// Package collector defines the collector interface and shared helpers.
// Each collector lives in its own sub-package and turns Catalyst Center API
// responses into a snapshot of bounded-cardinality metrics.
package collector

import (
	"context"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/config"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector polls one area of the API.
type Collector interface {
	Name() string
	Collect(ctx context.Context, env *Env, snap *snapshot.Snapshot) error
}

// Env is what a collector gets for one run.
type Env struct {
	Client      *client.Client
	Config      *config.Config
	Shared      *Shared
	Log         *slog.Logger
	Concurrency int
	// SoftError records a non-fatal error (an optional endpoint failed) and
	// lets the run continue.
	SoftError func(endpoint string, err error)
}

// Soft reports a non-fatal error if a handler is set.
func (e *Env) Soft(endpoint string, err error) {
	if e.SoftError != nil {
		e.SoftError(endpoint, err)
	} else if e.Log != nil {
		e.Log.Warn("optional endpoint failed", "endpoint", endpoint, "err", err)
	}
}

// SiteRef is a site known from site health summaries.
type SiteRef struct {
	ID        string
	Hierarchy string
	Type      string
}

// DeviceRef is a device known from the devices collector.
type DeviceRef struct {
	Role   string
	Family string
}

// Shared carries data one collector learns and another can reuse, so the
// API is not asked twice (sites for applications, device roles for
// interfaces).
type Shared struct {
	mu      sync.RWMutex
	sites   []SiteRef
	devices map[string]DeviceRef
}

// SetSites replaces the known sites.
func (s *Shared) SetSites(sites []SiteRef) {
	s.mu.Lock()
	s.sites = sites
	s.mu.Unlock()
}

// Sites returns the known sites.
func (s *Shared) Sites() []SiteRef {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]SiteRef(nil), s.sites...)
}

// SetDevices replaces the known devices.
func (s *Shared) SetDevices(m map[string]DeviceRef) {
	s.mu.Lock()
	s.devices = m
	s.mu.Unlock()
}

// Device returns a known device.
func (s *Shared) Device(id string) (DeviceRef, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.devices[id]
	return d, ok
}

// SiteAtDepth truncates a site hierarchy to depth levels
// ("Global/EMEA/DE/Site-A/Floor-1", 3 -> "Global/EMEA/DE"). Empty input
// becomes "unassigned".
func SiteAtDepth(h string, depth int) string {
	h = strings.Trim(strings.TrimSpace(h), "/")
	if h == "" {
		return "unassigned"
	}
	parts := strings.Split(h, "/")
	if depth > 0 && len(parts) > depth {
		parts = parts[:depth]
	}
	return strings.Join(parts, "/")
}

// Band normalises Wi-Fi band spellings ("5GHZ", "5 GHz", "5.0") to
// 2.4GHz / 5GHz / 6GHz. Empty input becomes "none".
func Band(b string) string {
	b = strings.ToLower(strings.ReplaceAll(b, " ", ""))
	switch {
	case b == "":
		return "none"
	case strings.HasPrefix(b, "2.4") || strings.HasPrefix(b, "2g") || b == "2":
		return "2.4GHz"
	case strings.HasPrefix(b, "5"):
		return "5GHz"
	case strings.HasPrefix(b, "6"):
		return "6GHz"
	default:
		return "other"
	}
}

// Label lower-cases a free-text API value and replaces spaces, so label
// values are stable ("Switches and Hubs" -> "switches_and_hubs").
func Label(v string) string {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" {
		return "unknown"
	}
	return strings.NewReplacer(" ", "_", "-", "_", "/", "_").Replace(v)
}

// HealthBucket maps a 1-10 health score to poor (1-3), fair (4-7),
// good (8-10) or no_data (missing or <= 0).
func HealthBucket(score *float64) string {
	switch {
	case score == nil || *score <= 0 || math.IsNaN(*score):
		return "no_data"
	case *score <= 3:
		return "poor"
	case *score <= 7:
		return "fair"
	default:
		return "good"
	}
}

// TopN returns a function that maps a key to itself when it is one of the n
// most frequent keys, or to "other".
func TopN(counts map[string]int, n int) func(string) string {
	type kv struct {
		k string
		v int
	}
	list := make([]kv, 0, len(counts))
	for k, v := range counts {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(a, b int) bool {
		if list[a].v != list[b].v {
			return list[a].v > list[b].v
		}
		return list[a].k < list[b].k
	})
	keep := map[string]bool{}
	for idx, e := range list {
		if n > 0 && idx >= n {
			break
		}
		keep[e.k] = true
	}
	return func(k string) string {
		if keep[k] {
			return k
		}
		return "other"
	}
}

// V dereferences a nullable number (nil -> 0, false).
func V(p *float64) (float64, bool) {
	if p == nil || math.IsNaN(*p) {
		return 0, false
	}
	return *p, true
}

// Deref returns *p or "".
func Deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
