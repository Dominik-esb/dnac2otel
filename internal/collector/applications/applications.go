// Package applications exports application health per building site (top N
// applications by usage, ranked over every page of the site up to
// --collector.applications.max-pages). The endpoint needs siteId; sites come from the
// site_health collector, or are fetched here if it has not run yet.
package applications

import (
	"context"
	"slices"
	"sort"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the applications collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "applications" }

// Metric names.
const (
	MHealth     = "dnac_application_health_score"
	MUsage      = "dnac_application_usage_bytes"
	MThroughput = "dnac_application_throughput_bps"
	MLoss       = "dnac_application_packet_loss_percent"
	MLatency    = "dnac_application_latency_milliseconds"
	MJitter     = "dnac_application_jitter_milliseconds"
	MApps       = "dnac_application_count"
	MTruncated  = "dnac_applications_truncated"
)

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	sites := env.Shared.Sites()
	if !slices.ContainsFunc(sites, func(s collector.SiteRef) bool { return s.Type == "building" }) {
		sites = nil
		q := map[string][]string{"siteType": {"building"}, "view": {"site"}}
		res, err := client.GetAllPages[api.SiteHealthSummary](ctx, env.Client, api.PathSiteHealthSummaries, q, client.PageOptions{
			PageSize: api.MaxPageSiteHealthSummaries, Concurrency: env.Concurrency, MaxPages: 500,
		})
		if err != nil {
			return err
		}
		for _, r := range res.Items {
			sites = append(sites, collector.SiteRef{ID: r.ID, Hierarchy: r.SiteHierarchy, Type: strings.ToLower(r.SiteType)})
		}
	}
	n := 0
	var lastErr error
	ok := 0
	for _, st := range sites {
		if st.Type != "building" {
			continue
		}
		if n >= env.Config.ApplicationsMaxSites {
			break
		}
		n++
		res, err := client.GetAllPages[api.NetworkApplication](ctx, env.Client, api.PathNetworkApplications,
			map[string][]string{"siteId": {st.ID}}, client.PageOptions{PageSize: api.MaxPageApplications, MaxPages: env.Config.ApplicationsMaxPages, Concurrency: 1})
		if err != nil {
			env.Soft(api.PathNetworkApplications, err)
			lastErr = err
			continue
		}
		ok++
		apps := res.Items
		// The count is the total the API reports, not what was fetched.
		total := res.Total
		if total < len(apps) {
			total = len(apps)
		}
		truncated := 0.0
		if res.Truncated {
			truncated = 1
			env.Log.Warn("application list truncated by --collector.applications.max-pages; the top N ranking covers only the fetched applications",
				"site", st.Hierarchy, "total", total, "fetched", len(apps))
		}
		sort.Slice(apps, func(a, b int) bool {
			ua, _ := collector.V(apps[a].Usage)
			ub, _ := collector.V(apps[b].Usage)
			return ua > ub
		})
		siteA := attribute.String("site", st.Hierarchy)
		s.Set(MApps, "Applications with data per site (total reported by the API).", "{application}", float64(total), siteA)
		s.Set(MTruncated, "1 if the application list of the site was cut by --collector.applications.max-pages; the top N ranking then covers only the fetched pages.", "", truncated, siteA)
		for idx, a := range apps {
			if idx >= env.Config.ApplicationsTopN {
				break
			}
			at := []attribute.KeyValue{siteA, attribute.String("application", a.ApplicationName), attribute.String("relevance", collector.Label(a.BusinessRelevance))}
			set := func(name, desc, unit string, p *float64) {
				if v, ok := collector.V(p); ok {
					s.Set(name, desc, unit, v, at...)
				}
			}
			set(MHealth, "Application health score (1-10) per site.", "{score}", a.HealthScore)
			set(MUsage, "Application usage per site.", "By", a.Usage)
			set(MThroughput, "Application throughput per site (bits per second).", "{bps}", a.Throughput)
			set(MLoss, "Application packet loss per site.", "%", a.PacketLossPercent)
			set(MLatency, "Application network latency per site.", "ms", a.NetworkLatency)
			set(MJitter, "Application jitter per site.", "ms", a.Jitter)
		}
	}
	if ok == 0 && lastErr != nil {
		return lastErr
	}
	return nil
}
