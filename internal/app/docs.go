package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"sort"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Dominik-esb/dnac2otel/internal/config"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

// DocsRow describes one exported metric.
type DocsRow struct {
	Name, Type, Unit, Description string
	Labels                        []string
}

// CollectAll runs every collector once against an in-process mock server and
// returns all exported metrics (collector metrics and self metrics).
func CollectAll(ctx context.Context, build Build) ([]metricdata.Metrics, error) {
	srv := httptest.NewServer(mock.New(mock.Options{Username: "docs", Password: "docs"}))
	defer srv.Close()
	env := map[string]string{
		"DNAC2OTEL_DNAC_URL": srv.URL, "DNAC2OTEL_DNAC_USERNAME": "docs", "DNAC2OTEL_PASSWORD": "docs",
		"DNAC2OTEL_CLIENT_RATE_LIMIT": "1000", "DNAC2OTEL_CLIENT_BURST": "1000",
		"DNAC2OTEL_COLLECTOR_DEVICES_PER_DEVICE": "true",
	}
	for _, d := range config.Defaults {
		env[config.EnvName("collector."+d.Name)] = "true"
	}
	cfg, err := config.Parse(nil, func(k string) string { return env[k] })
	if err != nil {
		return nil, err
	}
	reader := sdkmetric.NewManualReader()
	var prod sdkmetric.Producer
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), build, Options{
		ExtraReaders: []func(p sdkmetric.Producer) sdkmetric.Reader{func(p sdkmetric.Producer) sdkmetric.Reader {
			prod = p
			return reader
		}},
	})
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"site_health", "devices", "network_health", "client_health", "clients", "interfaces",
		"issues", "services", "system", "inventory", "fabric", "applications"} {
		if err := a.Runner.RunOnce(ctx, name); err != nil {
			return nil, fmt.Errorf("collector %s: %w", name, err)
		}
	}
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		return nil, err
	}
	var out []metricdata.Metrics
	for _, sm := range rm.ScopeMetrics {
		out = append(out, sm.Metrics...)
	}
	// The manual reader does not use producers registered on other readers.
	sms, err := prod.Produce(ctx)
	if err != nil {
		return nil, err
	}
	for _, sm := range sms {
		out = append(out, sm.Metrics...)
	}
	return out, nil
}

// PromName returns the Prometheus name of an OTel metric as exported by
// dnac2otel (counters get _total).
func PromName(m metricdata.Metrics) string {
	if s, ok := m.Data.(metricdata.Sum[int64]); ok && s.IsMonotonic && !strings.HasSuffix(m.Name, "_total") {
		return m.Name + "_total"
	}
	if s, ok := m.Data.(metricdata.Sum[float64]); ok && s.IsMonotonic && !strings.HasSuffix(m.Name, "_total") {
		return m.Name + "_total"
	}
	return m.Name
}

// Rows converts metrics into documentation rows, sorted by name.
func Rows(ms []metricdata.Metrics) []DocsRow {
	byName := map[string]*DocsRow{}
	for _, m := range ms {
		row := byName[m.Name]
		if row == nil {
			row = &DocsRow{Name: PromName(m), Unit: m.Unit, Description: m.Description}
			byName[m.Name] = row
		}
		keys := map[string]bool{}
		for _, l := range row.Labels {
			keys[l] = true
		}
		var sets []attribute.Set
		switch d := m.Data.(type) {
		case metricdata.Gauge[float64]:
			row.Type, sets = "gauge", attrsOf(d.DataPoints, func(p metricdata.DataPoint[float64]) attribute.Set { return p.Attributes })
		case metricdata.Gauge[int64]:
			row.Type, sets = "gauge", attrsOf(d.DataPoints, func(p metricdata.DataPoint[int64]) attribute.Set { return p.Attributes })
		case metricdata.Sum[int64]:
			row.Type, sets = "counter", attrsOf(d.DataPoints, func(p metricdata.DataPoint[int64]) attribute.Set { return p.Attributes })
		case metricdata.Sum[float64]:
			row.Type, sets = "counter", attrsOf(d.DataPoints, func(p metricdata.DataPoint[float64]) attribute.Set { return p.Attributes })
		case metricdata.Histogram[float64]:
			row.Type, sets = "histogram", attrsOf(d.DataPoints, func(p metricdata.HistogramDataPoint[float64]) attribute.Set { return p.Attributes })
		}
		for _, set := range sets {
			for _, kv := range set.ToSlice() {
				keys[string(kv.Key)] = true
			}
		}
		row.Labels = row.Labels[:0]
		for k := range keys {
			row.Labels = append(row.Labels, k)
		}
		sort.Strings(row.Labels)
	}
	out := make([]DocsRow, 0, len(byName))
	for _, r := range byName {
		out = append(out, *r)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

func attrsOf[P any](points []P, get func(P) attribute.Set) []attribute.Set {
	out := make([]attribute.Set, 0, len(points))
	for _, p := range points {
		out = append(out, get(p))
	}
	return out
}

// WriteDocs prints the metric reference as a Markdown table.
func WriteDocs(ctx context.Context, w io.Writer, build Build) error {
	ms, err := CollectAll(ctx, build)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "| Metric | Type | Unit | Labels | Description |")
	fmt.Fprintln(w, "|---|---|---|---|---|")
	seen := map[string]bool{}
	for _, r := range Rows(ms) {
		labels := "-"
		if len(r.Labels) > 0 {
			labels = "`" + strings.Join(r.Labels, "`, `") + "`"
		}
		unit := r.Unit
		if unit == "" {
			unit = "-"
		}
		fmt.Fprintf(w, "| `%s` | %s | %s | %s | %s |\n", r.Name, r.Type, strings.ReplaceAll(unit, "|", "\\|"), labels, strings.ReplaceAll(r.Description, "|", "\\|"))
		seen[r.Name] = true
	}
	for _, r := range eventOnly {
		if !seen[r.Name] {
			fmt.Fprintf(w, "| `%s` | %s | %s | %s | %s |\n", r.Name, r.Type, r.Unit, labelList(r.Labels), r.Description)
		}
	}
	return nil
}

// eventOnly lists self metrics that only appear once their event happened
// (errors, throttling, rate limiter waits), so a clean mock run lacks them.
var eventOnly = []DocsRow{
	{Name: "dnac2otel_collector_errors_total", Type: "counter", Unit: "-", Labels: []string{"collector", "type"},
		Description: "Collector errors by type (fatal run errors and optional_* endpoint failures). Appears after the first error."},
	{Name: "dnac2otel_api_rate_limit_waits_total", Type: "counter", Unit: "-", Labels: nil,
		Description: "Requests delayed by the local rate limiter. Appears after the first wait."},
	{Name: "dnac2otel_api_rate_limit_wait_seconds_total", Type: "counter", Unit: "s", Labels: nil,
		Description: "Time spent waiting for the local rate limiter. Appears after the first wait."},
	{Name: "dnac2otel_api_throttled_total", Type: "counter", Unit: "-", Labels: []string{"endpoint"},
		Description: "HTTP 429 answers from Catalyst Center by endpoint. Appears after the first 429."},
}

func labelList(l []string) string {
	if len(l) == 0 {
		return "-"
	}
	return "`" + strings.Join(l, "`, `") + "`"
}
