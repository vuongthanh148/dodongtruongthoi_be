package usecase

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/infrastructure/tiktok"
)

// TikTokAPI is the part of the TikTok client lead sync uses.
type TikTokAPI interface {
	ExchangeCode(ctx context.Context, authCode string) (tiktok.Token, error)
	ListLibraries(ctx context.Context, token string) ([]tiktok.Library, error)
	LeadTask(ctx context.Context, token, libraryID, pageID, taskID string) (id, status string, err error)
	DownloadLeads(ctx context.Context, token, libraryID, taskID string) ([]byte, error)
	MockLead(ctx context.Context, token, libraryID, pageID string, remove bool) error
	Subscribe(ctx context.Context, token, libraryID, callbackURL string) (string, error)
	Subscriptions(ctx context.Context) ([]tiktok.Subscription, error)
	Unsubscribe(ctx context.Context, subscriptionID string) error
}

type tokenBox interface {
	Seal(plain string) (string, error)
	Open(sealed string) (string, error)
}

type TikTokSyncConfig struct {
	AppID      string
	AppSecret  string // signs the OAuth state
	PublicURL  string // https://host, no trailing slash
	URLToken   string // optional path segment of the webhook URL
	LibraryID  string
	FormPageID string
}

var (
	ErrTikTokNotConfigured = errors.New("tiktok app id/secret not configured")
	ErrTikTokNotConnected  = errors.New("tiktok not authorized yet")
	ErrTikTokBusy          = errors.New("another tiktok job is running")
	ErrTikTokBadState      = errors.New("invalid or expired state")
)

const oauthStateTTL = 30 * time.Minute

// TikTokSyncUsecase connects the website to TikTok: OAuth, lead download,
// webhook subscription and its health.
type TikTokSyncUsecase struct {
	cfg   TikTokSyncConfig
	api   TikTokAPI
	conns domain.TikTokConnectionRepository
	leads domain.TikTokLeadRepository
	box   tokenBox
	now   func() time.Time

	// Polling of a download task; tests shorten these.
	pollEvery, pollFor time.Duration

	mu      sync.Mutex
	running string
	last    JobResult
}

func NewTikTokSyncUsecase(cfg TikTokSyncConfig, api TikTokAPI, conns domain.TikTokConnectionRepository,
	leads domain.TikTokLeadRepository, box tokenBox) *TikTokSyncUsecase {
	return &TikTokSyncUsecase{cfg: cfg, api: api, conns: conns, leads: leads, box: box, now: time.Now,
		pollEvery: 2 * time.Second, pollFor: 90 * time.Second}
}

// ---- OAuth -----------------------------------------------------------------

func (u *TikTokSyncUsecase) RedirectURL() string { return u.cfg.PublicURL + "/oauth/tiktok/callback" }

// CallbackURL is where TikTok delivers leads.
func (u *TikTokSyncUsecase) CallbackURL() string {
	cb := u.cfg.PublicURL + "/webhooks/tiktok-leads"
	if u.cfg.URLToken != "" {
		cb += "/" + u.cfg.URLToken
	}
	return cb
}

// AuthorizeURL is the link the Business Center admin opens to consent.
func (u *TikTokSyncUsecase) AuthorizeURL() (string, error) {
	if u.cfg.AppID == "" || u.cfg.AppSecret == "" {
		return "", ErrTikTokNotConfigured
	}
	q := url.Values{"app_id": {u.cfg.AppID}, "state": {u.newState()}, "redirect_uri": {u.RedirectURL()}}
	return "https://business-api.tiktok.com/portal/auth?" + q.Encode(), nil
}

func (u *TikTokSyncUsecase) stateMAC(payload string) string {
	m := hmac.New(sha256.New, []byte(u.cfg.AppSecret))
	m.Write([]byte("tiktok-oauth|" + payload))
	return hex.EncodeToString(m.Sum(nil))
}

func (u *TikTokSyncUsecase) newState() string {
	nonce := make([]byte, 6)
	_, _ = rand.Read(nonce)
	payload := strconv.FormatInt(u.now().Unix(), 10) + "-" + hex.EncodeToString(nonce)
	return payload + "." + u.stateMAC(payload)
}

func (u *TikTokSyncUsecase) checkState(state string) error {
	payload, mac, ok := strings.Cut(state, ".")
	if !ok || !hmac.Equal([]byte(mac), []byte(u.stateMAC(payload))) {
		return ErrTikTokBadState
	}
	stamp, _, _ := strings.Cut(payload, "-")
	secs, err := strconv.ParseInt(stamp, 10, 64)
	age := u.now().Sub(time.Unix(secs, 0))
	if err != nil || age < -time.Minute || age > oauthStateTTL {
		return ErrTikTokBadState
	}
	return nil
}

// HandleCallback verifies the state, trades the code for a token and stores it
// encrypted. A new token clears the old subscription state.
func (u *TikTokSyncUsecase) HandleCallback(ctx context.Context, authCode, state string) error {
	if u.cfg.AppID == "" || u.cfg.AppSecret == "" {
		return ErrTikTokNotConfigured
	}
	if err := u.checkState(state); err != nil {
		return err
	}
	if authCode == "" {
		return errors.New("authorization code missing")
	}
	tok, err := u.api.ExchangeCode(ctx, authCode)
	if err != nil {
		return err
	}
	sealed, err := u.box.Seal(tok.AccessToken)
	if err != nil {
		return err
	}
	if err := u.conns.SaveToken(ctx, domain.TikTokConnection{
		AccessTokenEnc: sealed, Scope: tok.Scope, AdvertiserIDs: strings.Join(tok.AdvertiserIDs, ","),
		AuthorizedAt: u.now().UTC(),
	}); err != nil {
		return err
	}
	log.Printf("tiktok oauth: token stored (scope=%q advertisers=%d)", tok.Scope, len(tok.AdvertiserIDs))
	return nil
}

func (u *TikTokSyncUsecase) token(ctx context.Context) (string, error) {
	conn, ok, err := u.conns.Get(ctx)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrTikTokNotConnected
	}
	return u.box.Open(conn.AccessTokenEnc)
}

// ---- Status ----------------------------------------------------------------

type SyncStatus struct {
	AppConfigured bool       `json:"app_configured"`
	Connected     bool       `json:"connected"`
	AuthorizedAt  *time.Time `json:"authorized_at,omitempty"`
	Scope         string     `json:"scope,omitempty"`

	LibraryID  string `json:"library_id"`
	FormPageID string `json:"form_page_id"`

	Subscribed        bool       `json:"subscribed"`
	SubscriptionID    string     `json:"subscription_id,omitempty"`
	SubscriptionError string     `json:"subscription_error,omitempty"`
	CheckedAt         *time.Time `json:"subscription_checked_at,omitempty"`

	RedirectURL string    `json:"redirect_url"`
	Job         JobResult `json:"job"`
}

func (u *TikTokSyncUsecase) Status(ctx context.Context) (SyncStatus, error) {
	st := SyncStatus{
		AppConfigured: u.cfg.AppID != "" && u.cfg.AppSecret != "",
		LibraryID:     u.cfg.LibraryID, FormPageID: u.cfg.FormPageID, RedirectURL: u.RedirectURL(),
	}
	conn, ok, err := u.conns.Get(ctx)
	if err != nil {
		return st, err
	}
	if ok {
		st.Connected, st.Scope = true, conn.Scope
		at := conn.AuthorizedAt
		st.AuthorizedAt = &at
		st.Subscribed, st.SubscriptionID = conn.SubscriptionOK, conn.SubscriptionID
		st.SubscriptionError, st.CheckedAt = conn.SubscriptionError, conn.SubscriptionCheckedAt
	}
	u.mu.Lock()
	st.Job = u.last
	if u.running != "" {
		st.Job = u.last // still the "running" record set by StartJob
	}
	u.mu.Unlock()
	return st, nil
}

// ---- Subscription ----------------------------------------------------------

func (u *TikTokSyncUsecase) hasOurSubscription(subs []tiktok.Subscription) (string, bool) {
	for _, s := range subs {
		if strings.EqualFold(s.Entity, "LEAD") && s.CallbackURL == u.CallbackURL() {
			return s.ID, true
		}
	}
	return "", false
}

// Subscribe registers the callback for the form library, reusing an existing
// identical subscription, then confirms it with /subscription/get/. Once ours is
// confirmed, subscriptions left on a previous address of this API are removed.
func (u *TikTokSyncUsecase) Subscribe(ctx context.Context) (string, error) {
	tok, err := u.token(ctx)
	if err != nil {
		return "", err
	}
	subs, err := u.api.Subscriptions(ctx)
	if err != nil {
		return "", err
	}
	id, found := u.hasOurSubscription(subs)
	if !found {
		if _, err := u.api.Subscribe(ctx, tok, u.cfg.LibraryID, u.CallbackURL()); err != nil {
			return "", err
		}
		if subs, err = u.api.Subscriptions(ctx); err != nil {
			return "", err
		}
		if id, found = u.hasOurSubscription(subs); !found {
			return "", errors.New("subscription not listed by tiktok after creating it")
		}
	}
	if err := u.conns.SaveSubscription(ctx, id, u.now().UTC()); err != nil {
		return "", err
	}
	log.Printf("tiktok subscription active: id=%s", id)
	for _, s := range subs {
		if !u.isPreviousAddress(s) {
			continue
		}
		// Not fatal: an extra delivery is stored once anyway, and the next Subscribe tries again.
		if err := u.api.Unsubscribe(ctx, s.ID); err != nil {
			log.Printf("tiktok old subscription not removed: id=%s: %v", s.ID, err)
			continue
		}
		log.Printf("tiktok old subscription removed: id=%s", s.ID)
	}
	return id, nil
}

// isPreviousAddress reports a lead subscription with our exact webhook path on another host.
func (u *TikTokSyncUsecase) isPreviousAddress(s tiktok.Subscription) bool {
	theirs, err1 := url.Parse(s.CallbackURL)
	ours, err2 := url.Parse(u.CallbackURL())
	return err1 == nil && err2 == nil && s.ID != "" && strings.EqualFold(s.Entity, "LEAD") &&
		theirs.Path == ours.Path && theirs.Host != ours.Host
}

func (u *TikTokSyncUsecase) Unsubscribe(ctx context.Context) error {
	conn, ok, err := u.conns.Get(ctx)
	if err != nil {
		return err
	}
	if !ok || conn.SubscriptionID == "" {
		return errors.New("no stored subscription")
	}
	if err := u.api.Unsubscribe(ctx, conn.SubscriptionID); err != nil {
		return err
	}
	return u.conns.SaveHealth(ctx, false, "unsubscribed", u.now().UTC())
}

// HealthCheck confirms TikTok still lists our subscription. A revoked token or a
// removed subscription stops leads silently, so a failure is logged loudly and
// kept in the status for the admin to see. No-op before the first authorization.
func (u *TikTokSyncUsecase) HealthCheck(ctx context.Context) {
	conn, ok, err := u.conns.Get(ctx)
	if err != nil || !ok || conn.SubscriptionID == "" {
		return
	}
	at := u.now().UTC()
	problem := ""
	if subs, err := u.api.Subscriptions(ctx); err != nil {
		problem = "cannot list subscriptions: " + err.Error()
	} else if _, found := u.hasOurSubscription(subs); !found {
		problem = "subscription is gone at TikTok (token revoked or removed); re-authorize and subscribe again"
	}
	if problem != "" {
		log.Printf("ALERT tiktok lead sync unhealthy: %s", problem)
	}
	if err := u.conns.SaveHealth(ctx, problem == "", problem, at); err != nil {
		log.Printf("tiktok health: save failed: %v", err)
	}
}

// RunHealthLoop checks shortly after start, then every interval, until ctx ends.
func (u *TikTokSyncUsecase) RunHealthLoop(ctx context.Context, first, every time.Duration) {
	timer := time.NewTimer(first)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			u.HealthCheck(cctx)
			cancel()
			timer.Reset(every)
		}
	}
}

// ---- Download jobs ---------------------------------------------------------

// JobResult is the outcome of the last background job. Counts only: no lead
// data is kept here.
type JobResult struct {
	Kind         string     `json:"kind"`
	State        string     `json:"state"` // running | done | failed
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	Error        string     `json:"error,omitempty"`
	LibraryFound *bool      `json:"library_found,omitempty"`
	Libraries    *int       `json:"libraries,omitempty"`
	LeadsInFile  *int       `json:"leads_in_file,omitempty"`
	Inserted     *int       `json:"inserted,omitempty"`
	Completed    *int       `json:"completed,omitempty"`
}

// Job kinds.
const (
	JobCheck  = "check"  // library list + download, counts only
	JobImport = "import" // insert leads missing from the CMS, fill id-only rows
	JobFill   = "fill"   // only fill id-only rows (never inserts)
)

// StartJob runs a job in the background. Only one runs at a time.
func (u *TikTokSyncUsecase) StartJob(kind string) error {
	if kind != JobCheck && kind != JobImport && kind != JobFill {
		return domain.ErrInvalidInput
	}
	u.mu.Lock()
	if u.running != "" {
		u.mu.Unlock()
		return ErrTikTokBusy
	}
	started := u.now().UTC()
	u.running = kind
	u.last = JobResult{Kind: kind, State: "running", StartedAt: started}
	u.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), u.pollFor+30*time.Second)
		defer cancel()
		res := u.runJob(ctx, kind)
		at := u.now().UTC()
		res.Kind, res.StartedAt, res.FinishedAt = kind, started, &at
		u.mu.Lock()
		u.last, u.running = res, ""
		u.mu.Unlock()
		log.Printf("tiktok job %s: %s %s", kind, res.State, res.Error)
	}()
	return nil
}

// QueueFill is the webhook's hook for id-only deliveries. It is quiet when a
// job is already running.
func (u *TikTokSyncUsecase) QueueFill(int) {
	if err := u.StartJob(JobFill); err != nil && !errors.Is(err, ErrTikTokBusy) && !errors.Is(err, ErrTikTokNotConnected) {
		log.Printf("tiktok fill not started: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func (u *TikTokSyncUsecase) runJob(ctx context.Context, kind string) JobResult {
	fail := func(err error) JobResult { return JobResult{State: "failed", Error: err.Error()} }
	tok, err := u.token(ctx)
	if err != nil {
		return fail(err)
	}

	out := JobResult{State: "done"}
	if kind == JobCheck {
		libs, err := u.api.ListLibraries(ctx, tok)
		if err != nil {
			return fail(err)
		}
		found := false
		for _, l := range libs {
			if l.ID == u.cfg.LibraryID {
				found = true
			}
		}
		out.Libraries, out.LibraryFound = ptr(len(libs)), ptr(found)
		if !found {
			return out // nothing to download from
		}
	}

	data, err := u.downloadCSV(ctx, tok)
	if err != nil {
		return fail(err)
	}
	leads, err := parseLeadCSV(data, u.now().UTC())
	if err != nil {
		return fail(err)
	}
	out.LeadsInFile = ptr(len(leads))

	switch kind {
	case JobImport:
		inserted, err := u.leads.InsertIgnore(ctx, leads)
		if err != nil {
			return fail(err)
		}
		out.Inserted = ptr(inserted)
		fallthrough
	case JobFill:
		done, err := u.leads.FillMissing(ctx, leads)
		if err != nil {
			return fail(err)
		}
		out.Completed = ptr(done)
	}
	return out
}

func (u *TikTokSyncUsecase) downloadCSV(ctx context.Context, tok string) ([]byte, error) {
	taskID, status, err := u.api.LeadTask(ctx, tok, u.cfg.LibraryID, u.cfg.FormPageID, "")
	if err != nil {
		return nil, err
	}
	deadline := u.now().Add(u.pollFor)
	for status != "SUCCEED" {
		if status == "FAILED" {
			return nil, errors.New("tiktok download task failed")
		}
		if u.now().After(deadline) {
			return nil, errors.New("tiktok download task timed out")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(u.pollEvery):
		}
		if _, status, err = u.api.LeadTask(ctx, tok, u.cfg.LibraryID, u.cfg.FormPageID, taskID); err != nil {
			return nil, err
		}
	}
	return u.api.DownloadLeads(ctx, tok, u.cfg.LibraryID, taskID)
}

// MockLead creates or deletes the form's one test lead.
func (u *TikTokSyncUsecase) MockLead(ctx context.Context, remove bool) error {
	tok, err := u.token(ctx)
	if err != nil {
		return err
	}
	return u.api.MockLead(ctx, tok, u.cfg.LibraryID, u.cfg.FormPageID, remove)
}

// ---- CSV -------------------------------------------------------------------

var csvMetaColumns = map[string]bool{
	"leadid": true, "createdtime": true, "adid": true, "adname": true, "adgroupid": true,
	"adgroupname": true, "campaignid": true, "campaignname": true, "formid": true, "formname": true,
}

// parseLeadCSV turns TikTok's lead file (csv, or a zip holding one) into leads
// by rebuilding each row in the webhook's shape, so one parser serves both.
func parseLeadCSV(data []byte, now time.Time) ([]domain.TikTokLead, error) {
	if bytes.HasPrefix(data, []byte("PK")) {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil || len(zr.File) == 0 {
			return nil, errors.New("lead file is not a readable zip")
		}
		f, err := zr.File[0].Open()
		if err != nil {
			return nil, errors.New("lead file is not a readable zip")
		}
		defer f.Close()
		if data, err = io.ReadAll(io.LimitReader(f, 64<<20)); err != nil {
			return nil, errors.New("lead file is not a readable zip")
		}
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, errors.New("lead file is not valid csv")
	}
	if len(rows) == 0 {
		return nil, errors.New("lead file is empty")
	}
	header := rows[0]
	col := map[string]int{}
	for i, h := range header {
		col[normalizeKey(h)] = i
	}
	idCol, ok := col["leadid"]
	if !ok {
		// An error body inside the file (see the download docs).
		return nil, errors.New("lead file has no 'lead id' column")
	}
	cell := func(row []string, i int) string {
		if i < 0 || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}

	var leads []domain.TikTokLead
	for _, row := range rows[1:] {
		id := cell(row, idCol)
		if id == "" {
			continue
		}
		var changes []any
		for i, h := range header {
			if v := cell(row, i); v != "" && !csvMetaColumns[normalizeKey(h)] {
				changes = append(changes, map[string]any{"field": h, "value": v})
			}
		}
		entry := map[string]any{
			"lead_id": id, "page_id": cell(row, indexOf(col, "formid")),
			"create_time": cell(row, indexOf(col, "createdtime")), "lead_source": "DOWNLOAD", "changes": changes,
		}
		raw, _ := json.Marshal(entry)
		leads = append(leads, parseTikTokEntry(entry, raw, raw, now))
	}
	return leads, nil
}

func indexOf(col map[string]int, key string) int {
	if i, ok := col[key]; ok {
		return i
	}
	return -1
}
