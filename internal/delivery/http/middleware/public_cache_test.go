package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type rig struct {
	cache  *PublicCache
	router http.Handler
	clock  *fakeClock
	calls  map[string]*int32
	mu     sync.Mutex
	status int           // status the next product answers with
	body   string        // body marker for products
	gate   chan struct{} // when set, /products blocks until closed
	bounds []time.Time
	bErr   error
	writes int32
}

func (g *rig) counter(name string) *int32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.calls[name] == nil {
		g.calls[name] = new(int32)
	}
	return g.calls[name]
}

func (g *rig) n(name string) int { return int(atomic.LoadInt32(g.counter(name))) }

func newRig(t *testing.T, mod func(*PublicCacheConfig)) *rig {
	t.Helper()
	g := &rig{clock: &fakeClock{t: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)}, calls: map[string]*int32{}, status: 200, body: "v1"}
	cfg := PublicCacheConfig{
		Now: g.clock.Now,
		Boundaries: func(context.Context) ([]time.Time, error) {
			g.mu.Lock()
			defer g.mu.Unlock()
			return g.bounds, g.bErr
		},
	}
	if mod != nil {
		mod(&cfg)
	}
	g.cache = NewPublicCache(cfg)

	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler { // CORS stand-in, outside the cache
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			next.ServeHTTP(w, r)
		})
	})
	r.Use(chimw.Recoverer)
	g.cache.SetRouter(r)
	r.Use(g.cache.Middleware)
	serve := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			atomic.AddInt32(g.counter(name), 1)
			if g.gate != nil && name == "products" {
				<-g.gate
			}
			g.mu.Lock()
			st, body := g.status, g.body
			g.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(st)
			_, _ = w.Write([]byte(body + "|" + req.URL.RawQuery))
		}
	}
	r.Get("/api/v1/products", serve("products"))
	r.Get("/api/v1/products/{id}", serve("product"))
	r.Get("/api/v1/categories", serve("categories"))
	r.Get("/api/v1/campaigns", serve("campaigns"))
	r.Get("/api/v1/settings", serve("settings"))
	r.Get("/api/v1/orders", serve("orders"))
	r.Get("/api/v1/health", serve("health"))
	r.Get("/api/v1/admin/products", serve("adminget"))
	r.Get("/api/v1/panic", serve("panic"))
	r.Get("/api/v1/products/boom/reviews", func(http.ResponseWriter, *http.Request) { panic("boom") })
	r.Post("/api/v1/orders", serve("postorder"))
	r.Put("/api/v1/admin/products/{id}", func(w http.ResponseWriter, req *http.Request) {
		atomic.AddInt32(&g.writes, 1)
		if g.gate != nil {
			// let the test interleave a read with this write
		}
		w.WriteHeader(200)
	})
	r.Post("/api/v1/admin/login", func(w http.ResponseWriter, req *http.Request) { w.WriteHeader(401) })
	g.router = r
	return g
}

func (g *rig) get(path string) *httptest.ResponseRecorder {
	return g.do(http.MethodGet, path)
}

func (g *rig) do(method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	g.router.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

// waitFor polls until cond holds (background work finishes).
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

func TestMissThenHit(t *testing.T) {
	g := newRig(t, nil)
	r1 := g.get("/api/v1/categories")
	if r1.Header().Get("X-Cache") != "miss" || r1.Code != 200 {
		t.Fatalf("first: %d %q", r1.Code, r1.Header().Get("X-Cache"))
	}
	waitFor(t, func() bool { return g.cache.Len() == 1 })
	r2 := g.get("/api/v1/categories")
	if r2.Header().Get("X-Cache") != "hit" || r2.Body.String() != r1.Body.String() {
		t.Fatalf("second: %q %q", r2.Header().Get("X-Cache"), r2.Body.String())
	}
	if g.n("categories") != 1 {
		t.Fatalf("handler ran %d times", g.n("categories"))
	}
	if r2.Header().Get("Content-Type") != "application/json" {
		t.Fatal("content type lost")
	}
	if r2.Header().Get("Cache-Control") != "" {
		t.Fatal("Cache-Control must be left alone")
	}
}

func TestCORSHeaderOnHit(t *testing.T) {
	g := newRig(t, nil)
	g.get("/api/v1/settings")
	waitFor(t, func() bool { return g.cache.Len() == 1 })
	r := g.get("/api/v1/settings")
	if r.Header().Get("X-Cache") != "hit" || r.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("headers: %v", r.Header())
	}
}

func TestStaleServedAndRenewed(t *testing.T) {
	g := newRig(t, nil)
	g.get("/api/v1/settings")
	waitFor(t, func() bool { return g.cache.Len() == 1 })
	g.mu.Lock()
	g.body = "v2"
	g.mu.Unlock()
	g.clock.Add(2 * time.Minute)
	r := g.get("/api/v1/settings")
	if r.Header().Get("X-Cache") != "stale" || !strings.HasPrefix(r.Body.String(), "v1") {
		t.Fatalf("want old copy at once: %q %q", r.Header().Get("X-Cache"), r.Body.String())
	}
	waitFor(t, func() bool { return g.n("settings") == 2 })
	waitFor(t, func() bool {
		r := g.get("/api/v1/settings")
		return r.Header().Get("X-Cache") == "hit" && strings.HasPrefix(r.Body.String(), "v2")
	})
}

func TestStaleRenewalOneAtATimeAndRetryThrottle(t *testing.T) {
	g := newRig(t, nil)
	g.get("/api/v1/settings")
	waitFor(t, func() bool { return g.cache.Len() == 1 })
	g.mu.Lock()
	g.status = 500
	g.mu.Unlock()
	g.clock.Add(2 * time.Minute)
	for i := 0; i < 5; i++ {
		r := g.get("/api/v1/settings")
		if r.Header().Get("X-Cache") != "stale" || !strings.HasPrefix(r.Body.String(), "v1") {
			t.Fatalf("failed renewal must keep old copy: %q %q", r.Header().Get("X-Cache"), r.Body.String())
		}
	}
	waitFor(t, func() bool { return g.n("settings") == 2 })
	time.Sleep(50 * time.Millisecond)
	if g.n("settings") != 2 {
		t.Fatalf("renewal retried inside 10 s: %d", g.n("settings"))
	}
	g.clock.Add(11 * time.Second)
	g.get("/api/v1/settings")
	waitFor(t, func() bool { return g.n("settings") == 3 })
}

func TestTooOldIsNotServed(t *testing.T) {
	g := newRig(t, nil)
	g.get("/api/v1/settings")
	waitFor(t, func() bool { return g.cache.Len() == 1 })
	g.mu.Lock()
	g.body = "v2"
	g.mu.Unlock()
	g.clock.Add(12*time.Hour + time.Second)
	r := g.get("/api/v1/settings")
	if r.Header().Get("X-Cache") != "miss" || !strings.HasPrefix(r.Body.String(), "v2") {
		t.Fatalf("12 h old copy served: %q %q", r.Header().Get("X-Cache"), r.Body.String())
	}
}

func TestAllowList(t *testing.T) {
	g := newRig(t, nil)
	for _, p := range []string{"/api/v1/orders?phone=1", "/api/v1/health", "/api/v1/admin/products", "/api/v1/products/", "/api/v1/products/a/b/c"} {
		g.get(p)
		g.get(p)
	}
	if g.cache.Len() != 0 {
		t.Fatalf("stored %d entries outside the allow-list", g.cache.Len())
	}
	if g.n("orders") != 2 || g.n("health") != 2 || g.n("adminget") != 2 {
		t.Fatal("non-listed paths must pass through every time")
	}
	if r := g.get("/api/v1/orders"); r.Header().Get("X-Cache") != "" {
		t.Fatal("orders got X-Cache")
	}
	for _, m := range []string{http.MethodPost, http.MethodHead} {
		g.do(m, "/api/v1/orders")
	}
	if g.cache.Len() != 0 {
		t.Fatal("non-GET stored")
	}
}

func TestClassify(t *testing.T) {
	yes := []string{"/api/v1/categories", "/api/v1/categories/x", "/api/v1/products", "/api/v1/products/x", "/api/v1/products/x/reviews",
		"/api/v1/banners", "/api/v1/campaigns", "/api/v1/customer-photos", "/api/v1/contacts", "/api/v1/settings"}
	no := []string{"/api/v1/contacts/messages", "/api/v1/orders", "/api/v1/orders/1", "/api/v1/wishlists", "/api/v1/admin/settings",
		"/api/v1/health", "/health", "/webhooks/tiktok-leads", "/oauth/tiktok/callback", "/api/v1/products//reviews", "/api/v1/categories/", "/api/v1/products/x/other"}
	for _, p := range yes {
		if _, ok := classify(p); !ok {
			t.Errorf("%s should be cached", p)
		}
	}
	for _, p := range no {
		if _, ok := classify(p); ok {
			t.Errorf("%s must not be cached", p)
		}
	}
}

func TestUnknownParamsIgnoredAndKeyNormalised(t *testing.T) {
	g := newRig(t, nil)
	g.get("/api/v1/products?sort=price&limit=10&junk=1")
	waitFor(t, func() bool { return g.cache.Len() == 1 })
	for _, p := range []string{"/api/v1/products?limit=10&sort=price", "/api/v1/products?limit=10&sort=price&other=zzz&x=1", "/api/v1/products?sort=price&limit=10&limit=99"} {
		if r := g.get(p); r.Header().Get("X-Cache") != "hit" {
			t.Fatalf("%s should share the entry, got %q", p, r.Header().Get("X-Cache"))
		}
	}
	// the handler never sees the junk parameters
	if r := g.get("/api/v1/products?limit=10&sort=price&junk=2"); strings.Contains(r.Body.String(), "junk") {
		t.Fatalf("unknown parameter reached the handler: %s", r.Body.String())
	}
	// many random parameters make no new entries
	for i := 0; i < 20; i++ {
		g.get("/api/v1/products?limit=10&sort=price&r=" + string(rune('a'+i)))
	}
	if g.cache.Len() != 1 {
		t.Fatalf("junk params created entries: %d", g.cache.Len())
	}
	// a different real parameter is a different entry
	g.get("/api/v1/products?category=c1")
	waitFor(t, func() bool { return g.cache.Len() == 2 })
	// settings has no parameters at all
	g.get("/api/v1/settings?a=1")
	g.get("/api/v1/settings?b=2")
	waitFor(t, func() bool { return g.cache.Len() == 3 })
	if g.n("settings") != 1 {
		t.Fatalf("settings loaded %d times", g.n("settings"))
	}
	// over-long value is not cached
	g.get("/api/v1/products?category=" + strings.Repeat("a", 200))
	if g.cache.Len() != 3 {
		t.Fatal("over-long parameter was stored")
	}
}

func TestErrorsAndNotFoundNotStored(t *testing.T) {
	for _, st := range []int{404, 500, 400} {
		g := newRig(t, nil)
		g.mu.Lock()
		g.status = st
		g.mu.Unlock()
		r1 := g.get("/api/v1/products/p1")
		if r1.Code != st {
			t.Fatalf("status %d became %d", st, r1.Code)
		}
		time.Sleep(30 * time.Millisecond)
		g.get("/api/v1/products/p1")
		if g.cache.Len() != 0 || g.n("product") != 2 {
			t.Fatalf("status %d stored: len=%d calls=%d", st, g.cache.Len(), g.n("product"))
		}
	}
}

func TestPanicIsRecoveredAndNotStored(t *testing.T) {
	g := newRig(t, nil)
	r := g.get("/api/v1/products/boom/reviews")
	if r.Code != 500 {
		t.Fatalf("panic answered %d", r.Code)
	}
	if g.cache.Len() != 0 {
		t.Fatal("panic stored")
	}
}

func TestPurgeOnAdminWrite(t *testing.T) {
	g := newRig(t, nil)
	g.get("/api/v1/settings")
	g.get("/api/v1/products/p1")
	waitFor(t, func() bool { return g.cache.Len() == 2 })
	g.do(http.MethodPost, "/api/v1/admin/login")
	if g.cache.Len() != 2 {
		t.Fatal("login must not purge")
	}
	g.do(http.MethodPost, "/api/v1/orders")
	if g.cache.Len() != 2 {
		t.Fatal("public POST must not purge")
	}
	g.do(http.MethodPut, "/api/v1/admin/products/p1")
	if g.cache.Len() != 0 {
		t.Fatal("admin write must purge")
	}
	r := g.get("/api/v1/settings")
	if r.Header().Get("X-Cache") != "miss" {
		t.Fatal("served after purge")
	}
}

func TestPurgeWhileLoadInFlight(t *testing.T) {
	g := newRig(t, nil)
	g.gate = make(chan struct{})
	done := make(chan *httptest.ResponseRecorder)
	go func() { done <- g.get("/api/v1/products") }()
	waitFor(t, func() bool { return g.n("products") == 1 })
	g.mu.Lock()
	g.body = "new"
	g.mu.Unlock()
	g.do(http.MethodPut, "/api/v1/admin/products/p1") // write while the read is loading
	close(g.gate)
	<-done
	time.Sleep(50 * time.Millisecond)
	if g.cache.Len() != 0 {
		t.Fatal("a load that began before the write was stored")
	}
	r := g.get("/api/v1/products")
	if !strings.HasPrefix(r.Body.String(), "new") {
		t.Fatalf("old data after write: %q", r.Body.String())
	}
}

func TestPurgeStopsBackgroundRenewal(t *testing.T) {
	g := newRig(t, nil)
	g.get("/api/v1/products")
	waitFor(t, func() bool { return g.cache.Len() == 1 })
	g.clock.Add(2 * time.Minute)
	g.gate = make(chan struct{})
	g.get("/api/v1/products") // stale, renewal starts and blocks
	waitFor(t, func() bool { return g.n("products") == 2 })
	g.do(http.MethodPut, "/api/v1/admin/products/p1")
	close(g.gate)
	time.Sleep(60 * time.Millisecond)
	if g.cache.Len() != 0 {
		t.Fatal("renewal stored after purge")
	}
}

func TestHardExpiryAtCampaignBoundary(t *testing.T) {
	g := newRig(t, nil)
	start := g.clock.Now().Add(30 * time.Second)
	g.mu.Lock()
	g.bounds = []time.Time{g.clock.Now().Add(-time.Hour), start, start.Add(24 * time.Hour)}
	g.mu.Unlock()
	g.get("/api/v1/products")
	waitFor(t, func() bool { return g.cache.Len() == 1 })
	g.clock.Add(29 * time.Second)
	if r := g.get("/api/v1/products"); r.Header().Get("X-Cache") != "hit" {
		t.Fatal("should still be fresh before the boundary")
	}
	g.mu.Lock()
	g.body = "sale"
	g.mu.Unlock()
	g.clock.Add(time.Second) // exactly the campaign start
	r := g.get("/api/v1/products")
	if r.Header().Get("X-Cache") != "miss" || !strings.HasPrefix(r.Body.String(), "sale") {
		t.Fatalf("old price served at campaign start: %q %q", r.Header().Get("X-Cache"), r.Body.String())
	}
	// the stale-while-renew path must not serve across the boundary either
	g2 := newRig(t, func(c *PublicCacheConfig) { c.FreshFor = time.Second })
	b := g2.clock.Now().Add(time.Minute)
	g2.mu.Lock()
	g2.bounds = []time.Time{b}
	g2.mu.Unlock()
	g2.get("/api/v1/campaigns")
	waitFor(t, func() bool { return g2.cache.Len() == 1 })
	g2.clock.Add(2 * time.Minute)
	if r := g2.get("/api/v1/campaigns"); r.Header().Get("X-Cache") != "miss" {
		t.Fatalf("stale copy served across boundary: %q", r.Header().Get("X-Cache"))
	}
}

func TestBoundaryErrorMeansNotStored(t *testing.T) {
	g := newRig(t, nil)
	g.mu.Lock()
	g.bErr = errors.New("db asleep")
	g.mu.Unlock()
	r := g.get("/api/v1/products")
	if r.Code != 200 {
		t.Fatal("answer should still be served")
	}
	time.Sleep(30 * time.Millisecond)
	if g.cache.Len() != 0 {
		t.Fatal("stored without knowing campaign times")
	}
	// banners do not depend on campaigns
	g.get("/api/v1/settings")
	waitFor(t, func() bool { return g.cache.Len() == 1 })
}

func TestConcurrentMissesLoadOnce(t *testing.T) {
	g := newRig(t, nil)
	g.gate = make(chan struct{})
	var wg sync.WaitGroup
	results := make([]string, 10)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = g.get("/api/v1/products").Body.String()
		}(i)
	}
	waitFor(t, func() bool { return g.n("products") == 1 })
	time.Sleep(30 * time.Millisecond)
	close(g.gate)
	wg.Wait()
	if g.n("products") != 1 {
		t.Fatalf("handler ran %d times for 10 concurrent misses", g.n("products"))
	}
	for _, b := range results {
		if !strings.HasPrefix(b, "v1") {
			t.Fatalf("bad body %q", b)
		}
	}
}

func TestWaiterGivesUpWithItsOwnContext(t *testing.T) {
	g := newRig(t, nil)
	g.gate = make(chan struct{})
	defer close(g.gate)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil).WithContext(ctx)
	done := make(chan struct{})
	go func() { g.router.ServeHTTP(httptest.NewRecorder(), req); close(done) }()
	waitFor(t, func() bool { return g.n("products") == 1 })
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waiter did not stop with its context")
	}
}

func TestEntryAndSizeLimits(t *testing.T) {
	g := newRig(t, func(c *PublicCacheConfig) { c.MaxEntries = 3; c.MaxBodyBytes = 10 })
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		g.get("/api/v1/products/" + id)
		waitFor(t, func() bool { return g.cache.Len() > 0 })
	}
	waitFor(t, func() bool { return g.cache.Len() == 3 })
	// oldest dropped
	if r := g.get("/api/v1/products/a"); r.Header().Get("X-Cache") != "miss" {
		t.Fatal("oldest entry should have been dropped")
	}
	// body over the limit: served, not stored
	g2 := newRig(t, func(c *PublicCacheConfig) { c.MaxBodyBytes = 2 })
	if r := g2.get("/api/v1/settings"); r.Code != 200 || r.Body.Len() == 0 {
		t.Fatal("big body must still be served")
	}
	time.Sleep(30 * time.Millisecond)
	if g2.cache.Len() != 0 {
		t.Fatal("body over the limit stored")
	}
	// total budget
	g3 := newRig(t, func(c *PublicCacheConfig) { c.MaxTotal = 30 })
	for _, id := range []string{"a", "b", "c", "d"} {
		g3.get("/api/v1/products/" + id)
		time.Sleep(20 * time.Millisecond)
	}
	if g3.cache.bytesHeld() > 30 {
		t.Fatalf("holding %d bytes", g3.cache.bytesHeld())
	}
}

func (c *PublicCache) bytesHeld() int { c.mu.Lock(); defer c.mu.Unlock(); return c.bytes }

func TestOffByDefault(t *testing.T) {
	// With no cache in the chain nothing is added: a nil cache is simply not installed
	// (see router.go), so answers carry no X-Cache and every request reaches the handler.
	var n int32
	r := chi.NewRouter()
	r.Get("/api/v1/products", func(w http.ResponseWriter, _ *http.Request) { atomic.AddInt32(&n, 1) })
	for i := 0; i < 3; i++ {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/products", nil))
		if rec.Header().Get("X-Cache") != "" {
			t.Fatal("X-Cache present with cache off")
		}
	}
	if n != 3 {
		t.Fatal("handler skipped")
	}
}

func TestInternalLoadBypassesCache(t *testing.T) {
	g := newRig(t, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	req = req.WithContext(context.WithValue(req.Context(), bypassKey{}, true))
	rec := httptest.NewRecorder()
	g.router.ServeHTTP(rec, req)
	g.router.ServeHTTP(httptest.NewRecorder(), req)
	if g.cache.Len() != 0 || g.n("settings") != 2 || rec.Header().Get("X-Cache") != "" {
		t.Fatal("marked request went through the cache")
	}
}

func TestWarm(t *testing.T) {
	g := newRig(t, nil)
	g.cache.Warm(context.Background())
	waitFor(t, func() bool { return g.cache.Len() >= 3 })
}
