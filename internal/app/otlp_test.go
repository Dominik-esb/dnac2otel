package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	collpb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/grpc"
)

// receiver is a minimal OTLP gRPC metrics receiver with gRPC's default
// 4 MiB message limit, like the OpenTelemetry Collector.
type receiver struct {
	collpb.UnimplementedMetricsServiceServer
	points atomic.Int64
}

func (r *receiver) Export(_ context.Context, req *collpb.ExportMetricsServiceRequest) (*collpb.ExportMetricsServiceResponse, error) {
	for _, rm := range req.ResourceMetrics {
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				if g := m.GetGauge(); g != nil {
					r.points.Add(int64(len(g.DataPoints)))
				}
			}
		}
	}
	return &collpb.ExportMetricsServiceResponse{}, nil
}

func startReceiver(t *testing.T) (string, *receiver) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	r := &receiver{}
	collpb.RegisterMetricsServiceServer(srv, r)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return lis.Addr().String(), r
}

// bigExport builds about 9 MB of uncompressed OTLP (60,000 gauge points with
// long label values).
func bigExport() *metricdata.ResourceMetrics {
	pts := make([]metricdata.DataPoint[float64], 60000)
	for i := range pts {
		pts[i] = metricdata.DataPoint[float64]{
			Attributes: attribute.NewSet(
				attribute.String("site", "Global/EMEA/DE/Site-A/"+strings.Repeat("x", 60)),
				attribute.Int("i", i),
			),
			Value: float64(i),
		}
	}
	return &metricdata.ResourceMetrics{Resource: resource.Empty(), ScopeMetrics: []metricdata.ScopeMetrics{{
		Metrics: []metricdata.Metrics{{Name: "dnac_test", Data: metricdata.Gauge[float64]{DataPoints: pts}}},
	}}}
}

func TestOTLPLargeExportIsBatched(t *testing.T) {
	addr, rcv := startReceiver(t)
	ctx := context.Background()

	// Unbatched and uncompressed: rejected by the receiver, as seen live.
	plain, err := otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithEndpoint(addr), otlpmetricgrpc.WithInsecure(),
		otlpmetricgrpc.WithCompressor("none"), otlpmetricgrpc.WithRetry(otlpmetricgrpc.RetryConfig{Enabled: false}))
	if err != nil {
		t.Fatal(err)
	}
	if err := newBatchExporter(plain, 0, slog.New(slog.NewTextHandler(io.Discard, nil))).Export(ctx, bigExport()); err == nil ||
		!strings.Contains(err.Error(), "larger than max") {
		t.Fatalf("expected the receiver to reject the oversized request, got %v", err)
	}

	// Default settings (gzip, 2000 points per request): accepted.
	exp, err := otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithEndpoint(addr), otlpmetricgrpc.WithInsecure(),
		otlpmetricgrpc.WithCompressor("gzip"))
	if err != nil {
		t.Fatal(err)
	}
	o := &obsRec{}
	b := newBatchExporter(exp, 2000, slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.setObserver(o)
	if err := b.Export(ctx, bigExport()); err != nil {
		t.Fatal(err)
	}
	if got := rcv.points.Load(); got != 60000 {
		t.Fatalf("receiver got %d points, want 60000", got)
	}
	if o.requests != 30 || o.failed != 0 {
		t.Fatalf("observer %+v", *o)
	}
}
