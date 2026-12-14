// Package fabric exports SD-Access fabric site, virtual network and transit
// health. Many systems have no fabric: empty lists produce only the entity
// count (0).
package fabric

import (
	"context"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the fabric collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "fabric" }

// Metric names.
const (
	MEntities = "dnac_fabric_entities"
	MHealth   = "dnac_fabric_good_health_percent"
	MDevices  = "dnac_fabric_devices"
	MIssues   = "dnac_fabric_issues"
)

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	ok := 0
	var lastErr error
	for _, k := range []struct{ kind, path string }{{"site", api.PathFabricSiteHealth}, {"vn", api.PathVirtualNetworkHealth}, {"transit", api.PathTransitNetworkHealth}} {
		res, err := client.GetAllPages[api.FabricHealth](ctx, env.Client, k.path, nil, client.PageOptions{
			PageSize: api.MaxPageFabric, Concurrency: env.Concurrency, MaxPages: 10,
		})
		if err != nil {
			env.Soft(k.path, err)
			lastErr = err
			continue
		}
		ok++
		kind := attribute.String("kind", k.kind)
		s.Set(MEntities, "Fabric entities with health data, by kind (site, vn, transit).", "{entity}", float64(len(res.Items)), kind)
		for _, r := range res.Items {
			name := attribute.String("name", r.Name)
			if v, ok := collector.V(r.GoodHealthPercentage); ok {
				s.Set(MHealth, "Percentage of fabric devices in good health per fabric entity.", "%", v, kind, name)
			}
			for st, p := range map[string]*float64{"total": r.TotalDeviceCount, "good": r.GoodHealthDeviceCount, "fair": r.FairHealthDeviceCount, "poor": r.PoorHealthDeviceCount} {
				if v, ok := collector.V(p); ok {
					s.Set(MDevices, "Fabric devices per entity and health state.", "{device}", v, kind, name, attribute.String("state", st))
				}
			}
			for pr, p := range map[string]*float64{"p1": r.P1IssueCount, "p2": r.P2IssueCount, "p3": r.P3IssueCount} {
				if v, ok := collector.V(p); ok {
					s.Set(MIssues, "Fabric issues per entity and priority.", "{issue}", v, kind, name, attribute.String("priority", pr))
				}
			}
		}
	}
	if ok == 0 {
		return lastErr
	}
	return nil
}
