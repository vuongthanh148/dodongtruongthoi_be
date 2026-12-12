package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
	"github.com/vuongthanh148/dodongtruongthoi_be/pkg/response"
)

// AdminTikTokSyncHandler drives lead sync from the admin API. Routes sit inside
// the admin-auth group. Responses carry counts and states, never lead data or
// the token.
type AdminTikTokSyncHandler struct {
	sync         *usecase.TikTokSyncUsecase
	telegramTest func() error // nil when Telegram is not configured
}

// WithTelegramTest enables POST /tiktok/telegram-test.
func (h *AdminTikTokSyncHandler) WithTelegramTest(f func() error) *AdminTikTokSyncHandler {
	h.telegramTest = f
	return h
}

// TelegramTest sends a test message and reports whether Telegram accepted it.
func (h *AdminTikTokSyncHandler) TelegramTest(w http.ResponseWriter, _ *http.Request) {
	if h.telegramTest == nil {
		response.Error(w, http.StatusServiceUnavailable, "telegram is not configured")
		return
	}
	if err := h.telegramTest(); err != nil {
		response.Error(w, http.StatusBadGateway, err.Error())
		return
	}
	response.Success(w, http.StatusOK, map[string]bool{"sent": true})
}

func NewAdminTikTokSyncHandler(s *usecase.TikTokSyncUsecase) *AdminTikTokSyncHandler {
	return &AdminTikTokSyncHandler{sync: s}
}

func (h *AdminTikTokSyncHandler) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, usecase.ErrTikTokNotConfigured):
		response.Error(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, usecase.ErrTikTokNotConnected):
		response.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, usecase.ErrTikTokBusy):
		response.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrInvalidInput):
		response.Error(w, http.StatusBadRequest, "invalid request")
	default:
		// TikTok's own message (code + text) is safe: the client strips secrets.
		response.Error(w, http.StatusBadGateway, err.Error())
	}
}

func (h *AdminTikTokSyncHandler) Status(w http.ResponseWriter, r *http.Request) {
	st, err := h.sync.Status(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "could not read status")
		return
	}
	response.Success(w, http.StatusOK, st)
}

func (h *AdminTikTokSyncHandler) AuthorizeURL(w http.ResponseWriter, r *http.Request) {
	u, err := h.sync.AuthorizeURL()
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, http.StatusOK, map[string]string{
		"authorize_url": u, "redirect_url": h.sync.RedirectURL(),
	})
}

// StartJob handles POST /tiktok/jobs/{kind}: check | import | fill.
func (h *AdminTikTokSyncHandler) StartJob(kindOf func(*http.Request) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h.sync.StartJob(kindOf(r)); err != nil {
			h.fail(w, err)
			return
		}
		response.Success(w, http.StatusAccepted, map[string]string{"started": kindOf(r)})
	}
}

func (h *AdminTikTokSyncHandler) Subscribe(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	id, err := h.sync.Subscribe(ctx)
	if err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, http.StatusOK, map[string]any{"subscribed": true, "subscription_id": id})
}

func (h *AdminTikTokSyncHandler) Unsubscribe(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if err := h.sync.Unsubscribe(ctx); err != nil {
		h.fail(w, err)
		return
	}
	response.Success(w, http.StatusOK, map[string]bool{"subscribed": false})
}

// HealthCheck runs the subscription check now and returns the fresh status.
func (h *AdminTikTokSyncHandler) HealthCheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	h.sync.HealthCheck(ctx)
	h.Status(w, r)
}

func (h *AdminTikTokSyncHandler) MockLead(remove bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		if err := h.sync.MockLead(ctx, remove); err != nil {
			h.fail(w, err)
			return
		}
		response.Success(w, http.StatusOK, map[string]bool{"ok": true})
	}
}
