// Package runner schedules collectors, publishes their snapshots and keeps
// their status for the self metrics, /readyz and the status page.
package runner

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/config"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Status is the state of one collector.
type Status struct {
	Name         string
	Enabled      bool
	Interval     time.Duration
	Running      bool
	Runs         int
	Failures     int
	LastRun      time.Time
	LastSuccess  time.Time
	LastDuration time.Duration
	LastError    string
	// Series is the number of data points in the current snapshot (OTLP
	// data points); PromSeries counts histogram buckets, _sum and _count.
	Series     int
	PromSeries int
}

// Runner runs collectors on their intervals.
type Runner struct {
	cfg        *config.Config
	store      *snapshot.Store
	log        *slog.Logger
	shared     *collector.Shared
	collectors map[string]collector.Collector
	order      []string
	client     *client.Client
	self       *SelfMetrics

	mu     sync.RWMutex
	status map[string]*Status
}

// New creates a runner for the given collectors. Only collectors enabled in
// cfg are scheduled.
func New(cfg *config.Config, store *snapshot.Store, log *slog.Logger, all []collector.Collector) *Runner {
	r := &Runner{
		cfg: cfg, store: store, log: log, shared: &collector.Shared{},
		collectors: map[string]collector.Collector{}, status: map[string]*Status{},
	}
	for _, c := range all {
		cc := cfg.Collectors[c.Name()]
		if cc == nil {
			continue
		}
		r.collectors[c.Name()] = c
		r.order = append(r.order, c.Name())
		r.status[c.Name()] = &Status{Name: c.Name(), Enabled: cc.Enabled, Interval: cc.Interval}
	}
	return r
}

// SetClient sets the API client and the self metrics (both may be created
// after the runner because they reference each other).
func (r *Runner) SetClient(c *client.Client, self *SelfMetrics) {
	r.client = c
	r.self = self
}

// Statuses returns a copy of all collector states, sorted by name.
func (r *Runner) Statuses() []Status {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Status, 0, len(r.status))
	for _, s := range r.status {
		out = append(out, *s)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

// Ready reports whether every enabled collector has run at least once and at
// least one has succeeded.
func (r *Runner) Ready() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ok := false
	for _, s := range r.status {
		if !s.Enabled {
			continue
		}
		if s.Runs == 0 {
			return false
		}
		if !s.LastSuccess.IsZero() {
			ok = true
		}
	}
	return ok
}

// Run starts all enabled collectors and blocks until ctx is done. Start
// times are staggered so the API does not get every first request at once.
func (r *Runner) Run(ctx context.Context) {
	var wg sync.WaitGroup
	names := make([]string, 0, len(r.collectors))
	for _, n := range r.order {
		if r.cfg.Collectors[n].Enabled {
			names = append(names, n)
		}
	}
	for idx, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.loop(ctx, n, time.Duration(idx)*2*time.Second)
		}()
	}
	wg.Wait()
}

func (r *Runner) loop(ctx context.Context, name string, delay time.Duration) {
	t := time.NewTimer(delay)
	select {
	case <-ctx.Done():
		t.Stop()
		return
	case <-t.C:
	}
	interval := r.cfg.Collectors[name].Interval
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		_ = r.RunOnce(ctx, name)
		select {
		case <-ctx.Done():
			return
		case <-tick.C: // a run longer than the interval drops ticks instead of piling up
		}
	}
}

// RunOnce runs one collector now (used by the scheduler, tests and `docs`).
func (r *Runner) RunOnce(ctx context.Context, name string) error {
	c, ok := r.collectors[name]
	if !ok {
		return errors.New("unknown collector " + name)
	}
	cc := r.cfg.Collectors[name]
	r.mu.Lock()
	st := r.status[name]
	if st.Running {
		r.mu.Unlock()
		return errors.New("collector " + name + " is still running")
	}
	st.Running = true
	r.mu.Unlock()

	rctx, cancel := context.WithTimeout(ctx, cc.Timeout)
	defer cancel()
	log := r.log.With("collector", name)
	env := &collector.Env{
		Client: r.client, Config: r.cfg, Shared: r.shared, Log: log, Concurrency: cc.Concurrency,
		SoftError: func(endpoint string, err error) {
			log.Warn("optional endpoint failed", "endpoint", endpoint, "err", err)
			if r.self != nil {
				r.self.softError(name, client.ErrorType(err))
			}
		},
	}
	start := time.Now()
	snap := snapshot.New(name)
	err := c.Collect(rctx, env, snap)
	dur := time.Since(start)
	if err == nil && rctx.Err() != nil {
		err = rctx.Err()
	}
	if r.self != nil {
		r.self.collectorRun(name, dur, client.ErrorType(err))
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	st.Running = false
	st.Runs++
	st.LastRun = start
	st.LastDuration = dur
	if err != nil {
		st.Failures++
		st.LastError = err.Error()
		log.Warn("collector run failed", "duration", dur.Round(time.Millisecond), "err", err)
		return err
	}
	snap.Time = time.Now()
	maxAge := 3 * cc.Interval
	if maxAge < 15*time.Minute {
		maxAge = 15 * time.Minute
	}
	r.store.Publish(snap, maxAge)
	st.LastError = ""
	st.LastSuccess = snap.Time
	st.Series, st.PromSeries = snap.Series(), snap.PromSeries()
	log.Info("collector run finished", "duration", dur.Round(time.Millisecond), "points", st.Series, "prometheus_series", st.PromSeries)
	return nil
}
