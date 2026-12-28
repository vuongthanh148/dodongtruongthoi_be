package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
	"github.com/vuongthanh148/dodongtruongthoi_be/pkg/response"
)

// AdminSEOHandler serves /admin/seo. Routes sit inside the admin-auth group.
type AdminSEOHandler struct {
	seo *usecase.SEOUsecase
}

func NewAdminSEOHandler(s *usecase.SEOUsecase) *AdminSEOHandler {
	return &AdminSEOHandler{seo: s}
}

// Get returns the stored numbers for ?days=7 or 28. It never calls Google.
func (h *AdminSEOHandler) Get(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	view, err := h.seo.View(r.Context(), days)
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		response.Error(w, http.StatusBadRequest, "days must be 7 or 28")
	case err != nil:
		response.Error(w, http.StatusInternalServerError, "could not read seo numbers")
	default:
		response.Success(w, http.StatusOK, view)
	}
}

// Check asks Google again for the sources that are not working, at most every 10 minutes.
func (h *AdminSEOHandler) Check(w http.ResponseWriter, r *http.Request) {
	err := h.seo.Check(r.Context())
	switch {
	case errors.Is(err, usecase.ErrSEOTooSoon):
		response.Error(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, usecase.ErrSEONoKey), errors.Is(err, usecase.ErrSEONotNeeded):
		response.Error(w, http.StatusConflict, err.Error())
	case err != nil:
		response.Error(w, http.StatusInternalServerError, "could not start the check")
	default:
		response.Success(w, http.StatusAccepted, map[string]bool{"started": true})
	}
}
