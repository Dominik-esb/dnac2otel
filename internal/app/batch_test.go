package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
)

type fakeExporter struct {
	sdkmetric.Exporter
	batches []int
	fail    func(i int) error
}

func (f *fakeExporter) Export(_ context.Context, rm *metricdata.ResourceMetrics) error {
	f.batches = append(f.batches, countPoints(rm))
	if f.fail != nil {
		return f.fail(len(f.batches) - 1)
	}
	return nil
}

type obsRec struct{ points, requests, failed int }

func (o *obsRec) OTLPExport(p, r, f int) { o.points, o.requests, o.failed = p, r, f }

func gauge(name string, n int) metricdata.Metrics {
	pts := make([]metricdata.DataPoint[float64], n)
	for i := range pts {
		pts[i] = metricdata.DataPoint[float64]{Attributes: attribute.NewSet(attribute.Int("i", i)), Value: float64(i)}
	}
	return metricdata.Metrics{Name: name, Unit: "%", Data: metricdata.Gauge[float64]{DataPoints: pts}}
}

func hist(name string, n int) metricdata.Metrics {
	pts := make([]metricdata.HistogramDataPoint[float64], n)
	for i := range pts {
		pts[i] = metricdata.HistogramDataPoint[float64]{Attributes: attribute.NewSet(attribute.Int("i", i)), Bounds: []float64{1}, BucketCounts: []uint64{1, 0}, Count: 1}
	}
	return metricdata.Metrics{Name: name, Data: metricdata.Histogram[float64]{DataPoints: pts, Temporality: metricdata.CumulativeTemporality}}
}

func sample() *metricdata.ResourceMetrics {
	return &metricdata.ResourceMetrics{
		Resource: resource.Empty(),
		ScopeMetrics: []metricdata.ScopeMetrics{
			{Metrics: []metricdata.Metrics{gauge("a", 7), hist("b", 5), gauge("empty", 0)}},
			{Metrics: []metricdata.Metrics{gauge("c", 4)}},
		},
	}
}

func TestSplitResourceMetrics(t *testing.T) {
	rm := sample()
	batches := splitResourceMetrics(rm, 3)
	total := 0
	names := map[string]int{}
	for _, b := range batches {
		n := countPoints(b)
		if n > 3 {
			t.Fatalf("batch with %d points", n)
		}
		if b.Resource != rm.Resource {
			t.Fatal("resource lost")
		}
		total += n
		for _, sm := range b.ScopeMetrics {
			for _, m := range sm.Metrics {
				names[m.Name] += pointsOf(m.Data)
			}
		}
	}
	if total != 16 || names["a"] != 7 || names["b"] != 5 || names["c"] != 4 {
		t.Fatalf("points lost: total %d, %v", total, names)
	}
	if _, ok := names["empty"]; !ok {
		t.Fatal("metric without points dropped")
	}
	if len(batches) != 6 {
		t.Fatalf("%d batches, want 6", len(batches))
	}
}

func TestBatchExporterSplitsAndReports(t *testing.T) {
	inner := &fakeExporter{}
	var logs bytes.Buffer
	b := newBatchExporter(inner, 5, slog.New(slog.NewTextHandler(&logs, nil)))
	o := &obsRec{}
	b.setObserver(o)
	if err := b.Export(context.Background(), sample()); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(inner.batches) != "[5 5 5 1]" {
		t.Fatalf("batches %v", inner.batches)
	}
	if *o != (obsRec{16, 4, 0}) {
		t.Fatalf("observer %+v", *o)
	}

	// No split below the limit, and 0 disables splitting.
	inner.batches = nil
	if err := newBatchExporter(inner, 0, slog.Default()).Export(context.Background(), sample()); err != nil || len(inner.batches) != 1 {
		t.Fatalf("unsplit export: %v %v", err, inner.batches)
	}
}

func TestBatchExporterLogsRejectedRequests(t *testing.T) {
	inner := &fakeExporter{fail: func(i int) error {
		if i == 1 {
			return errors.New("rpc error: code = ResourceExhausted desc = grpc: received message larger than max (7831714 vs. 4194304)")
		}
		return nil
	}}
	var logs bytes.Buffer
	b := newBatchExporter(inner, 5, slog.New(slog.NewTextHandler(&logs, nil)))
	o := &obsRec{}
	b.setObserver(o)
	err := b.Export(context.Background(), sample())
	if err == nil || !strings.Contains(err.Error(), "request 2/4") {
		t.Fatalf("error %v", err)
	}
	if len(inner.batches) != 4 {
		t.Fatal("remaining requests must still be sent")
	}
	for _, want := range []string{"OTLP export failed", "total_points=16", "points=5", "max-batch-series"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %q: %s", want, logs.String())
		}
	}
	if *o != (obsRec{16, 4, 1}) {
		t.Fatalf("observer %+v", *o)
	}
}
