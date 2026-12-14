package mock

import (
	"math"
	"strings"

	"github.com/Dominik-esb/dnac2otel/internal/api"
)

func under(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func good(v *float64) bool { return v != nil && *v >= 8 }

type counter struct{ n, good float64 }

func (c *counter) add(isGood bool) {
	c.n++
	if isGood {
		c.good++
	}
}

func pct(c counter) *float64 {
	if c.n == 0 {
		return nil
	}
	return f(math.Round(c.good / c.n * 100))
}

func cnt(v float64) *float64 { return f(v) }

// siteSummary aggregates devices, clients and issues below a site.
func (d *Dataset) siteSummary(st *Site) api.SiteHealthSummary {
	var all, access, core, dist, router, wireless, ap, wlc, sw counter
	for _, dev := range d.Devices {
		if st != nil && !under(dev.SiteHierarchy, st.Hierarchy) {
			continue
		}
		var hs *float64
		if dev.MetricsDetails != nil {
			hs = dev.MetricsDetails.OverallHealthScore
		}
		g := good(hs)
		all.add(g)
		switch {
		case dev.DeviceFamily == "Unified AP":
			ap.add(g)
			wireless.add(g)
		case dev.DeviceFamily == "Wireless Controller":
			wlc.add(g)
			wireless.add(g)
		case dev.DeviceFamily == "Routers":
			router.add(g)
		case dev.DeviceFamily == "Switches and Hubs":
			sw.add(g)
			switch dev.DeviceRole {
			case "ACCESS":
				access.add(g)
			case "CORE":
				core.add(g)
			case "DISTRIBUTION":
				dist.add(g)
			}
		}
	}
	var clients, wired, wl counter
	var usage float64
	for _, c := range d.Clients {
		// Health summaries count connected clients, not the 24-hour list.
		if c.ConnectionStatus != "connected" || (st != nil && !under(c.SiteHierarchy, st.Hierarchy)) {
			continue
		}
		var hs *float64
		if c.Health != nil {
			hs = c.Health.OverallScore
		}
		g := good(hs)
		clients.add(g)
		if c.Type == "Wireless" {
			wl.add(g)
		} else {
			wired.add(g)
		}
		if c.Traffic != nil && c.Traffic.Usage != nil {
			usage += *c.Traffic.Usage
		}
	}
	var p [5]float64
	var issues float64
	for _, is := range d.Issues {
		if is.Status != "ACTIVE" {
			continue
		}
		if st != nil && (is.SiteHierarchy == nil || !under(*is.SiteHierarchy, st.Hierarchy)) {
			continue
		}
		issues++
		if len(is.Priority) == 2 && is.Priority[1] >= '1' && is.Priority[1] <= '4' {
			p[is.Priority[1]-'0']++
		}
	}
	out := api.SiteHealthSummary{
		NetworkDeviceCount: cnt(all.n), NetworkDeviceGoodHealthCount: cnt(all.good), NetworkDeviceGoodHealthPercentage: pct(all),
		ClientCount: cnt(clients.n), ClientGoodHealthCount: cnt(clients.good), ClientGoodHealthPercentage: pct(clients),
		WiredClientCount: cnt(wired.n), WiredClientGoodHealthCount: cnt(wired.good), WiredClientGoodHealthPercentage: pct(wired),
		WirelessClientCount: cnt(wl.n), WirelessClientGoodHealthCount: cnt(wl.good), WirelessClientGoodHealthPercentage: pct(wl),
		AccessDeviceCount: cnt(access.n), AccessDeviceGoodHealthCount: cnt(access.good), AccessDeviceGoodHealthPercentage: pct(access),
		CoreDeviceCount: cnt(core.n), CoreDeviceGoodHealthCount: cnt(core.good), CoreDeviceGoodHealthPercentage: pct(core),
		DistributionDeviceCount: cnt(dist.n), DistributionDeviceGoodHealthCount: cnt(dist.good), DistributionDeviceGoodHealthPercentage: pct(dist),
		RouterDeviceCount: cnt(router.n), RouterDeviceGoodHealthCount: cnt(router.good), RouterDeviceGoodHealthPercentage: pct(router),
		WirelessDeviceCount: cnt(wireless.n), WirelessDeviceGoodHealthCount: cnt(wireless.good), WirelessDeviceGoodHealthPercentage: pct(wireless),
		APDeviceCount: cnt(ap.n), APDeviceGoodHealthCount: cnt(ap.good), APDeviceGoodHealthPercentage: pct(ap),
		WLCDeviceCount: cnt(wlc.n), WLCDeviceGoodHealthCount: cnt(wlc.good), WLCDeviceGoodHealthPercentage: pct(wlc),
		SwitchDeviceCount: cnt(sw.n), SwitchDeviceGoodHealthCount: cnt(sw.good), SwitchDeviceGoodHealthPercentage: pct(sw),
		ClientDataUsage: cnt(usage), IssueCount: cnt(issues),
		P1IssueCount: cnt(p[1]), P2IssueCount: cnt(p[2]), P3IssueCount: cnt(p[3]), P4IssueCount: cnt(p[4]),
	}
	if st != nil {
		out.ID, out.SiteHierarchy, out.SiteHierarchyID, out.SiteType = st.ID, st.Hierarchy, st.HierarchyID, st.Type
	}
	return out
}

// networkHealth builds the overall network health answer.
func (d *Dataset) networkHealth() api.NetworkHealth {
	type cat struct {
		name                         string
		total, good, fair, bad, none float64
		sum                          float64
	}
	cats := map[string]*cat{}
	order := []string{"Access", "Distribution", "Core", "Router", "Wireless"}
	for _, n := range order {
		cats[n] = &cat{name: n}
	}
	var out api.NetworkHealth
	var goodN, fairN, badN, noneN, maint int
	var scoreSum float64
	for _, dev := range d.Devices {
		var c *cat
		switch {
		case dev.DeviceFamily == "Unified AP" || dev.DeviceFamily == "Wireless Controller":
			c = cats["Wireless"]
		case dev.DeviceFamily == "Routers":
			c = cats["Router"]
		case dev.DeviceRole == "CORE":
			c = cats["Core"]
		case dev.DeviceRole == "DISTRIBUTION":
			c = cats["Distribution"]
		default:
			c = cats["Access"]
		}
		c.total++
		if dev.MaintenanceModeEnabled {
			maint++
		}
		var hs *float64
		if dev.MetricsDetails != nil {
			hs = dev.MetricsDetails.OverallHealthScore
		}
		switch {
		case hs == nil:
			c.none++
			noneN++
			continue
		case *hs >= 8:
			c.good++
			goodN++
		case *hs >= 4:
			c.fair++
			fairN++
		default:
			c.bad++
			badN++
		}
		c.sum += *hs
		scoreSum += *hs
	}
	monitored := goodN + fairN + badN
	score := 0
	if monitored > 0 {
		score = int(math.Round(float64(goodN) / float64(monitored) * 100))
	}
	out.Response = []api.NetworkHealthPoint{{
		Time: d.Generated.UTC().Format("2006-01-02T15:04:05.000+0000"), HealthScore: &score,
		TotalCount: len(d.Devices), GoodCount: goodN, FairCount: fairN, BadCount: badN, NoHealthCount: noneN,
		MaintenanceModeCount: maint, TimeinMillis: d.Generated.UnixMilli(),
	}}
	out.MeasuredBy = "global"
	out.LatestHealthScore = &score
	out.MonitoredDevices = monitored
	out.MonitoredHealthyDevices = goodN
	out.MonitoredUnHealthyDevices = fairN + badN
	out.MonitoredPoorHealthDevices = badN
	out.MonitoredFairHealthDevices = fairN
	out.NoHealthDevices = noneN
	out.TotalDevices = len(d.Devices)
	out.HealthContributingDevices = monitored
	for _, n := range order {
		c := cats[n]
		if c.total == 0 {
			continue
		}
		mon := c.good + c.fair + c.bad
		hd := api.HealthDistribution{
			Category: c.name, TotalCount: c.total, GoodCount: c.good, FairCount: c.fair, BadCount: c.bad, NoHealthCount: c.none,
			GoodPercentage: math.Round(c.good / c.total * 100), FairPercentage: math.Round(c.fair / c.total * 100),
			BadPercentage: math.Round(c.bad / c.total * 100), NoHealthPercentage: math.Round(c.none / c.total * 100),
		}
		if mon > 0 {
			hd.HealthScore = f(math.Round(c.good / mon * 100))
		}
		out.HealthDistribution = append(out.HealthDistribution, hd)
	}
	return out
}

// clientHealth builds the overall client health answer.
func (d *Dataset) clientHealth() api.ClientHealth {
	type agg struct{ total, poor, fair, good, idle, nodata, new, maint float64 }
	by := map[string]*agg{"ALL": {}, "WIRED": {}, "WIRELESS": {}}
	for _, c := range d.Clients {
		if c.ConnectionStatus != "connected" {
			continue
		}
		t := "WIRED"
		if c.Type == "Wireless" {
			t = "WIRELESS"
		}
		for _, a := range []*agg{by["ALL"], by[t]} {
			a.total++
			var hs float64
			if c.Health != nil && c.Health.OverallScore != nil {
				hs = *c.Health.OverallScore
			}
			switch {
			case c.ConnectionStatus != "connected" && hs == 0:
				a.idle++
			case hs == 0:
				a.nodata++
			case hs >= 8:
				a.good++
			case hs >= 4:
				a.fair++
			default:
				a.poor++
			}
		}
	}
	site := api.ClientHealthSite{SiteID: "global"}
	start, end := d.Generated.Add(-5*60e9).UnixMilli(), d.Generated.UnixMilli()
	for _, t := range []string{"ALL", "WIRED", "WIRELESS"} {
		a := by[t]
		score := -1.0
		if mon := a.good + a.fair + a.poor; mon > 0 {
			score = math.Round(a.good / mon * 100)
		}
		sd := api.ScoreDetail{
			ScoreCategory: api.ScoreCategory{ScoreCategory: "CLIENT_TYPE", Value: t},
			ScoreValue:    f(score), ClientCount: i(int(a.total)), ClientUniqueCount: i(int(a.total)),
			MaintenanceAffectedClientCount: i(0), Starttime: start, Endtime: end,
		}
		if t != "ALL" {
			for _, kv := range []struct {
				k string
				v float64
			}{{"POOR", a.poor}, {"FAIR", a.fair}, {"GOOD", a.good}, {"IDLE", a.idle}, {"NODATA", a.nodata}, {"NEW", a.new}} {
				sd.ScoreList = append(sd.ScoreList, api.ScoreDetail{
					ScoreCategory: api.ScoreCategory{ScoreCategory: "SCORE_TYPE", Value: kv.k},
					ScoreValue:    f(-1), ClientCount: i(int(kv.v)), ClientUniqueCount: i(int(kv.v)),
					MaintenanceAffectedClientCount: i(0), Starttime: start, Endtime: end,
				})
			}
		}
		site.ScoreDetail = append(site.ScoreDetail, sd)
	}
	return api.ClientHealth{Response: []api.ClientHealthSite{site}}
}
