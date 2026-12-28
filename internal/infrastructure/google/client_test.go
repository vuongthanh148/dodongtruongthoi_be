package google

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

func testKey(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "reader@test.iam.gserviceaccount.com",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	return base64.StdEncoding.EncodeToString(raw)
}

func testClient(t *testing.T, mux *http.ServeMux) *Client {
	t.Helper()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := NewClient(Config{KeyB64: testKey(t), Site: "sc-domain:dodong.store", PropertyID: "571037633", SitemapURL: srv.URL + "/sitemap.xml"})
	if err != nil {
		t.Fatal(err)
	}
	c.ep = endpoints{token: srv.URL + "/token", search: srv.URL + "/gsc", inspect: srv.URL + "/inspect", analytics: srv.URL + "/ga"}
	return c
}

func tokenOK(mux *http.ServeMux, calls *atomic.Int32) {
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.Count(r.FormValue("assertion"), ".") != 2 {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		fmt.Fprint(w, `{"access_token":"t","expires_in":3600}`)
	})
}

func TestBadKeysAreNamedAndNeverPrinted(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte(`{"type":"service_account","client_email":"a@b","private_key":"SECRET-PART"}`))
	for name, key := range map[string]string{"not base64": "{json}", "other json": base64.StdEncoding.EncodeToString([]byte(`{"type":"user"}`)), "broken pem": secret} {
		_, err := NewClient(Config{KeyB64: key})
		if !errors.Is(err, domain.ErrGoogleBadKey) || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSearchDaysAndTokenReuse(t *testing.T) {
	mux, calls := http.NewServeMux(), &atomic.Int32{}
	tokenOK(mux, calls)
	mux.HandleFunc("/gsc/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t" || !strings.Contains(r.RequestURI, "/sites/sc-domain:dodong.store/searchAnalytics/query") {
			t.Errorf("bad request %s", r.RequestURI)
		}
		fmt.Fprint(w, `{"rows":[{"keys":["2026-12-20"],"clicks":3,"impressions":40,"ctr":0.075,"position":8.5}]}`)
	})
	c := testClient(t, mux)
	for range 2 {
		days, err := c.SearchDays(context.Background(), "2026-12-01", "2026-12-28")
		if err != nil || len(days) != 1 || days[0].Clicks != 3 || days[0].Position != 8.5 {
			t.Fatalf("%v %v", days, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("token asked %d times", calls.Load())
	}
}

func TestErrorsBecomeReasons(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   error
	}{
		{403, `{"error":{"message":"User does not have sufficient permission for site","errors":[{"reason":"forbidden"}]}}`, domain.ErrGoogleNoAccess},
		{403, `{"error":{"status":"PERMISSION_DENIED","message":"User does not have sufficient permissions for this property."}}`, domain.ErrGoogleNoAccess},
		{403, `{"error":{"status":"PERMISSION_DENIED","details":[{"reason":"SERVICE_DISABLED"}]}}`, domain.ErrGoogleAPIOff},
		{403, `{"error":{"errors":[{"reason":"accessNotConfigured"}]}}`, domain.ErrGoogleAPIOff},
		{429, `{"error":{"status":"RESOURCE_EXHAUSTED"}}`, domain.ErrGoogleQuota},
		{403, `{"error":{"errors":[{"reason":"rateLimitExceeded"}]}}`, domain.ErrGoogleQuota},
	}
	for _, tc := range cases {
		if err := apiError(tc.status, []byte(tc.body)); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.body, err)
		}
	}
	if err := apiError(500, []byte("<html>")); errors.Is(err, domain.ErrGoogleNoAccess) {
		t.Error("a server error is not a permission problem")
	}
}

func TestSitemapStatus(t *testing.T) {
	mux := http.NewServeMux()
	tokenOK(mux, &atomic.Int32{})
	c := testClient(t, mux)
	mux.HandleFunc("/gsc/", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"sitemap":[{"path":%q,"lastDownloaded":"2026-12-27T01:00:00Z","isPending":false,"warnings":"0","errors":"2"}]}`, c.cfg.SitemapURL)
	})
	s, err := c.Sitemap(context.Background())
	if err != nil || !s.Submitted || s.Errors != 2 {
		t.Fatalf("%+v %v", s, err)
	}
}

const sitemapXML = `<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>https://x/a</loc></url><url><loc>https://x/b</loc></url><url><loc>https://x/c</loc></url></urlset>`

func TestIndexingCountsOnlyWhatWasChecked(t *testing.T) {
	mux := http.NewServeMux()
	tokenOK(mux, &atomic.Int32{})
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, sitemapXML) })
	mux.HandleFunc("/inspect", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ InspectionURL string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch in.InspectionURL {
		case "https://x/a":
			fmt.Fprint(w, `{"inspectionResult":{"indexStatusResult":{"verdict":"PASS","coverageState":"ok"}}}`)
		case "https://x/b":
			fmt.Fprint(w, `{"inspectionResult":{"indexStatusResult":{"verdict":"NEUTRAL","coverageState":"Chưa thu thập"}}}`)
		default:
			w.WriteHeader(500)
		}
	})
	got, err := testClient(t, mux).Indexing(context.Background())
	if err != nil || got.Total != 3 || got.Checked != 2 || got.Indexed != 1 || len(got.NotIndexed) != 1 || got.NotIndexed[0].Reason != "Chưa thu thập" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestIndexingDeniedStopsAfterOnePage(t *testing.T) {
	mux, asked := http.NewServeMux(), &atomic.Int32{}
	tokenOK(mux, &atomic.Int32{})
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, sitemapXML) })
	mux.HandleFunc("/inspect", func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.WriteHeader(403)
	})
	got, err := testClient(t, mux).Indexing(context.Background())
	if err != nil || !got.Denied || asked.Load() != 1 {
		t.Fatalf("%+v %v asked %d", got, err, asked.Load())
	}
}

func TestVisits(t *testing.T) {
	mux, calls := http.NewServeMux(), &atomic.Int32{}
	tokenOK(mux, &atomic.Int32{})
	row := func(dim string, a, b, c int) string {
		return fmt.Sprintf(`{"dimensionValues":[{"value":%q}],"metricValues":[{"value":"%d"},{"value":"%d"},{"value":"%d"}]}`, dim, a, b, c)
	}
	mux.HandleFunc("/ga/properties/571037633:batchRunReports", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct{ Requests []json.RawMessage }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if len(in.Requests) > 5 {
			t.Errorf("%d reports in one batch", len(in.Requests))
		}
		if len(in.Requests) == 2 {
			if !strings.Contains(string(in.Requests[0]), `"/admin"`) {
				t.Error("admin pages are not left out")
			}
			fmt.Fprintf(w, `{"reports":[{"rows":[%s]},{}]}`, row("/", 4, 5, 9))
			return
		}
		totals := row("previous", 1, 1, 1) + "," + row("current", 10, 12, 30)
		fmt.Fprintf(w, `{"reports":[{"rows":[%s]},{"rows":[%s]},{"rows":[%s]},{},{}]}`, row("20261227", 2, 3, 4), totals, row("Direct", 8, 9, 20))
	})
	days, ranges, err := testClient(t, mux).Visits(context.Background(), "2025-08-28", []domain.SEOPeriod{{From: "2026-12-21", To: "2026-12-27"}, {From: "2026-11-30", To: "2026-12-27"}})
	if err != nil || calls.Load() != 2 || len(days) != 1 || days[0].Views != 4 {
		t.Fatalf("%v %v calls %d", days, err, calls.Load())
	}
	if ranges[0].Total.Users != 10 || ranges[0].Previous.Users != 1 || ranges[0].Channels[0].Name != "Direct" || ranges[0].Pages[0].Views != 9 || ranges[1].Total.Users != 0 {
		t.Errorf("%+v", ranges)
	}
}
