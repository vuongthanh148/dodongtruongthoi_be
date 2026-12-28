package usecase

import (
	"context"
	"errors"
	"log"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

const (
	// SEODefaultAccount is shown before a key is installed; afterwards the key's own address is.
	SEODefaultAccount = "dodong-seo-reader@dodong-seo.iam.gserviceaccount.com"

	seoDailyHour     = 6 // Vietnam time
	seoHistoryMonths = 16
	seoTopRows       = 25
	seoSearchDelay   = 3 // Search Console's final numbers are 2 to 3 days old
	seoCheckEvery    = 10 * time.Minute
	seoErrorRetry    = 3 * time.Hour
	seoReadTimeout   = 3 * time.Minute
)

var (
	ErrSEONoKey     = errors.New("google key is not installed")
	ErrSEOTooSoon   = errors.New("checked less than 10 minutes ago")
	ErrSEONotNeeded = errors.New("numbers are up to date")

	seoZone    = time.FixedZone("ICT", 7*3600)
	seoSources = []string{domain.SEOSearch, domain.SEOVisits}
	seoRanges  = []int{7, 28}
)

// SEOReader is the Google client.
type SEOReader interface {
	Email() string
	SearchDays(ctx context.Context, from, to string) ([]domain.SEODay, error)
	SearchTop(ctx context.Context, from, to, dimension string) ([]domain.SEORow, error)
	Sitemap(ctx context.Context) (domain.SEOSitemap, error)
	Indexing(ctx context.Context) (domain.SEOIndexing, error)
	Visits(ctx context.Context, historyFrom string, periods []domain.SEOPeriod) ([]domain.SEODay, []domain.SEORange, error)
}

type SEOConfig struct {
	Site       string
	PropertyID string
	BadKey     bool // a key is set but cannot be read
}

// SEOUsecase reads Google once a day into the database. The admin page only ever
// reads the database, so opening it costs no Google call.
type SEOUsecase struct {
	cfg    SEOConfig
	repo   domain.SEORepository
	google SEOReader // nil without a usable key
	now    func() time.Time

	mu      sync.Mutex
	running map[string]bool
}

func NewSEOUsecase(cfg SEOConfig, repo domain.SEORepository, google SEOReader) *SEOUsecase {
	return &SEOUsecase{cfg: cfg, repo: repo, google: google, now: time.Now, running: map[string]bool{}}
}

// ---- What the page shows ---------------------------------------------------

type SEODayView struct {
	Date string `json:"date"`
	domain.SEOMetrics
}

type SEOSection struct {
	// State: ok | waiting (key is there, first read not done) | no_key | bad_key | no_access | api_off | quota | error
	State     string              `json:"state"`
	UpdatedAt *time.Time          `json:"updated_at,omitempty"`
	Running   bool                `json:"running"`
	Range     *domain.SEORange    `json:"range,omitempty"` // nil until the first good read
	Total     *domain.SEOMetrics  `json:"total,omitempty"`
	Previous  *domain.SEOMetrics  `json:"previous,omitempty"` // nil when the period before has no numbers
	Days      []SEODayView        `json:"days,omitempty"`     // every day of the range, zeros included
	Sitemap   *domain.SEOSitemap  `json:"sitemap,omitempty"`
	Indexing  *domain.SEOIndexing `json:"indexing,omitempty"`
}

type SEOView struct {
	Account     string     `json:"account"`
	Site        string     `json:"site"`
	PropertyID  string     `json:"property_id"`
	NextCheckAt *time.Time `json:"next_check_at,omitempty"` // set while a manual check has to wait
	Search      SEOSection `json:"search"`
	Visits      SEOSection `json:"visits"`
}

func (u *SEOUsecase) View(ctx context.Context, days int) (SEOView, error) {
	if days != 7 && days != 28 {
		return SEOView{}, domain.ErrInvalidInput
	}
	v := SEOView{Account: SEODefaultAccount, Site: u.cfg.Site, PropertyID: u.cfg.PropertyID}
	if u.google != nil {
		v.Account = u.google.Email()
	}
	for _, source := range seoSources {
		stored, err := u.repo.Get(ctx, source)
		if err != nil {
			return SEOView{}, err
		}
		section, err := u.section(ctx, source, days, stored)
		if err != nil {
			return SEOView{}, err
		}
		if source == domain.SEOSearch {
			v.Search = section
		} else {
			v.Visits = section
		}
		if u.google != nil && section.State != "ok" && stored.AttemptedAt != nil {
			if next := stored.AttemptedAt.Add(seoCheckEvery); next.After(u.now()) && (v.NextCheckAt == nil || next.Before(*v.NextCheckAt)) {
				v.NextCheckAt = &next
			}
		}
	}
	return v, nil
}

func (u *SEOUsecase) section(ctx context.Context, source string, days int, stored domain.SEOSource) (SEOSection, error) {
	s := SEOSection{State: stored.State, UpdatedAt: stored.SucceededAt}
	u.mu.Lock()
	s.Running = u.running[source]
	u.mu.Unlock()
	switch {
	case u.cfg.BadKey:
		s.State = "bad_key"
	case u.google == nil:
		s.State = "no_key"
	case s.State == "":
		s.State = "waiting"
	}
	if stored.Data == nil {
		return s, nil
	}
	rng, ok := stored.Data.Ranges[strconv.Itoa(days)]
	if !ok {
		return s, nil
	}
	from, err := time.Parse(time.DateOnly, rng.From)
	if err != nil {
		return s, err
	}
	to := from.AddDate(0, 0, days-1)
	rows, err := u.repo.Days(ctx, source, from.AddDate(0, 0, -days), to)
	if err != nil {
		return s, err
	}
	byDay := map[string]domain.SEOMetrics{}
	var current, previous []domain.SEOMetrics
	for _, r := range rows {
		byDay[r.Day.Format(time.DateOnly)] = r.SEOMetrics
		if r.Day.Before(from) {
			previous = append(previous, r.SEOMetrics)
		} else {
			current = append(current, r.SEOMetrics)
		}
	}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		s.Days = append(s.Days, SEODayView{Date: date, SEOMetrics: byDay[date]})
	}
	total := sumSearch(current)
	s.Total = &total
	if len(previous) > 0 {
		p := sumSearch(previous)
		s.Previous = &p
	}
	if source == domain.SEOVisits {
		// Users of a range are not the sum of its days: take Google's own totals.
		s.Total = rng.Total
		if s.Previous != nil {
			s.Previous = rng.Previous
		}
	}
	rng.Total, rng.Previous = nil, nil
	s.Range, s.Sitemap, s.Indexing = &rng, stored.Data.Sitemap, stored.Data.Indexing
	return s, nil
}

// sumSearch adds days up; the position is the average over impressions, as Google computes it.
func sumSearch(rows []domain.SEOMetrics) domain.SEOMetrics {
	var out domain.SEOMetrics
	var weighted float64
	for _, m := range rows {
		out.Clicks += m.Clicks
		out.Impressions += m.Impressions
		weighted += m.Position * float64(m.Impressions)
	}
	if out.Impressions > 0 {
		out.Position = weighted / float64(out.Impressions)
	}
	return out
}

// ---- Reading Google --------------------------------------------------------

// RunDaily reads Google once a day, or again after 3 hours when a read failed by accident.
// It sleeps until the next possible time instead of polling, so a sleeping database is left alone.
func (u *SEOUsecase) RunDaily(ctx context.Context, first time.Duration) {
	if u.google == nil {
		return // also the standby server, which has no key and must not touch the stored state
	}
	timer := time.NewTimer(first)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(u.readDue(ctx))
		}
	}
}

// lastDailyRun is the newest 06:00 (Vietnam) that has passed.
func lastDailyRun(now time.Time) time.Time {
	n := now.In(seoZone)
	at := time.Date(n.Year(), n.Month(), n.Day(), seoDailyHour, 0, 0, 0, seoZone)
	if at.After(n) {
		at = at.AddDate(0, 0, -1)
	}
	return at
}

// readDue reads each source that has not been tried since the last 06:00 and returns how long to sleep.
func (u *SEOUsecase) readDue(ctx context.Context) time.Duration {
	retry := false
	for _, source := range seoSources {
		notSince := lastDailyRun(u.now())
		stored, err := u.repo.Get(ctx, source)
		if err == nil && stored.State == "error" {
			if again := u.now().Add(-seoErrorRetry); again.After(notSince) {
				notSince = again
			}
		}
		var claimed bool
		if err == nil {
			claimed, err = u.claim(ctx, source, notSince)
		}
		if err != nil {
			log.Printf("seo: %s: %v", source, err)
			retry = true
			continue
		}
		if claimed {
			retry = u.read(ctx, source) == "error" || retry
		} else {
			retry = stored.State == "error" || retry
		}
	}
	sleep := lastDailyRun(u.now()).AddDate(0, 0, 1).Sub(u.now()) + time.Minute
	if retry && sleep > seoErrorRetry {
		sleep = seoErrorRetry + time.Minute
	}
	return sleep
}

// claim takes the right to read one source: not running here, and not tried since notSince by any server.
func (u *SEOUsecase) claim(ctx context.Context, source string, notSince time.Time) (bool, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running[source] {
		return false, nil
	}
	ok, err := u.repo.Claim(ctx, source, u.now(), notSince)
	if ok {
		u.running[source] = true
	}
	return ok, err
}

// read asks Google for one claimed source, stores the outcome and returns the new state.
func (u *SEOUsecase) read(parent context.Context, source string) string {
	defer func() {
		u.mu.Lock()
		delete(u.running, source)
		u.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(parent, seoReadTimeout)
	defer cancel()

	now := u.now()
	today := now.In(seoZone)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	history := today.AddDate(0, -seoHistoryMonths, 0)

	var report domain.SEOReport
	var days []domain.SEODay
	var err error
	if source == domain.SEOSearch {
		report, days, err = u.readSearch(ctx, today, history)
	} else {
		report, days, err = u.readVisits(ctx, today, history)
	}
	if err == nil {
		if err = u.repo.SaveReport(ctx, source, report, days, now, history); err == nil {
			log.Printf("seo: %s read, %d days", source, len(days))
			return "ok"
		}
	}
	state := seoState(err)
	log.Printf("seo: %s failed (%s): %v", source, state, err)
	// The read may have used up its own time: store the outcome with a fresh limit.
	saveCtx, cancelSave := context.WithTimeout(context.WithoutCancel(parent), 10*time.Second)
	defer cancelSave()
	if saveErr := u.repo.SaveFailure(saveCtx, source, state); saveErr != nil {
		log.Printf("seo: %s: could not store the state: %v", source, saveErr)
	}
	return state
}

func seoState(err error) string {
	switch {
	case errors.Is(err, domain.ErrGoogleBadKey):
		return "bad_key"
	case errors.Is(err, domain.ErrGoogleNoAccess):
		return "no_access"
	case errors.Is(err, domain.ErrGoogleAPIOff):
		return "api_off"
	case errors.Is(err, domain.ErrGoogleQuota):
		return "quota"
	}
	return "error"
}

// periods are the 7 and 28 days that end on last, each with the same number of days before it.
func periods(last time.Time) []domain.SEOPeriod {
	date := func(back int) string { return last.AddDate(0, 0, -back).Format(time.DateOnly) }
	out := make([]domain.SEOPeriod, len(seoRanges))
	for i, n := range seoRanges {
		out[i] = domain.SEOPeriod{From: date(n - 1), To: date(0), PrevFrom: date(2*n - 1), PrevTo: date(n)}
	}
	return out
}

func (u *SEOUsecase) readSearch(ctx context.Context, today, history time.Time) (domain.SEOReport, []domain.SEODay, error) {
	report := domain.SEOReport{Ranges: map[string]domain.SEORange{}}
	days, err := u.google.SearchDays(ctx, history.Format(time.DateOnly), today.Format(time.DateOnly))
	if err != nil {
		return report, nil, err
	}
	// Days without impressions are missing from the answer, so a quiet shop's newest row can be old.
	last := today.AddDate(0, 0, -seoSearchDelay)
	for _, d := range days {
		if d.Day.After(last) {
			last = d.Day
		}
	}
	for i, p := range periods(last) {
		rng := domain.SEORange{From: p.From, To: p.To}
		if rng.Queries, err = u.top(ctx, p, "query"); err != nil {
			return report, nil, err
		}
		if rng.Pages, err = u.top(ctx, p, "page"); err != nil {
			return report, nil, err
		}
		report.Ranges[strconv.Itoa(seoRanges[i])] = rng
	}

	// Sitemap and indexing are extras: when one fails, its last good answer stays.
	stored, err := u.repo.Get(ctx, domain.SEOSearch)
	if err != nil {
		return report, nil, err
	}
	if stored.Data != nil {
		report.Sitemap, report.Indexing = stored.Data.Sitemap, stored.Data.Indexing
	}
	if sitemap, err := u.google.Sitemap(ctx); err != nil {
		log.Printf("seo: sitemap: %v", err)
	} else {
		report.Sitemap = &sitemap
	}
	if indexing, err := u.google.Indexing(ctx); err != nil {
		log.Printf("seo: indexing: %v", err)
	} else {
		report.Indexing = &indexing
	}
	return report, days, nil
}

func (u *SEOUsecase) top(ctx context.Context, p domain.SEOPeriod, dimension string) ([]domain.SEORow, error) {
	rows, err := u.google.SearchTop(ctx, p.From, p.To, dimension)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Clicks != rows[j].Clicks {
			return rows[i].Clicks > rows[j].Clicks
		}
		return rows[i].Impressions > rows[j].Impressions
	})
	return rows[:min(len(rows), seoTopRows)], nil
}

func (u *SEOUsecase) readVisits(ctx context.Context, today, history time.Time) (domain.SEOReport, []domain.SEODay, error) {
	report := domain.SEOReport{Ranges: map[string]domain.SEORange{}}
	days, ranges, err := u.google.Visits(ctx, history.Format(time.DateOnly), periods(today.AddDate(0, 0, -1)))
	if err != nil {
		return report, nil, err
	}
	for i, rng := range ranges {
		report.Ranges[strconv.Itoa(seoRanges[i])] = rng
	}
	return report, days, nil
}

// Check reads the sources that are not working now, in the background. It is for setup and
// for errors: working numbers are refreshed by the daily run only.
func (u *SEOUsecase) Check(ctx context.Context) error {
	if u.google == nil {
		return ErrSEONoKey
	}
	needed, started := false, false
	for _, source := range seoSources {
		stored, err := u.repo.Get(ctx, source)
		if err != nil {
			return err
		}
		if stored.State == "ok" {
			continue
		}
		needed = true
		ok, err := u.claim(ctx, source, u.now().Add(-seoCheckEvery))
		if err != nil {
			return err
		}
		if ok {
			started = true
			go u.read(context.WithoutCancel(ctx), source) // longer than one request may take
		}
	}
	switch {
	case !needed:
		return ErrSEONotNeeded
	case !started:
		return ErrSEOTooSoon
	}
	return nil
}
