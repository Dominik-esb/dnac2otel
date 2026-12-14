// Package client is a small, read-only Cisco Catalyst Center API client.
//
// The client can only send GET requests, plus exactly one POST to the token
// endpoint. This is enforced by the HTTP transport (see readOnlyTransport),
// so no code path in this program can change anything on Catalyst Center.
package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// AuthPath is the only path the client may POST to.
const AuthPath = "/dna/system/api/v1/auth/token"

// ErrNotReadOnly is returned for any request that is not a GET (or the token POST).
var ErrNotReadOnly = errors.New("dnac2otel client is read-only: request refused")

// Observer receives client events for self-monitoring. All methods must be
// safe for concurrent use.
type Observer interface {
	// Request is called once per HTTP response (or transport error, code 0).
	Request(endpoint string, code int, d time.Duration)
	// RateLimitWait is called when the local rate limiter delayed a request.
	RateLimitWait(d time.Duration)
	// Throttled is called when Catalyst Center answered 429.
	Throttled(endpoint string)
	// TokenRefresh is called after each token request.
	TokenRefresh(ok bool)
}

type nopObserver struct{}

func (nopObserver) Request(string, int, time.Duration) {}
func (nopObserver) RateLimitWait(time.Duration)        {}
func (nopObserver) Throttled(string)                   {}
func (nopObserver) TokenRefresh(bool)                  {}

// Config configures a Client.
type Config struct {
	BaseURL            string
	Username           string
	Password           string
	InsecureSkipVerify bool
	CAFile             string
	// RateLimit is the global request rate in requests per second (default 1).
	RateLimit float64
	// Burst is the limiter burst (default 3).
	Burst int
	// RequestTimeout bounds a single HTTP request (default 60s).
	RequestTimeout time.Duration
	// MaxRetries for 429, 5xx and transport errors. 0 disables retries;
	// negative values are rejected by New. The command-line default (3)
	// comes from the config package.
	MaxRetries int
	// ThrottleBackoff is used after a 429 without Retry-After (default 20s).
	ThrottleBackoff time.Duration
	// RetryBackoff is the base backoff for 5xx and transport errors (default 2s).
	RetryBackoff time.Duration
	// TokenTTL is how long a token is assumed valid (default 60m). The client
	// refreshes 5 minutes before that, and on any 401.
	TokenTTL  time.Duration
	UserAgent string
	Observer  Observer
	Logger    *slog.Logger
	// Transport overrides the base transport (tests). It is still wrapped
	// by the read-only guard.
	Transport http.RoundTripper
}

// Client is safe for concurrent use.
type Client struct {
	base    *url.URL
	cfg     Config
	http    *http.Client
	limiter *rate.Limiter
	obs     Observer
	log     *slog.Logger

	mu      sync.Mutex
	token   string
	expires time.Time
}

// New creates a client. It does not contact Catalyst Center.
func New(cfg Config) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(cfg.BaseURL, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid Catalyst Center URL %q", cfg.BaseURL)
	}
	if cfg.RateLimit <= 0 {
		cfg.RateLimit = 1
	}
	if cfg.Burst <= 0 {
		cfg.Burst = 3
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 60 * time.Second
	}
	if cfg.MaxRetries < 0 {
		return nil, fmt.Errorf("max retries must not be negative, got %d", cfg.MaxRetries)
	}
	if cfg.ThrottleBackoff <= 0 {
		cfg.ThrottleBackoff = 20 * time.Second
	}
	if cfg.RetryBackoff <= 0 {
		cfg.RetryBackoff = 2 * time.Second
	}
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = 60 * time.Minute
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "dnac2otel"
	}
	if cfg.Observer == nil {
		cfg.Observer = nopObserver{}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	base := cfg.Transport
	if base == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.InsecureSkipVerify} //nolint:gosec // opt-in flag
		if cfg.CAFile != "" {
			pem, err := os.ReadFile(cfg.CAFile)
			if err != nil {
				return nil, fmt.Errorf("read CA file: %w", err)
			}
			pool, _ := x509.SystemCertPool()
			if pool == nil {
				pool = x509.NewCertPool()
			}
			if !pool.AppendCertsFromPEM(pem) {
				return nil, errors.New("CA file contains no PEM certificates")
			}
			tlsCfg.RootCAs = pool
		}
		tr.TLSClientConfig = tlsCfg
		tr.MaxIdleConnsPerHost = 8
		base = tr
	}
	c := &Client{
		base: u,
		cfg:  cfg,
		http: &http.Client{
			Transport: &readOnlyTransport{next: base},
			Timeout:   cfg.RequestTimeout,
			// Never follow redirects: X-Auth-Token is a custom header and
			// would be forwarded to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		limiter: rate.NewLimiter(rate.Limit(cfg.RateLimit), cfg.Burst),
		obs:     cfg.Observer,
		log:     cfg.Logger,
	}
	return c, nil
}

// readOnlyTransport refuses every request except GET and the token POST.
type readOnlyTransport struct{ next http.RoundTripper }

func (t *readOnlyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := checkReadOnly(r.Method, r.URL.Path); err != nil {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, err
	}
	return t.next.RoundTrip(r)
}

func checkReadOnly(method, path string) error {
	switch {
	case method == http.MethodGet:
		return nil
	case method == http.MethodPost && path == AuthPath:
		return nil
	default:
		return fmt.Errorf("%w: %s %s", ErrNotReadOnly, method, path)
	}
}

// APIError is a non-2xx answer from Catalyst Center.
type APIError struct {
	Endpoint string
	Status   int
	Code     string
	Message  string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("GET %s: HTTP %d", e.Endpoint, e.Status)
	if e.Code != "" {
		msg += " code " + e.Code
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	return msg
}

// ErrorType classifies an error into a small, bounded set of values for the
// errors-by-type self metric.
func ErrorType(err error) string {
	var ae *APIError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, ErrNotReadOnly):
		return "read_only_violation"
	case errors.As(err, &ae):
		switch {
		case ae.Status == 401 || ae.Status == 403:
			return "auth"
		case ae.Status == 404:
			return "not_found"
		case ae.Status == 429:
			return "rate_limited"
		case ae.Status >= 500:
			return "http_5xx"
		default:
			return "http_4xx"
		}
	case errors.Is(err, errDecode):
		return "decode"
	case errors.Is(err, errAuth):
		return "auth"
	default:
		return "network"
	}
}

var (
	errDecode = errors.New("decode response")
	errAuth   = errors.New("authentication failed")
)

func (c *Client) wait(ctx context.Context) error {
	start := time.Now()
	if err := c.limiter.Wait(ctx); err != nil {
		return err
	}
	if d := time.Since(start); d > time.Millisecond {
		c.obs.RateLimitWait(d)
	}
	return nil
}

// getToken returns a valid token, logging in when needed.
func (c *Client) getToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires.Add(-5*time.Minute)) {
		return c.token, nil
	}
	tok, err := c.login(ctx)
	c.obs.TokenRefresh(err == nil)
	if err != nil {
		return "", err
	}
	c.token = tok
	c.expires = time.Now().Add(c.cfg.TokenTTL)
	return tok, nil
}

func (c *Client) invalidate(tok string) {
	c.mu.Lock()
	if c.token == tok {
		c.token = ""
	}
	c.mu.Unlock()
}

func (c *Client) login(ctx context.Context) (string, error) {
	if err := c.wait(ctx); err != nil {
		return "", err
	}
	u := *c.base
	u.Path = c.base.Path + AuthPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(c.cfg.Username, c.cfg.Password)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		c.obs.Request(AuthPath, 0, time.Since(start))
		return "", fmt.Errorf("%w: %v", errAuth, redact(err))
	}
	defer func() { _ = resp.Body.Close() }()
	c.obs.Request(AuthPath, resp.StatusCode, time.Since(start))
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: token request returned HTTP %d", errAuth, resp.StatusCode)
	}
	var out struct {
		Token string `json:"Token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Token == "" {
		return "", fmt.Errorf("%w: token response has no Token field", errAuth)
	}
	c.log.Debug("obtained API token")
	return out.Token, nil
}

// redact removes the URL user info from transport errors, just in case.
func redact(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if u, perr := url.Parse(ue.URL); perr == nil {
			u.User = nil
			u.RawQuery = ""
			return fmt.Errorf("%s %s: %v", ue.Op, u.String(), ue.Err)
		}
	}
	return err
}

// Get sends GET path?query and decodes the JSON answer into out (if non-nil).
// It handles token refresh on 401, honours 429 Retry-After and retries 5xx
// and transport errors with backoff.
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) error {
	refreshed := false
	for attempt := 0; ; attempt++ {
		if err := c.wait(ctx); err != nil {
			return err
		}
		tok, err := c.getToken(ctx)
		if err != nil {
			return err
		}
		u := *c.base
		u.Path = c.base.Path + path
		u.RawQuery = query.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return err
		}
		req.Header.Set("X-Auth-Token", tok)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.cfg.UserAgent)
		start := time.Now()
		resp, err := c.http.Do(req)
		if err != nil {
			c.obs.Request(path, 0, time.Since(start))
			if ctx.Err() != nil || errors.Is(err, ErrNotReadOnly) || attempt >= c.cfg.MaxRetries {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return redact(err)
			}
			if err := sleep(ctx, backoff(c.cfg.RetryBackoff, attempt)); err != nil {
				return err
			}
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
		_ = resp.Body.Close()
		c.obs.Request(path, resp.StatusCode, time.Since(start))
		c.log.Debug("api request", "path", path, "status", resp.StatusCode, "duration", time.Since(start).Round(time.Millisecond))
		if rerr != nil {
			if attempt >= c.cfg.MaxRetries {
				return fmt.Errorf("read %s: %w", path, rerr)
			}
			continue
		}
		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			if out == nil {
				return nil
			}
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("%w: %s: %v", errDecode, path, err)
			}
			return nil
		case resp.StatusCode == http.StatusUnauthorized && !refreshed:
			refreshed = true
			c.invalidate(tok)
			continue
		case resp.StatusCode == http.StatusTooManyRequests:
			c.obs.Throttled(path)
			if attempt >= c.cfg.MaxRetries {
				return parseAPIError(path, resp.StatusCode, body)
			}
			d := retryAfter(resp.Header.Get("Retry-After"), c.cfg.ThrottleBackoff)
			c.log.Warn("rate limited by Catalyst Center, backing off", "path", path, "wait", d)
			if err := sleep(ctx, d); err != nil {
				return err
			}
			continue
		case resp.StatusCode >= 500 && attempt < c.cfg.MaxRetries:
			if err := sleep(ctx, backoff(c.cfg.RetryBackoff, attempt)); err != nil {
				return err
			}
			continue
		default:
			return parseAPIError(path, resp.StatusCode, body)
		}
	}
}

func backoff(base time.Duration, attempt int) time.Duration {
	d := base << attempt
	if d > time.Minute {
		d = time.Minute
	}
	return d
}

func retryAfter(h string, def time.Duration) time.Duration {
	if h == "" {
		return def
	}
	if s, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
		return 0
	}
	return def
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func parseAPIError(path string, status int, body []byte) error {
	e := &APIError{Endpoint: path, Status: status}
	var list struct {
		Response []struct {
			ErrorCode any    `json:"errorCode"`
			Message   string `json:"message"`
		} `json:"response"`
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &list) == nil {
		if len(list.Response) > 0 {
			if list.Response[0].ErrorCode != nil {
				e.Code = fmt.Sprint(list.Response[0].ErrorCode)
			}
			e.Message = list.Response[0].Message
		} else if list.Error != "" {
			e.Message = list.Error
		}
	}
	if len(e.Message) > 200 {
		e.Message = e.Message[:200] + "..."
	}
	return e
}

// IsStatus reports whether err is an APIError with one of the given statuses.
func IsStatus(err error, statuses ...int) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	for _, s := range statuses {
		if ae.Status == s {
			return true
		}
	}
	return false
}
