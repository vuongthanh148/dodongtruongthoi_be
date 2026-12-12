package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
	"github.com/vuongthanh148/dodongtruongthoi_be/pkg/response"
)

// AdminTikTokLeadHandler serves the admin leads page. Routes are registered
// inside the admin-auth group; nothing here is public.
type AdminTikTokLeadHandler struct {
	usecase *usecase.TikTokLeadUsecase
}

func NewAdminTikTokLeadHandler(u *usecase.TikTokLeadUsecase) *AdminTikTokLeadHandler {
	return &AdminTikTokLeadHandler{usecase: u}
}

type tiktokLeadJSON struct {
	ID              string     `json:"id"`
	FormPageID      string     `json:"form_page_id"`
	Source          string     `json:"source"`
	Name            string     `json:"name"`
	Phone           string     `json:"phone"`
	SizeAnswer      string     `json:"size_answer"`
	City            string     `json:"city"`
	Status          string     `json:"status"`
	Note            string     `json:"note"`
	StatusChangedAt *time.Time `json:"status_changed_at"`
	LeadCreatedAt   *time.Time `json:"lead_created_at"`
	ReceivedAt      time.Time  `json:"received_at"`
	// Unreadable marks deliveries with neither name nor phone (pings, unknown shapes).
	Unreadable bool `json:"unreadable"`
	// RawPayload is only sent by the detail endpoint.
	TikTokLeadID string          `json:"tiktok_lead_id,omitempty"`
	RawPayload   json.RawMessage `json:"raw_payload,omitempty"`
}

func toTikTokLeadJSON(l domain.TikTokLead, detail bool) tiktokLeadJSON {
	out := tiktokLeadJSON{
		ID: l.ID, FormPageID: l.FormPageID, Source: l.Source, Name: l.Name, Phone: l.Phone,
		SizeAnswer: l.SizeAnswer, City: l.City, Status: l.Status, Note: l.Note, StatusChangedAt: l.StatusChangedAt,
		LeadCreatedAt: l.LeadCreatedAt, ReceivedAt: l.ReceivedAt,
		Unreadable: strings.TrimSpace(l.Name) == "" && strings.TrimSpace(l.Phone) == "",
	}
	if detail {
		out.TikTokLeadID = l.TikTokLeadID
		if json.Valid(l.RawPayload) {
			out.RawPayload = l.RawPayload
		}
	}
	return out
}

func (h *AdminTikTokLeadHandler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		response.Error(w, http.StatusNotFound, "lead not found")
	case errors.Is(err, domain.ErrInvalidInput):
		response.Error(w, http.StatusBadRequest, "invalid status or note")
	default:
		response.Error(w, http.StatusInternalServerError, "internal error")
	}
}

func (h *AdminTikTokLeadHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	leads, err := h.usecase.ListLeads(r.Context(), strings.TrimSpace(r.URL.Query().Get("status")), limit)
	if err != nil {
		h.writeError(w, err)
		return
	}
	out := make([]tiktokLeadJSON, 0, len(leads))
	for _, l := range leads {
		out = append(out, toTikTokLeadJSON(l, false))
	}
	response.Success(w, http.StatusOK, out)
}

func (h *AdminTikTokLeadHandler) Get(w http.ResponseWriter, r *http.Request) {
	lead, err := h.usecase.GetLead(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.Success(w, http.StatusOK, toTikTokLeadJSON(lead, true))
}

func (h *AdminTikTokLeadHandler) Update(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status *string `json:"status"`
		Note   *string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	lead, err := h.usecase.UpdateLead(r.Context(), chi.URLParam(r, "id"), body.Status, body.Note)
	if err != nil {
		h.writeError(w, err)
		return
	}
	response.Success(w, http.StatusOK, toTikTokLeadJSON(lead, false))
}

func (h *AdminTikTokLeadHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.usecase.DeleteLead(r.Context(), chi.URLParam(r, "id")); err != nil {
		h.writeError(w, err)
		return
	}
	response.Success(w, http.StatusOK, nil)
}
