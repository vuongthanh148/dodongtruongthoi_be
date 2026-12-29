package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/delivery/http/middleware"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type fakeBotSwitches map[string]domain.BotSwitch

func (f fakeBotSwitches) List(context.Context) ([]domain.BotSwitch, error) {
	var out []domain.BotSwitch
	for _, s := range f {
		out = append(out, s)
	}
	return out, nil
}

func (f fakeBotSwitches) Get(_ context.Context, slug string) (domain.BotSwitch, error) {
	s, ok := f[slug]
	if !ok {
		return s, domain.ErrNotFound
	}
	return s, nil
}

func (f fakeBotSwitches) Set(ctx context.Context, slug string, on bool, by string, at time.Time) (domain.BotSwitch, bool, error) {
	s, err := f.Get(ctx, slug)
	if err != nil || s.Enabled == on {
		return s, false, err
	}
	s.Enabled, s.ChangedBy, s.ChangedAt = on, &by, &at
	f[slug] = s
	return s, true, nil
}

func TestBotSwitch(t *testing.T) {
	repo := fakeBotSwitches{"gia-linh": {PageSlug: "gia-linh", Name: "Gia Linh", Enabled: true}}
	var audits []string
	h := NewBotSwitchHandler(repo, func(_ *http.Request, typ, id, action, actor string, _, after any) {
		audits = append(audits, typ+" "+id+" "+actor+" "+after.(map[string]string)["bot"])
	})
	r := chi.NewRouter()
	r.Get("/internal/bot-switches/{page}", h.State)
	r.Put("/bot-switches/{page}", h.Set)
	do := func(method, path, body string, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), middleware.AdminUsernameKey, "lan"))
		if len(header) == 2 {
			req.Header.Set(header[0], header[1])
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	state := func() string {
		return strings.TrimSpace(do("GET", "/internal/bot-switches/gia-linh", "").Body.String())
	}

	if got := state(); got != `{"enabled":true}` {
		t.Fatalf("start: %s", got)
	}
	for _, bad := range []string{``, `{}`, `{"enabled":null}`, `{"enabled":"off"}`} {
		if w := do("PUT", "/bot-switches/gia-linh", bad); w.Code != 400 {
			t.Errorf("body %q: got %d, want 400", bad, w.Code)
		}
	}
	if got := state(); got != `{"enabled":true}` {
		t.Fatalf("a bad request changed the switch: %s", got)
	}
	for range 2 { // the second changes nothing and is not logged again
		if w := do("PUT", "/bot-switches/gia-linh", `{"enabled":false}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"changed_by":"lan"`) {
			t.Fatalf("off: %d %s", w.Code, w.Body)
		}
	}
	if got := state(); got != `{"enabled":false}` {
		t.Fatalf("after off: %s", got)
	}
	do("PUT", "/bot-switches/gia-linh", `{"enabled":true}`)
	if got := state(); got != `{"enabled":true}` {
		t.Fatalf("after on: %s", got)
	}
	if got := strings.Join(audits, ", "); got != "bot gia-linh lan tắt, bot gia-linh lan bật" {
		t.Errorf("audit: %s", got)
	}
	if w := do("PUT", "/bot-switches/other", `{"enabled":false}`); w.Code != 404 {
		t.Errorf("unknown page: %d", w.Code)
	}
	if w := do("GET", "/internal/bot-switches/gia-linh", "", "X-Forwarded-For", "1.2.3.4"); w.Code != 404 || strings.Contains(w.Body.String(), "enabled") {
		t.Errorf("reachable from the internet: %d %s", w.Code, w.Body)
	}
}
