// Package system exports Catalyst Center appliance health and performance
// (GET /dna/intent/api/v1/diagnostics/system/health and /performance).
package system

import (
	"context"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the system collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "system" }

// Metric names.
const (
	MPerformance = "dnac_system_performance"
	MEvents      = "dnac_system_health_events"
	MInfo        = "dnac_system_info"
)

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	var perf api.SystemPerformance
	perfErr := env.Client.Get(ctx, api.PathSystemPerformance, nil, &perf)
	if perfErr == nil {
		for name, k := range perf.KPIs {
			v, err := strconv.ParseFloat(strings.TrimSpace(k.Utilization), 64)
			if err != nil {
				continue
			}
			s.Set(MPerformance, "Catalyst Center appliance KPI (cpu and memory in percent, network rates in the reported units).", "", v,
				attribute.String("kpi", collector.Label(name)), attribute.String("units", strings.TrimSpace(k.Units)))
		}
		if perf.Version != "" {
			s.Set(MInfo, "Catalyst Center version (value is always 1).", "", 1, attribute.String("version", perf.Version))
		}
	} else {
		env.Soft(api.PathSystemPerformance, perfErr)
	}
	var health api.SystemHealth
	q := map[string][]string{"summary": {"true"}}
	if err := env.Client.Get(ctx, api.PathSystemHealth, q, &health); err != nil {
		if perfErr != nil {
			return err
		}
		env.Soft(api.PathSystemHealth, err)
		return nil
	}
	for _, e := range health.HealthEvents {
		s.Add(MEvents, "Catalyst Center system health events by domain, sub-domain, severity and status.", "{event}", 1,
			attribute.String("domain", collector.Label(e.Domain)),
			attribute.String("subdomain", collector.Label(e.SubDomain)),
			attribute.String("severity", strconv.Itoa(e.Severity)),
			attribute.String("status", collector.Label(e.Status)))
	}
	if perf.Version == "" && health.Version != "" {
		s.Set(MInfo, "Catalyst Center version (value is always 1).", "", 1, attribute.String("version", health.Version))
	}
	return nil
}
