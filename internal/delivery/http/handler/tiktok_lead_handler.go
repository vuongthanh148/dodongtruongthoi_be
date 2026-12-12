package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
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
	secrets  []string // app secret first; verifies the signature header
	urlToken string   // unguessable path segment, for senders without a secret
}

// NewTikTokLeadHandler takes the app secret (TikTok signs deliveries with it).
func NewTikTokLeadHandler(u *usecase.TikTokLeadUsecase, secret, urlToken string) *TikTokLeadHandler {
	h := &TikTokLeadHandler{usecase: u, urlToken: urlToken}
	return h.AlsoAccept(secret)
}

// AlsoAccept adds secrets a signature may be made with (empty ones are ignored).
func (h *TikTokLeadHandler) AlsoAccept(secrets ...string) *TikTokLeadHandler {
	for _, s := range secrets {
		if s == "" {
			continue
		}
		dup := false
		for _, have := range h.secrets {
			dup = dup || have == s
		}
		if !dup {
			h.secrets = append(h.secrets, s)
		}
	}
	return h
}

func (h *TikTokLeadHandler) Receive(w http.ResponseWriter, r *http.Request) {
	if len(h.secrets) == 0 && h.urlToken == "" {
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

	if len(h.secrets) > 0 {
		scheme, ok := h.verify(r.Header, body)
		if !ok {
			// Names and sizes only: no body, no signature value, no secret.
			log.Printf("tiktok webhook: rejected, bad signature (headers=%s body_bytes=%d secrets_tried=%d)",
				headerNames(r.Header), len(body), len(h.secrets))
			response.Error(w, http.StatusUnauthorized, "invalid signature")
			return
		}
		log.Printf("tiktok webhook: signature ok (%s)", scheme)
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

// verify reports which scheme matched. TikTok's lead webhook does not document
// its signing string, so several plausible ones are tried, each with every
// accepted secret; the matching scheme is logged so it can be pinned down.
//   - X-Open-Signature: HMAC-SHA256 of the body (hex or base64), or of the body
//     with non-ASCII written as \uXXXX, or prefixed by a timestamp header.
//   - Tiktok-Signature "t=..,s=..": HMAC of "t.body" (TikTok for Developers).
func (h *TikTokLeadHandler) verify(header http.Header, body []byte) (string, bool) {
	type candidate struct {
		name string
		msg  []byte
	}
	var candidates []candidate
	var signature string

	if sig := header.Get("X-Open-Signature"); sig != "" {
		signature = sig
		candidates = append(candidates,
			candidate{"X-Open-Signature/body", body},
			candidate{"X-Open-Signature/body-unicode-escaped", escapeUnicode(body)})
		for name, values := range header {
			lower := strings.ToLower(name)
			if len(values) == 0 || !strings.Contains(lower, "time") || !isDigits(values[0]) {
				continue
			}
			ts := []byte(values[0])
			candidates = append(candidates,
				candidate{"X-Open-Signature/" + lower + "+body", append(append([]byte{}, ts...), body...)},
				candidate{"X-Open-Signature/" + lower + ".body", append(append(append([]byte{}, ts...), '.'), body...)})
		}
	} else if sig := header.Get("Tiktok-Signature"); sig != "" {
		var timestamp string
		for _, part := range strings.Split(sig, ",") {
			key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
			switch key {
			case "t":
				timestamp = value
			case "s":
				signature = value
			}
		}
		if timestamp != "" {
			candidates = append(candidates, candidate{"Tiktok-Signature/t.body", append([]byte(timestamp+"."), body...)})
		}
	}
	signature = strings.TrimPrefix(strings.TrimSpace(signature), "sha256=")
	if signature == "" {
		return "", false
	}

	for _, secret := range h.secrets {
		for _, c := range candidates {
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write(c.msg)
			sum := mac.Sum(nil)
			if hmac.Equal([]byte(strings.ToLower(signature)), []byte(hex.EncodeToString(sum))) ||
				hmac.Equal([]byte(signature), []byte(base64.StdEncoding.EncodeToString(sum))) {
				return c.name, true
			}
		}
	}
	return "", false
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func headerNames(header http.Header) string {
	names := make([]string, 0, len(header))
	for name := range header {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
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
