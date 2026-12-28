package usecase

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type fakeSEORepo struct {
	mu      sync.Mutex
	sources map[string]domain.SEOSource
	days    map[string][]domain.SEODay
}

func (r *fakeSEORepo) Get(_ context.Context, s string) (domain.SEOSource, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sources[s], nil
}
func (r *fakeSEORepo) Claim(_ context.Context, s string, now, notSince time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row := r.sources[s]
	if row.AttemptedAt != nil && !row.AttemptedAt.Before(notSince) {
		return false, nil
	}
	row.AttemptedAt = &now
	r.sources[s] = row
	return true, nil
}
func (r *fakeSEORepo) SaveReport(_ context.Context, s string, data domain.SEOReport, days []domain.SEODay, now, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	row := r.sources[s]
	row.State, row.SucceededAt, row.Data = "ok", &now, &data
	r.sources[s], r.days[s] = row, days
	return nil
}
func (r *fakeSEORepo) SaveFailure(_ context.Context, s, state string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	row := r.sources[s]
	row.State = state
	r.sources[s] = row
	return nil
}
func (r *fakeSEORepo) Days(_ context.Context, s string, from, to time.Time) ([]domain.SEODay, error) {
	var out []domain.SEODay
	for _, d := range r.days[s] {
		if !d.Day.Before(from) && !d.Day.After(to) {
			out = append(out, d)
		}
	}
	return out, nil
}

type fakeGoogle struct {
	searchErr, visitsErr error
	searchReads, visits  int
	days                 []domain.SEODay
}

func (g *fakeGoogle) Email() string { return "key@owner" }
func (g *fakeGoogle) SearchDays(context.Context, string, string) ([]domain.SEODay, error) {
	g.searchReads++
	return g.days, g.searchErr
}
func (g *fakeGoogle) SearchTop(context.Context, string, string, string) ([]domain.SEORow, error) {
	rows := []domain.SEORow{{Name: "few", SEOMetrics: domain.SEOMetrics{Impressions: 1}}, {Name: "many", SEOMetrics: domain.SEOMetrics{Impressions: 9}}}
	for i := range 40 {
		rows = append(rows, domain.SEORow{Name: fmt.Sprint(i)})
	}
	return rows, nil
}
func (g *fakeGoogle) Sitemap(context.Context) (domain.SEOSitemap, error) {
	return domain.SEOSitemap{}, errors.New("down")
}
func (g *fakeGoogle) Indexing(context.Context) (domain.SEOIndexing, error) {
	return domain.SEOIndexing{Total: 26, Checked: 26, Indexed: 21}, nil
}
func (g *fakeGoogle) Visits(_ context.Context, _ string, p []domain.SEOPeriod) ([]domain.SEODay, []domain.SEORange, error) {
	g.visits++
	out := make([]domain.SEORange, len(p))
	for i := range p {
		out[i] = domain.SEORange{From: p[i].From, To: p[i].To, Total: &domain.SEOMetrics{Users: 5}, Previous: &domain.SEOMetrics{}}
	}
	return nil, out, g.visitsErr
}

func seoDay(date string, clicks, impressions int64, position float64) domain.SEODay {
	d, _ := time.Parse(time.DateOnly, date)
	return domain.SEODay{Day: d, SEOMetrics: domain.SEOMetrics{Clicks: clicks, Impressions: impressions, Position: position}}
}

func newSEOTest(g *fakeGoogle) (*SEOUsecase, *fakeSEORepo, *time.Time) {
	repo := &fakeSEORepo{sources: map[string]domain.SEOSource{}, days: map[string][]domain.SEODay{}}
	u := NewSEOUsecase(SEOConfig{Site: "s", PropertyID: "p"}, repo, g)
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, seoZone)
	u.now = func() time.Time { return now }
	return u, repo, &now
}

func TestSEOReadsOnceADay(t *testing.T) {
	g := &fakeGoogle{}
	u, _, now := newSEOTest(g)
	ctx := context.Background()
	if sleep := u.readDue(ctx); sleep != 21*time.Hour+time.Minute {
		t.Errorf("sleep %v", sleep)
	}
	*now = now.Add(5 * time.Hour) // a restart in the afternoon
	u.readDue(ctx)
	for range 20 { // staff open the page
		if _, err := u.View(ctx, 7); err != nil {
			t.Fatal(err)
		}
	}
	if err := u.Check(ctx); !errors.Is(err, ErrSEONotNeeded) {
		t.Errorf("check on working numbers: %v", err)
	}
	if g.searchReads != 1 || g.visits != 1 {
		t.Fatalf("read %d and %d times", g.searchReads, g.visits)
	}
	*now = now.Add(16*time.Hour + time.Minute) // 06:01 the next day
	u.readDue(ctx)
	if g.searchReads != 2 {
		t.Errorf("no read the next day")
	}
}

func TestSEOFailureKeepsNumbersAndTheOtherSource(t *testing.T) {
	g := &fakeGoogle{days: []domain.SEODay{seoDay("2026-12-25", 2, 10, 4)}}
	u, repo, now := newSEOTest(g)
	ctx := context.Background()
	u.readDue(ctx)
	g.searchErr = fmt.Errorf("%w: http 403", domain.ErrGoogleNoAccess)
	*now = now.Add(24 * time.Hour)
	u.readDue(ctx)
	v, err := u.View(ctx, 7)
	if err != nil || v.Search.State != "no_access" || v.Search.Total == nil || v.Search.Total.Clicks != 2 || v.Visits.State != "ok" || v.Account != "key@owner" {
		t.Fatalf("%+v %v", v, err)
	}
	if err := u.Check(ctx); !errors.Is(err, ErrSEOTooSoon) || v.NextCheckAt == nil {
		t.Errorf("check right after an attempt: %v", err)
	}
	*now = now.Add(11 * time.Minute)
	visits := g.visits
	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if s, _ := repo.Get(ctx, domain.SEOSearch); s.State == "no_access" {
			time.Sleep(time.Millisecond)
		}
	}
	if g.visits != visits {
		t.Error("a check must not read the source that works")
	}
}

func TestSEOAccidentalErrorIsRetriedAfterThreeHours(t *testing.T) {
	g := &fakeGoogle{visitsErr: errors.New("timeout")}
	u, _, now := newSEOTest(g)
	if sleep := u.readDue(context.Background()); sleep != 3*time.Hour+time.Minute {
		t.Errorf("sleep %v", sleep)
	}
	*now = now.Add(3*time.Hour + time.Minute)
	u.readDue(context.Background())
	if g.visits != 2 || g.searchReads != 1 {
		t.Errorf("visits %d search %d", g.visits, g.searchReads)
	}
}

func TestSEOViewNumbers(t *testing.T) {
	g := &fakeGoogle{days: []domain.SEODay{
		seoDay("2026-12-17", 1, 10, 20), // the 7 days before
		seoDay("2026-12-20", 3, 30, 10), seoDay("2026-12-25", 1, 10, 2),
	}}
	u, _, _ := newSEOTest(g)
	u.readDue(context.Background())
	v, err := u.View(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	s := v.Search
	if s.Range.From != "2026-12-19" || s.Range.To != "2026-12-25" || len(s.Days) != 7 || s.Days[1].Clicks != 3 || s.Days[2].Impressions != 0 {
		t.Errorf("%+v %+v", s.Range, s.Days)
	}
	if s.Total.Clicks != 4 || s.Total.Position != 8 || s.Previous == nil || s.Previous.Clicks != 1 {
		t.Errorf("total %+v previous %+v", s.Total, s.Previous)
	}
	if len(s.Range.Queries) != 25 || s.Range.Queries[0].Name != "many" || s.Indexing.Indexed != 21 || s.Sitemap != nil {
		t.Errorf("queries %d indexing %+v sitemap %+v", len(s.Range.Queries), s.Indexing, s.Sitemap)
	}
	if v.Visits.Total.Users != 5 || v.Visits.Previous != nil || v.Visits.Range.To != "2026-12-27" {
		t.Errorf("visits %+v", v.Visits)
	}
	if _, err := u.View(context.Background(), 30); !errors.Is(err, domain.ErrInvalidInput) {
		t.Error("only 7 and 28 days")
	}
}

func TestSEOWithoutKey(t *testing.T) {
	repo := &fakeSEORepo{sources: map[string]domain.SEOSource{}, days: map[string][]domain.SEODay{}}
	u := NewSEOUsecase(SEOConfig{}, repo, nil)
	v, err := u.View(context.Background(), 28)
	if err != nil || v.Search.State != "no_key" || v.Account != SEODefaultAccount {
		t.Errorf("%+v %v", v, err)
	}
	if err := u.Check(context.Background()); !errors.Is(err, ErrSEONoKey) || len(repo.sources) != 0 {
		t.Errorf("%v, touched %v", err, repo.sources)
	}
	bad := NewSEOUsecase(SEOConfig{BadKey: true}, repo, nil)
	if v, _ := bad.View(context.Background(), 7); v.Visits.State != "bad_key" {
		t.Errorf("%s", v.Visits.State)
	}
}
