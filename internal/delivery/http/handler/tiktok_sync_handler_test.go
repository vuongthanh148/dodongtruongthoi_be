package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/infrastructure/tiktok"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
)

type stubAPI struct{ exchanged int }

func (s *stubAPI) ExchangeCode(context.Context, string) (tiktok.Token, error) {
	s.exchanged++
	return tiktok.Token{AccessToken: "tok-plain"}, nil
}
func (*stubAPI) ListLibraries(context.Context, string) ([]tiktok.Library, error) { return nil, nil }
func (*stubAPI) LeadTask(context.Context, string, string, string, string) (string, string, error) {
	return "", "", nil
}
func (*stubAPI) DownloadLeads(context.Context, string, string, string) ([]byte, error) {
	return nil, nil
}
func (*stubAPI) MockLead(context.Context, string, string, string, bool) error { return nil }
func (*stubAPI) Subscribe(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (*stubAPI) Subscriptions(context.Context) ([]tiktok.Subscription, error) { return nil, nil }
func (*stubAPI) Unsubscribe(context.Context, string) error                    { return nil }

type stubConn struct{ saved *domain.TikTokConnection }

func (s *stubConn) Get(context.Context) (domain.TikTokConnection, bool, error) {
	if s.saved == nil {
		return domain.TikTokConnection{}, false, nil
	}
	return *s.saved, true, nil
}
func (s *stubConn) SaveToken(_ context.Context, c domain.TikTokConnection) error {
	s.saved = &c
	return nil
}
func (*stubConn) SaveSubscription(context.Context, string, time.Time) error { return nil }
func (*stubConn) SaveHealth(context.Context, bool, string, time.Time) error { return nil }

type plainBox struct{}

func (plainBox) Seal(s string) (string, error) { return "sealed(" + s + ")", nil }
func (plainBox) Open(s string) (string, error) { return s, nil }

func newSyncHTTP(appID string) (*stubAPI, *stubConn, *usecase.TikTokSyncUsecase, http.Handler) {
	api, conn := &stubAPI{}, &stubConn{}
	u := usecase.NewTikTokSyncUsecase(usecase.TikTokSyncConfig{
		AppID: appID, AppSecret: "sec", PublicURL: "https://api.example", LibraryID: "L", FormPageID: "P",
	}, api, conn, &fakeLeadRepo{leads: map[string]domain.TikTokLead{}}, plainBox{})
	r := chi.NewRouter()
	r.Get("/oauth/tiktok/callback", NewTikTokOAuthHandler(u).Callback)
	admin := NewAdminTikTokSyncHandler(u)
	r.Get("/tiktok/status", admin.Status)
	r.Get("/tiktok/authorize-url", admin.AuthorizeURL)
	return api, conn, u, r
}

func validStateFrom(t *testing.T, u *usecase.TikTokSyncUsecase) string {
	t.Helper()
	link, err := u.AuthorizeURL()
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(link)
	return parsed.Query().Get("state")
}

func TestOAuthCallbackRejectsBadStateWithoutCallingTikTok(t *testing.T) {
	api, conn, _, h := newSyncHTTP("app1")
	w := do(h, "GET", "/oauth/tiktok/callback?auth_code=abc&state=forged.123", "", nil)
	if w.Code != 400 || api.exchanged != 0 || conn.saved != nil {
		t.Fatalf("code=%d exchanged=%d saved=%v", w.Code, api.exchanged, conn.saved != nil)
	}
	if strings.Contains(w.Body.String(), "abc") || strings.Contains(w.Body.String(), "forged") {
		t.Fatal("page echoes request values")
	}
}

func TestOAuthCallbackStoresTokenOnValidState(t *testing.T) {
	api, conn, u, h := newSyncHTTP("app1")
	state := validStateFrom(t, u)
	w := do(h, "GET", "/oauth/tiktok/callback?auth_code=abc&state="+url.QueryEscape(state), "", nil)
	if w.Code != 200 || api.exchanged != 1 || conn.saved == nil {
		t.Fatalf("code=%d exchanged=%d body=%s", w.Code, api.exchanged, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "tok-plain") {
		t.Fatalf("headers/body: %v %s", w.Header(), w.Body)
	}
	// The same link also accepts the code under TikTok's alternative name.
	w = do(h, "GET", "/oauth/tiktok/callback?code=zzz&state="+url.QueryEscape(state), "", nil)
	if w.Code != 200 || api.exchanged != 2 {
		t.Fatalf("code param: %d %d", w.Code, api.exchanged)
	}
}

func TestOAuthCallbackWhenAppNotConfigured(t *testing.T) {
	_, _, _, h := newSyncHTTP("")
	if w := do(h, "GET", "/oauth/tiktok/callback?auth_code=a&state=b", "", nil); w.Code == 200 {
		t.Fatalf("unconfigured app answered %d", w.Code)
	}
	if w := do(h, "GET", "/tiktok/authorize-url", "", nil); w.Code != 503 {
		t.Fatalf("authorize-url without app id: %d", w.Code)
	}
}

func TestAdminStatusAndAuthorizeURL(t *testing.T) {
	_, _, _, h := newSyncHTTP("app1")
	w := do(h, "GET", "/tiktok/authorize-url", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "redirect_url") ||
		!strings.Contains(w.Body.String(), "https://api.example/oauth/tiktok/callback") {
		t.Fatalf("authorize-url: %d %s", w.Code, w.Body)
	}
	w = do(h, "GET", "/tiktok/status", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"connected":false`) || strings.Contains(w.Body.String(), "token") {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}
}

func TestWebhookWithIdOnlyLeadQueuesCompletion(t *testing.T) {
	repo := &fakeLeadRepo{leads: map[string]domain.TikTokLead{}}
	uc := usecase.NewTikTokLeadUsecase(repo)
	var queued int
	uc.AfterIngest = func(n int) { queued += n }
	r := chi.NewRouter()
	r.HandleFunc("/webhooks/tiktok-leads", NewTikTokLeadHandler(uc, testSecret, "").Receive)

	idOnly := `{"meta_data":{"lead_id":"9001","page_id":"7316012341567602945"}}`
	if w := do(r, "POST", base, idOnly, map[string]string{"X-Open-Signature": sign(idOnly)}); w.Code != 200 || queued != 1 {
		t.Fatalf("id-only: code=%d queued=%d", w.Code, queued)
	}
	complete := `{"meta_data":{"lead_id":"9002","page_id":"7316012341567602945"},"lead_data":{"phone_number":"0900000009"}}`
	if w := do(r, "POST", base, complete, map[string]string{"X-Open-Signature": sign(complete)}); w.Code != 200 || queued != 1 {
		t.Fatalf("complete lead must not queue: code=%d queued=%d", w.Code, queued)
	}
	if repo.leads["9002"].Phone != "0900000009" || repo.leads["9001"].TikTokLeadID != "9001" {
		t.Fatalf("stored: %+v", repo.leads)
	}
}

func signWith(secret, msg string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

func TestWebhookVerifiesWithAppSecretAndLegacyWebhookSecret(t *testing.T) {
	const appSecret, legacy = "the-app-secret", "random-webhook-secret"
	repo := &fakeLeadRepo{leads: map[string]domain.TikTokLead{}}
	uc := usecase.NewTikTokLeadUsecase(repo)
	r := chi.NewRouter()
	r.HandleFunc("/webhooks/tiktok-leads", NewTikTokLeadHandler(uc, appSecret, "").AlsoAccept(legacy, "", appSecret).Receive)

	body := `{"object":1,"entry":[{"id":501,"page_id":7316012341567602945,"changes":[{"field":"phone_number","value":"0900000050"}]}]}`
	for name, sig := range map[string]string{
		"app secret":    signWith(appSecret, body),
		"legacy secret": signWith(legacy, body),
	} {
		if w := do(r, "POST", base, body, map[string]string{"X-Open-Signature": sig}); w.Code != 200 {
			t.Errorf("%s rejected: %d", name, w.Code)
		}
	}
	for name, sig := range map[string]string{
		"unknown secret": signWith("someone-else", body),
		"empty":          "",
		"body tampered":  signWith(appSecret, body+" "),
	} {
		if w := do(r, "POST", base, body, map[string]string{"X-Open-Signature": sig}); w.Code != 401 {
			t.Errorf("%s accepted: %d", name, w.Code)
		}
	}
	if w := do(r, "POST", base, body, nil); w.Code != 401 {
		t.Errorf("unsigned accepted: %d", w.Code)
	}
}

func TestWebhookAcceptsBase64DigestAndTimestampedMessage(t *testing.T) {
	const secret = "app-secret-2"
	repo := &fakeLeadRepo{leads: map[string]domain.TikTokLead{}}
	r := chi.NewRouter()
	r.HandleFunc("/webhooks/tiktok-leads", NewTikTokLeadHandler(usecase.NewTikTokLeadUsecase(repo), secret, "").Receive)
	body := `{"object":1,"entry":[{"id":502,"changes":[]}],"time":1765300000}`

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	b64 := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if w := do(r, "POST", base, body, map[string]string{"X-Open-Signature": b64}); w.Code != 200 {
		t.Errorf("base64 digest rejected: %d", w.Code)
	}

	ts := "1765300000"
	if w := do(r, "POST", base, body, map[string]string{
		"X-Open-Signature": signWith(secret, ts+"."+body), "X-Open-Timestamp": ts,
	}); w.Code != 200 {
		t.Errorf("timestamp.body rejected: %d", w.Code)
	}
	// A timestamp header alone, with a signature over the plain body that does not match, still fails.
	if w := do(r, "POST", base, body, map[string]string{
		"X-Open-Signature": signWith("wrong", body), "X-Open-Timestamp": ts,
	}); w.Code != 401 {
		t.Errorf("wrong secret accepted: %d", w.Code)
	}
}

func TestWebhookWithNoSecretOrTokenStaysClosed(t *testing.T) {
	r := chi.NewRouter()
	r.HandleFunc("/webhooks/tiktok-leads", NewTikTokLeadHandler(usecase.NewTikTokLeadUsecase(&fakeLeadRepo{leads: map[string]domain.TikTokLead{}}), "", "").Receive)
	if w := do(r, "POST", base, `{}`, nil); w.Code != 503 {
		t.Fatalf("code %d", w.Code)
	}
}

func TestWebhookKeepsCityOutOfTheSizeColumn(t *testing.T) {
	repo, h := newTikTok(testSecret, "")
	body := `{"object":1,"entry":[{"id":601,"page_id":7316012341567602945,"lead_source":"INSTANT_FORM","changes":[{"field":"phone_number","value":"0900000060"},{"field":"city","value":"Hải Phòng"}]}]}`
	if w := do(h, "POST", base, body, map[string]string{"X-Open-Signature": sign(body)}); w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
	l := repo.leads["601"]
	if l.City != "Hải Phòng" || l.SizeAnswer != "" || l.Phone != "0900000060" {
		t.Fatalf("%+v", l)
	}
}

func TestTelegramTestEndpoint(t *testing.T) {
	h := NewAdminTikTokSyncHandler(nil)
	if w := do(http.HandlerFunc(h.TelegramTest), "POST", "/x", "", nil); w.Code != 503 {
		t.Fatalf("unconfigured: %d", w.Code)
	}
	h.WithTelegramTest(func() error { return nil })
	if w := do(http.HandlerFunc(h.TelegramTest), "POST", "/x", "", nil); w.Code != 200 {
		t.Fatalf("ok: %d", w.Code)
	}
	h.WithTelegramTest(func() error { return errors.New("send failed: status 403 Forbidden") })
	if w := do(http.HandlerFunc(h.TelegramTest), "POST", "/x", "", nil); w.Code != 502 || !strings.Contains(w.Body.String(), "403") {
		t.Fatalf("failed: %d %s", w.Code, w.Body)
	}
}
