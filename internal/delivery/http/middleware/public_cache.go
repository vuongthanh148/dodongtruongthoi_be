package middleware

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// PublicCache keeps recent answers to a short list of public read endpoints in
// memory, so a visitor does not wait for the sleeping database (Neon needs about
// 4 s to wake after 5 idle minutes).
//
// Correctness rules, in order of importance:
//   - Only GET on an explicit allow-list of path shapes is ever cached. Orders,
//     wishlists, health, admin, webhooks and oauth pass through untouched.
//   - Only status 200 is stored. Errors and 404 never are.
//   - Prices change by the clock (campaigns start and end), so an entry that
//     depends on campaigns expires at the next campaign start or end.
//   - Any write under /api/v1/admin/ empties the whole cache, before and after
//     the handler runs, and a load that began before a purge is never stored.
//
// It is off unless the caller builds it (PUBLIC_CACHE=on).
type PublicCache struct {
	cfg PublicCacheConfig

	mu      sync.Mutex
	gen     uint64
	entries map[string]*list.Element // key -> element holding *cacheEntry
	order   *list.List               // front = newest, back = oldest
	bytes   int
	flights map[string]*flight
	retryAt map[string]time.Time // earliest next background renewal per key

	router http.Handler
}

// PublicCacheConfig tunes the cache. Zero values take the defaults noted.
type PublicCacheConfig struct {
	// Boundaries returns every campaign start and end time. Required: without
	// it entries that depend on campaigns are not stored.
	Boundaries func(ctx context.Context) ([]time.Time, error)
	// Now is the clock. Default time.Now.
	Now func() time.Time

	MaxEntries   int           // default 300
	MaxBodyBytes int           // default 2 MB
	MaxTotal     int           // total body bytes held, default 64 MB
	FreshFor     time.Duration // default 60 s
	MaxStale     time.Duration // default 12 h
	LoadTimeout  time.Duration // default 30 s
	RenewTimeout time.Duration // default 20 s
	RetryEvery   time.Duration // default 10 s
}

type cacheEntry struct {
	key         string
	status      int
	contentType string
	body        []byte
	storedAt    time.Time
	hardExpiry  time.Time // zero = none
}

// result is one finished load, shared with every request that waited for it.
type result struct {
	status      int
	contentType string
	body        []byte
}

type flight struct {
	done chan struct{}
	res  result
}

type bypassKey struct{}

// IsCacheLoad reports whether the request is the cache's own internal load,
// which must skip the cache and the request logger.
func IsCacheLoad(ctx context.Context) bool {
	v, _ := ctx.Value(bypassKey{}).(bool)
	return v
}

func NewPublicCache(cfg PublicCacheConfig) *PublicCache {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.MaxEntries <= 0 {
		cfg.MaxEntries = 300
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 2 << 20
	}
	if cfg.MaxTotal <= 0 {
		cfg.MaxTotal = 64 << 20
	}
	if cfg.FreshFor <= 0 {
		cfg.FreshFor = 60 * time.Second
	}
	if cfg.MaxStale <= 0 {
		cfg.MaxStale = 12 * time.Hour
	}
	if cfg.LoadTimeout <= 0 {
		cfg.LoadTimeout = 30 * time.Second
	}
	if cfg.RenewTimeout <= 0 {
		cfg.RenewTimeout = 20 * time.Second
	}
	if cfg.RetryEvery <= 0 {
		cfg.RetryEvery = 10 * time.Second
	}
	return &PublicCache{
		cfg:     cfg,
		entries: map[string]*list.Element{},
		order:   list.New(),
		flights: map[string]*flight{},
		retryAt: map[string]time.Time{},
	}
}

// SetRouter gives the cache the full router. Loads run through it with a fresh
// context, never through the live request (chi pools request contexts).
func (c *PublicCache) SetRouter(h http.Handler) { c.router = h }

// ---- Request classification ------------------------------------------------

type route struct {
	timeDependent bool
	queryParams   []string
}

// classify returns the cache rule for an escaped URL path, or false when the
// path is not on the allow-list.
func classify(escapedPath string) (route, bool) {
	rest, ok := strings.CutPrefix(escapedPath, "/api/v1/")
	if !ok {
		return route{}, false
	}
	segs := strings.Split(rest, "/")
	switch segs[0] {
	case "banners", "customer-photos", "contacts", "settings":
		return route{}, len(segs) == 1
	case "campaigns":
		return route{timeDependent: true}, len(segs) == 1
	case "categories":
		if len(segs) == 1 || (len(segs) == 2 && segs[1] != "") {
			return route{timeDependent: true}, true
		}
	case "products":
		switch {
		case len(segs) == 1:
			return route{timeDependent: true, queryParams: []string{"category", "sort", "limit", "offset"}}, true
		case len(segs) == 2 && segs[1] != "":
			return route{timeDependent: true}, true
		case len(segs) == 3 && segs[1] != "" && segs[2] == "reviews":
			return route{timeDependent: true}, true
		}
	}
	return route{}, false
}

// cacheKey builds path + only the query parameters the handler reads, in fixed
// order. ok is false when a value is too long to be a real parameter.
func cacheKey(escapedPath string, rt route, q url.Values) (key, query string, ok bool) {
	if len(rt.queryParams) > 0 {
		clean := url.Values{}
		for _, name := range rt.queryParams {
			v := q.Get(name) // the handler reads the first value only
			if v == "" {
				continue
			}
			if len(v) > 100 {
				return "", "", false
			}
			clean.Set(name, v)
		}
		query = clean.Encode() // sorted by name
	}
	key = escapedPath
	if query != "" {
		key += "?" + query
	}
	return key, query, true
}

func isAdminWrite(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	p := r.URL.Path
	if !strings.HasPrefix(p, "/api/v1/admin/") {
		return false
	}
	return p != "/api/v1/admin/login" && p != "/api/v1/admin/refresh"
}

// ---- Middleware ------------------------------------------------------------

func (c *PublicCache) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsCacheLoad(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}

		if isAdminWrite(r) {
			c.purge()
			defer c.purge() // also when the handler panics or fails
			next.ServeHTTP(w, r)
			return
		}

		if r.Method != http.MethodGet || c.router == nil {
			next.ServeHTTP(w, r)
			return
		}
		escaped := r.URL.EscapedPath()
		rt, ok := classify(escaped)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		key, query, ok := cacheKey(escaped, rt, r.URL.Query())
		if !ok {
			next.ServeHTTP(w, r)
			return
		}

		now := c.cfg.Now()
		c.mu.Lock()
		if el, found := c.entries[key]; found {
			e := el.Value.(*cacheEntry)
			if c.usable(e, now) {
				age := now.Sub(e.storedAt)
				state := "hit"
				if age >= c.cfg.FreshFor {
					state = "stale"
					c.maybeRenewLocked(key, escaped, query, rt, now)
				}
				res := result{status: e.status, contentType: e.contentType, body: e.body}
				c.mu.Unlock()
				writeResult(w, res, state)
				return
			}
			c.removeLocked(el)
		}
		f := c.flightLocked(key, escaped, query, rt, false)
		c.mu.Unlock()

		select {
		case <-f.done:
			writeResult(w, f.res, "miss")
		case <-r.Context().Done():
			// The client is gone; the load carries on for whoever else waits.
		}
	})
}

// usable reports whether an entry may still be served at all.
func (c *PublicCache) usable(e *cacheEntry, now time.Time) bool {
	if now.Sub(e.storedAt) > c.cfg.MaxStale {
		return false
	}
	if !e.hardExpiry.IsZero() && !now.Before(e.hardExpiry) {
		return false
	}
	return true
}

func writeResult(w http.ResponseWriter, res result, state string) {
	if res.contentType != "" {
		w.Header().Set("Content-Type", res.contentType)
	}
	w.Header().Set("X-Cache", state)
	w.WriteHeader(res.status)
	_, _ = w.Write(res.body)
}

// ---- Loading ---------------------------------------------------------------

// maybeRenewLocked starts a background renewal unless one is running or one
// failed less than RetryEvery ago. c.mu must be held.
func (c *PublicCache) maybeRenewLocked(key, escaped, query string, rt route, now time.Time) {
	if _, running := c.flights[key]; running {
		return
	}
	if at, ok := c.retryAt[key]; ok && now.Before(at) {
		return
	}
	c.flightLocked(key, escaped, query, rt, true)
}

// flightLocked returns the running load for key, or starts one. c.mu must be held.
func (c *PublicCache) flightLocked(key, escaped, query string, rt route, renewal bool) *flight {
	if f, ok := c.flights[key]; ok {
		return f
	}
	f := &flight{done: make(chan struct{})}
	c.flights[key] = f
	gen := c.gen
	go c.run(key, escaped, query, rt, renewal, f, gen)
	return f
}

func (c *PublicCache) run(key, escaped, query string, rt route, renewal bool, f *flight, gen uint64) {
	storable := false
	defer func() {
		if p := recover(); p != nil {
			log.Printf("public cache: load of %s panicked: %v", key, p)
			f.res = result{status: http.StatusInternalServerError, contentType: "application/json",
				body: []byte(`{"success":false,"message":"internal error"}` + "\n")}
			storable = false
		}
		c.mu.Lock()
		if cur, ok := c.flights[key]; ok && cur == f {
			delete(c.flights, key)
		}
		if renewal && !storable {
			c.retryAt[key] = c.cfg.Now().Add(c.cfg.RetryEvery)
		}
		c.mu.Unlock()
		close(f.done)
	}()

	timeout := c.cfg.LoadTimeout
	if renewal {
		timeout = c.cfg.RenewTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Time before anything is read: boundaries at or after it are still ahead.
	startedAt := c.cfg.Now()
	var expiry time.Time
	boundariesOK := true
	if rt.timeDependent {
		boundariesOK = false
		if c.cfg.Boundaries != nil {
			if bounds, err := c.cfg.Boundaries(ctx); err == nil {
				boundariesOK = true
				for _, t := range bounds {
					if t.Before(startedAt) {
						continue
					}
					if expiry.IsZero() || t.Before(expiry) {
						expiry = t
					}
				}
			} else {
				log.Printf("public cache: campaign times unavailable, not caching %s: %v", key, err)
			}
		}
	}

	target := "http://cache.internal" + escaped
	if query != "" {
		target += "?" + query
	}
	req, err := http.NewRequestWithContext(context.WithValue(ctx, bypassKey{}, true), http.MethodGet, target, nil)
	if err != nil {
		f.res = result{status: http.StatusInternalServerError, contentType: "application/json",
			body: []byte(`{"success":false,"message":"internal error"}` + "\n")}
		return
	}
	req.Header.Set("Accept", "application/json")
	rec := newRecorder()
	c.router.ServeHTTP(rec, req)
	f.res = result{status: rec.status(), contentType: rec.Header().Get("Content-Type"), body: rec.body.Bytes()}

	if f.res.status != http.StatusOK || !boundariesOK || len(f.res.body) > c.cfg.MaxBodyBytes {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen { // a purge happened while this load ran
		return
	}
	c.storeLocked(&cacheEntry{
		key: key, status: f.res.status, contentType: f.res.contentType, body: f.res.body,
		storedAt: startedAt, hardExpiry: expiry,
	})
	delete(c.retryAt, key)
	storable = true
}

// ---- Store -----------------------------------------------------------------

func (c *PublicCache) storeLocked(e *cacheEntry) {
	if old, ok := c.entries[e.key]; ok {
		c.removeLocked(old)
	}
	c.entries[e.key] = c.order.PushFront(e)
	c.bytes += len(e.body)
	for c.order.Len() > c.cfg.MaxEntries || c.bytes > c.cfg.MaxTotal {
		oldest := c.order.Back()
		if oldest == nil || oldest.Value.(*cacheEntry) == e {
			break
		}
		c.removeLocked(oldest)
	}
}

func (c *PublicCache) removeLocked(el *list.Element) {
	e := el.Value.(*cacheEntry)
	c.order.Remove(el)
	delete(c.entries, e.key)
	delete(c.retryAt, e.key)
	c.bytes -= len(e.body)
}

// purge empties the cache and forgets running loads, so no request that comes
// after it can join an older load, and no older load can store its result.
func (c *PublicCache) purge() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	c.entries = map[string]*list.Element{}
	c.order.Init()
	c.bytes = 0
	c.flights = map[string]*flight{}
	c.retryAt = map[string]time.Time{}
}

// Len is the number of stored entries (for tests and logs).
func (c *PublicCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// ---- Warm-up ---------------------------------------------------------------

// Warm loads the main public reads once, so the first visitor after a start
// does not wait for the database. Failures are only logged.
func (c *PublicCache) Warm(ctx context.Context) {
	if c.router == nil {
		return
	}
	get := func(path string) []byte {
		if ctx.Err() != nil {
			return nil
		}
		reqCtx, cancel := context.WithTimeout(ctx, c.cfg.LoadTimeout+5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "http://cache.internal"+path, nil)
		if err != nil {
			return nil
		}
		rec := newRecorder()
		c.router.ServeHTTP(rec, req)
		if rec.status() != http.StatusOK {
			log.Printf("public cache: warm-up of %s answered %d", path, rec.status())
			return nil
		}
		return rec.body.Bytes()
	}

	get("/api/v1/products")
	list := get("/api/v1/products?limit=100")
	for _, p := range []string{"/api/v1/categories", "/api/v1/banners", "/api/v1/campaigns",
		"/api/v1/customer-photos", "/api/v1/contacts", "/api/v1/settings"} {
		get(p)
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if list != nil && json.Unmarshal(list, &parsed) == nil {
		for _, p := range parsed.Data {
			if p.ID != "" {
				get("/api/v1/products/" + url.PathEscape(p.ID))
			}
		}
	}
	log.Printf("public cache: warm-up done, %d entries", c.Len())
}

// ---- Response recorder -----------------------------------------------------

type recorder struct {
	h    http.Header
	code int
	body bytes.Buffer
}

func newRecorder() *recorder { return &recorder{h: http.Header{}} }

func (r *recorder) Header() http.Header { return r.h }
func (r *recorder) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
}
func (r *recorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = http.StatusOK
	}
	return r.body.Write(b)
}
func (r *recorder) status() int {
	if r.code == 0 {
		return http.StatusOK
	}
	return r.code
}
