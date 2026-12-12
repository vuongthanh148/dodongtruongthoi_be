package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
)

const testSecret = "test-app-secret"
const testToken = "test-url-token-0123456789"

type fakeLeadRepo struct {
	leads map[string]domain.TikTokLead
	err   error
}

func (f *fakeLeadRepo) List(context.Context, string, int) ([]domain.TikTokLead, error) {
	return nil, nil
}
func (f *fakeLeadRepo) Get(context.Context, string) (domain.TikTokLead, error) {
	return domain.TikTokLead{}, domain.ErrNotFound
}
func (f *fakeLeadRepo) Update(context.Context, string, *string, *string) (domain.TikTokLead, error) {
	return domain.TikTokLead{}, domain.ErrNotFound
}
func (f *fakeLeadRepo) Delete(context.Context, string) error { return domain.ErrNotFound }

func (f *fakeLeadRepo) InsertIgnore(_ context.Context, leads []domain.TikTokLead) ([]domain.TikTokLead, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []domain.TikTokLead
	for _, l := range leads {
		if _, ok := f.leads[l.TikTokLeadID]; !ok {
			f.leads[l.TikTokLeadID] = l
			out = append(out, l)
		}
	}
	return out, nil
}

func newTikTok(secret, token string) (*fakeLeadRepo, http.Handler) {
	repo := &fakeLeadRepo{leads: map[string]domain.TikTokLead{}}
	h := NewTikTokLeadHandler(usecase.NewTikTokLeadUsecase(repo), secret, token)
	r := chi.NewRouter()
	r.HandleFunc("/webhooks/tiktok-leads", h.Receive)
	r.HandleFunc("/webhooks/tiktok-leads/{token}", h.Receive)
	return repo, r
}

func sign(msg string) string {
	m := hmac.New(sha256.New, []byte(testSecret))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

func do(h http.Handler, method, url, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

const sample = `{"object":1,"time":1765300000,"entry":[{"id":6933104364294816005,"page_id":7717116000889487636,"create_time":1765299990,"lead_source":"INSTANT_FORM","changes":[{"field":"name","value":"Nguyen Van A"},{"field":"phone_number","value":"+84900000000"},{"field":"Anh/chị quan tâm kích thước nào?","value":"127×237"}]}]}`

const base = "/webhooks/tiktok-leads"

func TestTikTokStoresSignedLeadOnce(t *testing.T) {
	repo, h := newTikTok(testSecret, "")
	for i := 0; i < 2; i++ {
		if w := do(h, "POST", base, sample, map[string]string{"X-Open-Signature": sign(sample)}); w.Code != 200 {
			t.Fatalf("code %d %s", w.Code, w.Body)
		}
	}
	if len(repo.leads) != 1 {
		t.Fatalf("want 1 lead, got %d", len(repo.leads))
	}
	l := repo.leads["6933104364294816005"]
	if l.FormPageID != "7717116000889487636" || l.Source != "INSTANT_FORM" || l.Name != "Nguyen Van A" ||
		l.Phone != "+84900000000" || l.SizeAnswer != "127×237" || l.LeadCreatedAt == nil {
		t.Fatalf("bad lead %+v", l)
	}
	if !strings.Contains(string(l.RawPayload), "6933104364294816005") {
		t.Fatalf("raw payload lost: %s", l.RawPayload)
	}
}

func TestTikTokAcceptsDocumentedSignatureVariants(t *testing.T) {
	escaped := strings.NewReplacer("ị", `ị`, "â", `â`, "í", `í`, "ư", `ư`, "ớ", `ớ`, "à", `à`, "×", `×`).Replace(sample)
	for name, hdr := range map[string]map[string]string{
		"escaped-unicode": {"X-Open-Signature": sign(escaped)},
		"timestamped":     {"Tiktok-Signature": "t=1765300000,s=" + sign("1765300000."+sample)},
	} {
		_, h := newTikTok(testSecret, "")
		if w := do(h, "POST", base, sample, hdr); w.Code != 200 {
			t.Errorf("%s: code %d", name, w.Code)
		}
	}
}

func TestTikTokRejects(t *testing.T) {
	cases := map[string]struct {
		secret, token, url string
		hdr                map[string]string
		want               int
	}{
		"no signature":   {testSecret, "", base, nil, 401},
		"bad signature":  {testSecret, "", base, map[string]string{"X-Open-Signature": sign("other")}, 401},
		"missing token":  {"", testToken, base, nil, 401},
		"wrong token":    {"", testToken, base + "/nope", nil, 401},
		"token not both": {testSecret, testToken, base + "/" + testToken, nil, 401},
		"unconfigured":   {"", "", base, nil, 503},
	}
	for name, c := range cases {
		repo, h := newTikTok(c.secret, c.token)
		if w := do(h, "POST", c.url, sample, c.hdr); w.Code != c.want || len(repo.leads) != 0 {
			t.Errorf("%s: code %d, stored %d", name, w.Code, len(repo.leads))
		}
	}
}

func TestTikTokURLTokenOnly(t *testing.T) {
	repo, h := newTikTok("", testToken)
	if w := do(h, "POST", base+"/"+testToken, sample, nil); w.Code != 200 || len(repo.leads) != 1 {
		t.Fatalf("code %d stored %d", w.Code, len(repo.leads))
	}
}

func TestTikTokNeverDropsUnexpectedShapes(t *testing.T) {
	for _, body := range []string{
		`{"LeadID":"abc","PageID":"1","CreateTime":1765299990,"LeadSource":"INSTANT_FORM","phone_number":"0900"}`,
		`{"something":"new"}`,
		`not json`,
		`{"entry":[{"id":5}]}`,
	} {
		repo, h := newTikTok("", testToken)
		if w := do(h, "POST", base+"/"+testToken, body, nil); w.Code != 200 || len(repo.leads) != 1 {
			t.Errorf("%s: code %d stored %d", body, w.Code, len(repo.leads))
		}
	}
}

func TestTikTokDBFailureAsksForRetry(t *testing.T) {
	repo, h := newTikTok("", testToken)
	repo.err = errors.New("db down")
	if w := do(h, "POST", base+"/"+testToken, sample, nil); w.Code != 500 {
		t.Fatalf("code %d", w.Code)
	}
}

func TestTikTokEchoesVerificationChallenge(t *testing.T) {
	repo, h := newTikTok(testSecret, "")
	if w := do(h, "GET", base+"?challenge=abc123", "", nil); w.Code != 200 || w.Body.String() != "abc123" {
		t.Fatalf("GET: %d %q", w.Code, w.Body)
	}
	if w := do(h, "POST", base, `{"challenge":"xyz"}`, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"challenge":"xyz"`) {
		t.Fatalf("POST: %d %q", w.Code, w.Body)
	}
	if len(repo.leads) != 0 {
		t.Fatal("ping must not be stored")
	}
}

func (r *fakeLeadRepo) FillMissing(context.Context, []domain.TikTokLead) ([]domain.TikTokLead, error) {
	return nil, nil
}
