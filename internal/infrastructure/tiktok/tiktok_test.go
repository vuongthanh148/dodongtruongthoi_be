package tiktok

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBoxRoundTripAndWrongKey(t *testing.T) {
	a, _ := NewBox("secret-one")
	sealed, err := a.Seal("tok-123")
	if err != nil || strings.Contains(sealed, "tok-123") {
		t.Fatalf("seal: %v %q", err, sealed)
	}
	if got, err := a.Open(sealed); err != nil || got != "tok-123" {
		t.Fatalf("open: %q %v", got, err)
	}
	b, _ := NewBox("secret-two")
	if _, err := b.Open(sealed); err == nil {
		t.Fatal("a different app secret must not open the token")
	}
	if _, err := a.Open("not-base64!!"); err == nil {
		t.Fatal("garbage must fail")
	}
	if _, err := NewBox(""); err == nil {
		t.Fatal("empty secret must be refused")
	}
}

func newClient(h http.HandlerFunc) (*Client, *httptest.Server) {
	srv := httptest.NewServer(h)
	return NewClient(srv.URL, "app-1", "app-secret"), srv
}

func TestExchangeCodeSendsAppCredsAndReadsToken(t *testing.T) {
	c, srv := newClient(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path != "/oauth2/access_token/" || body["app_id"] != "app-1" || body["secret"] != "app-secret" || body["auth_code"] != "code-9" {
			t.Errorf("bad request %s %v", r.URL.Path, body)
		}
		io.WriteString(w, `{"code":0,"message":"OK","data":{"access_token":"tok","scope":[1,2],"advertiser_ids":["11"]}}`)
	})
	defer srv.Close()
	tok, err := c.ExchangeCode(context.Background(), "code-9")
	if err != nil || tok.AccessToken != "tok" || tok.Scope != "1,2" || len(tok.AdvertiserIDs) != 1 {
		t.Fatalf("%+v %v", tok, err)
	}
}

func TestAPIErrorKeepsCodeNotSecrets(t *testing.T) {
	c, srv := newClient(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":40105,"message":"Access token is incorrect"}`)
	})
	defer srv.Close()
	_, err := c.ExchangeCode(context.Background(), "x")
	var api *APIError
	if err == nil || !strings.Contains(err.Error(), "40105") {
		t.Fatalf("want api error, got %v", err)
	}
	_ = api
}

func TestTransportErrorDropsURLAndSecret(t *testing.T) {
	c := NewClient("http://tiktok.invalid", "app-1", "very-secret")
	_, err := c.Subscriptions(context.Background())
	if err == nil || strings.Contains(err.Error(), "very-secret") || strings.Contains(err.Error(), "app_id") || strings.Contains(err.Error(), "?") {
		t.Fatalf("error leaks request url: %v", err)
	}
}

func TestSubscribeBodyAndLibraryKey(t *testing.T) {
	c, srv := newClient(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			AppID, Secret    string            `json:"-"`
			Entity           string            `json:"subscribe_entity"`
			Callback         string            `json:"callback_url"`
			SubscriptionInfo map[string]string `json:"subscription_detail"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		d := body.SubscriptionInfo
		if r.URL.Path != "/subscription/subscribe/" || body.Entity != "LEAD" || body.Callback != "https://x/cb" ||
			d["library_id"] != "L1" || d["lead_source"] != "INSTANT_FORM" || d["access_token"] != "tok" || d["page_id"] != "" {
			t.Errorf("bad subscribe %s %+v", r.URL.Path, body)
		}
		io.WriteString(w, `{"code":0,"data":{"subscription_id":"S1"}}`)
	})
	defer srv.Close()
	if id, err := c.Subscribe(context.Background(), "tok", "L1", "https://x/cb"); err != nil || id != "S1" {
		t.Fatalf("%q %v", id, err)
	}
}

func TestDownloadLeadsJSONErrorBecomesError(t *testing.T) {
	calls := 0
	c, srv := newClient(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Access-Token") != "tok" || r.URL.Query().Get("library_id") != "L1" || r.URL.Query().Get("task_id") != "T1" {
			t.Errorf("bad download request %s", r.URL.RawQuery)
		}
		if calls == 1 {
			io.WriteString(w, `{"message":"failed to download.","code":40000,"data":{}}`)
			return
		}
		io.WriteString(w, "lead id,Phone number\n1,0900000000\n")
	})
	defer srv.Close()
	if _, err := c.DownloadLeads(context.Background(), "tok", "L1", "T1"); err == nil {
		t.Fatal("json error body must be an error")
	}
	data, err := c.DownloadLeads(context.Background(), "tok", "L1", "T1")
	if err != nil || !strings.HasPrefix(string(data), "lead id") {
		t.Fatalf("%q %v", data, err)
	}
}

func TestMockLeadDeleteLooksUpTheLeadIdFirst(t *testing.T) {
	var steps []string
	c, srv := newClient(func(w http.ResponseWriter, r *http.Request) {
		steps = append(steps, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/page/lead/mock/get/":
			q := r.URL.Query()
			if q.Get("library_id") != "L1" || q.Get("page_id") != "P1" || q.Get("lead_source") != "INSTANT_FORM" {
				t.Errorf("bad get query %s", r.URL.RawQuery)
			}
			// TikTok sends the id as a number: it must survive as written.
			io.WriteString(w, `{"code":0,"data":{"meta_data":{"lead_id":7126711421177430274},"lead_data":{}}}`)
		case "/page/lead/mock/delete/":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["lead_id"] != "7126711421177430274" || body["library_id"] != "L1" {
				t.Errorf("bad delete body %v", body)
			}
			io.WriteString(w, `{"code":0,"data":{}}`)
		}
	})
	defer srv.Close()
	if err := c.MockLead(context.Background(), "tok", "L1", "P1", true); err != nil {
		t.Fatal(err)
	}
	if strings.Join(steps, ",") != "GET /page/lead/mock/get/,POST /page/lead/mock/delete/" {
		t.Fatalf("steps %v", steps)
	}
}

func TestMockLeadDeleteWhenNoTestLeadExists(t *testing.T) {
	deleted := false
	c, srv := newClient(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/delete/") {
			deleted = true
		}
		io.WriteString(w, `{"code":0,"data":{"meta_data":{}}}`)
	})
	defer srv.Close()
	err := c.MockLead(context.Background(), "tok", "L1", "P1", true)
	if err == nil || deleted {
		t.Fatalf("err=%v deleted=%v", err, deleted)
	}
}
