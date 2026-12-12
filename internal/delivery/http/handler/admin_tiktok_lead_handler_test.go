package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
)

const leadID = "11111111-1111-4111-8111-111111111111"

// adminLeadRepo is an in-memory stand-in holding obviously synthetic rows.
type adminLeadRepo struct{ leads map[string]domain.TikTokLead }

func (r *adminLeadRepo) InsertIgnore(context.Context, []domain.TikTokLead) ([]domain.TikTokLead, error) {
	return nil, nil
}

func (r *adminLeadRepo) List(_ context.Context, status string, limit int) ([]domain.TikTokLead, error) {
	out := []domain.TikTokLead{}
	for _, l := range r.leads {
		if status == "" || l.Status == status {
			out = append(out, l)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *adminLeadRepo) Get(_ context.Context, id string) (domain.TikTokLead, error) {
	l, ok := r.leads[id]
	if !ok {
		return domain.TikTokLead{}, domain.ErrNotFound
	}
	return l, nil
}

func (r *adminLeadRepo) Update(_ context.Context, id string, status, note *string) (domain.TikTokLead, error) {
	l, ok := r.leads[id]
	if !ok {
		return domain.TikTokLead{}, domain.ErrNotFound
	}
	if status != nil && *status != l.Status {
		l.Status = *status
		now := time.Now()
		l.StatusChangedAt = &now
	}
	if note != nil {
		l.Note = *note
	}
	r.leads[id] = l
	return l, nil
}

func (r *adminLeadRepo) Delete(_ context.Context, id string) error {
	if _, ok := r.leads[id]; !ok {
		return domain.ErrNotFound
	}
	delete(r.leads, id)
	return nil
}

func newAdminLeads() (*adminLeadRepo, http.Handler) {
	repo := &adminLeadRepo{leads: map[string]domain.TikTokLead{
		leadID: {
			ID: leadID, TikTokLeadID: "synthetic-1", Name: "MAU THU 01", Phone: "0900000001",
			SizeAnswer: "127×237", City: "Hà Nội", Status: domain.TikTokLeadNew, RawPayload: []byte(`{"secret":"raw"}`),
			ReceivedAt: time.Now(),
		},
	}}
	h := NewAdminTikTokLeadHandler(usecase.NewTikTokLeadUsecase(repo))
	r := chi.NewRouter()
	r.Get("/tiktok-leads", h.List)
	r.Get("/tiktok-leads/{id}", h.Get)
	r.Put("/tiktok-leads/{id}", h.Update)
	r.Delete("/tiktok-leads/{id}", h.Delete)
	return repo, r
}

func call(h http.Handler, method, url, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestAdminLeadsListOmitsRawPayloadAndFiltersStatus(t *testing.T) {
	_, h := newAdminLeads()
	w := call(h, "GET", "/tiktok-leads", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "raw_payload") || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `"city":"Hà Nội"`) {
		t.Fatalf("city missing: %s", w.Body)
	}
	if !strings.Contains(w.Body.String(), `"status":"new"`) {
		t.Fatalf("status missing: %s", w.Body)
	}
	if w := call(h, "GET", "/tiktok-leads?status=ordered", ""); !strings.Contains(w.Body.String(), `"data":[]`) {
		t.Fatalf("filter: %s", w.Body)
	}
	if w := call(h, "GET", "/tiktok-leads?status=bogus", ""); w.Code != 400 {
		t.Fatalf("bad status code %d", w.Code)
	}
}

func TestAdminLeadDetailIncludesRawPayload(t *testing.T) {
	_, h := newAdminLeads()
	w := call(h, "GET", "/tiktok-leads/"+leadID, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"raw_payload":{"secret":"raw"}`) {
		t.Fatalf("detail: %d %s", w.Code, w.Body)
	}
	if w := call(h, "GET", "/tiktok-leads/not-a-uuid", ""); w.Code != 404 {
		t.Fatalf("bad id code %d", w.Code)
	}
}

func TestAdminLeadUpdate(t *testing.T) {
	repo, h := newAdminLeads()
	w := call(h, "PUT", "/tiktok-leads/"+leadID, `{"status":"consulted","note":"  goi lai 9h  "}`)
	if w.Code != 200 {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	l := repo.leads[leadID]
	if l.Status != domain.TikTokLeadConsulted || l.Note != "goi lai 9h" || l.StatusChangedAt == nil {
		t.Fatalf("not applied: %+v", l)
	}
	// Note only: status untouched.
	call(h, "PUT", "/tiktok-leads/"+leadID, `{"note":"x"}`)
	if repo.leads[leadID].Status != domain.TikTokLeadConsulted {
		t.Fatal("note-only update changed status")
	}
	for name, body := range map[string]string{
		"bad status": `{"status":"won"}`,
		"empty":      `{}`,
		"long note":  `{"note":"` + strings.Repeat("a", 2001) + `"}`,
		"not json":   `nope`,
	} {
		if w := call(h, "PUT", "/tiktok-leads/"+leadID, body); w.Code != 400 {
			t.Errorf("%s: code %d", name, w.Code)
		}
	}
	if w := call(h, "PUT", "/tiktok-leads/22222222-2222-4222-8222-222222222222", `{"note":"x"}`); w.Code != 404 {
		t.Errorf("unknown id: %d", w.Code)
	}
}

func TestAdminLeadDelete(t *testing.T) {
	repo, h := newAdminLeads()
	if w := call(h, "DELETE", "/tiktok-leads/"+leadID, ""); w.Code != 200 || len(repo.leads) != 0 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := call(h, "DELETE", "/tiktok-leads/"+leadID, ""); w.Code != 404 {
		t.Fatalf("second delete: %d", w.Code)
	}
}

func TestAdminLeadUnreadableFlag(t *testing.T) {
	repo, h := newAdminLeads()
	l := repo.leads[leadID]
	l.Name, l.Phone = "", ""
	repo.leads[leadID] = l
	var out struct {
		Data []struct {
			Unreadable bool `json:"unreadable"`
		} `json:"data"`
	}
	_ = json.Unmarshal(call(h, "GET", "/tiktok-leads", "").Body.Bytes(), &out)
	if len(out.Data) != 1 || !out.Data[0].Unreadable {
		t.Fatalf("unreadable not flagged: %+v", out)
	}
}

func (r *adminLeadRepo) FillMissing(context.Context, []domain.TikTokLead) ([]domain.TikTokLead, error) {
	return nil, nil
}
