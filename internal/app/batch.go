package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// ExportObserver receives the outcome of every OTLP export.
type ExportObserver interface {
	// OTLPExport is called once per export with the number of data points,
	// the number of requests it was split into and the requests that failed.
	OTLPExport(points, requests, failed int)
}

// batchExporter splits large exports into requests of at most max data
// points. OTLP receivers limit the request size (gRPC: 4 MiB by default),
// and one Catalyst Center can produce tens of thousands of series.
type batchExporter struct {
	sdkmetric.Exporter
	max int
	log *slog.Logger
	obs atomic.Pointer[ExportObserver]
}

func newBatchExporter(inner sdkmetric.Exporter, max int, log *slog.Logger) *batchExporter {
	return &batchExporter{Exporter: inner, max: max, log: log}
}

func (b *batchExporter) setObserver(o ExportObserver) { b.obs.Store(&o) }

// Export implements sdkmetric.Exporter.
func (b *batchExporter) Export(ctx context.Context, rm *metricdata.ResourceMetrics) error {
	total := countPoints(rm)
	batches := []*metricdata.ResourceMetrics{rm}
	if b.max > 0 && total > b.max {
		batches = splitResourceMetrics(rm, b.max)
	}
	var errs []error
	for i, batch := range batches {
		if err := b.Exporter.Export(ctx, batch); err != nil {
			args := []any{"request", i + 1, "requests", len(batches), "points", countPoints(batch), "total_points", total, "err", err}
			if strings.Contains(err.Error(), "larger than max") || strings.Contains(err.Error(), "413") {
				args = append(args, "hint", "the receiver rejected the request size; lower --otlp.max-batch-series or keep --otlp.compression=gzip")
			}
			b.log.Error("OTLP export failed", args...)
			errs = append(errs, fmt.Errorf("request %d/%d: %w", i+1, len(batches), err))
		}
	}
	if o := b.obs.Load(); o != nil {
		(*o).OTLPExport(total, len(batches), len(errs))
	}
	return errors.Join(errs...)
}

func countPoints(rm *metricdata.ResourceMetrics) int {
	n := 0
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			n += pointsOf(m.Data)
		}
	}
	return n
}

func pointsOf(d metricdata.Aggregation) int {
	switch d := d.(type) {
	case metricdata.Gauge[int64]:
		return len(d.DataPoints)
	case metricdata.Gauge[float64]:
		return len(d.DataPoints)
	case metricdata.Sum[int64]:
		return len(d.DataPoints)
	case metricdata.Sum[float64]:
		return len(d.DataPoints)
	case metricdata.Histogram[int64]:
		return len(d.DataPoints)
	case metricdata.Histogram[float64]:
		return len(d.DataPoints)
	case metricdata.ExponentialHistogram[int64]:
		return len(d.DataPoints)
	case metricdata.ExponentialHistogram[float64]:
		return len(d.DataPoints)
	case metricdata.Summary:
		return len(d.DataPoints)
	}
	return 0
}

// slice returns the data points [lo, hi) of an aggregation.
func slice(d metricdata.Aggregation, lo, hi int) metricdata.Aggregation {
	switch d := d.(type) {
	case metricdata.Gauge[int64]:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	case metricdata.Gauge[float64]:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	case metricdata.Sum[int64]:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	case metricdata.Sum[float64]:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	case metricdata.Histogram[int64]:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	case metricdata.Histogram[float64]:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	case metricdata.ExponentialHistogram[int64]:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	case metricdata.ExponentialHistogram[float64]:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	case metricdata.Summary:
		d.DataPoints = d.DataPoints[lo:hi]
		return d
	}
	return d
}

// splitResourceMetrics splits rm into batches of at most max data points.
// A metric with more points than fit is split across batches; each batch
// keeps the resource, scope and metric metadata.
func splitResourceMetrics(rm *metricdata.ResourceMetrics, max int) []*metricdata.ResourceMetrics {
	var out []*metricdata.ResourceMetrics
	cur := &metricdata.ResourceMetrics{Resource: rm.Resource}
	room := max
	flush := func() {
		if len(cur.ScopeMetrics) > 0 {
			out = append(out, cur)
		}
		cur = &metricdata.ResourceMetrics{Resource: rm.Resource}
		room = max
	}
	for _, sm := range rm.ScopeMetrics {
		var scope *metricdata.ScopeMetrics
		addMetric := func(m metricdata.Metrics) {
			if scope == nil {
				cur.ScopeMetrics = append(cur.ScopeMetrics, metricdata.ScopeMetrics{Scope: sm.Scope})
				scope = &cur.ScopeMetrics[len(cur.ScopeMetrics)-1]
			}
			scope.Metrics = append(scope.Metrics, m)
		}
		for _, m := range sm.Metrics {
			n := pointsOf(m.Data)
			for lo := 0; lo < n || (n == 0 && lo == 0); {
				if room == 0 {
					flush()
					scope = nil
				}
				hi := min(n, lo+room)
				part := m
				part.Data = slice(m.Data, lo, hi)
				addMetric(part)
				room -= hi - lo
				if n == 0 {
					break
				}
				lo = hi
			}
		}
	}
	flush()
	return out
}
