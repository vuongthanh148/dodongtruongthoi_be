// Package telegram sends staff notifications about TikTok leads. It is
// optional: without a bot token and chat id every call is a no-op, and a
// failed send is only logged, so it can never get in the way of storing a lead.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

const (
	defaultBase = "https://api.telegram.org"
	// Above this many leads in one batch (a backfill) a single summary is sent.
	maxIndividual = 5
)

// vietnam is UTC+7 without needing tzdata on the host.
var vietnam = time.FixedZone("ICT", 7*3600)

type Notifier struct {
	token, chatID, base, siteURL string
	http                         *http.Client
}

// New returns a notifier; it is disabled (Enabled() false) unless both the
// token and chat id are set. siteURL is the public website, no trailing slash.
func New(token, chatID, siteURL string) *Notifier {
	return &Notifier{
		token: strings.TrimSpace(token), chatID: strings.TrimSpace(chatID), base: defaultBase,
		siteURL: strings.TrimRight(siteURL, "/"), http: &http.Client{Timeout: 10 * time.Second},
	}
}

func (n *Notifier) Enabled() bool { return n != nil && n.token != "" && n.chatID != "" }

// NewLeads announces newly stored leads. It returns at once; sending runs in the background.
func (n *Notifier) NewLeads(leads []domain.TikTokLead) {
	if !n.Enabled() || len(leads) == 0 {
		return
	}
	go func() {
		for _, text := range n.leadMessages(leads) {
			n.send(text)
		}
	}()
}

// Alert sends a plain warning. It returns at once.
func (n *Notifier) Alert(text string) {
	if !n.Enabled() {
		return
	}
	go n.send("CẢNH BÁO: " + text + "\nKiểm tra: " + n.siteURL + "/admin/tiktok-sync")
}

// SendTest sends a short message and waits for the result, so the admin can
// prove the bot and chat id work. The error never contains the token.
func (n *Notifier) SendTest() error {
	if !n.Enabled() {
		return errors.New("telegram is not configured")
	}
	return n.post("Tin thử từ website Đồ Đồng Trường Thọ: thông báo khách TikTok đã hoạt động.")
}

func (n *Notifier) leadMessages(leads []domain.TikTokLead) []string {
	link := n.siteURL + "/admin/tiktok-leads"
	if len(leads) > maxIndividual {
		return []string{fmt.Sprintf("Có %d khách mới từ TikTok.\nXem: %s", len(leads), link)}
	}
	msgs := make([]string, 0, len(leads))
	for _, l := range leads {
		msgs = append(msgs, leadText(l, link))
	}
	return msgs
}

func leadText(l domain.TikTokLead, link string) string {
	when := l.ReceivedAt
	if l.LeadCreatedAt != nil {
		when = *l.LeadCreatedAt
	}
	var b strings.Builder
	b.WriteString("Khách mới từ TikTok\n")
	if l.Name != "" {
		b.WriteString("Tên: " + l.Name + "\n")
	}
	b.WriteString("SĐT: " + orDash(l.Phone) + "\n")
	b.WriteString("Thành phố: " + orDash(l.City) + "\n")
	if l.SizeAnswer != "" {
		b.WriteString("Kích cỡ: " + l.SizeAnswer + "\n")
	}
	b.WriteString("Thời gian: " + when.In(vietnam).Format("15:04 02/01/2006") + "\n")
	b.WriteString("Nguồn: " + sourceLabel(l.Source) + "\n")
	b.WriteString("Xem: " + link)
	return b.String()
}

func sourceLabel(s string) string {
	switch s {
	case "DOWNLOAD":
		return "Tải về"
	case "DIRECT_MESSAGE":
		return "Tin nhắn"
	default:
		return "Tự động"
	}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// send posts one message in the background path; failures are only logged.
func (n *Notifier) send(text string) {
	if err := n.post(text); err != nil {
		log.Printf("telegram: %v", err)
	}
}

// post sends one message. Errors never include the request URL, which holds the bot token.
func (n *Notifier) post(text string) error {
	body, _ := json.Marshal(map[string]any{"chat_id": n.chatID, "text": text, "disable_web_page_preview": true})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.base+"/bot"+n.token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot build request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := n.http.Do(req)
	if err != nil {
		return errors.New("send failed (network)")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		var out struct {
			Description string `json:"description"`
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		_ = json.Unmarshal(raw, &out)
		return fmt.Errorf("send failed: status %d %s", res.StatusCode, out.Description)
	}
	return nil
}
