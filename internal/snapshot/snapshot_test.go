package snapshot

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestHistogramBuckets(t *testing.T) {
	s := New("t")
	bounds := []float64{-72, -65, -55, -45}
	for _, v := range []float64{-80, -72, -71, -65, -64, -55, -50, -45, -44, -30} {
		s.Observe("rssi", "", "", bounds, v, attribute.String("site", "a"))
	}
	m := s.metrics["rssi"]
	set := attribute.NewSet(attribute.String("site", "a"))
	p := m.hists[set.Equivalent()]
	want := []uint64{2, 2, 2, 2, 2} // le semantics: -72 goes to the first bucket
	for i := range want {
		if p.counts[i] != want[i] {
			t.Fatalf("bucket %d = %d, want %d (all %v)", i, p.counts[i], want[i], p.counts)
		}
	}
	if p.count != 10 || p.min != -80 || p.max != -30 {
		t.Fatalf("count=%d min=%v max=%v", p.count, p.min, p.max)
	}
}

func TestGaugeAddSetAndCallerSliceUntouched(t *testing.T) {
	s := New("t")
	attrs := []attribute.KeyValue{attribute.String("z", "1"), attribute.String("a", "2")}
	s.Add("g", "", "", 1, attrs...)
	s.Add("g", "", "", 2, attrs...)
	if attrs[0].Key != "z" {
		t.Fatal("caller slice was reordered")
	}
	if v, _ := s.Value("g", attrs...); v != 3 {
		t.Fatalf("got %v", v)
	}
	s.Set("g", "", "", 7, attrs...)
	if v, _ := s.Value("g", attrs...); v != 7 {
		t.Fatalf("got %v", v)
	}
	if s.Series() != 1 {
		t.Fatalf("series %d", s.Series())
	}
}

func TestStoreProduceAndExpiry(t *testing.T) {
	st := NewStore("test")
	now := time.Now()
	st.now = func() time.Time { return now }
	s := New("c1")
	s.Set("g", "d", "%", 5, attribute.String("k", "v"))
	s.Observe("h", "d", "s", []float64{1, 2}, 1.5)
	s.Time = now
	st.Publish(s, time.Minute)
	sm, err := st.Produce(context.Background())
	if err != nil || len(sm) != 1 || len(sm[0].Metrics) != 2 {
		t.Fatalf("produce: %v %v", sm, err)
	}
	h, ok := sm[0].Metrics[1].Data.(metricdata.Histogram[float64])
	if !ok || h.DataPoints[0].Count != 1 || h.DataPoints[0].BucketCounts[1] != 1 {
		t.Fatalf("histogram %#v", sm[0].Metrics[1].Data)
	}
	if st.Get("c1") == nil {
		t.Fatal("snapshot missing")
	}
	now = now.Add(2 * time.Minute)
	sm, _ = st.Produce(context.Background())
	if len(sm) != 0 || st.Get("c1") != nil {
		t.Fatal("stale snapshot still exported")
	}
}

func TestDeclareHistogram(t *testing.T) {
	s := New("t")
	s.DeclareHistogram("h", "", "", []float64{1})
	if !s.Has("h") || s.Series() != 0 {
		t.Fatal("declared histogram should exist without series")
	}
}

func TestPromSeries(t *testing.T) {
	s := New("x")
	s.Set("g", "", "", 1, attribute.String("a", "1"))
	s.Set("g", "", "", 1, attribute.String("a", "2"))
	s.Observe("h", "", "", []float64{1, 2}, 1.5, attribute.String("a", "1"))
	if s.Series() != 3 || s.PromSeries() != 2+5 {
		t.Fatalf("series %d, prom series %d", s.Series(), s.PromSeries())
	}
}
