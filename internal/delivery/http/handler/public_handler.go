package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/delivery/http/middleware"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
	"github.com/vuongthanh148/dodongtruongthoi_be/pkg/response"
)

type PublicHandler struct {
	platform *usecase.PlatformUsecase

	// ordersByPhoneLimiter caps GET /orders?phone= per phone number, on top of
	// the router's per-IP limiter on the same route (HANDOFF.md: "Rate-limit
	// per phone and per IP").
	ordersByPhoneLimiter *middleware.RateLimiter
}

func NewPublicHandler(platform *usecase.PlatformUsecase) *PublicHandler {
	return &PublicHandler{
		platform:             platform,
		ordersByPhoneLimiter: middleware.NewRateLimiter(10, time.Minute),
	}
}

func (h *PublicHandler) ListCategories(w http.ResponseWriter, r *http.Request) {
	result, err := h.platform.ListCategories(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) GetCategory(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	row, ok, err := h.platform.GetCategory(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		response.Error(w, http.StatusNotFound, "category not found")
		return
	}
	response.Success(w, http.StatusOK, row)
}

func (h *PublicHandler) ListProducts(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	rows, err := h.platform.ListProducts(r.Context(), domain.ProductQuery{
		Category: r.URL.Query().Get("category"),
		Sort:     r.URL.Query().Get("sort"),
		Limit:    limit,
		Offset:   offset,
	}, false)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, rows)
}

func (h *PublicHandler) GetProduct(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	row, ok, err := h.platform.GetProduct(r.Context(), id, false)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		response.Error(w, http.StatusNotFound, "product not found")
		return
	}
	response.Success(w, http.StatusOK, row)
}

func (h *PublicHandler) ListProductReviews(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	result, err := h.platform.ListReviews(r.Context(), id, false)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) SubmitReview(w http.ResponseWriter, r *http.Request) {
	productID := chi.URLParam(r, "id")
	if productID == "" {
		response.Error(w, http.StatusBadRequest, "product id is required")
		return
	}

	var body struct {
		ReviewerName string `json:"reviewer_name"`
		Rating       int    `json:"rating"`
		Body         string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid body")
		return
	}

	if body.ReviewerName == "" {
		response.Error(w, http.StatusBadRequest, "reviewer_name is required")
		return
	}
	if body.Rating < 1 || body.Rating > 5 {
		response.Error(w, http.StatusBadRequest, "rating must be between 1 and 5")
		return
	}

	result, err := h.platform.CreateReview(r.Context(), productID, body.ReviewerName, body.Rating, ptrIfNotEmpty(body.Body))
	if err != nil {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.Success(w, http.StatusCreated, result)
}

func (h *PublicHandler) ListBanners(w http.ResponseWriter, r *http.Request) {
	result, err := h.platform.ListBanners(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) ListCampaigns(w http.ResponseWriter, r *http.Request) {
	result, err := h.platform.ListAllCampaigns(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) ListCustomerPhotos(w http.ResponseWriter, r *http.Request) {
	result, err := h.platform.ListCustomerPhotos(r.Context(), false)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) ListContacts(w http.ResponseWriter, r *http.Request) {
	result, err := h.platform.ListContacts(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
	result, err := h.platform.GetPublicSettings(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) CreateOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Phone         string `json:"phone"`
		CustomerName  string `json:"customerName"`
		Address       string `json:"address"`
		Note          string `json:"note"`
		PaymentMethod string `json:"paymentMethod"`
		Items         []struct {
			ProductID       string            `json:"productId"`
			SizeCode        string            `json:"sizeCode"`
			SizeLabel       string            `json:"sizeLabel"`
			SelectedAttrs   map[string]string `json:"selectedAttrs"`
			Quantity        int               `json:"quantity"`
			UnitPrice       int64             `json:"unitPrice"`
			VariantImageURL string            `json:"variantImageUrl"`
		} `json:"items"`
	}

	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid body")
		return
	}

	items := make([]usecase.CreateOrderItem, 0, len(body.Items))
	for _, it := range body.Items {
		items = append(items, usecase.CreateOrderItem{
			ProductID:       it.ProductID,
			SizeCode:        ptrIfNotEmpty(it.SizeCode),
			SizeLabel:       ptrIfNotEmpty(it.SizeLabel),
			SelectedAttrs:   it.SelectedAttrs,
			Quantity:        it.Quantity,
			UnitPrice:       it.UnitPrice,
			VariantImageURL: ptrIfNotEmpty(it.VariantImageURL),
		})
	}

	order, err := h.platform.CreateOrder(r.Context(), usecase.CreateOrderRequest{
		Phone:         body.Phone,
		CustomerName:  ptrIfNotEmpty(body.CustomerName),
		Address:       ptrIfNotEmpty(body.Address),
		Note:          ptrIfNotEmpty(body.Note),
		PaymentMethod: ptrIfNotEmpty(body.PaymentMethod),
		Items:         items,
	})
	if err != nil {
		var verr usecase.OrderValidationError
		if errors.As(err, &verr) {
			// Same envelope as response.Error, plus the field so the client can mark it.
			response.JSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": verr.Message, "field": verr.Field})
			return
		}
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	response.Success(w, http.StatusCreated, createdOrderResponse{
		Order:      order,
		LookupCode: order.LookupCode,
	})
}

// createdOrderResponse is the create view of an order. It is the only response that
// returns the lookup code, which the buyer keeps to verify the order later.
type createdOrderResponse struct {
	domain.Order
	LookupCode string `json:"lookup_code"`
}

func (h *PublicHandler) ListOrdersByPhone(w http.ResponseWriter, r *http.Request) {
	phone := strings.TrimSpace(r.URL.Query().Get("phone"))
	if phone == "" {
		response.Error(w, http.StatusBadRequest, "phone is required")
		return
	}
	if !h.ordersByPhoneLimiter.Allow(phone) {
		response.Error(w, http.StatusTooManyRequests, "too many requests, try again later")
		return
	}
	result, err := h.platform.ListOrdersByPhone(r.Context(), phone)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	summaries := make([]orderSummary, 0, len(result))
	for _, ord := range result {
		summaries = append(summaries, toOrderSummary(ord))
	}
	response.Success(w, http.StatusOK, summaries)
}

// orderSummary is the list view of an order. It omits customer details, the
// delivery address, notes, unit prices, and the order total; those are only
// returned by GetOrder after verification (HANDOFF.md: "Order lookup security").
type orderSummary struct {
	ID        string             `json:"id"`
	Status    string             `json:"status"`
	CreatedAt time.Time          `json:"created_at"`
	Items     []orderSummaryItem `json:"items"`
}

type orderSummaryItem struct {
	ProductTitle string `json:"product_title"`
	Quantity     int    `json:"quantity"`
}

func toOrderSummary(ord domain.Order) orderSummary {
	items := make([]orderSummaryItem, 0, len(ord.Items))
	for _, it := range ord.Items {
		items = append(items, orderSummaryItem{ProductTitle: it.ProductTitle, Quantity: it.Quantity})
	}
	return orderSummary{
		ID:        ord.ID,
		Status:    ord.Status,
		CreatedAt: ord.CreatedAt,
		Items:     items,
	}
}

// VerifyOrder exchanges a phone and lookup code for a short-lived order token.
func (h *PublicHandler) VerifyOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	if strings.TrimSpace(body.Phone) == "" || strings.TrimSpace(body.Code) == "" {
		response.Error(w, http.StatusBadRequest, "phone and code are required")
		return
	}

	session, err := h.platform.VerifyOrderLookup(r.Context(), body.Phone, body.Code)
	if err != nil {
		var locked usecase.OrderLookupLockedError
		var invalid usecase.OrderLookupInvalidCodeError
		switch {
		case errors.As(err, &locked):
			response.ErrorData(w, http.StatusTooManyRequests, "locked", map[string]any{
				"locked_until": locked.LockedUntil.Format(time.RFC3339),
			})
		case errors.As(err, &invalid):
			response.ErrorData(w, http.StatusUnauthorized, "invalid code", map[string]any{
				"remaining_attempts": invalid.RemainingAttempts,
			})
		default:
			response.Error(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	response.Success(w, http.StatusOK, map[string]any{
		"token":      session.Token,
		"expires_at": session.ExpiresAt.Format(time.RFC3339),
		"order_id":   session.OrderID,
	})
}

// authorizeOrder writes 401 and returns false unless the X-Order-Token header is a
// live session verified for order id.
func (h *PublicHandler) authorizeOrder(w http.ResponseWriter, r *http.Request, id string) bool {
	ok, err := h.platform.AuthorizeOrder(r.Context(), r.Header.Get("X-Order-Token"), id)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return false
	}
	if !ok {
		response.Error(w, http.StatusUnauthorized, "verification required")
		return false
	}
	return true
}

// GetOrder returns the full order to the buyer whose token was verified for it.
func (h *PublicHandler) GetOrder(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !h.authorizeOrder(w, r, id) {
		return
	}

	row, ok, err := h.platform.GetOrder(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		response.Error(w, http.StatusNotFound, "order not found")
		return
	}
	response.Success(w, http.StatusOK, row)
}

func (h *PublicHandler) CancelOrder(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		response.Error(w, http.StatusBadRequest, "order id is required")
		return
	}
	if !h.authorizeOrder(w, r, id) {
		return
	}
	if err := h.platform.CancelOrder(r.Context(), id); err != nil {
		switch {
		case errors.Is(err, domain.ErrNotFound):
			response.Error(w, http.StatusNotFound, err.Error())
		case errors.Is(err, domain.ErrConflict):
			response.Error(w, http.StatusConflict, err.Error())
		default:
			response.Error(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	row, ok, err := h.platform.GetOrder(r.Context(), id)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		response.Error(w, http.StatusNotFound, "order not found")
		return
	}
	response.Success(w, http.StatusOK, row)
}

func (h *PublicHandler) GetWishlistByPhone(w http.ResponseWriter, r *http.Request) {
	phone := strings.TrimSpace(r.URL.Query().Get("phone"))
	if phone == "" {
		response.Error(w, http.StatusBadRequest, "phone is required")
		return
	}
	result, err := h.platform.GetWishlist(r.Context(), phone)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) SyncWishlist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Phone      string   `json:"phone"`
		ProductIDs []string `json:"productIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	if strings.TrimSpace(body.Phone) == "" {
		response.Error(w, http.StatusBadRequest, "phone is required")
		return
	}
	result, err := h.platform.SyncWishlist(r.Context(), body.Phone, body.ProductIDs)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, result)
}

func (h *PublicHandler) DeleteWishlistItem(w http.ResponseWriter, r *http.Request) {
	phone := chi.URLParam(r, "phone")
	productID := chi.URLParam(r, "productId")
	if phone == "" || productID == "" {
		response.Error(w, http.StatusBadRequest, "phone and productId are required")
		return
	}
	err := h.platform.DeleteWishlistItem(r.Context(), phone, productID)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *PublicHandler) SubmitContactMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name    string `json:"name"`
		Phone   string `json:"phone"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid body")
		return
	}

	result, err := h.platform.SubmitContactMessage(r.Context(), body.Name, body.Phone, body.Message)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidInput) {
			response.Error(w, http.StatusBadRequest, err.Error())
			return
		}
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(w, http.StatusCreated, result)
}
