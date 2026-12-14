// Package collectortest runs collectors against the mock server in tests.
package collectortest

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/config"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Harness is a mock server plus a client and collector environment.
type Harness struct {
	Mock   *mock.Server
	Env    *collector.Env
	Config *config.Config
	Soft   []error
}

// New starts a mock server. env overrides DNAC2OTEL_* settings.
// wrap optionally decorates the mock handler (to simulate API quirks).
func New(t *testing.T, opts mock.Options, env map[string]string, wrap ...func(http.Handler) http.Handler) *Harness {
	t.Helper()
	opts.Username, opts.Password = "tester", "test-password"
	m := mock.New(opts)
	var h0 http.Handler = m
	for _, w := range wrap {
		h0 = w(h0)
	}
	srv := httptest.NewServer(h0)
	t.Cleanup(srv.Close)
	vars := map[string]string{
		"DNAC2OTEL_DNAC_URL": srv.URL, "DNAC2OTEL_DNAC_USERNAME": "tester", "DNAC2OTEL_PASSWORD": "test-password",
	}
	for k, v := range env {
		vars[k] = v
	}
	cfg, err := config.Parse(nil, func(k string) string { return vars[k] })
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Config{BaseURL: srv.URL, Username: "tester", Password: "test-password", RateLimit: 1000, Burst: 1000, MaxRetries: 3})
	if err != nil {
		t.Fatal(err)
	}
	h := &Harness{Mock: m, Config: cfg}
	h.Env = &collector.Env{
		Client: c, Config: cfg, Shared: &collector.Shared{}, Concurrency: 2,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		SoftError: func(_ string, err error) { h.Soft = append(h.Soft, err) },
	}
	return h
}

// Run runs one collector and fails the test on error.
func (h *Harness) Run(t *testing.T, c collector.Collector) *snapshot.Snapshot {
	t.Helper()
	s := snapshot.New(c.Name())
	if err := c.Collect(context.Background(), h.Env, s); err != nil {
		t.Fatalf("%s: %v", c.Name(), err)
	}
	if len(h.Soft) > 0 {
		t.Fatalf("%s: unexpected soft errors: %v", c.Name(), h.Soft)
	}
	if s.Series() == 0 {
		t.Fatalf("%s produced no series", c.Name())
	}
	return s
}
