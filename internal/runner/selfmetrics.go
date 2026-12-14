package runner

import (
	"context"
	"runtime"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// SelfMetrics are the dnac2otel_* metrics about the exporter itself.
type SelfMetrics struct {
	duration     metric.Float64Histogram
	runs         metric.Int64Counter
	errors       metric.Int64Counter
	requests     metric.Int64Counter
	reqDuration  metric.Float64Histogram
	rlWaits      metric.Int64Counter
	rlWaitSecs   metric.Float64Counter
	throttled    metric.Int64Counter
	tokenRefresh metric.Int64Counter
	otlpExports  metric.Int64Counter
	otlpRequests metric.Int64Counter
	otlpPoints   metric.Int64Gauge
}

// NewSelfMetrics registers the self metrics. The observable gauges read
// collector status from r.
func NewSelfMetrics(m metric.Meter, r *Runner, version, revision string) (*SelfMetrics, error) {
	s := &SelfMetrics{}
	var err error
	if s.duration, err = m.Float64Histogram("dnac2otel_collector_duration_seconds",
		metric.WithDescription("Duration of collector runs."), metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600, 900)); err != nil {
		return nil, err
	}
	if s.runs, err = m.Int64Counter("dnac2otel_collector_runs",
		metric.WithDescription("Collector runs by result (success, error)."), metric.WithUnit("{run}")); err != nil {
		return nil, err
	}
	if s.errors, err = m.Int64Counter("dnac2otel_collector_errors",
		metric.WithDescription("Collector errors by type (fatal run errors and optional endpoint failures)."), metric.WithUnit("{error}")); err != nil {
		return nil, err
	}
	if s.requests, err = m.Int64Counter("dnac2otel_api_requests",
		metric.WithDescription("Catalyst Center API requests by endpoint and HTTP status code (0 = transport error)."), metric.WithUnit("{request}")); err != nil {
		return nil, err
	}
	if s.reqDuration, err = m.Float64Histogram("dnac2otel_api_request_duration_seconds",
		metric.WithDescription("Catalyst Center API request duration by endpoint."), metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.1, 0.25, 0.5, 1, 2.5, 5, 10, 20, 30, 60)); err != nil {
		return nil, err
	}
	if s.rlWaits, err = m.Int64Counter("dnac2otel_api_rate_limit_waits",
		metric.WithDescription("Requests delayed by the local rate limiter."), metric.WithUnit("{request}")); err != nil {
		return nil, err
	}
	if s.rlWaitSecs, err = m.Float64Counter("dnac2otel_api_rate_limit_wait_seconds",
		metric.WithDescription("Time spent waiting for the local rate limiter."), metric.WithUnit("s")); err != nil {
		return nil, err
	}
	if s.throttled, err = m.Int64Counter("dnac2otel_api_throttled",
		metric.WithDescription("HTTP 429 answers from Catalyst Center by endpoint."), metric.WithUnit("{request}")); err != nil {
		return nil, err
	}
	if s.tokenRefresh, err = m.Int64Counter("dnac2otel_token_refreshes",
		metric.WithDescription("API token requests by result."), metric.WithUnit("{request}")); err != nil {
		return nil, err
	}
	if s.otlpExports, err = m.Int64Counter("dnac2otel_otlp_exports",
		metric.WithDescription("OTLP exports by result (error if any request of the export failed)."), metric.WithUnit("{export}")); err != nil {
		return nil, err
	}
	if s.otlpRequests, err = m.Int64Counter("dnac2otel_otlp_requests",
		metric.WithDescription("OTLP export requests by result (large exports are split, see --otlp.max-batch-series)."), metric.WithUnit("{request}")); err != nil {
		return nil, err
	}
	if s.otlpPoints, err = m.Int64Gauge("dnac2otel_otlp_export_points",
		metric.WithDescription("Data points (series) in the last OTLP export."), metric.WithUnit("{point}")); err != nil {
		return nil, err
	}
	lastSuccess, err := m.Float64ObservableGauge("dnac2otel_collector_last_success_timestamp_seconds",
		metric.WithDescription("Unix time of the last successful collector run."), metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	success, err := m.Int64ObservableGauge("dnac2otel_collector_success",
		metric.WithDescription("1 if the last collector run succeeded."))
	if err != nil {
		return nil, err
	}
	series, err := m.Int64ObservableGauge("dnac2otel_collector_series",
		metric.WithDescription("Prometheus series exported by the collector's current snapshot (histogram buckets, _sum and _count counted)."), metric.WithUnit("{series}"))
	if err != nil {
		return nil, err
	}
	enabled, err := m.Int64ObservableGauge("dnac2otel_collector_enabled",
		metric.WithDescription("1 if the collector is enabled."))
	if err != nil {
		return nil, err
	}
	interval, err := m.Float64ObservableGauge("dnac2otel_collector_interval_seconds",
		metric.WithDescription("Configured poll interval of the collector."), metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	build, err := m.Int64ObservableGauge("dnac2otel_build_info",
		metric.WithDescription("Build information (value is always 1)."))
	if err != nil {
		return nil, err
	}
	buildAttrs := metric.WithAttributes(attribute.String("version", version), attribute.String("revision", revision),
		attribute.String("goversion", runtime.Version()))
	_, err = m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		o.ObserveInt64(build, 1, buildAttrs)
		for _, st := range r.Statuses() {
			a := metric.WithAttributes(attribute.String("collector", st.Name))
			on := int64(0)
			if st.Enabled {
				on = 1
			}
			o.ObserveInt64(enabled, on, a)
			o.ObserveFloat64(interval, st.Interval.Seconds(), a)
			if !st.Enabled || st.Runs == 0 {
				continue
			}
			ok := int64(0)
			if st.LastError == "" {
				ok = 1
			}
			o.ObserveInt64(success, ok, a)
			o.ObserveInt64(series, int64(st.PromSeries), a)
			if !st.LastSuccess.IsZero() {
				o.ObserveFloat64(lastSuccess, float64(st.LastSuccess.UnixNano())/1e9, a)
			}
		}
		return nil
	}, lastSuccess, success, series, enabled, interval, build)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SelfMetrics) collectorRun(name string, d time.Duration, errType string) {
	ctx := context.Background()
	a := attribute.String("collector", name)
	s.duration.Record(ctx, d.Seconds(), metric.WithAttributes(a))
	result := "success"
	if errType != "" {
		result = "error"
		s.errors.Add(ctx, 1, metric.WithAttributes(a, attribute.String("type", errType)))
	}
	s.runs.Add(ctx, 1, metric.WithAttributes(a, attribute.String("result", result)))
}

func (s *SelfMetrics) softError(name, errType string) {
	s.errors.Add(context.Background(), 1, metric.WithAttributes(attribute.String("collector", name), attribute.String("type", "optional_"+errType)))
}

// Request implements client.Observer.
func (s *SelfMetrics) Request(endpoint string, code int, d time.Duration) {
	ctx := context.Background()
	s.requests.Add(ctx, 1, metric.WithAttributes(attribute.String("endpoint", endpoint), attribute.String("code", strconv.Itoa(code))))
	s.reqDuration.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("endpoint", endpoint)))
}

// RateLimitWait implements client.Observer.
func (s *SelfMetrics) RateLimitWait(d time.Duration) {
	ctx := context.Background()
	s.rlWaits.Add(ctx, 1)
	s.rlWaitSecs.Add(ctx, d.Seconds())
}

// Throttled implements client.Observer.
func (s *SelfMetrics) Throttled(endpoint string) {
	s.throttled.Add(context.Background(), 1, metric.WithAttributes(attribute.String("endpoint", endpoint)))
}

// TokenRefresh implements client.Observer.
func (s *SelfMetrics) TokenRefresh(ok bool) {
	result := "success"
	if !ok {
		result = "error"
	}
	s.tokenRefresh.Add(context.Background(), 1, metric.WithAttributes(attribute.String("result", result)))
}

// OTLPExport implements app.ExportObserver.
func (s *SelfMetrics) OTLPExport(points, requests, failed int) {
	ctx := context.Background()
	result := "success"
	if failed > 0 {
		result = "error"
	}
	s.otlpExports.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
	if ok := requests - failed; ok > 0 {
		s.otlpRequests.Add(ctx, int64(ok), metric.WithAttributes(attribute.String("result", "success")))
	}
	if failed > 0 {
		s.otlpRequests.Add(ctx, int64(failed), metric.WithAttributes(attribute.String("result", "error")))
	}
	s.otlpPoints.Record(ctx, int64(points))
}
