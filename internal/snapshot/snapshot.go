// Package snapshot holds the latest metric values produced by each collector.
//
// Collectors build a Snapshot while they talk to the Catalyst Center API and
// publish it to the Store when the run is complete. The Store implements the
// OpenTelemetry SDK metric.Producer interface, so OTLP exports and Prometheus
// scrapes read the last published values and never wait on the API.
package snapshot

import (
	"context"
	"sort"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/instrumentation"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// Kind is the metric data type of a snapshot metric.
type Kind int

const (
	// Gauge is a point-in-time value.
	Gauge Kind = iota
	// Histogram is a distribution of the current population (for example the
	// RSSI of all clients right now). It is exported as a cumulative OTLP
	// histogram whose start time is the collection time, so it is meant to be
	// read directly (sum by le) rather than with rate().
	Histogram
)

// Metric is one named metric with all its data points.
type Metric struct {
	Name        string
	Description string
	Unit        string
	Kind        Kind
	Bounds      []float64
	gauges      map[attribute.Distinct]*gaugePoint
	hists       map[attribute.Distinct]*histPoint
}

type gaugePoint struct {
	attrs attribute.Set
	value float64
}

type histPoint struct {
	attrs  attribute.Set
	counts []uint64
	sum    float64
	count  uint64
	min    float64
	max    float64
}

// Snapshot is the set of metrics produced by one collector run.
type Snapshot struct {
	Collector string
	Time      time.Time
	metrics   map[string]*Metric
	order     []string
}

// New returns an empty snapshot for a collector.
func New(collector string) *Snapshot {
	return &Snapshot{Collector: collector, metrics: map[string]*Metric{}}
}

func (s *Snapshot) metric(name, desc, unit string, kind Kind, bounds []float64) *Metric {
	m, ok := s.metrics[name]
	if !ok {
		m = &Metric{Name: name, Description: desc, Unit: unit, Kind: kind, Bounds: bounds}
		if kind == Gauge {
			m.gauges = map[attribute.Distinct]*gaugePoint{}
		} else {
			m.hists = map[attribute.Distinct]*histPoint{}
		}
		s.metrics[name] = m
		s.order = append(s.order, name)
	}
	return m
}

// Set records a gauge value. Setting the same attribute set twice keeps the
// last value.
func (s *Snapshot) Set(name, desc, unit string, value float64, attrs ...attribute.KeyValue) {
	m := s.metric(name, desc, unit, Gauge, nil)
	set := newSet(attrs)
	m.gauges[set.Equivalent()] = &gaugePoint{attrs: set, value: value}
}

// Add adds to a gauge value (useful for counting items while iterating).
func (s *Snapshot) Add(name, desc, unit string, delta float64, attrs ...attribute.KeyValue) {
	m := s.metric(name, desc, unit, Gauge, nil)
	set := newSet(attrs)
	p, ok := m.gauges[set.Equivalent()]
	if !ok {
		p = &gaugePoint{attrs: set}
		m.gauges[set.Equivalent()] = p
	}
	p.value += delta
}

// Observe records one value into a histogram with the given bucket bounds.
// The bounds of the first Observe call for a metric name win.
func (s *Snapshot) Observe(name, desc, unit string, bounds []float64, value float64, attrs ...attribute.KeyValue) {
	m := s.metric(name, desc, unit, Histogram, bounds)
	set := newSet(attrs)
	p, ok := m.hists[set.Equivalent()]
	if !ok {
		p = &histPoint{attrs: set, counts: make([]uint64, len(m.Bounds)+1), min: value, max: value}
		m.hists[set.Equivalent()] = p
	}
	idx := sort.SearchFloat64s(m.Bounds, value) // first bound >= value (le semantics)
	p.counts[idx]++
	p.sum += value
	p.count++
	if value < p.min {
		p.min = value
	}
	if value > p.max {
		p.max = value
	}
}

// DeclareHistogram makes sure a histogram metric exists even when no value is
// observed, so that dashboards show an empty distribution instead of no data.
func (s *Snapshot) DeclareHistogram(name, desc, unit string, bounds []float64) {
	s.metric(name, desc, unit, Histogram, bounds)
}

// Series returns the number of time series (data points) in the snapshot.
// A histogram data point counts once.
func (s *Snapshot) Series() int {
	n := 0
	for _, m := range s.metrics {
		n += len(m.gauges) + len(m.hists)
	}
	return n
}

// PromSeries returns the number of Prometheus series the snapshot produces:
// a histogram data point counts once per bucket (including +Inf) plus _sum
// and _count.
func (s *Snapshot) PromSeries() int {
	n := 0
	for _, m := range s.metrics {
		n += len(m.gauges) + len(m.hists)*(len(m.Bounds)+3)
	}
	return n
}

// Metrics returns the metrics in insertion order.
func (s *Snapshot) Metrics() []*Metric {
	out := make([]*Metric, 0, len(s.order))
	for _, name := range s.order {
		out = append(out, s.metrics[name])
	}
	return out
}

// Value returns a gauge value for tests and tooling.
func (s *Snapshot) Value(name string, attrs ...attribute.KeyValue) (float64, bool) {
	m, ok := s.metrics[name]
	if !ok || m.Kind != Gauge {
		return 0, false
	}
	set := newSet(attrs)
	p, ok := m.gauges[set.Equivalent()]
	if !ok {
		return 0, false
	}
	return p.value, true
}

// Sum returns the sum of all gauge points of a metric whose attributes contain
// all of the given attributes.
func (s *Snapshot) Sum(name string, match ...attribute.KeyValue) float64 {
	m, ok := s.metrics[name]
	if !ok {
		return 0
	}
	var total float64
	for _, p := range m.gauges {
		if contains(p.attrs, match) {
			total += p.value
		}
	}
	for _, p := range m.hists {
		if contains(p.attrs, match) {
			total += float64(p.count)
		}
	}
	return total
}

// Has reports whether a metric name exists in the snapshot.
func (s *Snapshot) Has(name string) bool {
	_, ok := s.metrics[name]
	return ok
}

// newSet copies attrs first: attribute.NewSet sorts its argument in place,
// which would reorder the caller's slice.
func newSet(attrs []attribute.KeyValue) attribute.Set {
	return attribute.NewSet(append([]attribute.KeyValue(nil), attrs...)...)
}

func contains(set attribute.Set, match []attribute.KeyValue) bool {
	for _, kv := range match {
		v, ok := set.Value(kv.Key)
		if !ok || v != kv.Value {
			return false
		}
	}
	return true
}

// Points returns the attribute sets of a metric, for tests and tooling.
func (s *Snapshot) Points(name string) []attribute.Set {
	m, ok := s.metrics[name]
	if !ok {
		return nil
	}
	var out []attribute.Set
	for _, p := range m.gauges {
		out = append(out, p.attrs)
	}
	for _, p := range m.hists {
		out = append(out, p.attrs)
	}
	return out
}

// Store keeps the last published snapshot per collector.
type Store struct {
	mu    sync.RWMutex
	snaps map[string]*entry
	scope instrumentation.Scope
	now   func() time.Time
}

type entry struct {
	snap   *Snapshot
	maxAge time.Duration
}

// NewStore returns an empty store. version is reported as the instrumentation
// scope version.
func NewStore(version string) *Store {
	return &Store{
		snaps: map[string]*entry{},
		scope: instrumentation.Scope{Name: "github.com/Dominik-esb/dnac2otel", Version: version},
		now:   time.Now,
	}
}

// Publish replaces the snapshot of a collector. Snapshots older than maxAge
// are no longer exported (stale data is worse than a gap). maxAge <= 0 means
// no expiry.
func (st *Store) Publish(s *Snapshot, maxAge time.Duration) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.snaps[s.Collector] = &entry{snap: s, maxAge: maxAge}
}

// Get returns the current snapshot of a collector, or nil.
func (st *Store) Get(collector string) *Snapshot {
	st.mu.RLock()
	defer st.mu.RUnlock()
	e, ok := st.snaps[collector]
	if !ok || st.expired(e) {
		return nil
	}
	return e.snap
}

func (st *Store) expired(e *entry) bool {
	return e.maxAge > 0 && st.now().Sub(e.snap.Time) > e.maxAge
}

// Produce implements go.opentelemetry.io/otel/sdk/metric.Producer.
func (st *Store) Produce(context.Context) ([]metricdata.ScopeMetrics, error) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	names := make([]string, 0, len(st.snaps))
	for n := range st.snaps {
		names = append(names, n)
	}
	sort.Strings(names)
	sm := metricdata.ScopeMetrics{Scope: st.scope}
	now := st.now()
	for _, n := range names {
		e := st.snaps[n]
		if st.expired(e) {
			continue
		}
		for _, m := range e.snap.Metrics() {
			sm.Metrics = append(sm.Metrics, toMetricdata(m, e.snap.Time, now))
		}
	}
	if len(sm.Metrics) == 0 {
		return nil, nil
	}
	return []metricdata.ScopeMetrics{sm}, nil
}

func toMetricdata(m *Metric, collected, now time.Time) metricdata.Metrics {
	out := metricdata.Metrics{Name: m.Name, Description: m.Description, Unit: m.Unit}
	switch m.Kind {
	case Gauge:
		g := metricdata.Gauge[float64]{}
		for _, p := range m.gauges {
			g.DataPoints = append(g.DataPoints, metricdata.DataPoint[float64]{
				Attributes: p.attrs, StartTime: collected, Time: now, Value: p.value,
			})
		}
		out.Data = g
	case Histogram:
		h := metricdata.Histogram[float64]{Temporality: metricdata.CumulativeTemporality}
		for _, p := range m.hists {
			counts := make([]uint64, len(p.counts))
			copy(counts, p.counts)
			h.DataPoints = append(h.DataPoints, metricdata.HistogramDataPoint[float64]{
				Attributes: p.attrs, StartTime: collected, Time: now,
				Count: p.count, Bounds: m.Bounds, BucketCounts: counts, Sum: p.sum,
				Min: metricdata.NewExtrema(p.min), Max: metricdata.NewExtrema(p.max),
			})
		}
		out.Data = h
	}
	return out
}
