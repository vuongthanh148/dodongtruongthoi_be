package handler

import (
	"errors"
	"html"
	"log"
	"net/http"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
)

// TikTokOAuthHandler receives the browser redirect after the Business Center
// admin consents. It is public by necessity; the signed state it requires only
// exists in links produced for a logged-in admin.
type TikTokOAuthHandler struct {
	sync *usecase.TikTokSyncUsecase
}

func NewTikTokOAuthHandler(s *usecase.TikTokSyncUsecase) *TikTokOAuthHandler {
	return &TikTokOAuthHandler{sync: s}
}

func (h *TikTokOAuthHandler) Callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	code := q.Get("auth_code")
	if code == "" {
		code = q.Get("code")
	}
	err := h.sync.HandleCallback(r.Context(), code, q.Get("state"))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err != nil {
		// The code and state stay out of the log; the reason is enough.
		log.Printf("tiktok oauth callback failed: %v", err)
		status := http.StatusBadGateway
		msg := "Không kết nối được TikTok. Hãy mở lại liên kết cấp quyền mới."
		if errors.Is(err, usecase.ErrTikTokBadState) {
			status, msg = http.StatusBadRequest, "Liên kết cấp quyền đã hết hạn hoặc không hợp lệ. Hãy tạo liên kết mới."
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(page(msg)))
		return
	}
	_, _ = w.Write([]byte(page("Đã kết nối TikTok. Có thể đóng tab này.")))
}

func page(message string) string {
	return `<!doctype html><html lang="vi"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<title>TikTok</title><body style="font-family:sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem"><p>` +
		html.EscapeString(message) + `</p></body></html>`
}
