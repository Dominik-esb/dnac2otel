package client

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Dominik-esb/dnac2otel/internal/config"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func newMock(t *testing.T, opts mock.Options) (*mock.Server, *httptest.Server) {
	t.Helper()
	opts.Username, opts.Password = "tester", "s3cret-test"
	m := mock.New(opts)
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return m, srv
}

func newClient(t *testing.T, base string, mod func(*Config)) *Client {
	t.Helper()
	cfg := Config{BaseURL: base, Username: "tester", Password: "s3cret-test", RateLimit: 1000, Burst: 100,
		ThrottleBackoff: 10 * time.Millisecond, RetryBackoff: time.Millisecond, MaxRetries: 3}
	if mod != nil {
		mod(&cfg)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCheckReadOnly(t *testing.T) {
	cases := []struct {
		method, path string
		ok           bool
	}{
		{http.MethodGet, "/dna/intent/api/v1/network-health", true},
		{http.MethodGet, "/anything", true},
		{http.MethodPost, AuthPath, true},
		{http.MethodPost, "/dna/data/api/v1/clients/query", false},
		{http.MethodPost, AuthPath + "/", false},
		{http.MethodPut, "/dna/intent/api/v1/network-device", false},
		{http.MethodDelete, "/dna/intent/api/v1/network-device/1", false},
		{http.MethodPatch, "/x", false},
		{http.MethodHead, "/x", false},
		{http.MethodOptions, "/x", false},
		{http.MethodPut, AuthPath, false},
	}
	for _, c := range cases {
		err := checkReadOnly(c.method, c.path)
		if (err == nil) != c.ok {
			t.Errorf("%s %s: got err=%v, want ok=%v", c.method, c.path, err, c.ok)
		}
		if err != nil && !errors.Is(err, ErrNotReadOnly) {
			t.Errorf("%s %s: error is not ErrNotReadOnly: %v", c.method, c.path, err)
		}
	}
}

// TestTransportRefusesWrites sends write requests through the client's own
// http.Client and checks that nothing reaches the server.
func TestTransportRefusesWrites(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	c := newClient(t, srv.URL, nil)
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		req, _ := http.NewRequest(m, srv.URL+"/dna/intent/api/v1/network-device", strings.NewReader("{}"))
		_, err := c.http.Do(req)
		if err == nil || !errors.Is(err, ErrNotReadOnly) {
			t.Errorf("%s: expected ErrNotReadOnly, got %v", m, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("server received %d write requests", hits.Load())
	}
	if ErrorType(errors.Join(ErrNotReadOnly)) != "read_only_violation" {
		t.Error("ErrorType should classify read-only violations")
	}
}

func TestOnlyGetAndTokenPostOnTheWire(t *testing.T) {
	m, srv := newMock(t, mock.Options{Clients: 50})
	c := newClient(t, srv.URL, nil)
	ctx := context.Background()
	var out map[string]any
	for _, p := range []string{"/dna/intent/api/v1/network-health", "/dna/data/api/v1/networkDevices", "/dna/intent/api/v1/site/count"} {
		if err := c.Get(ctx, p, nil, &out); err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
	}
	meth := m.Methods()
	if meth[http.MethodPost] != 1 {
		t.Errorf("expected exactly 1 POST (token), got %d", meth[http.MethodPost])
	}
	for k := range meth {
		if k != http.MethodGet && k != http.MethodPost {
			t.Errorf("unexpected method on the wire: %s", k)
		}
	}
	if m.Requests(AuthPath) != 1 {
		t.Errorf("expected one token request, got %d", m.Requests(AuthPath))
	}
}

func TestTokenRefreshOn401(t *testing.T) {
	m, srv := newMock(t, mock.Options{Clients: 10})
	var refreshes atomic.Int32
	obs := &recObserver{onToken: func(bool) { refreshes.Add(1) }}
	c := newClient(t, srv.URL, func(cfg *Config) { cfg.Observer = obs })
	ctx := context.Background()
	if err := c.Get(ctx, "/dna/intent/api/v1/site/count", nil, nil); err != nil {
		t.Fatal(err)
	}
	m.ExpireTokens()
	if err := c.Get(ctx, "/dna/intent/api/v1/site/count", nil, nil); err != nil {
		t.Fatalf("expected transparent refresh, got %v", err)
	}
	if refreshes.Load() != 2 || m.Requests(AuthPath) != 2 {
		t.Fatalf("expected 2 token requests, got %d/%d", refreshes.Load(), m.Requests(AuthPath))
	}
}

func TestTokenRefreshBeforeExpiry(t *testing.T) {
	m, srv := newMock(t, mock.Options{Clients: 10})
	// TTL below the 5 minute safety margin: every request needs a new token.
	c := newClient(t, srv.URL, func(cfg *Config) { cfg.TokenTTL = time.Minute })
	for range 3 {
		if err := c.Get(context.Background(), "/dna/intent/api/v1/site/count", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if m.Requests(AuthPath) != 3 {
		t.Fatalf("expected proactive refresh per request, got %d token requests", m.Requests(AuthPath))
	}
}

func TestBadCredentials(t *testing.T) {
	_, srv := newMock(t, mock.Options{Clients: 10})
	var logs bytes.Buffer
	c := newClient(t, srv.URL, func(cfg *Config) {
		cfg.Password = "wrong-password-value"
		cfg.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	err := c.Get(context.Background(), "/dna/intent/api/v1/site/count", nil, nil)
	if err == nil || ErrorType(err) != "auth" {
		t.Fatalf("expected auth error, got %v (%s)", err, ErrorType(err))
	}
	if strings.Contains(err.Error(), "wrong-password-value") || strings.Contains(logs.String(), "wrong-password-value") {
		t.Fatal("password leaked into error or logs")
	}
}

func TestSecretsNeverLogged(t *testing.T) {
	_, srv := newMock(t, mock.Options{Clients: 10})
	var logs bytes.Buffer
	var tokSeen string
	c := newClient(t, srv.URL, func(cfg *Config) {
		cfg.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	if err := c.Get(context.Background(), "/dna/intent/api/v1/site/count", nil, nil); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	tokSeen = c.token
	c.mu.Unlock()
	if tokSeen == "" {
		t.Fatal("no token obtained")
	}
	if strings.Contains(logs.String(), tokSeen) || strings.Contains(logs.String(), "s3cret-test") {
		t.Fatal("token or password found in logs")
	}
}

func TestThrottleRetryAfter(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == AuthPath {
			_, _ = w.Write([]byte(`{"Token":"t"}`))
			return
		}
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"response":1}`))
	}))
	defer srv.Close()
	var throttled atomic.Int32
	c := newClient(t, srv.URL, func(cfg *Config) { cfg.Observer = &recObserver{onThrottle: func() { throttled.Add(1) }} })
	start := time.Now()
	var out IntResponse
	if err := c.Get(context.Background(), "/x", nil, &out); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 900*time.Millisecond {
		t.Fatalf("Retry-After not honoured, retried after %v", d)
	}
	if out.Response != 1 || throttled.Load() != 1 {
		t.Fatalf("unexpected result %d, throttled %d", out.Response, throttled.Load())
	}
}

func TestThrottleDefaultBackoffAndGiveUp(t *testing.T) {
	_, srv := newMock(t, mock.Options{Clients: 10, ThrottleEvery: 1})
	c := newClient(t, srv.URL, func(cfg *Config) { cfg.MaxRetries = 2; cfg.ThrottleBackoff = 20 * time.Millisecond })
	start := time.Now()
	err := c.Get(context.Background(), "/dna/intent/api/v1/site/count", nil, nil)
	if !IsStatus(err, 429) || ErrorType(err) != "rate_limited" {
		t.Fatalf("expected 429 after retries, got %v", err)
	}
	if d := time.Since(start); d < 40*time.Millisecond {
		t.Fatalf("expected two backoffs of 20ms, took %v", d)
	}
}

// Regression test for issue #1: an explicit --client.max-retries=0 must
// disable retries. Omitted gives the default of 3 retries (4 attempts).
func TestMaxRetriesFromConfig(t *testing.T) {
	var gets atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == AuthPath {
			_, _ = w.Write([]byte(`{"Token":"test-token"}`))
			return
		}
		gets.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	env := map[string]string{"DNAC2OTEL_DNAC_URL": srv.URL, "DNAC2OTEL_DNAC_USERNAME": "tester", "DNAC2OTEL_PASSWORD": "s3cret-test"}
	for _, tc := range []struct {
		args     []string
		attempts int64
	}{{nil, 4}, {[]string{"--client.max-retries=0"}, 1}, {[]string{"--client.max-retries=1"}, 2}} {
		cfg, err := config.Parse(tc.args, func(k string) string { return env[k] })
		if err != nil {
			t.Fatal(err)
		}
		c, err := New(Config{BaseURL: cfg.DNACURL, Username: cfg.Username, Password: cfg.Password,
			RateLimit: 1000, Burst: 100, RetryBackoff: time.Millisecond, MaxRetries: cfg.MaxRetries})
		if err != nil {
			t.Fatal(err)
		}
		gets.Store(0)
		if err := c.Get(context.Background(), "/dna/intent/api/v1/site/count", nil, nil); !IsStatus(err, 503) {
			t.Fatalf("%v: expected HTTP 503, got %v", tc.args, err)
		}
		if got := gets.Load(); got != tc.attempts {
			t.Errorf("%v: %d GETs, want %d", tc.args, got, tc.attempts)
		}
	}
	if _, err := config.Parse([]string{"--client.max-retries=-1"}, func(k string) string { return env[k] }); err == nil {
		t.Error("negative --client.max-retries accepted by the config")
	}
	if _, err := New(Config{BaseURL: srv.URL, MaxRetries: -1}); err == nil {
		t.Error("negative MaxRetries accepted by the client")
	}
}

func TestRetryAfterParsing(t *testing.T) {
	def := 20 * time.Second
	if retryAfter("", def) != def || retryAfter("junk", def) != def {
		t.Error("default not used")
	}
	if retryAfter("7", def) != 7*time.Second {
		t.Error("seconds not parsed")
	}
	future := time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat)
	if d := retryAfter(future, def); d <= 0 || d > 4*time.Second {
		t.Errorf("http date parsed to %v", d)
	}
}

func TestAPIErrorParsing(t *testing.T) {
	_, srv := newMock(t, mock.Options{Clients: 10})
	c := newClient(t, srv.URL, nil)
	err := c.Get(context.Background(), "/dna/data/api/v1/clients/count", url.Values{"band": {"5"}}, nil)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 400 || ae.Code != "400" || !strings.Contains(ae.Message, "band") {
		t.Fatalf("unexpected error %#v", err)
	}
	err = c.Get(context.Background(), "/dna/intent/api/v1/dna-maps-service/floors", nil, nil)
	if !IsStatus(err, 404) || ErrorType(err) != "not_found" {
		t.Fatalf("expected 404, got %v", err)
	}
}

func TestNoRedirects(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth-Token") != "" {
			leaked.Store(true)
		}
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == AuthPath {
			_, _ = w.Write([]byte(`{"Token":"t"}`))
			return
		}
		http.Redirect(w, r, other.URL+"/steal", http.StatusFound)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL, nil)
	err := c.Get(context.Background(), "/x", nil, nil)
	if !IsStatus(err, http.StatusFound) {
		t.Fatalf("expected the redirect to be returned as error, got %v", err)
	}
	if leaked.Load() {
		t.Fatal("token was sent to the redirect target")
	}
}

func TestPagingOneBasedConcurrent(t *testing.T) {
	m, srv := newMock(t, mock.Options{Clients: 1234})
	c := newClient(t, srv.URL, nil)
	type row struct {
		ID string `json:"id"`
	}
	res, err := GetAllPages[row](context.Background(), c, "/dna/data/api/v1/clients", nil, PageOptions{PageSize: 500, Concurrency: 3})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1234 || len(res.Items) != 1234 || res.Pages != 3 || res.Truncated {
		t.Fatalf("got total=%d items=%d pages=%d truncated=%v", res.Total, len(res.Items), res.Pages, res.Truncated)
	}
	seen := map[string]bool{}
	for _, r := range res.Items {
		if seen[r.ID] {
			t.Fatalf("duplicate row %s: offsets overlap", r.ID)
		}
		seen[r.ID] = true
	}
	if got := m.Requests("/dna/data/api/v1/clients"); got != 3 {
		t.Fatalf("expected 3 page requests, got %d", got)
	}
}

func TestPagingMaxPages(t *testing.T) {
	_, srv := newMock(t, mock.Options{Clients: 1234})
	c := newClient(t, srv.URL, nil)
	res, err := GetAllPages[map[string]any](context.Background(), c, "/dna/data/api/v1/clients", nil, PageOptions{PageSize: 100, MaxPages: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Truncated || len(res.Items) != 200 || res.Total != 1234 {
		t.Fatalf("got truncated=%v items=%d total=%d", res.Truncated, len(res.Items), res.Total)
	}
}

func TestPagingWithoutCount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == AuthPath {
			_, _ = w.Write([]byte(`{"Token":"t"}`))
			return
		}
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		switch off {
		case 1:
			_, _ = w.Write([]byte(`{"response":[{"id":"a"},{"id":"b"}]}`))
		case 3:
			_, _ = w.Write([]byte(`{"response":[{"id":"c"}]}`))
		default:
			t.Errorf("unexpected offset %d", off)
		}
	}))
	defer srv.Close()
	c := newClient(t, srv.URL, nil)
	res, err := GetAllPages[map[string]any](context.Background(), c, "/x", nil, PageOptions{PageSize: 2})
	if err != nil || len(res.Items) != 3 {
		t.Fatalf("got %d items, err %v", len(res.Items), err)
	}
}

func TestPageLimitRespected(t *testing.T) {
	_, srv := newMock(t, mock.Options{Clients: 10})
	c := newClient(t, srv.URL, nil)
	_, err := GetAllPages[map[string]any](context.Background(), c, "/dna/data/api/v1/clients", nil, PageOptions{PageSize: 501})
	if !IsStatus(err, 400) {
		t.Fatalf("mock should reject limit 501 like Catalyst Center, got %v", err)
	}
}

func TestRateLimiter(t *testing.T) {
	_, srv := newMock(t, mock.Options{Clients: 10})
	var waits atomic.Int32
	c := newClient(t, srv.URL, func(cfg *Config) {
		cfg.RateLimit, cfg.Burst = 20, 1
		cfg.Observer = &recObserver{onWait: func() { waits.Add(1) }}
	})
	start := time.Now()
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.Get(context.Background(), "/dna/intent/api/v1/site/count", nil, nil)
		}()
	}
	wg.Wait()
	// 1 token request + 5 GETs at 20/s with burst 1 take at least ~250ms.
	if d := time.Since(start); d < 200*time.Millisecond {
		t.Fatalf("rate limit not applied: %v", d)
	}
	if waits.Load() == 0 {
		t.Fatal("rate limit waits not reported")
	}
}

type recObserver struct {
	onToken    func(bool)
	onThrottle func()
	onWait     func()
}

func (r *recObserver) Request(string, int, time.Duration) {}
func (r *recObserver) RateLimitWait(time.Duration) {
	if r.onWait != nil {
		r.onWait()
	}
}
func (r *recObserver) Throttled(string) {
	if r.onThrottle != nil {
		r.onThrottle()
	}
}
func (r *recObserver) TokenRefresh(ok bool) {
	if r.onToken != nil {
		r.onToken(ok)
	}
}
