package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/delivery/http/middleware"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/pkg/response"
)

// AuditRecorder writes one line of the admin activity log.
type AuditRecorder func(r *http.Request, entityType, entityID, action, actor string, before, after any)

// BotSwitchHandler serves the bot's on/off switch: List and Set for /admin/bot, State for the bot itself.
type BotSwitchHandler struct {
	repo  domain.BotSwitchRepository
	audit AuditRecorder
}

func NewBotSwitchHandler(repo domain.BotSwitchRepository, audit AuditRecorder) *BotSwitchHandler {
	return &BotSwitchHandler{repo: repo, audit: audit}
}

func (h *BotSwitchHandler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.repo.List(r.Context())
	if err != nil {
		log.Printf("bot switch: list: %v", err)
		response.Error(w, http.StatusInternalServerError, "could not read the bot switches")
		return
	}
	response.Success(w, http.StatusOK, rows)
}

func (h *BotSwitchHandler) Set(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"` // a missing value must never switch anything
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Enabled == nil {
		response.Error(w, http.StatusBadRequest, "enabled must be true or false")
		return
	}
	slug, actor := chi.URLParam(r, "page"), middleware.GetAdminUsername(r)
	row, changed, err := h.repo.Set(r.Context(), slug, *body.Enabled, actor, time.Now())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		response.Error(w, http.StatusNotFound, "unknown page")
		return
	case err != nil:
		log.Printf("bot switch: set %s: %v", slug, err)
		response.Error(w, http.StatusInternalServerError, "could not save the bot switch")
		return
	}
	if changed {
		log.Printf("bot switch: %s enabled=%v by %s", slug, row.Enabled, actor)
		h.audit(r, "bot", slug, "update", actor, map[string]string{"bot": onOff(!row.Enabled)}, map[string]string{"bot": onOff(row.Enabled)})
	}
	response.Success(w, http.StatusOK, row)
}

func onOff(on bool) string {
	if on {
		return "bật"
	}
	return "tắt"
}

// State answers the bot, which calls the API container directly on the server's private network.
// Anything that came in through the public web server carries X-Forwarded-For and gets a 404.
func (h *BotSwitchHandler) State(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("X-Forwarded-For")) > 0 {
		http.NotFound(w, r)
		return
	}
	row, err := h.repo.Get(r.Context(), chi.URLParam(r, "page"))
	switch {
	case errors.Is(err, domain.ErrNotFound):
		response.Error(w, http.StatusNotFound, "unknown page")
	case err != nil:
		log.Printf("bot switch: read: %v", err)
		response.Error(w, http.StatusInternalServerError, "could not read the bot switch")
	default:
		response.JSON(w, http.StatusOK, map[string]bool{"enabled": row.Enabled})
	}
}
