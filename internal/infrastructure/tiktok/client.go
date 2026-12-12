// Package tiktok is a small client for the TikTok API for Business endpoints
// used by lead sync. Errors never contain the access token, the app secret or
// request URLs (a net/http error would otherwise print the query string).
package tiktok

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const DefaultBaseURL = "https://business-api.tiktok.com/open_api/v1.3"

// maxResponse caps what we read back; a lead CSV above 10 MB comes zipped.
const maxResponse = 12 << 20

type Client struct {
	BaseURL   string
	AppID     string
	AppSecret string
	HTTP      *http.Client
}

func NewClient(baseURL, appID, appSecret string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), AppID: appID, AppSecret: appSecret,
		HTTP: &http.Client{Timeout: 25 * time.Second},
	}
}

// APIError is a non-zero "code" from TikTok.
type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("tiktok api code %d: %s", e.Code, e.Message) }

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// do sends a request and returns the raw body. token is sent as Access-Token.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, token string) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	target := c.BaseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, errors.New("tiktok request could not be built")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Access-Token", token)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drops the URL (and its secret) from the message
		}
		return nil, fmt.Errorf("tiktok request failed: %w", err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return nil, errors.New("tiktok response unreadable")
	}
	if res.StatusCode >= 500 {
		return nil, fmt.Errorf("tiktok http %d", res.StatusCode)
	}
	return out, nil
}

// call is do plus envelope handling; it returns the "data" object.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, body any, token string) (json.RawMessage, error) {
	raw, err := c.do(ctx, method, path, query, body, token)
	if err != nil {
		return nil, err
	}
	return unwrap(raw)
}

func unwrap(raw []byte) (json.RawMessage, error) {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, errors.New("tiktok response is not JSON")
	}
	if env.Code != 0 {
		return nil, &APIError{Code: env.Code, Message: env.Message}
	}
	return env.Data, nil
}

type Token struct {
	AccessToken   string
	Scope         string
	AdvertiserIDs []string
}

// ExchangeCode trades the one-time auth_code for a long-term access token.
func (c *Client) ExchangeCode(ctx context.Context, authCode string) (Token, error) {
	data, err := c.call(ctx, http.MethodPost, "/oauth2/access_token/", nil,
		map[string]string{"app_id": c.AppID, "secret": c.AppSecret, "auth_code": authCode}, "")
	if err != nil {
		return Token{}, err
	}
	var d struct {
		AccessToken   string   `json:"access_token"`
		Scope         any      `json:"scope"`
		AdvertiserIDs []string `json:"advertiser_ids"`
	}
	if err := json.Unmarshal(data, &d); err != nil || d.AccessToken == "" {
		return Token{}, errors.New("tiktok returned no access token")
	}
	scope := ""
	switch s := d.Scope.(type) {
	case string:
		scope = s
	case []any:
		parts := make([]string, 0, len(s))
		for _, p := range s {
			parts = append(parts, fmt.Sprint(p))
		}
		scope = strings.Join(parts, ",")
	}
	return Token{AccessToken: d.AccessToken, Scope: scope, AdvertiserIDs: d.AdvertiserIDs}, nil
}

type Library struct {
	ID           string `json:"library_id"`
	Name         string `json:"library_name"`
	AdvertiserID string `json:"advertiser_id"`
}

func (c *Client) ListLibraries(ctx context.Context, token string) ([]Library, error) {
	data, err := c.call(ctx, http.MethodGet, "/page/library/get/",
		url.Values{"page": {"1"}, "page_size": {"100"}}, nil, token)
	if err != nil {
		return nil, err
	}
	var d struct {
		List []Library `json:"list"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, errors.New("tiktok library list unreadable")
	}
	return d.List, nil
}

// LeadTask creates a download task, or polls it when taskID is given.
func (c *Client) LeadTask(ctx context.Context, token, libraryID, pageID, taskID string) (id, status string, err error) {
	body := map[string]string{"library_id": libraryID, "page_id": pageID}
	if taskID != "" {
		body["task_id"] = taskID
	}
	data, err := c.call(ctx, http.MethodPost, "/page/lead/task/", nil, body, token)
	if err != nil {
		return "", "", err
	}
	var d struct {
		TaskID string `json:"task_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(data, &d); err != nil || d.TaskID == "" {
		return "", "", errors.New("tiktok task response unreadable")
	}
	return d.TaskID, d.Status, nil
}

// DownloadLeads returns the CSV (or zip) bytes of a finished task. A JSON error
// body is turned into an error.
func (c *Client) DownloadLeads(ctx context.Context, token, libraryID, taskID string) ([]byte, error) {
	raw, err := c.do(ctx, http.MethodGet, "/page/lead/task/download/",
		url.Values{"library_id": {libraryID}, "task_id": {taskID}}, nil, token)
	if err != nil {
		return nil, err
	}
	if t := bytes.TrimSpace(raw); len(t) > 0 && t[0] == '{' {
		if _, err := unwrap(t); err != nil {
			return nil, err
		}
	}
	return raw, nil
}

// MockLead creates the form's test lead (TikTok allows one per form) or, with
// remove, deletes it. Deleting needs the lead's id, which is looked up first.
func (c *Client) MockLead(ctx context.Context, token, libraryID, pageID string, remove bool) error {
	if !remove {
		_, err := c.call(ctx, http.MethodPost, "/page/lead/mock/create/", nil,
			map[string]string{"lead_source": "INSTANT_FORM", "library_id": libraryID, "page_id": pageID}, token)
		return err
	}

	data, err := c.call(ctx, http.MethodGet, "/page/lead/mock/get/", url.Values{
		"lead_source": {"INSTANT_FORM"}, "library_id": {libraryID}, "page_id": {pageID},
	}, nil, token)
	if err != nil {
		return err
	}
	var got struct {
		MetaData struct {
			LeadID json.RawMessage `json:"lead_id"`
		} `json:"meta_data"`
	}
	leadID := ""
	if json.Unmarshal(data, &got) == nil {
		leadID = strings.Trim(strings.TrimSpace(string(got.MetaData.LeadID)), `"`)
	}
	if leadID == "" || leadID == "null" {
		return errors.New("tiktok has no test lead for this form")
	}
	_, err = c.call(ctx, http.MethodPost, "/page/lead/mock/delete/", nil,
		map[string]string{"library_id": libraryID, "lead_id": leadID}, token)
	return err
}

type Subscription struct {
	ID          string `json:"subscription_id"`
	Entity      string `json:"subscribe_entity"`
	CallbackURL string `json:"callback_url"`
}

func (c *Client) Subscribe(ctx context.Context, token, libraryID, callbackURL string) (string, error) {
	data, err := c.call(ctx, http.MethodPost, "/subscription/subscribe/", nil, map[string]any{
		"app_id": c.AppID, "secret": c.AppSecret, "subscribe_entity": "LEAD", "callback_url": callbackURL,
		"subscription_detail": map[string]string{
			"access_token": token, "lead_source": "INSTANT_FORM", "library_id": libraryID,
		},
	}, "")
	if err != nil {
		return "", err
	}
	var d struct {
		ID string `json:"subscription_id"`
	}
	if err := json.Unmarshal(data, &d); err != nil || d.ID == "" {
		return "", errors.New("tiktok returned no subscription id")
	}
	return d.ID, nil
}

func (c *Client) Subscriptions(ctx context.Context) ([]Subscription, error) {
	data, err := c.call(ctx, http.MethodGet, "/subscription/get/", url.Values{
		"app_id": {c.AppID}, "secret": {c.AppSecret}, "subscribe_entity": {"LEAD"},
		"page": {"1"}, "page_size": {"100"},
	}, nil, "")
	if err != nil {
		return nil, err
	}
	var d struct {
		Subscriptions []Subscription `json:"subscriptions"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, errors.New("tiktok subscription list unreadable")
	}
	return d.Subscriptions, nil
}

func (c *Client) Unsubscribe(ctx context.Context, subscriptionID string) error {
	_, err := c.call(ctx, http.MethodPost, "/subscription/unsubscribe/", nil, map[string]string{
		"app_id": c.AppID, "secret": c.AppSecret, "subscription_id": subscriptionID,
	}, "")
	return err
}
