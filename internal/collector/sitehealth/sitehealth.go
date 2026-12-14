// Package sitehealth exports per-site health summaries
// (GET /dna/data/api/v1/siteHealthSummaries and .../summaryAnalytics).
package sitehealth

import (
	"context"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the site_health collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "site_health" }

// Metric names.
const (
	MDeviceCount   = "dnac_site_devices"
	MDeviceGoodPct = "dnac_site_devices_good_health_percent"
	MClientCount   = "dnac_site_clients"
	MClientGoodPct = "dnac_site_clients_good_health_percent"
	MUsage         = "dnac_site_client_data_usage_bytes"
	MIssues        = "dnac_site_issues"
	MSites         = "dnac_site_health_sites"
)

type roleFields struct {
	role       string
	count, pct *float64
}

// emit exports one site. Device roles other than "all" are only exported
// with --collector.site_health.device-roles (they multiply the series per site).
func emit(s *snapshot.Snapshot, r api.SiteHealthSummary, base []attribute.KeyValue, withRoles bool) {
	with := func(kv attribute.KeyValue) []attribute.KeyValue {
		return append(slices.Clone(base), kv)
	}
	roles := []roleFields{
		{"all", r.NetworkDeviceCount, r.NetworkDeviceGoodHealthPercentage},
		{"access", r.AccessDeviceCount, r.AccessDeviceGoodHealthPercentage},
		{"core", r.CoreDeviceCount, r.CoreDeviceGoodHealthPercentage},
		{"distribution", r.DistributionDeviceCount, r.DistributionDeviceGoodHealthPercentage},
		{"router", r.RouterDeviceCount, r.RouterDeviceGoodHealthPercentage},
		{"wireless", r.WirelessDeviceCount, r.WirelessDeviceGoodHealthPercentage},
		{"ap", r.APDeviceCount, r.APDeviceGoodHealthPercentage},
		{"wlc", r.WLCDeviceCount, r.WLCDeviceGoodHealthPercentage},
		{"switch", r.SwitchDeviceCount, r.SwitchDeviceGoodHealthPercentage},
	}
	if !withRoles {
		roles = roles[:1]
	}
	for _, rf := range roles {
		a := with(attribute.String("role", rf.role))
		if v, ok := collector.V(rf.count); ok {
			s.Set(MDeviceCount, "Network devices per site and role (site health summary).", "{device}", v, a...)
		}
		if v, ok := collector.V(rf.pct); ok {
			s.Set(MDeviceGoodPct, "Percentage of network devices in good health per site and role.", "%", v, a...)
		}
	}
	types := []roleFields{
		{"all", r.ClientCount, r.ClientGoodHealthPercentage},
		{"wired", r.WiredClientCount, r.WiredClientGoodHealthPercentage},
		{"wireless", r.WirelessClientCount, r.WirelessClientGoodHealthPercentage},
	}
	for _, tf := range types {
		a := with(attribute.String("type", tf.role))
		if v, ok := collector.V(tf.count); ok {
			s.Set(MClientCount, "Clients per site and type (site health summary).", "{client}", v, a...)
		}
		if v, ok := collector.V(tf.pct); ok {
			s.Set(MClientGoodPct, "Percentage of clients in good health per site and type.", "%", v, a...)
		}
	}
	if v, ok := collector.V(r.ClientDataUsage); ok {
		s.Set(MUsage, "Client data usage per site in the summary window.", "By", v, base...)
	}
	for p, ptr := range map[string]*float64{"p1": r.P1IssueCount, "p2": r.P2IssueCount, "p3": r.P3IssueCount, "p4": r.P4IssueCount} {
		if v, ok := collector.V(ptr); ok {
			s.Set(MIssues, "Open issues per site and priority (site health summary).", "{issue}", v, with(attribute.String("priority", p))...)
		}
	}
}

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	types := env.Config.SiteHealthSiteTypes
	// Only the configured site types are requested (siteType filter), which
	// keeps the number of 20-row pages low on large deployments.
	res, err := client.GetAllPages[api.SiteHealthSummary](ctx, env.Client, api.PathSiteHealthSummaries,
		map[string][]string{"siteType": types}, client.PageOptions{
			PageSize: api.MaxPageSiteHealthSummaries, Concurrency: env.Concurrency, MaxPages: 500,
		})
	if err != nil {
		return err
	}
	var refs []collector.SiteRef
	perType := map[string]int{}
	for _, r := range res.Items {
		st := strings.ToLower(r.SiteType)
		refs = append(refs, collector.SiteRef{ID: r.ID, Hierarchy: r.SiteHierarchy, Type: st})
		perType[collector.Label(st)]++
		if !slices.Contains(types, st) {
			continue
		}
		// Areas can be nested deeply (zones, rooms modelled as areas); only
		// areas down to --collector.site_health.max-depth are exported.
		// Buildings and floors are exported whenever their type is selected.
		if max := env.Config.SiteHealthMaxDepth; st == "area" && max > 0 && strings.Count(r.SiteHierarchy, "/")+1 > max {
			continue
		}
		emit(s, r, []attribute.KeyValue{
			attribute.String("site", r.SiteHierarchy),
			attribute.String("site_type", collector.Label(st)),
			attribute.String("site_id", r.ID),
		}, env.Config.SiteHealthDeviceRoles)
	}
	for t, n := range perType {
		s.Set(MSites, "Sites with health data, by site type.", "{site}", float64(n), attribute.String("site_type", t))
	}
	env.Shared.SetSites(refs)

	var sum api.SiteHealthAnalytics
	if err := env.Client.Get(ctx, api.PathSiteHealthAnalytics, nil, &sum); err != nil {
		env.Soft(api.PathSiteHealthAnalytics, err)
		return nil
	}
	emit(s, sum.Response, []attribute.KeyValue{
		attribute.String("site", "Global"),
		attribute.String("site_type", "global"),
		attribute.String("site_id", ""),
	}, env.Config.SiteHealthDeviceRoles)
	return nil
}
