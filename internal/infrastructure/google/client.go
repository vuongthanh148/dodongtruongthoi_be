// Package google reads Search Console and GA4 for the SEO dashboard, with a
// service account and read-only scopes. Plain HTTP: the official SDK would add
// dozens of modules for a handful of calls.
package google

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

const (
	scopes       = "https://www.googleapis.com/auth/webmasters.readonly https://www.googleapis.com/auth/analytics.readonly"
	maxBody      = 8 << 20
	maxInspected = 100 // Google allows 2000 inspections a day; the shop has about 26 pages
	inspectors   = 4
)

type Config struct {
	KeyB64     string // the service account JSON file, base64 on one line
	Site       string // sc-domain:dodong.store
	PropertyID string // GA4 property number
	SitemapURL string
}

// Endpoints, replaced in tests.
type endpoints struct{ token, search, inspect, analytics string }

type Client struct {
	cfg   Config
	email string
	key   *rsa.PrivateKey
	ep    endpoints
	http  *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

// NewClient reads the key. Errors never contain any part of it.
func NewClient(cfg Config) (*Client, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cfg.KeyB64))
	if err != nil {
		return nil, fmt.Errorf("%w: not base64", domain.ErrGoogleBadKey)
	}
	var file struct {
		Type       string `json:"type"`
		Email      string `json:"client_email"`
		PrivateKey string `json:"private_key"`
	}
	if json.Unmarshal(raw, &file) != nil || file.Type != "service_account" || file.Email == "" {
		return nil, fmt.Errorf("%w: not a service account file", domain.ErrGoogleBadKey)
	}
	block, _ := pem.Decode([]byte(file.PrivateKey))
	if block == nil {
		return nil, fmt.Errorf("%w: no private key", domain.ErrGoogleBadKey)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(*rsa.PrivateKey)
	if err != nil || !ok {
		return nil, fmt.Errorf("%w: unreadable private key", domain.ErrGoogleBadKey)
	}
	return &Client{
		cfg: cfg, email: file.Email, key: key,
		ep: endpoints{
			token:     "https://oauth2.googleapis.com/token",
			search:    "https://www.googleapis.com/webmasters/v3",
			inspect:   "https://searchconsole.googleapis.com/v1/urlInspection/index:inspect",
			analytics: "https://analyticsdata.googleapis.com/v1beta",
		},
		http: &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// Email is the service account that needs access.
func (c *Client) Email() string { return c.email }

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.token != "" && now.Before(c.expires) {
		return c.token, nil
	}
	enc := base64.RawURLEncoding
	claims, err := json.Marshal(map[string]any{
		"iss": c.email, "scope": scopes, "aud": "https://oauth2.googleapis.com/token",
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", err
	}
	unsigned := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {unsigned + "." + enc.EncodeToString(sig)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ep.token, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("google token: %w", err)
	}
	defer res.Body.Close()
	var body struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
		Error   string `json:"error"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body)
	if res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnauthorized {
		return "", fmt.Errorf("%w: %s", domain.ErrGoogleBadKey, body.Error)
	}
	if res.StatusCode != http.StatusOK || decodeErr != nil || body.Token == "" {
		return "", fmt.Errorf("google token: http %d", res.StatusCode)
	}
	c.token, c.expires = body.Token, now.Add(time.Duration(body.Expires)*time.Second-time.Minute)
	return c.token, nil
}

// call sends one API request. in == nil makes it a GET.
func (c *Client) call(ctx context.Context, address string, in, out any) error {
	token, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	method, body := http.MethodGet, io.Reader(nil)
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		method, body = http.MethodPost, bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return apiError(res.StatusCode, raw)
	}
	return json.Unmarshal(raw, out)
}

func apiError(status int, raw []byte) error {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	reasons := body.Error.Status
	for _, e := range body.Error.Errors {
		reasons += " " + e.Reason
	}
	for _, d := range body.Error.Details {
		reasons += " " + d.Reason
	}
	kind := error(nil)
	switch {
	case strings.Contains(reasons, "SERVICE_DISABLED") || strings.Contains(reasons, "accessNotConfigured"):
		kind = domain.ErrGoogleAPIOff
	case status == http.StatusTooManyRequests || strings.Contains(reasons, "RESOURCE_EXHAUSTED") ||
		strings.Contains(reasons, "quotaExceeded") || strings.Contains(reasons, "ateLimitExceeded"):
		kind = domain.ErrGoogleQuota
	case status == http.StatusForbidden:
		kind = domain.ErrGoogleNoAccess
	default:
		return fmt.Errorf("google http %d: %s", status, body.Error.Message)
	}
	return fmt.Errorf("%w: http %d %s", kind, status, body.Error.Message)
}

// ---- Search Console --------------------------------------------------------

type searchRow struct {
	Keys        []string `json:"keys"`
	Clicks      float64  `json:"clicks"`
	Impressions float64  `json:"impressions"`
	Position    float64  `json:"position"`
}

func (c *Client) siteURL(path string) string {
	return c.ep.search + "/sites/" + url.PathEscape(c.cfg.Site) + path
}

func (c *Client) searchQuery(ctx context.Context, from, to, dimension string, limit int) ([]searchRow, error) {
	var out struct {
		Rows []searchRow `json:"rows"`
	}
	err := c.call(ctx, c.siteURL("/searchAnalytics/query"), map[string]any{
		"startDate": from, "endDate": to, "dimensions": []string{dimension}, "rowLimit": limit,
		"type": "web", "dataState": "final",
	}, &out)
	return out.Rows, err
}

func (r searchRow) metrics() domain.SEOMetrics {
	return domain.SEOMetrics{Clicks: int64(r.Clicks), Impressions: int64(r.Impressions), Position: r.Position}
}

// SearchDays returns one row for each day that had impressions.
func (c *Client) SearchDays(ctx context.Context, from, to string) ([]domain.SEODay, error) {
	rows, err := c.searchQuery(ctx, from, to, "date", 1000)
	if err != nil {
		return nil, err
	}
	out := make([]domain.SEODay, 0, len(rows))
	for _, r := range rows {
		if len(r.Keys) != 1 {
			continue
		}
		day, err := time.Parse(time.DateOnly, r.Keys[0])
		if err != nil {
			return nil, fmt.Errorf("search console date %q", r.Keys[0])
		}
		out = append(out, domain.SEODay{Day: day, SEOMetrics: r.metrics()})
	}
	return out, nil
}

// SearchTop lists queries or pages ("query" or "page") of a range, in Google's order (most clicks first).
func (c *Client) SearchTop(ctx context.Context, from, to, dimension string) ([]domain.SEORow, error) {
	rows, err := c.searchQuery(ctx, from, to, dimension, 1000)
	if err != nil {
		return nil, err
	}
	out := make([]domain.SEORow, 0, len(rows))
	for _, r := range rows {
		if len(r.Keys) == 1 {
			out = append(out, domain.SEORow{Name: r.Keys[0], SEOMetrics: r.metrics()})
		}
	}
	return out, nil
}

func (c *Client) Sitemap(ctx context.Context) (domain.SEOSitemap, error) {
	var out struct {
		Sitemap []struct {
			Path     string `json:"path"`
			LastRead string `json:"lastDownloaded"`
			Pending  bool   `json:"isPending"`
			Warnings int64  `json:"warnings,string"`
			Errors   int64  `json:"errors,string"`
		} `json:"sitemap"`
	}
	if err := c.call(ctx, c.siteURL("/sitemaps"), nil, &out); err != nil {
		return domain.SEOSitemap{}, err
	}
	for _, s := range out.Sitemap {
		if s.Path == c.cfg.SitemapURL {
			return domain.SEOSitemap{Submitted: true, Pending: s.Pending, Errors: s.Errors, Warnings: s.Warnings, LastRead: s.LastRead, SitemapURL: s.Path}, nil
		}
	}
	return domain.SEOSitemap{SitemapURL: c.cfg.SitemapURL}, nil
}

func (c *Client) sitemapPages(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.SitemapURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sitemap http %d", res.StatusCode)
	}
	var set struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(&set); err != nil {
		return nil, fmt.Errorf("sitemap: %w", err)
	}
	var out []string
	for _, u := range set.URLs {
		if loc := strings.TrimSpace(u.Loc); loc != "" {
			out = append(out, loc)
		}
	}
	return out, nil
}

// Indexing inspects every page of the sitemap. A page Google could not check
// lowers Checked; it is never counted as "not indexed".
func (c *Client) Indexing(ctx context.Context) (domain.SEOIndexing, error) {
	pages, err := c.sitemapPages(ctx)
	if err != nil {
		return domain.SEOIndexing{}, err
	}
	out := domain.SEOIndexing{Total: len(pages), NotIndexed: []domain.SEOPageStatus{}}
	if len(pages) > maxInspected {
		pages = pages[:maxInspected]
	}
	type verdict struct {
		indexed bool
		reason  string
		err     error
	}
	results := make([]verdict, len(pages))
	inspect := func(i int) {
		var body struct {
			Result struct {
				Index struct {
					Verdict  string `json:"verdict"`
					Coverage string `json:"coverageState"`
				} `json:"indexStatusResult"`
			} `json:"inspectionResult"`
		}
		err := c.call(ctx, c.ep.inspect, map[string]string{"inspectionUrl": pages[i], "siteUrl": c.cfg.Site, "languageCode": "vi"}, &body)
		if err == nil && body.Result.Index.Verdict == "" {
			err = fmt.Errorf("no verdict")
		}
		results[i] = verdict{body.Result.Index.Verdict == "PASS", body.Result.Index.Coverage, err}
	}
	if len(pages) > 0 {
		// The first page alone: when inspecting is not allowed, the rest is not asked.
		inspect(0)
		if stop := results[0].err; errors.Is(stop, domain.ErrGoogleNoAccess) {
			return domain.SEOIndexing{Total: out.Total, NotIndexed: out.NotIndexed, Denied: true}, nil
		} else if errors.Is(stop, domain.ErrGoogleQuota) || errors.Is(stop, domain.ErrGoogleAPIOff) {
			return domain.SEOIndexing{}, stop
		}
		var wg sync.WaitGroup
		next := make(chan int)
		for range inspectors {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range next {
					inspect(i)
				}
			}()
		}
		for i := 1; i < len(pages); i++ {
			next <- i
		}
		close(next)
		wg.Wait()
	}
	for i, r := range results {
		switch {
		case r.err != nil:
			continue
		case r.indexed:
			out.Indexed++
		default:
			out.NotIndexed = append(out.NotIndexed, domain.SEOPageStatus{URL: pages[i], Reason: r.reason})
		}
		out.Checked++
	}
	return out, nil
}
