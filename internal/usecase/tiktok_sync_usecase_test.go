package usecase

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/infrastructure/tiktok"
)

type fakeAPI struct {
	mu        sync.Mutex
	subs      []tiktok.Subscription
	subscribe int
	libs      []tiktok.Library
	csv       string
	taskPolls int
	exchErr   error
	listErr   error
}

func (f *fakeAPI) ExchangeCode(_ context.Context, code string) (tiktok.Token, error) {
	if f.exchErr != nil {
		return tiktok.Token{}, f.exchErr
	}
	return tiktok.Token{AccessToken: "plain-token-xyz", Scope: "leads", AdvertiserIDs: []string{"1"}}, nil
}
func (f *fakeAPI) ListLibraries(context.Context, string) ([]tiktok.Library, error) {
	return f.libs, nil
}
func (f *fakeAPI) LeadTask(_ context.Context, _, _, _, taskID string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if taskID == "" {
		return "T1", "CREATED", nil
	}
	f.taskPolls++
	if f.taskPolls < 2 {
		return "T1", "RUNNING", nil
	}
	return "T1", "SUCCEED", nil
}
func (f *fakeAPI) DownloadLeads(context.Context, string, string, string) ([]byte, error) {
	return []byte(f.csv), nil
}
func (f *fakeAPI) MockLead(context.Context, string, string, string, bool) error { return nil }
func (f *fakeAPI) Subscribe(_ context.Context, _, lib, cb string) (string, error) {
	f.subscribe++
	f.subs = append(f.subs, tiktok.Subscription{ID: "S1", Entity: "LEAD", CallbackURL: cb})
	return "S1", nil
}
func (f *fakeAPI) Subscriptions(context.Context) ([]tiktok.Subscription, error) {
	return f.subs, f.listErr
}
func (f *fakeAPI) Unsubscribe(context.Context, string) error { f.subs = nil; return nil }

type memConn struct {
	c  domain.TikTokConnection
	ok bool
}

func (m *memConn) Get(context.Context) (domain.TikTokConnection, bool, error) { return m.c, m.ok, nil }
func (m *memConn) SaveToken(_ context.Context, c domain.TikTokConnection) error {
	m.c, m.ok = c, true
	return nil
}
func (m *memConn) SaveSubscription(_ context.Context, id string, at time.Time) error {
	m.c.SubscriptionID, m.c.SubscriptionOK, m.c.SubscriptionError, m.c.SubscriptionCheckedAt = id, true, "", &at
	return nil
}
func (m *memConn) SaveHealth(_ context.Context, ok bool, e string, at time.Time) error {
	m.c.SubscriptionOK, m.c.SubscriptionError, m.c.SubscriptionCheckedAt = ok, e, &at
	return nil
}

type memLeads struct {
	mu    sync.Mutex
	leads map[string]domain.TikTokLead
}

func (m *memLeads) InsertIgnore(_ context.Context, ls []domain.TikTokLead) ([]domain.TikTokLead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.TikTokLead
	for _, l := range ls {
		if _, ok := m.leads[l.TikTokLeadID]; !ok {
			m.leads[l.TikTokLeadID] = l
			out = append(out, l)
		}
	}
	return out, nil
}
func (m *memLeads) FillMissing(_ context.Context, ls []domain.TikTokLead) ([]domain.TikTokLead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.TikTokLead
	for _, l := range ls {
		if cur, ok := m.leads[l.TikTokLeadID]; ok && cur.Name == "" && cur.Phone == "" {
			cur.Name, cur.Phone, cur.SizeAnswer = l.Name, l.Phone, l.SizeAnswer
			m.leads[l.TikTokLeadID] = cur
			out = append(out, l)
		}
	}
	return out, nil
}
func (m *memLeads) List(context.Context, string, int) ([]domain.TikTokLead, error) { return nil, nil }
func (m *memLeads) Get(context.Context, string) (domain.TikTokLead, error) {
	return domain.TikTokLead{}, domain.ErrNotFound
}
func (m *memLeads) Update(context.Context, string, *string, *string) (domain.TikTokLead, error) {
	return domain.TikTokLead{}, domain.ErrNotFound
}
func (m *memLeads) Delete(context.Context, string) error { return nil }

type xorBox struct{}

func (xorBox) Seal(s string) (string, error) { return "sealed:" + reverse(s), nil }
func (xorBox) Open(s string) (string, error) { return reverse(strings.TrimPrefix(s, "sealed:")), nil }
func reverse(s string) string {
	b := []byte(s)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

func newSync() (*TikTokSyncUsecase, *fakeAPI, *memConn, *memLeads) {
	api := &fakeAPI{libs: []tiktok.Library{{ID: "7316012341567570177"}}}
	conns, leads := &memConn{}, &memLeads{leads: map[string]domain.TikTokLead{}}
	u := NewTikTokSyncUsecase(TikTokSyncConfig{
		AppID: "app1", AppSecret: "sec", PublicURL: "https://api.example", URLToken: "urltok",
		LibraryID: "7316012341567570177", FormPageID: "7316012341567602945",
	}, api, conns, leads, xorBox{})
	u.pollEvery, u.pollFor = time.Millisecond, 5*time.Second
	return u, api, conns, leads
}

func stateOf(t *testing.T, u *TikTokSyncUsecase) string {
	t.Helper()
	link, err := u.AuthorizeURL()
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(link, "state=")
	end := strings.Index(link[i:], "&")
	if end < 0 {
		end = len(link) - i
	}
	return strings.ReplaceAll(link[i+6:i+end], "%2E", ".")
}

func TestAuthorizeURLCarriesAppRedirectAndState(t *testing.T) {
	u, _, _, _ := newSync()
	link, _ := u.AuthorizeURL()
	for _, want := range []string{"business-api.tiktok.com/portal/auth", "app_id=app1",
		"redirect_uri=https%3A%2F%2Fapi.example%2Foauth%2Ftiktok%2Fcallback", "state="} {
		if !strings.Contains(link, want) {
			t.Errorf("missing %q in %s", want, link)
		}
	}
	if strings.Contains(link, "sec") && strings.Contains(link, "secret") {
		t.Error("secret in link")
	}
}

func TestCallbackStoresEncryptedTokenAndChecksState(t *testing.T) {
	u, _, conns, _ := newSync()
	ctx := context.Background()
	if err := u.HandleCallback(ctx, "code", "forged.state"); !errors.Is(err, ErrTikTokBadState) {
		t.Fatalf("forged state: %v", err)
	}
	if conns.ok {
		t.Fatal("nothing may be stored for a bad state")
	}
	if err := u.HandleCallback(ctx, "code", stateOf(t, u)); err != nil {
		t.Fatal(err)
	}
	if !conns.ok || strings.Contains(conns.c.AccessTokenEnc, "plain-token-xyz") {
		t.Fatalf("token not stored encrypted: %+v", conns.c)
	}
	if tok, _ := u.token(ctx); tok != "plain-token-xyz" {
		t.Fatalf("token round trip: %q", tok)
	}
}

func TestStateExpires(t *testing.T) {
	u, _, _, _ := newSync()
	st := stateOf(t, u)
	u.now = func() time.Time { return time.Now().Add(oauthStateTTL + time.Minute) }
	if err := u.HandleCallback(context.Background(), "code", st); !errors.Is(err, ErrTikTokBadState) {
		t.Fatalf("expired state accepted: %v", err)
	}
}

func TestCallbackWithoutAuthCodeOrFailedExchange(t *testing.T) {
	u, api, conns, _ := newSync()
	if err := u.HandleCallback(context.Background(), "", stateOf(t, u)); err == nil {
		t.Fatal("missing code accepted")
	}
	api.exchErr = errors.New("boom")
	if err := u.HandleCallback(context.Background(), "c", stateOf(t, u)); err == nil || conns.ok {
		t.Fatalf("failed exchange stored a token: %v %v", err, conns.ok)
	}
}

func connect(t *testing.T, u *TikTokSyncUsecase) {
	t.Helper()
	if err := u.HandleCallback(context.Background(), "code", stateOf(t, u)); err != nil {
		t.Fatal(err)
	}
}

func TestSubscribeCreatesThenReusesAndVerifies(t *testing.T) {
	u, api, conns, _ := newSync()
	ctx := context.Background()
	if _, err := u.Subscribe(ctx); !errors.Is(err, ErrTikTokNotConnected) {
		t.Fatalf("before auth: %v", err)
	}
	connect(t, u)
	id, err := u.Subscribe(ctx)
	if err != nil || id != "S1" || !conns.c.SubscriptionOK || api.subscribe != 1 {
		t.Fatalf("subscribe: %q %v %+v", id, err, conns.c)
	}
	if api.subs[0].CallbackURL != "https://api.example/webhooks/tiktok-leads/urltok" {
		t.Fatalf("callback %q", api.subs[0].CallbackURL)
	}
	if _, err := u.Subscribe(ctx); err != nil || api.subscribe != 1 {
		t.Fatalf("second call must reuse (creates=%d, err=%v)", api.subscribe, err)
	}
}

func TestHealthCheckFlagsMissingSubscription(t *testing.T) {
	u, api, conns, _ := newSync()
	rec := &recNotifier{}
	u.Notifier = rec
	ctx := context.Background()
	connect(t, u)
	u.HealthCheck(ctx) // not subscribed yet: no-op
	if conns.c.SubscriptionCheckedAt != nil {
		t.Fatal("health check ran before any subscription")
	}
	_, _ = u.Subscribe(ctx)
	u.HealthCheck(ctx)
	if !conns.c.SubscriptionOK {
		t.Fatalf("healthy subscription flagged: %+v", conns.c)
	}
	if len(rec.alerts) != 0 {
		t.Fatalf("alerted while healthy: %v", rec.alerts)
	}
	api.subs = nil // revoked at TikTok
	u.HealthCheck(ctx)
	if conns.c.SubscriptionOK || !strings.Contains(conns.c.SubscriptionError, "gone") {
		t.Fatalf("lost subscription not flagged: %+v", conns.c)
	}
	if len(rec.alerts) != 1 || !strings.Contains(rec.alerts[0], "gone") {
		t.Fatalf("no alert sent: %v", rec.alerts)
	}
}

const sampleCSV = "lead id,created_time,ad_id,form_id,form_name,Phone number,City\n" +
	"7001,2026-12-09 03:00:00(UTC+00:00),0,7316012341567602945,Upgraded form,0900000001,Ha Noi\n" +
	"7002,2026-12-09 04:30:00(UTC+00:00),0,7316012341567602945,Upgraded form,0900000002,Hue\n"

func waitJob(t *testing.T, u *TikTokSyncUsecase) JobResult {
	t.Helper()
	for i := 0; i < 500; i++ {
		st, _ := u.Status(context.Background())
		if st.Job.State != "running" {
			return st.Job
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("job did not finish")
	return JobResult{}
}

func TestCheckJobReportsCountsOnly(t *testing.T) {
	u, api, _, leads := newSync()
	api.csv = sampleCSV
	connect(t, u)
	if err := u.StartJob(JobCheck); err != nil {
		t.Fatal(err)
	}
	r := waitJob(t, u)
	if r.State != "done" || r.LibraryFound == nil || !*r.LibraryFound || r.LeadsInFile == nil || *r.LeadsInFile != 2 {
		t.Fatalf("check result %+v", r)
	}
	if len(leads.leads) != 0 {
		t.Fatal("check must not write leads")
	}
	if strings.Contains(r.Error, "0900") {
		t.Fatal("lead data in job result")
	}
}

func TestCheckJobLibraryMissing(t *testing.T) {
	u, api, _, _ := newSync()
	api.libs = []tiktok.Library{{ID: "other"}}
	connect(t, u)
	_ = u.StartJob(JobCheck)
	r := waitJob(t, u)
	if r.State != "done" || *r.LibraryFound || r.LeadsInFile != nil {
		t.Fatalf("%+v", r)
	}
}

func TestImportInsertsMissingAndFillCompletesIdOnlyRows(t *testing.T) {
	u, api, _, leads := newSync()
	rec := &recNotifier{}
	u.Notifier = rec
	api.csv = sampleCSV
	connect(t, u)
	// 7001 arrived by webhook with no name/phone; 7002 never arrived.
	leads.leads["7001"] = domain.TikTokLead{TikTokLeadID: "7001"}

	_ = u.StartJob(JobFill)
	if r := waitJob(t, u); *r.Completed != 1 || len(leads.leads) != 1 {
		t.Fatalf("fill must only complete existing rows: %+v (rows=%d)", r, len(leads.leads))
	}
	if leads.leads["7001"].Phone != "0900000001" {
		t.Fatalf("not completed: %+v", leads.leads["7001"])
	}
	if len(rec.leads) != 1 || rec.leads[0].Phone != "0900000001" || rec.leads[0].Source != "INSTANT_FORM" {
		t.Fatalf("filled lead not announced as a webhook lead: %+v", rec.leads)
	}

	api.taskPolls = 0
	_ = u.StartJob(JobImport)
	if r := waitJob(t, u); *r.Inserted != 1 || len(leads.leads) != 2 {
		t.Fatalf("import: %+v rows=%d", r, len(leads.leads))
	}
	if len(rec.leads) != 2 || rec.leads[1].Phone != "0900000002" || rec.leads[1].Source != "DOWNLOAD" {
		t.Fatalf("imported lead not announced: %+v", rec.leads)
	}
	got := leads.leads["7002"]
	if got.Phone != "0900000002" || got.SizeAnswer != "" || got.LeadCreatedAt == nil ||
		got.FormPageID != "7316012341567602945" || got.Name != "" || got.City != "Hue" {
		t.Fatalf("organic lead mapped wrong (city must not become size): %+v", got)
	}
}

func TestOnlyOneJobAtATime(t *testing.T) {
	u, api, _, _ := newSync()
	api.csv = sampleCSV
	connect(t, u)
	u.pollEvery = 50 * time.Millisecond
	_ = u.StartJob(JobCheck)
	if err := u.StartJob(JobCheck); !errors.Is(err, ErrTikTokBusy) {
		t.Fatalf("second job: %v", err)
	}
	waitJob(t, u)
	if err := u.StartJob("bogus"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("bogus kind: %v", err)
	}
}

func TestParseLeadCSVZipAndBadFile(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("leads.csv")
	w.Write([]byte("\xef\xbb\xbf" + sampleCSV))
	zw.Close()
	leads, err := parseLeadCSV(buf.Bytes(), time.Now())
	if err != nil || len(leads) != 2 {
		t.Fatalf("zip: %v %d", err, len(leads))
	}
	if _, err := parseLeadCSV([]byte("message,code\nfailed,40000\n"), time.Now()); err == nil {
		t.Fatal("file without lead id column must fail")
	}
}

func TestWebhookLeadDataShapeParses(t *testing.T) {
	body := []byte(`{"meta_data":{"lead_id":7126711421177430274,"page_id":7316012341567602945,"create_time":"2026-12-12 05:00:00","lead_source":"INSTANT_FORM"},` +
		`"lead_data":{"name":"Jane Doe","phone_number":"0900000003","City":"Da Nang"}}`)
	l := parseTikTokDelivery(body, time.Now())[0]
	if l.City != "Da Nang" || l.TikTokLeadID != "7126711421177430274" || l.FormPageID != "7316012341567602945" || l.Source != "INSTANT_FORM" ||
		l.Name != "Jane Doe" || l.Phone != "0900000003" || l.SizeAnswer != "" || l.LeadCreatedAt == nil {
		t.Fatalf("%+v", l)
	}
}

func TestPayloadShapeHasNoValuesOrQuestionText(t *testing.T) {
	shape := payloadShape([]byte(`{"meta_data":{"lead_id":"7","page_id":"8"},"lead_data":{"phone_number":"0900000009","Số điện thoại nhà":"x"}}`))
	for _, leak := range []string{"0900000009", "nhà", "phone_number"} {
		if strings.Contains(shape, leak) {
			t.Fatalf("shape leaks %q: %s", leak, shape)
		}
	}
	if !strings.Contains(shape, "meta_data.lead_id") || !strings.Contains(shape, "lead_data.*") {
		t.Fatalf("shape %s", shape)
	}
}

func TestQueueFillIsSafeBeforeAuthorization(t *testing.T) {
	u, _, _, _ := newSync()
	u.QueueFill(1)
	if r := waitJob(t, u); r.State != "failed" || !strings.Contains(r.Error, "not authorized") {
		t.Fatalf("%+v", r)
	}
}

type recNotifier struct {
	mu     sync.Mutex
	leads  []domain.TikTokLead
	alerts []string
}

func (r *recNotifier) NewLeads(ls []domain.TikTokLead) {
	r.mu.Lock()
	r.leads = append(r.leads, ls...)
	r.mu.Unlock()
}
func (r *recNotifier) Alert(s string) {
	r.mu.Lock()
	r.alerts = append(r.alerts, s)
	r.mu.Unlock()
}

func TestWebhookNotifiesNewReadableLeadsOnce(t *testing.T) {
	rec := &recNotifier{}
	uc := NewTikTokLeadUsecase(&memLeads{leads: map[string]domain.TikTokLead{}})
	uc.Notifier = rec
	body := []byte(`{"object":1,"entry":[{"id":901,"lead_source":"INSTANT_FORM","changes":[{"field":"phone_number","value":"0900000090"},{"field":"city","value":"Huế"}]}]}`)
	for i := 0; i < 2; i++ { // TikTok delivers at least once: the repeat must stay quiet
		if err := uc.Ingest(context.Background(), body); err != nil {
			t.Fatal(err)
		}
	}
	if len(rec.leads) != 1 || rec.leads[0].Phone != "0900000090" || rec.leads[0].City != "Huế" {
		t.Fatalf("%+v", rec.leads)
	}
}

func TestIdOnlyLeadIsAnnouncedAfterItIsFilled(t *testing.T) {
	rec := &recNotifier{}
	uc := NewTikTokLeadUsecase(&memLeads{leads: map[string]domain.TikTokLead{}})
	uc.Notifier = rec
	if err := uc.Ingest(context.Background(), []byte(`{"object":1,"entry":[{"id":902,"lead_source":"INSTANT_FORM","changes":[]}]}`)); err != nil {
		t.Fatal(err)
	}
	if len(rec.leads) != 0 {
		t.Fatalf("announced a lead with nothing to act on: %+v", rec.leads)
	}
}

func TestNotifierBeingNilIsFine(t *testing.T) {
	uc := NewTikTokLeadUsecase(&memLeads{leads: map[string]domain.TikTokLead{}})
	if err := uc.Ingest(context.Background(), []byte(`{"object":1,"entry":[{"id":903,"changes":[{"field":"phone_number","value":"0900000091"}]}]}`)); err != nil {
		t.Fatal(err)
	}
}
