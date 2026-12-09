package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"unicode/utf16"

	"github.com/go-chi/chi/v5"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
	"github.com/vuongthanh148/dodongtruongthoi_be/pkg/response"
)

// maxTikTokBody fits TikTok's largest documented batch (1000 leads).
const maxTikTokBody = 2 << 20

// TikTokLeadHandler receives TikTok's lead webhook. A request must pass every
// check that is configured; with none configured the endpoint stays closed.
type TikTokLeadHandler struct {
	usecase  *usecase.TikTokLeadUsecase
	secret   string // app secret: verifies the signature header
	urlToken string // unguessable path segment, for senders without a secret
}

func NewTikTokLeadHandler(u *usecase.TikTokLeadUsecase, secret, urlToken string) *TikTokLeadHandler {
	return &TikTokLeadHandler{usecase: u, secret: secret, urlToken: urlToken}
}

func (h *TikTokLeadHandler) Receive(w http.ResponseWriter, r *http.Request) {
	if h.secret == "" && h.urlToken == "" {
		response.Error(w, http.StatusServiceUnavailable, "webhook not configured")
		return
	}
	if h.urlToken != "" && subtle.ConstantTimeCompare([]byte(chi.URLParam(r, "token")), []byte(h.urlToken)) != 1 {
		log.Printf("tiktok webhook: rejected, wrong or missing URL token")
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	// Verification ping by query string: echo it back.
	if r.Method == http.MethodGet {
		echo := r.URL.Query().Get("challenge")
		if echo == "" {
			echo = "ok"
		}
		if len(echo) > 512 {
			response.Error(w, http.StatusBadRequest, "challenge too long")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, echo)
		return
	}
	if r.Method != http.MethodPost {
		response.Error(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// The signature covers the bytes as sent, so read them before any parsing.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxTikTokBody))
	if err != nil {
		response.Error(w, http.StatusRequestEntityTooLarge, "body too large")
		return
	}

	// Verification ping by body. It stores nothing, so it needs no signature.
	if challenge, ok := challengeOf(body); ok {
		response.JSON(w, http.StatusOK, map[string]string{"challenge": challenge})
		return
	}

	if h.secret != "" && !h.validSignature(r.Header, body) {
		log.Printf("tiktok webhook: rejected, bad signature (X-Open-Signature=%t Tiktok-Signature=%t)",
			r.Header.Get("X-Open-Signature") != "", r.Header.Get("Tiktok-Signature") != "")
		response.Error(w, http.StatusUnauthorized, "invalid signature")
		return
	}
	if len(body) == 0 {
		response.Success(w, http.StatusOK, nil)
		return
	}

	// Store before acknowledging: a non-200 makes TikTok deliver again.
	if err := h.usecase.Ingest(r.Context(), body); err != nil {
		log.Printf("tiktok webhook: store failed: %v", err)
		response.Error(w, http.StatusInternalServerError, "could not store lead")
		return
	}
	response.Success(w, http.StatusOK, nil)
}

func challengeOf(body []byte) (string, bool) {
	var ping map[string]any
	if json.Unmarshal(body, &ping) != nil {
		return "", false
	}
	challenge, ok := ping["challenge"].(string)
	if _, lead := ping["entry"]; lead || !ok || len(ping) > 2 || len(challenge) > 512 {
		return "", false
	}
	return challenge, true
}

// validSignature accepts TikTok's two documented schemes:
//   - X-Open-Signature (Marketing API lead webhooks): HMAC of the payload, which
//     TikTok computes with non-ASCII characters written as \uXXXX.
//   - Tiktok-Signature "t=..,s=.." (TikTok for Developers): HMAC of "t.body".
func (h *TikTokLeadHandler) validSignature(header http.Header, body []byte) bool {
	matches := func(signature string, message []byte) bool {
		mac := hmac.New(sha256.New, []byte(h.secret))
		mac.Write(message)
		return hmac.Equal([]byte(strings.ToLower(signature)), []byte(hex.EncodeToString(mac.Sum(nil))))
	}

	if sig := header.Get("X-Open-Signature"); sig != "" {
		return matches(sig, body) || matches(sig, escapeUnicode(body))
	}

	var timestamp, sig string
	for _, part := range strings.Split(header.Get("Tiktok-Signature"), ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch key {
		case "t":
			timestamp = value
		case "s":
			sig = value
		}
	}
	return timestamp != "" && sig != "" && matches(sig, append([]byte(timestamp+"."), body...))
}

func escapeUnicode(body []byte) []byte {
	var out strings.Builder
	for _, c := range string(body) {
		switch {
		case c < 0x80:
			out.WriteRune(c)
		case c > 0xFFFF:
			hi, lo := utf16.EncodeRune(c)
			fmt.Fprintf(&out, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(&out, `\u%04x`, c)
		}
	}
	return []byte(out.String())
}
