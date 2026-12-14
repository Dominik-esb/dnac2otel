// Package networkhealth exports the overall network health
// (GET /dna/intent/api/v1/network-health).
package networkhealth

import (
	"context"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the network_health collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "network_health" }

const (
	mScore      = "dnac_network_health_score_percent"
	mDevices    = "dnac_network_health_devices"
	mCatScore   = "dnac_network_health_category_score_percent"
	mCatDevices = "dnac_network_health_category_devices"
	dScore      = "Overall network health score (percentage of monitored devices in good health)."
	dDevices    = "Network devices by health state as reported by network health."
	dCatScore   = "Network health score per device category."
	dCatDevices = "Network devices per device category and health state."
	unitDevices = "{device}"
)

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	var nh api.NetworkHealth
	q := map[string][]string{"timestamp": {strconv.FormatInt(time.Now().UnixMilli(), 10)}}
	if err := env.Client.Get(ctx, api.PathNetworkHealth, q, &nh); err != nil {
		return err
	}
	score := nh.LatestHealthScore
	if score == nil && len(nh.Response) > 0 {
		score = nh.Response[len(nh.Response)-1].HealthScore
	}
	if score != nil && *score >= 0 {
		s.Set(mScore, dScore, "%", float64(*score))
	}
	state := func(st string, v int) {
		s.Set(mDevices, dDevices, unitDevices, float64(v), attribute.String("state", st))
	}
	state("total", nh.TotalDevices)
	state("monitored", nh.MonitoredDevices)
	state("good", nh.MonitoredHealthyDevices)
	state("fair", nh.MonitoredFairHealthDevices)
	state("poor", nh.MonitoredPoorHealthDevices)
	state("no_health", nh.NoHealthDevices)
	state("unmonitored", nh.UnMonitoredDevices)
	state("not_applicable", nh.NotApplicableDevices)
	maint := 0
	if len(nh.Response) > 0 {
		maint = nh.Response[len(nh.Response)-1].MaintenanceModeCount
	}
	state("maintenance", maint)
	for _, c := range nh.HealthDistribution {
		cat := attribute.String("category", collector.Label(c.Category))
		if v, ok := collector.V(c.HealthScore); ok && v >= 0 {
			s.Set(mCatScore, dCatScore, "%", v, cat)
		}
		for st, v := range map[string]float64{
			"total": c.TotalCount, "good": c.GoodCount, "fair": c.FairCount,
			"poor": c.BadCount, "no_health": c.NoHealthCount, "third_party": c.ThirdPartyDeviceCount,
		} {
			s.Set(mCatDevices, dCatDevices, unitDevices, v, cat, attribute.String("state", st))
		}
	}
	return nil
}
