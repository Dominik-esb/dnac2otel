// Package app wires configuration, API client, collectors, OpenTelemetry
// exporters and the HTTP server together.
package app

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"

	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector/all"
	"github.com/Dominik-esb/dnac2otel/internal/config"
	"github.com/Dominik-esb/dnac2otel/internal/runner"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Build carries version information set at link time.
type Build struct {
	Version  string
	Revision string
}

// App is a fully wired exporter.
type App struct {
	Config   *config.Config
	Runner   *runner.Runner
	Store    *snapshot.Store
	Provider *sdkmetric.MeterProvider
	Registry *prometheus.Registry
	Log      *slog.Logger
	build    Build
}

// Options adds extra readers (tests and `docs` use a ManualReader).
type Options struct {
	ExtraReaders []func(p sdkmetric.Producer) sdkmetric.Reader
	// Transport overrides the HTTP transport of the API client (tests).
	Transport http.RoundTripper
}

// New builds the exporter. It does not start polling.
func New(ctx context.Context, cfg *config.Config, log *slog.Logger, build Build, opts Options) (*App, error) {
	store := snapshot.NewStore(build.Version)
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
		attribute.String("service.name", "dnac2otel"),
		attribute.String("service.version", build.Version),
		attribute.String("service.instance.id", cfg.Cluster),
		attribute.String("dnac.cluster", cfg.Cluster),
	))
	if err != nil {
		return nil, err
	}
	promExp, err := otelprom.New(otelprom.WithRegisterer(reg), otelprom.WithProducer(store), otelprom.WithoutScopeInfo())
	if err != nil {
		return nil, err
	}
	mpOpts := []sdkmetric.Option{sdkmetric.WithResource(res), sdkmetric.WithReader(promExp)}
	var batch *batchExporter
	if cfg.OTLPEndpoint != "" {
		exp, err := otlpExporter(ctx, cfg)
		if err != nil {
			return nil, err
		}
		batch = newBatchExporter(exp, cfg.OTLPMaxBatch, log)
		mpOpts = append(mpOpts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(batch,
			sdkmetric.WithInterval(cfg.OTLPInterval), sdkmetric.WithTimeout(cfg.OTLPInterval), sdkmetric.WithProducer(store))))
	}
	for _, mk := range opts.ExtraReaders {
		mpOpts = append(mpOpts, sdkmetric.WithReader(mk(store)))
	}
	mp := sdkmetric.NewMeterProvider(mpOpts...)

	r := runner.New(cfg, store, log, all.Collectors())
	self, err := runner.NewSelfMetrics(mp.Meter("github.com/Dominik-esb/dnac2otel"), r, build.Version, build.Revision)
	if err != nil {
		return nil, err
	}
	c, err := client.New(client.Config{
		BaseURL: cfg.DNACURL, Username: cfg.Username, Password: cfg.Password,
		InsecureSkipVerify: cfg.InsecureSkipVerify, CAFile: cfg.CAFile,
		RateLimit: cfg.RateLimit, Burst: cfg.Burst, RequestTimeout: cfg.RequestTimeout, MaxRetries: cfg.MaxRetries,
		UserAgent: "dnac2otel/" + build.Version, Observer: self, Logger: log, Transport: opts.Transport,
	})
	if err != nil {
		return nil, err
	}
	r.SetClient(c, self)
	if batch != nil {
		batch.setObserver(self)
	}
	return &App{Config: cfg, Runner: r, Store: store, Provider: mp, Registry: reg, Log: log, build: build}, nil
}

func otlpExporter(ctx context.Context, cfg *config.Config) (sdkmetric.Exporter, error) {
	isURL := strings.Contains(cfg.OTLPEndpoint, "://")
	switch cfg.OTLPProtocol {
	case "http":
		o := []otlpmetrichttp.Option{}
		if isURL {
			o = append(o, otlpmetrichttp.WithEndpointURL(cfg.OTLPEndpoint))
		} else {
			o = append(o, otlpmetrichttp.WithEndpoint(cfg.OTLPEndpoint))
		}
		if cfg.OTLPInsecure {
			o = append(o, otlpmetrichttp.WithInsecure())
		}
		if cfg.OTLPCompression == "gzip" {
			o = append(o, otlpmetrichttp.WithCompression(otlpmetrichttp.GzipCompression))
		} else {
			o = append(o, otlpmetrichttp.WithCompression(otlpmetrichttp.NoCompression))
		}
		return otlpmetrichttp.New(ctx, o...)
	default:
		o := []otlpmetricgrpc.Option{}
		if isURL {
			o = append(o, otlpmetricgrpc.WithEndpointURL(cfg.OTLPEndpoint))
		} else {
			o = append(o, otlpmetricgrpc.WithEndpoint(cfg.OTLPEndpoint))
		}
		if cfg.OTLPInsecure {
			o = append(o, otlpmetricgrpc.WithInsecure())
		}
		o = append(o, otlpmetricgrpc.WithCompressor(cfg.OTLPCompression))
		return otlpmetricgrpc.New(ctx, o...)
	}
}

// Handler returns the HTTP handler with /metrics, /healthz, /readyz and /.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(a.Config.MetricsPath, promhttp.HandlerFor(a.Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !a.Runner.Ready() {
			http.Error(w, "not ready: waiting for the first successful collector runs", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ready\n"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		sts := a.Runner.Statuses()
		points, series := 0, 0
		for _, st := range sts {
			points += st.Series
			series += st.PromSeries
		}
		_ = statusPage.Execute(w, map[string]any{
			"Version": a.build.Version, "Cluster": a.Config.Cluster, "MetricsPath": a.Config.MetricsPath,
			"OTLP": a.Config.OTLPEndpoint, "MaxBatch": a.Config.OTLPMaxBatch, "Compression": a.Config.OTLPCompression,
			"Collectors": sts, "Points": points, "PromSeries": series, "Now": time.Now(),
		})
	})
	return mux
}

var statusPage = template.Must(template.New("status").Funcs(template.FuncMap{
	"ago": func(t time.Time) string {
		if t.IsZero() {
			return "never"
		}
		return time.Since(t).Round(time.Second).String() + " ago"
	},
	"dur": func(d time.Duration) string { return d.Round(time.Millisecond).String() },
}).Parse(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>dnac2otel</title>
<style>body{font-family:system-ui,sans-serif;margin:2em}table{border-collapse:collapse}td,th{border:1px solid #ccc;padding:4px 8px;text-align:left}.err{color:#b00}.ok{color:#070}</style>
</head><body>
<h1>dnac2otel {{.Version}}</h1>
<p>Cluster: <b>{{.Cluster}}</b> &middot; <a href="{{.MetricsPath}}">{{.MetricsPath}}</a> &middot; <a href="/healthz">/healthz</a> &middot; <a href="/readyz">/readyz</a>{{if .OTLP}} &middot; OTLP: {{.OTLP}} ({{.Compression}}, up to {{.MaxBatch}} points per request){{end}}</p>
<table><tr><th>Collector</th><th>Enabled</th><th>Interval</th><th>Last run</th><th>Duration</th><th>Last success</th><th>OTLP points</th><th>Prometheus series</th><th>Runs / failures</th><th>Last error</th></tr>
{{range .Collectors}}<tr><td>{{.Name}}</td><td>{{if .Enabled}}yes{{else}}no{{end}}</td><td>{{.Interval}}</td><td>{{ago .LastRun}}{{if .Running}} (running){{end}}</td><td>{{dur .LastDuration}}</td><td>{{ago .LastSuccess}}</td><td>{{.Series}}</td><td>{{.PromSeries}}</td><td>{{.Runs}} / {{.Failures}}</td><td class="{{if .LastError}}err{{else}}ok{{end}}">{{if .LastError}}{{.LastError}}{{else}}-{{end}}</td></tr>
{{end}}<tr><th colspan="6">Total (collector snapshots, without self metrics)</th><th>{{.Points}}</th><th>{{.PromSeries}}</th><th colspan="2"></th></tr></table>
</body></html>`))

// Serve runs the HTTP server and the collectors until ctx is done.
func (a *App) Serve(parent context.Context) error {
	ctx, stop := context.WithCancel(parent)
	defer stop()
	srv := &http.Server{Addr: a.Config.ListenAddress, Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() {
		a.Log.Info("listening", "address", a.Config.ListenAddress)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	done := make(chan struct{})
	go func() {
		a.Runner.Run(ctx)
		close(done)
	}()
	var err error
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	stop()
	shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
	<-done
	if perr := a.Provider.Shutdown(shut); perr != nil {
		a.Log.Warn("meter provider shutdown", "err", perr)
	}
	if err != nil {
		return fmt.Errorf("http server: %w", err)
	}
	return nil
}
