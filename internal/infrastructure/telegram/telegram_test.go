package telegram

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type sink struct {
	mu    sync.Mutex
	paths []string
	texts []string
	chats []string
}

func (s *sink) handler(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ChatID string `json:"chat_id"`
			Text   string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		s.paths, s.texts, s.chats = append(s.paths, r.URL.Path), append(s.texts, body.Text), append(s.chats, body.ChatID)
		s.mu.Unlock()
		w.WriteHeader(status)
		io.WriteString(w, `{"ok":false,"description":"Forbidden: bot was blocked"}`)
	}
}

func (s *sink) wait(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < 100; i++ {
		s.mu.Lock()
		got := len(s.texts)
		s.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected %d messages", n)
}

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newTest(h http.HandlerFunc) (*Notifier, *httptest.Server) {
	srv := httptest.NewServer(h)
	n := New("123:SECRET-TOKEN", "-1001", "https://www.dodong.store/")
	n.base = srv.URL
	return n, srv
}

func lead() domain.TikTokLead {
	created := time.Date(2026, 12, 9, 3, 15, 0, 0, time.UTC) // 10:15 in Vietnam
	return domain.TikTokLead{Phone: "0900000001", City: "Hà Nội", Source: "DOWNLOAD", LeadCreatedAt: &created,
		ReceivedAt: time.Date(2026, 12, 12, 15, 5, 0, 0, time.UTC)}
}

func TestDisabledWithoutTokenOrChat(t *testing.T) {
	for _, n := range []*Notifier{New("", "1", "x"), New("t", "", "x"), nil} {
		if n.Enabled() {
			t.Fatal("should be disabled")
		}
		n.NewLeads([]domain.TikTokLead{lead()}) // must not panic or send
		n.Alert("x")
	}
}

func TestLeadMessageHasEssentials(t *testing.T) {
	s := &sink{}
	n, srv := newTest(s.handler(200))
	defer srv.Close()
	n.NewLeads([]domain.TikTokLead{lead()})
	s.wait(t, 1)
	if s.paths[0] != "/bot123:SECRET-TOKEN/sendMessage" || s.chats[0] != "-1001" {
		t.Fatalf("path %q chat %q", s.paths[0], s.chats[0])
	}
	for _, want := range []string{"0900000001", "Hà Nội", "10:15 09/12/2026", "Tải về", "https://www.dodong.store/admin/tiktok-leads"} {
		if !strings.Contains(s.texts[0], want) {
			t.Errorf("missing %q in %q", want, s.texts[0])
		}
	}
}

func TestWebhookSourceAndMissingCity(t *testing.T) {
	l := lead()
	l.Source, l.City = "INSTANT_FORM", ""
	text := leadText(l, "link")
	if !strings.Contains(text, "Nguồn: Tự động") || !strings.Contains(text, "Thành phố: —") {
		t.Fatal(text)
	}
}

func TestBackfillIsSummarised(t *testing.T) {
	s := &sink{}
	n, srv := newTest(s.handler(200))
	defer srv.Close()
	leads := make([]domain.TikTokLead, 8)
	for i := range leads {
		leads[i] = lead()
	}
	n.NewLeads(leads)
	s.wait(t, 1)
	time.Sleep(100 * time.Millisecond)
	if len(s.texts) != 1 || !strings.Contains(s.texts[0], "8 khách mới") {
		t.Fatalf("%v", s.texts)
	}
}

func TestAlertPointsToSyncPage(t *testing.T) {
	s := &sink{}
	n, srv := newTest(s.handler(200))
	defer srv.Close()
	n.Alert("đăng ký lỗi")
	s.wait(t, 1)
	if !strings.HasPrefix(s.texts[0], "CẢNH BÁO: đăng ký lỗi") || !strings.Contains(s.texts[0], "/admin/tiktok-sync") {
		t.Fatal(s.texts[0])
	}
}

func TestFailureIsLoggedWithoutTokenAndDoesNotBlock(t *testing.T) {
	buf := &lockedBuf{}
	log.SetOutput(buf)
	defer log.SetOutput(io.Discard)

	s := &sink{}
	n, srv := newTest(s.handler(403))
	start := time.Now()
	n.NewLeads([]domain.TikTokLead{lead()})
	if time.Since(start) > 200*time.Millisecond {
		t.Fatal("NewLeads blocked")
	}
	s.wait(t, 1)
	time.Sleep(100 * time.Millisecond)
	srv.Close()

	// A dead server (network error) must also stay quiet about the token.
	n.NewLeads([]domain.TikTokLead{lead()})
	time.Sleep(300 * time.Millisecond)

	out := buf.String()
	if !strings.Contains(out, "403") || strings.Contains(out, "SECRET-TOKEN") || strings.Contains(out, "0900000001") {
		t.Fatalf("log: %s", out)
	}
}

func TestSendTestReportsResultWithoutLeakingToken(t *testing.T) {
	if err := New("", "", "x").SendTest(); err == nil {
		t.Fatal("unconfigured must fail")
	}
	s := &sink{}
	n, srv := newTest(s.handler(200))
	if err := n.SendTest(); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	s2 := &sink{}
	n2, srv2 := newTest(s2.handler(403))
	defer srv2.Close()
	err := n2.SendTest()
	if err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("%v", err)
	}
	if err := n.SendTest(); err == nil || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("dead server: %v", err)
	}
}
