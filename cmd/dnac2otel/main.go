// Command dnac2otel exports Cisco Catalyst Center Assurance and inventory
// data as OpenTelemetry metrics (OTLP push and Prometheus /metrics).
//
// Usage:
//
//	dnac2otel [flags]        run the exporter
//	dnac2otel mock [flags]   run a synthetic Catalyst Center API
//	dnac2otel docs           print the metric reference (Markdown)
//	dnac2otel sizing         print Prometheus series per metric for a mock deployment
//	dnac2otel version        print the version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Dominik-esb/dnac2otel/internal/app"
	"github.com/Dominik-esb/dnac2otel/internal/config"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

// Set with -ldflags "-X main.version=... -X main.revision=...".
var (
	version  = "dev"
	revision = "unknown"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "", "run":
		err = run(ctx, args)
	case "mock":
		err = runMock(ctx, args)
	case "docs":
		err = app.WriteDocs(ctx, os.Stdout, app.Build{Version: version, Revision: revision})
	case "sizing":
		err = runSizing(ctx, args)
	case "version":
		fmt.Printf("dnac2otel %s (%s)\n", version, revision)
	default:
		err = fmt.Errorf("unknown command %q (use run, mock, docs, sizing or version)", cmd)
	}
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "dnac2otel:", err)
		os.Exit(1)
	}
}

func newLogger(level, format string) *slog.Logger {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		l = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: l}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

func run(ctx context.Context, args []string) error {
	cfg, err := config.Parse(args, os.Getenv)
	if err != nil {
		return err
	}
	log := newLogger(cfg.LogLevel, cfg.LogFormat)
	log.Info("starting dnac2otel", "version", version, "cluster", cfg.Cluster, "collectors", cfg.Enabled(),
		"otlp", cfg.OTLPEndpoint, "rate_limit", cfg.RateLimit)
	a, err := app.New(ctx, cfg, log, app.Build{Version: version, Revision: revision}, app.Options{})
	if err != nil {
		return err
	}
	return a.Serve(ctx)
}

func runMock(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("dnac2otel mock", flag.ContinueOnError)
	listen := fs.String("listen-address", ":8080", "address of the mock API (plain HTTP)")
	user := fs.String("username", "admin", "accepted API user")
	clients := fs.Int("clients", 2000, "number of synthetic clients")
	seed := fs.Uint64("seed", 1, "dataset seed")
	nBuildings := fs.Int("buildings", 5, "number of buildings (more than 5 simulates a large deployment)")
	throttle := fs.Int("throttle-every", 0, "answer every Nth request with HTTP 429 (0 = never)")
	pageDelay := fs.Duration("page-delay", 0, "delay added to every list request")
	epoch := fs.Duration("epoch", 5*time.Minute, "how often measured values change")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pass := os.Getenv("DNAC2OTEL_MOCK_PASSWORD")
	if pass == "" {
		pass = "mock-password"
	}
	log := newLogger("info", "text")
	srv := &http.Server{
		Addr: *listen, ReadHeaderTimeout: 10 * time.Second,
		Handler: mock.New(mock.Options{
			Username: *user, Password: pass, Clients: *clients, Buildings: *nBuildings, Seed: *seed,
			ThrottleEvery: *throttle, RetryAfter: "2", PageDelay: *pageDelay, Epoch: *epoch,
		}),
	}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sh)
	}()
	log.Info("mock Catalyst Center listening (synthetic data only)", "address", *listen, "clients", *clients, "buildings", *nBuildings)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// runSizing runs the enabled collectors once against an in-process mock of
// the given size and prints the Prometheus series per metric. Collector
// settings come from DNAC2OTEL_COLLECTOR_* environment variables, so a
// planned configuration can be sized before it is deployed.
func runSizing(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("sizing", flag.ContinueOnError)
	nBuildings := fs.Int("buildings", 400, "number of buildings in the simulated deployment")
	clients := fs.Int("clients", 40000, "number of clients in the simulated deployment")
	if err := fs.Parse(args); err != nil {
		return err
	}
	extra := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "DNAC2OTEL_COLLECTOR_") {
			extra[k] = v
		}
	}
	fmt.Printf("# simulated deployment: %d buildings, %d clients\n", *nBuildings, *clients)
	_, err := app.WriteSizing(ctx, os.Stdout, app.Build{Version: version, Revision: revision},
		mock.Options{Buildings: *nBuildings, Clients: *clients}, extra)
	return err
}
