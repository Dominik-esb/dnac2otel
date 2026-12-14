// Command dashgen generates the Grafana dashboards in grafana/dashboards.
//
//	go run ./tools/dashgen -out grafana/dashboards
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// le formats a bucket bound the way Prometheus stores it for OTLP histograms.
func le(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if *leDecimal && !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

var leDecimal = flag.Bool("le-decimal", false, "format integer le values with .0 (Prometheus 3 normalisation)")

func main() {
	out := flag.String("out", "grafana/dashboards", "output directory")
	flag.Parse()
	boards := map[string]obj{
		"client-health.json":   clientHealth(),
		"network-health.json":  networkHealth(),
		"sites.json":           sites(),
		"issues-services.json": issuesServices(),
		"platform.json":        platform(),
		"exporter-health.json": exporterHealth(),
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	for name, b := range boards {
		data, err := json.MarshalIndent(b, "", "  ")
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(*out, name), append(data, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Println("wrote", filepath.Join(*out, name))
	}
}

// Client selectors. dnac_clients has every label; distributions have no
// SSID; onboarding failures have no band; roaming is per site only.
const (
	cs = `site=~"$site",type=~"$type",band=~"$band",ssid=~"$ssid"`
	hs = `site=~"$site",type=~"$type",band=~"$band"`
	fs = `site=~"$site",type=~"$type",ssid=~"$ssid"`
	rs = `site=~"$site"`
)

func bucket(metric, sel string, bound string) string {
	return fmt.Sprintf(`sum(%s_bucket{%s,le="%s"})`, metric, sel, bound)
}

func clientHealth() obj {
	g := &grid{}
	h := "dnac_clients_health_score"
	ov := hs
	good := fmt.Sprintf("(%s - %s)", bucket(h, ov, le(10)), bucket(h, ov, le(7)))
	fair := fmt.Sprintf("(%s - %s)", bucket(h, ov, le(7)), bucket(h, ov, le(3)))
	poor := fmt.Sprintf("(%s - %s)", bucket(h, ov, le(3)), bucket(h, ov, le(0)))
	monitored := fmt.Sprintf("(%s - %s)", bucket(h, ov, "+Inf"), bucket(h, ov, le(0)))
	// No data: clients in the window without a score (nulls are not exported
	// as 0) or with score 0.
	nodata := fmt.Sprintf("(sum(dnac_clients{%s}) - %s)", hs, monitored)
	const win = " (last 10 min)"
	const winDesc = " Clients seen in the collector window (--collector.clients.window, default 10m)."

	g.row("Overview")
	g.add(stat("Wireless client health", "Percentage of wireless clients in good health (client-health API).", "percent", pctHealth,
		qi(`dnac_client_health_score_percent{type="wireless"}`, "")), 4, 4)
	g.add(stat("Wired client health", "Percentage of wired clients in good health (client-health API).", "percent", pctHealth,
		qi(`dnac_client_health_score_percent{type="wired"}`, "")), 4, 4)
	g.add(stat("Healthy clients (filtered)", "Clients with health score 8-10 among clients with a score, for the selected site/type/band (SSID does not apply).", "percent", pctHealth,
		qi("100 * "+good+" / "+monitored, "")), 4, 4)
	g.add(stat("Total clients"+win, "Clients in the client list for the selection."+winDesc, "short", plain, qi(`sum(dnac_clients{`+cs+`})`, "")), 3, 4)
	g.add(stat("Active"+win, "Connected clients."+winDesc, "short", thresholds(thr{"green", nil}), qi(`sum(dnac_clients{`+cs+`,status="connected"}) or vector(0)`, "")), 3, 4)
	g.add(stat("Inactive"+win, "Clients that disconnected within the window (failed or left)."+winDesc, "short", thresholds(thr{"text", nil}), qi(`sum(dnac_clients{`+cs+`,status="disconnected"}) or vector(0)`, "")), 3, 4)
	g.add(stat("New", "Clients in the NEW score category (client-health API, all sites).", "short", plain, qi(`sum(dnac_client_health_category_clients{category="new",type=~"wired|wireless"}) or vector(0)`, "")), 3, 4)

	g.row("Onboarding and connectivity")
	g.add(bargauge("Onboarding funnel"+win, "Clients in the window, clients that are connected or still connecting, and clients that are not connected and report a failure reason."+winDesc, "short", plain, true,
		qi(`sum(dnac_clients{`+cs+`})`, "Clients"),
		qi(`sum(dnac_clients{`+cs+`,status="connected"}) or vector(0)`, "Connected"),
		qi(`sum(dnac_clients{`+cs+`,status="connecting"}) or vector(0)`, "Connecting"),
		qi(`sum(dnac_clients_onboarding_failures{`+fs+`}) or vector(0)`, "Failed onboarding")), 8, 7)
	g.add(bargauge("Onboarding failures by stage"+win, "Failed clients by the stage that failed (association, authentication, DHCP, other)."+winDesc, "short",
		thresholds(thr{"red", nil}), true, qi(`sum by (stage) (dnac_clients_onboarding_failures{`+fs+`})`, "{{stage}}")), 8, 7)
	conn := bargauge("Connectivity (health score)"+win, "Clients by health score: good 8-10, fair 4-7, poor 1-3, no data (no score reported)."+winDesc, "short", plain, true,
		qi(good, "Good"), qi(fair, "Fair"), qi(poor, "Poor"), qi(nodata, "No data"))
	conn["fieldConfig"].(obj)["overrides"] = []obj{
		colorOverride("Good", "green"), colorOverride("Fair", "orange"), colorOverride("Poor", "red"), colorOverride("No data", "text"),
	}
	conn["fieldConfig"].(obj)["defaults"].(obj)["color"] = obj{"mode": "fixed", "fixedColor": "blue"}
	g.add(conn, 8, 7)

	g.row("Distributions")
	g.add(histogram("Onboarding time", "Time from association to IP address for onboarded clients. Fail = clients whose onboarding failed.",
		"dnac_clients_onboarding_duration_seconds", hs,
		map[string]string{le(2): "< 2 s", le(4): "2-4 s", le(6): "4-6 s", le(8): "6-8 s", le(10): "8-10 s", "+Inf": "> 10 s", "Fail": "Fail"},
		map[string]string{le(10): "orange", "+Inf": "red", "Fail": "dark-red"},
		qi(`sum(dnac_clients_onboarding_failures{`+fs+`}) or vector(0)`, "Fail")), 6, 8)
	g.add(histogram("RSSI", "Wireless client RSSI, Catalyst Center buckets. Red/orange bars are the poor zone.",
		"dnac_clients_rssi_dbm", hs,
		map[string]string{le(-72): "< -72 dBm", le(-65): "-72 to -65", le(-55): "-64 to -55", le(-45): "-54 to -45", "+Inf": "> -45 dBm"},
		map[string]string{le(-72): "red", le(-65): "orange", le(-55): "green", le(-45): "green", "+Inf": "green"}), 6, 8)
	g.add(histogram("SNR", "Wireless client SNR, Catalyst Center buckets. Red/orange bars are the poor zone.",
		"dnac_clients_snr_db", hs,
		map[string]string{le(9): "< 10 dB", le(14): "10-14", le(19): "15-19", le(39): "20-39", "+Inf": ">= 40 dB"},
		map[string]string{le(9): "red", le(14): "orange", le(19): "yellow", le(39): "green", "+Inf": "green"}), 6, 8)
	g.add(histogram("Connection speed", "Client data rate / link speed in Mbps.", "dnac_clients_data_rate_mbps", hs,
		map[string]string{le(12): "<= 12", le(54): "12-54", le(200): "54-200", le(600): "200-600", le(1200): "600-1200", "+Inf": "> 1200"},
		map[string]string{le(12): "red", le(54): "orange"}), 6, 8)

	g.row("Site analytics")
	site := func(expr string) string { return expr }
	// Onboarding success = connected / (connected + failed) in the window.
	onbOK := `sum by (site) (dnac_clients{` + fs + `,status="connected"})`
	onbFail := `(sum by (site) (dnac_clients_onboarding_failures{` + fs + `}) or (0 * ` + onbOK + `))`
	onbPct := "100 * " + onbOK + " / (" + onbOK + " + " + onbFail + ")"
	onbDur := `sum by (site) (dnac_clients_onboarding_duration_seconds_sum{` + hs + `}) / sum by (site) (dnac_clients_onboarding_duration_seconds_count{` + hs + `})`
	speed := `sum by (site) (dnac_clients_data_rate_mbps_sum{` + hs + `}) / sum by (site) (dnac_clients_data_rate_mbps_count{` + hs + `})`
	roamPct := `100 * sum by (site) (dnac_clients_roaming_successes{` + rs + `}) / sum by (site) (dnac_clients_roaming_attempts{` + rs + `}) > -1`
	roamDur := `sum by (site) (dnac_clients_roaming_duration_seconds_sum{` + rs + `}) / sum by (site) (dnac_clients_roaming_duration_seconds_count{` + rs + `})`
	t := table("Sites"+win, "Client KPIs per site (site depth set by --collector.clients.site-depth). Onboarding success = connected / (connected + failed)."+winDesc,
		map[string]string{"site": "Site", "Value #A": "Clients", "Value #B": "Onboarding success", "Value #C": "Onboarding time",
			"Value #D": "Connection speed (Mbps)", "Value #E": "Roaming success", "Value #F": "Roaming time"},
		map[string]string{"Onboarding success": "percent", "Onboarding time": "s", "Roaming success": "percent", "Roaming time": "s", "Connection speed (Mbps)": "short"},
		qt(`sum by (site) (dnac_clients{`+cs+`})`), qt(site(onbPct)), qt(onbDur), qt(speed), qt(roamPct), qt(roamDur))
	colorCells(t, "Onboarding success", thresholds(thr{"red", nil}, thr{"orange", 85}, thr{"green", 95}))
	g.add(t, 24, 8)
	g.add(bargauge("Lowest onboarding success", "Bottom 3 sites by onboarding success.", "percent", thresholds(thr{"red", nil}, thr{"orange", 85}, thr{"green", 95}), true,
		qi("bottomk(3, "+onbPct+")", "{{site}}")), 5, 6)
	g.add(bargauge("Slowest onboarding", "Top 3 sites by average onboarding time.", "s", thresholds(thr{"green", nil}, thr{"orange", 4}, thr{"red", 8}), true,
		qi("topk(3, "+onbDur+")", "{{site}}")), 5, 6)
	g.add(bargauge("Lowest connection speed", "Bottom 3 sites by average data rate.", "short", thresholds(thr{"red", nil}, thr{"orange", 50}, thr{"green", 100}), true,
		qi("bottomk(3, "+speed+")", "{{site}}")), 5, 6)
	g.add(bargauge("Lowest roaming success", "Bottom 3 sites by roaming success.", "percent", thresholds(thr{"red", nil}, thr{"orange", 90}, thr{"green", 97}), true,
		qi("bottomk(3, "+roamPct+")", "{{site}}")), 5, 6)
	g.add(bargauge("Slowest roaming", "Top 3 sites by average roaming time.", "s", thresholds(thr{"green", nil}, thr{"orange", 0.5}, thr{"red", 1}), true,
		qi("topk(3, "+roamDur+")", "{{site}}")), 4, 6)

	g.row("Trends and failures")
	g.add(timeseries("Client health score", "Client-health API score over time.", "percent",
		q(`dnac_client_health_score_percent`, "{{type}}"), q("100 * "+good+" / "+monitored, "selection (client list)")), 12, 8)
	g.add(stacked(timeseries("Clients by status", "Clients over time by connection status.", "short",
		q(`sum by (status) (dnac_clients{`+cs+`})`, "{{status}}"))), 12, 8)
	g.add(bargauge("Top failure reasons", "Clients by latest failure reason (top N, rest as other).", "short", thresholds(thr{"orange", nil}), true,
		qi(`sort_desc(sum by (reason) (dnac_clients_failure_reasons{type=~"$type"}))`, "{{reason}}")), 12, 8)
	g.add(histogram("Onboarding step durations", "Association, authentication and DHCP durations, all steps combined (by client type only, no site).",
		"dnac_clients_onboarding_step_duration_seconds", `type=~"$type"`,
		map[string]string{le(0.5): "< 0.5 s", le(1): "0.5-1 s", le(2): "1-2 s", le(5): "2-5 s", "+Inf": "> 5 s"},
		map[string]string{le(5): "orange", "+Inf": "red"}), 12, 8)

	vars := []obj{
		labelVar("site", "Site", "dnac_clients", "site", true),
		labelVar("type", "Type", "dnac_clients", "type", true),
		labelVar("band", "Band", "dnac_clients", "band", true),
		withDesc(labelVar("ssid", "SSID", "dnac_clients", "ssid", true), "Applies to client counts and onboarding failures; distributions have no SSID label."),
	}
	return dashboard("dnac2otel-client-health", "Catalyst Center / Client Health",
		"Rebuild of the Catalyst Center Client Health page from dnac2otel metrics.", []string{"clients"}, vars, g)
}

func withDesc(v obj, d string) obj { v["description"] = d; return v }

func colorOverride(name, color string) obj {
	return obj{"matcher": obj{"id": "byName", "options": name}, "properties": []obj{{"id": "color", "value": obj{"mode": "fixed", "fixedColor": color}}}}
}

func networkHealth() obj {
	g := &grid{}
	dsel := `site=~"$site",family=~"$family",role=~"$role"`
	g.row("Overview")
	g.add(stat("Network health", "Overall network health score.", "percent", pctHealth, qi(`dnac_network_health_score_percent`, "")), 4, 4)
	g.add(stat("Devices", "Devices in the selection.", "short", plain, qi(`sum(dnac_devices{`+dsel+`})`, "")), 4, 4)
	g.add(stat("Good", "Devices with health 8-10.", "short", thresholds(thr{"green", nil}), qi(`sum(dnac_devices{`+dsel+`,health="good"}) or vector(0)`, "")), 3, 4)
	g.add(stat("Fair", "Devices with health 4-7.", "short", thresholds(thr{"orange", nil}), qi(`sum(dnac_devices{`+dsel+`,health="fair"}) or vector(0)`, "")), 3, 4)
	g.add(stat("Poor", "Devices with health 1-3.", "short", thresholds(thr{"red", nil}), qi(`sum(dnac_devices{`+dsel+`,health="poor"}) or vector(0)`, "")), 3, 4)
	g.add(stat("No data", "Devices without a health score.", "short", thresholds(thr{"text", nil}), qi(`sum(dnac_devices{`+dsel+`,health="no_data"}) or vector(0)`, "")), 3, 4)
	g.add(stat("Maintenance", "Devices in maintenance mode.", "short", thresholds(thr{"blue", nil}), qi(`sum(dnac_devices_maintenance{site=~"$site",family=~"$family"}) or vector(0)`, "")), 4, 4)

	g.row("Health by category, role and family")
	g.add(bargauge("Health score by category", "Network health score per device category (share of devices in good health). Red < 40, orange < 70, green >= 70, the 1-3 / 4-7 / 8-10 bands of Catalyst Center scaled to percent.", "percent", pctHealth, true,
		qi(`dnac_network_health_category_score_percent`, "{{category}}")), 8, 8)
	hb := piechart("Devices by health", "Devices by health bucket.", "short", qi(`sum by (health) (dnac_devices{`+dsel+`})`, "{{health}}"))
	hb["fieldConfig"].(obj)["overrides"] = []obj{colorOverride("good", "green"), colorOverride("fair", "orange"), colorOverride("poor", "red"), colorOverride("no_data", "text")}
	g.add(hb, 6, 8)
	reachColors := []obj{colorOverride("reachable", "green"), colorOverride("up", "green"), colorOverride("ping_reachable", "orange"),
		colorOverride("unreachable", "red"), colorOverride("down", "red"), colorOverride("unknown", "text")}
	rp := bargauge("Device reachability", "Devices by Assurance reachability (reachabilityHealthStatus).", "short", plain, true,
		qi(`sum by (reachability) (dnac_devices{`+dsel+`})`, "{{reachability}}"))
	rp["fieldConfig"].(obj)["overrides"] = reachColors
	g.add(rp, 5, 8)
	cp := bargauge("Device communication state", "Devices by inventory communication state (communicationState): reachable over the management protocol, ping only, or not at all.", "short", plain, true,
		qi(`sum by (communication_state) (dnac_devices_communication_state{site=~"$site",family=~"$family"})`, "{{communication_state}}"))
	cp["fieldConfig"].(obj)["overrides"] = reachColors
	g.add(cp, 5, 8)
	g.add(stacked(withBars(timeseries("Devices by role and health", "", "short", q(`sum by (role, health) (dnac_devices{`+dsel+`})`, "{{role}} {{health}}")))), 12, 8)
	g.add(bargauge("Devices by family", "", "short", plain, true, qi(`sum by (family) (dnac_devices{`+dsel+`})`, "{{family}}")), 12, 8)

	g.row("Sites")
	t := table("Devices per site", "Device health per site (site depth set by --collector.devices.site-depth).",
		map[string]string{"site": "Site", "Value #A": "Devices", "Value #B": "Good", "Value #C": "Poor", "Value #D": "Unreachable", "Value #E": "Maintenance", "Value #F": "Good %"},
		map[string]string{"Good %": "percent"},
		qt(`sum by (site) (dnac_devices{`+dsel+`})`),
		qt(`sum by (site) (dnac_devices{`+dsel+`,health="good"})`),
		qt(`sum by (site) (dnac_devices{`+dsel+`,health="poor"}) or 0 * sum by (site) (dnac_devices{`+dsel+`})`),
		qt(`sum by (site) (dnac_devices{`+dsel+`,reachability=~"unreachable|down"}) or 0 * sum by (site) (dnac_devices{`+dsel+`})`),
		qt(`sum by (site) (dnac_devices_maintenance{site=~"$site",family=~"$family"}) or 0 * sum by (site) (dnac_devices{`+dsel+`})`),
		qt(`100 * sum by (site) (dnac_devices{`+dsel+`,health="good"}) / sum by (site) (dnac_devices{`+dsel+`,health!="no_data"})`))
	colorCells(t, "Good %", pctHealth)
	g.add(t, 24, 8)

	g.row("Wireless RF (access point radios)")
	rf := `site=~"$site",band=~"$band"`
	g.add(stat("AP radios", "Radios in the selection.", "short", plain, qi(`sum(dnac_ap_radios{`+rf+`})`, "")), 4, 8)
	g.add(histogram("Noise floor", "AP radio noise (dBm). Above -85 dBm is noisy.", "dnac_ap_radio_noise_dbm", rf,
		map[string]string{le(-95): "<= -95", le(-90): "-95 to -90", le(-85): "-90 to -85", le(-80): "-85 to -80", "+Inf": "> -80"},
		map[string]string{le(-80): "orange", "+Inf": "red"}), 7, 8)
	pct := map[string]string{le(20): "0-20%", le(40): "20-40%", le(60): "40-60%", le(80): "60-80%", "+Inf": "80-100%"}
	hot := map[string]string{le(60): "orange", le(80): "red", "+Inf": "red"}
	g.add(histogram("Interference", "AP radio interference (%).", "dnac_ap_radio_interference_percent", rf, pct, hot), 6, 8)
	g.add(histogram("Channel utilisation", "AP radio channel utilisation (%).", "dnac_ap_radio_utilization_percent", rf, pct, hot), 7, 8)
	g.add(table("RF per site and band", "Average radio metrics per site and band.",
		map[string]string{"site": "Site", "band": "Band", "Value #A": "Radios", "Value #B": "Avg noise (dBm)", "Value #C": "Avg interference", "Value #D": "Avg utilisation", "Value #E": "Clients"},
		map[string]string{"Avg interference": "percent", "Avg utilisation": "percent"},
		qt(`sum by (site, band) (dnac_ap_radios{`+rf+`})`),
		qt(`sum by (site, band) (dnac_ap_radio_noise_dbm_sum{`+rf+`}) / sum by (site, band) (dnac_ap_radio_noise_dbm_count{`+rf+`})`),
		qt(`sum by (site, band) (dnac_ap_radio_interference_percent_sum{`+rf+`}) / sum by (site, band) (dnac_ap_radio_interference_percent_count{`+rf+`})`),
		qt(`sum by (site, band) (dnac_ap_radio_utilization_percent_sum{`+rf+`}) / sum by (site, band) (dnac_ap_radio_utilization_percent_count{`+rf+`})`),
		qt(`sum by (site, band) (dnac_ap_radio_clients{`+rf+`})`)), 24, 8)

	g.row("Trends")
	g.add(timeseries("Network health score", "", "percent", q(`dnac_network_health_score_percent`, "overall"), q(`dnac_network_health_category_score_percent`, "{{category}}")), 12, 8)
	g.add(timeseries("CPU and memory (average by family)", "", "percent",
		q(`sum by (family) (dnac_devices_cpu_utilization_percent_sum{family=~"$family"}) / sum by (family) (dnac_devices_cpu_utilization_percent_count{family=~"$family"})`, "CPU {{family}}"),
		q(`sum by (family) (dnac_devices_memory_utilization_percent_sum{family=~"$family"}) / sum by (family) (dnac_devices_memory_utilization_percent_count{family=~"$family"})`, "memory {{family}}")), 12, 8)

	vars := []obj{
		labelVar("site", "Site", "dnac_devices", "site", true),
		labelVar("family", "Family", "dnac_devices", "family", true),
		labelVar("role", "Role", "dnac_devices", "role", true),
		labelVar("band", "Band", "dnac_ap_radios", "band", true),
	}
	return dashboard("dnac2otel-network-health", "Catalyst Center / Network Health",
		"Network device health, health by role and family, per-site view and AP RF.", []string{"network"}, vars, g)
}

func withBars(p obj) obj {
	p["fieldConfig"].(obj)["defaults"].(obj)["custom"].(obj)["drawStyle"] = "bars"
	return p
}

func sites() obj {
	g := &grid{}
	st := `site_type=~"$site_type"`
	g.row("All sites")
	t := table("Sites", "Network and client health per site (site health summaries). Filter with the site type variable.",
		map[string]string{"site": "Site", "site_type": "Type", "Value #A": "Network health", "Value #B": "Client health", "Value #C": "Devices",
			"Value #D": "Clients", "Value #E": "Issues", "Value #F": "P1", "Value #G": "P2", "Value #H": "Data usage"},
		map[string]string{"Network health": "percent", "Client health": "percent", "Data usage": "bytes"},
		qt(`max by (site, site_type) (dnac_site_devices_good_health_percent{`+st+`,role="all"})`),
		qt(`max by (site, site_type) (dnac_site_clients_good_health_percent{`+st+`,type="all"})`),
		qt(`max by (site, site_type) (dnac_site_devices{`+st+`,role="all"})`),
		qt(`max by (site, site_type) (dnac_site_clients{`+st+`,type="all"})`),
		qt(`sum by (site, site_type) (dnac_site_issues{`+st+`})`),
		qt(`max by (site, site_type) (dnac_site_issues{`+st+`,priority="p1"})`),
		qt(`max by (site, site_type) (dnac_site_issues{`+st+`,priority="p2"})`),
		qt(`max by (site, site_type) (dnac_site_client_data_usage_bytes{`+st+`})`))
	colorCells(t, "Network health", pctHealth)
	colorCells(t, "Client health", pctHealth)
	colorCells(t, "P1", thresholds(thr{"transparent", nil}, thr{"red", 1}))
	g.add(t, 24, 10)

	sel := `site=~"$site"`
	g.row("Site: $site")
	g.add(stat("Network health", "", "percent", pctHealth, qi(`avg(dnac_site_devices_good_health_percent{`+sel+`,role="all"})`, "")), 4, 4)
	g.add(stat("Client health", "", "percent", pctHealth, qi(`avg(dnac_site_clients_good_health_percent{`+sel+`,type="all"})`, "")), 4, 4)
	g.add(stat("Wired client health", "", "percent", pctHealth, qi(`avg(dnac_site_clients_good_health_percent{`+sel+`,type="wired"})`, "")), 4, 4)
	g.add(stat("Wireless client health", "", "percent", pctHealth, qi(`avg(dnac_site_clients_good_health_percent{`+sel+`,type="wireless"})`, "")), 4, 4)
	g.add(stat("Devices", "", "short", plain, qi(`sum(dnac_site_devices{`+sel+`,role="all"})`, "")), 2, 4)
	g.add(stat("Clients", "", "short", plain, qi(`sum(dnac_site_clients{`+sel+`,type="all"})`, "")), 2, 4)
	g.add(stat("Open issues", "", "short", thresholds(thr{"green", nil}, thr{"orange", 1}, thr{"red", 10}), qi(`sum(dnac_site_issues{`+sel+`})`, "")), 4, 4)
	g.add(bargauge("Device health by role", "Percentage of devices in good health per role. Only \"all\" unless --collector.site_health.device-roles is set.", "percent", pctHealth, true,
		qi(`avg by (role) (dnac_site_devices_good_health_percent{`+sel+`})`, "{{role}}")), 8, 8)
	g.add(bargauge("Issues by priority", "", "short", thresholds(thr{"orange", nil}), true,
		qi(`sum by (priority) (dnac_site_issues{`+sel+`})`, "{{priority}}")), 8, 8)
	g.add(bargauge("Clients by type", "", "short", plain, true, qi(`sum by (type) (dnac_site_clients{`+sel+`,type!="all"})`, "{{type}}")), 8, 8)
	g.add(timeseries("Health over time", "", "percent",
		q(`dnac_site_devices_good_health_percent{`+sel+`,role="all"}`, "network {{site}}"),
		q(`dnac_site_clients_good_health_percent{`+sel+`,type="all"}`, "clients {{site}}")), 12, 8)
	g.add(timeseries("Clients over time", "", "short", q(`dnac_site_clients{`+sel+`,type!="all"}`, "{{site}} {{type}}")), 12, 8)

	vars := []obj{
		labelVar("site_type", "Site type", "dnac_site_devices", "site_type", true),
		labelVar("site", "Site", `dnac_site_devices{site_type=~"$site_type"}`, "site", true),
	}
	return dashboard("dnac2otel-sites", "Catalyst Center / Sites", "Per-site network and client health with drill-down.", []string{"sites"}, vars, g)
}

func issuesServices() obj {
	g := &grid{}
	g.row("Issues")
	for _, p := range []struct{ p, color string }{{"p1", "red"}, {"p2", "orange"}, {"p3", "yellow"}, {"p4", "blue"}} {
		g.add(stat("Open "+strings.ToUpper(p.p), "Active issues with priority "+strings.ToUpper(p.p)+" (assuranceIssues/count).", "short",
			thresholds(thr{"green", nil}, thr{p.color, 1}), qi(`dnac_issues_open{priority="`+p.p+`"}`, "")), 5, 4)
	}
	g.add(stat("All issues", "Issues reported by assuranceIssues/count without filters.", "short", plain, qi(`dnac_issues_reported`, "")), 4, 4)
	g.add(bargauge("Active issues by category", "From the issue list.", "short", thresholds(thr{"orange", nil}), true,
		qi(`sort_desc(sum by (category) (dnac_issues{status="active",priority=~"$priority"}))`, "{{category}}")), 8, 8)
	g.add(bargauge("Active issues by severity", "", "short", thresholds(thr{"orange", nil}), true,
		qi(`sum by (severity) (dnac_issues{status="active",priority=~"$priority"})`, "{{severity}}")), 8, 8)
	g.add(bargauge("Active issues by site", "", "short", thresholds(thr{"orange", nil}), true,
		qi(`sort_desc(sum by (site) (dnac_issues{status="active",priority=~"$priority"}))`, "{{site}}")), 8, 8)
	g.add(stacked(timeseries("Open issues by priority", "", "short", q(`dnac_issues_open`, "{{priority}}"))), 12, 8)
	g.add(table("Issues by priority and category", "",
		map[string]string{"priority": "Priority", "category": "Category", "status": "Status", "Value": "Issues"}, nil,
		qt(`sum by (priority, category, status) (dnac_issues{priority=~"$priority"})`)), 12, 8)

	g.row("Network services (AAA, DHCP, DNS)")
	sv := `service=~"$service"`
	tb := table("Servers", "Transactions, failures and latency per server in the last Assurance interval.",
		map[string]string{"service": "Service", "server": "Server", "Value #A": "Transactions", "Value #B": "Failed", "Value #C": "Failure %", "Value #D": "Latency", "Value #E": "Reporting devices"},
		map[string]string{"Failure %": "percent", "Latency": "ms"},
		qt(`sum by (service, server) (dnac_service_transactions{`+sv+`})`),
		qt(`sum by (service, server) (dnac_service_failed_transactions{`+sv+`})`),
		qt(`100 * sum by (service, server) (dnac_service_failed_transactions{`+sv+`}) / sum by (service, server) (dnac_service_transactions{`+sv+`})`),
		qt(`max by (service, server) (dnac_service_latency_milliseconds{`+sv+`})`),
		qt(`sum by (service, server) (dnac_service_reporting_devices{`+sv+`})`))
	colorCells(tb, "Failure %", thresholds(thr{"green", nil}, thr{"orange", 2}, thr{"red", 5}))
	g.add(tb, 24, 7)
	g.add(timeseries("Latency by server", "", "ms", q(`dnac_service_latency_milliseconds{`+sv+`}`, "{{service}} {{server}}")), 12, 8)
	g.add(timeseries("Failure rate by server", "", "percent",
		q(`100 * dnac_service_failed_transactions{`+sv+`} / dnac_service_transactions{`+sv+`}`, "{{service}} {{server}}")), 12, 8)
	g.add(bargauge("AAA transactions by method", "", "short", plain, true, qi(`sum by (method) (dnac_service_aaa_transactions)`, "{{method}}")), 8, 7)
	g.add(bargauge("AAA failures by method", "", "short", thresholds(thr{"red", nil}), true, qi(`sum by (method) (dnac_service_aaa_failed_transactions)`, "{{method}}")), 8, 7)
	g.add(bargauge("AAA latency by method", "", "ms", plain, true, qi(`avg by (method) (dnac_service_aaa_latency_milliseconds)`, "{{method}}")), 8, 7)

	vars := []obj{
		labelVar("priority", "Priority", "dnac_issues", "priority", true),
		labelVar("service", "Service", "dnac_service_transactions", "service", true),
	}
	return dashboard("dnac2otel-issues-services", "Catalyst Center / Issues & Services", "Assurance issues and AAA/DHCP/DNS service health.", []string{"issues"}, vars, g)
}

func platform() obj {
	g := &grid{}
	g.row("Catalyst Center appliance")
	g.add(stat("CPU", "Appliance CPU utilisation.", "percent", thresholds(thr{"green", nil}, thr{"orange", 70}, thr{"red", 90}), qi(`max(dnac_system_performance{kpi="cpu"})`, "")), 4, 4)
	g.add(stat("Memory", "Appliance memory utilisation.", "percent", thresholds(thr{"green", nil}, thr{"orange", 80}, thr{"red", 95}), qi(`max(dnac_system_performance{kpi="memory"})`, "")), 4, 4)
	g.add(stat("Version", "Catalyst Center version.", "short", plain, target{expr: `dnac_system_info`, legend: "{{version}}", instant: true}), 4, 4)
	g.add(stat("Health events (severity >= 3)", "System health events with severity 3 or higher.", "short", thresholds(thr{"green", nil}, thr{"orange", 1}, thr{"red", 5}),
		qi(`sum(dnac_system_health_events{severity=~"[3-9]"}) or vector(0)`, "")), 4, 4)
	g.add(stat("Inventory devices", "", "short", plain, qi(`dnac_inventory_devices`, "")), 4, 4)
	g.add(stat("Sites", "", "short", plain, qi(`dnac_inventory_sites`, "")), 4, 4)
	g.add(timeseries("CPU and memory", "", "percent", q(`dnac_system_performance{kpi=~"cpu|memory"}`, "{{kpi}}")), 12, 8)
	g.add(timeseries("Network rate", "", "Kbits", q(`dnac_system_performance{kpi=~"network.*"}`, "{{kpi}}")), 12, 8)
	g.add(table("Health events", "Catalyst Center system health events (summary).",
		map[string]string{"domain": "Domain", "subdomain": "Sub-domain", "severity": "Severity", "status": "Status", "Value": "Events"}, nil,
		qt(`sum by (domain, subdomain, severity, status) (dnac_system_health_events)`)), 24, 6)

	g.row("Compliance, EoX and licences")
	cp := piechart("Devices by compliance status", "", "short", qi(`dnac_compliance_devices{status!="all"}`, "{{status}}"))
	cp["fieldConfig"].(obj)["overrides"] = []obj{colorOverride("compliant", "green"), colorOverride("non_compliant", "red"), colorOverride("error", "dark-red")}
	g.add(cp, 8, 8)
	g.add(table("Compliance checks by type", "", map[string]string{"type": "Type", "status": "Status", "Value": "Checks"}, nil,
		qt(`sum by (type, status) (dnac_compliance_checks)`)), 8, 8)
	g.add(bargauge("EoX alerts", "Devices with End-of-Life / End-of-Sale alerts.", "short", thresholds(thr{"orange", nil}), true,
		qi(`dnac_eox_devices`, "{{type}}")), 8, 8)
	g.add(bargauge("Licences by level", "", "short", plain, true, qi(`sum by (dna_level) (dnac_license_devices)`, "{{dna_level}}")), 8, 7)
	g.add(bargauge("Licences by registration", "", "short", plain, true, qi(`sum by (registration_status) (dnac_license_devices)`, "{{registration_status}}")), 8, 7)
	g.add(stat("Expired licences", "", "short", thresholds(thr{"green", nil}, thr{"red", 1}), qi(`sum(dnac_license_devices{expired="true"}) or vector(0)`, "")), 8, 7)

	g.row("SD-Access fabric (optional collector)")
	g.add(bargauge("Fabric entities", "Fabric sites, virtual networks and transits with health data.", "short", plain, true, qi(`dnac_fabric_entities`, "{{kind}}")), 8, 7)
	g.add(table("Fabric health", "", map[string]string{"kind": "Kind", "name": "Name", "Value": "Good health"}, map[string]string{"Good health": "percent"},
		qt(`dnac_fabric_good_health_percent`)), 16, 7)

	g.row("Applications (optional collector)")
	g.add(table("Top applications per site", "Top N applications by usage per building.",
		map[string]string{"site": "Site", "application": "Application", "relevance": "Relevance", "Value #A": "Health", "Value #B": "Usage", "Value #C": "Throughput", "Value #D": "Latency", "Value #E": "Loss"},
		map[string]string{"Usage": "bytes", "Throughput": "bps", "Latency": "ms", "Loss": "percent"},
		qt(`dnac_application_health_score`), qt(`dnac_application_usage_bytes`), qt(`dnac_application_throughput_bps`),
		qt(`dnac_application_latency_milliseconds`), qt(`dnac_application_packet_loss_percent`)), 24, 9)

	return dashboard("dnac2otel-platform", "Catalyst Center / Platform", "Catalyst Center appliance health, inventory, compliance, EoX, licences, fabric and applications.", []string{"platform"}, nil, g)
}

func exporterHealth() obj {
	g := &grid{}
	g.add(textPanel("Health of the **dnac2otel** exporter itself: collector runs, API load on Catalyst Center, rate limiting and tokens. "+
		"Heavy collectors (clients, interfaces) run every 15 minutes by default."), 24, 2)
	g.row("Collectors")
	g.add(stat("Collectors failing", "Enabled collectors whose last run failed.", "short", thresholds(thr{"green", nil}, thr{"red", 1}),
		qi(`count(dnac2otel_collector_success == 0) or vector(0)`, "")), 6, 4)
	g.add(stat("Exported series", "Prometheus series in all collector snapshots (histogram buckets counted). Keep below ~15k; see README sizing.", "short",
		thresholds(thr{"green", nil}, thr{"orange", 15000}, thr{"red", 30000}), qi(`sum(dnac2otel_collector_series)`, "")), 6, 4)
	g.add(stat("API requests / min", "", "short", plain, qi(`sum(rate(dnac2otel_api_requests_total[$__rate_interval])) * 60`, "")), 6, 4)
	g.add(stat("Version", "", "short", plain, target{expr: `dnac2otel_build_info`, legend: "{{version}}", instant: true}), 6, 4)
	t := table("Collector status", "",
		map[string]string{"collector": "Collector", "Value #A": "Success", "Value #B": "Last success (age)", "Value #C": "Interval", "Value #D": "Avg duration", "Value #E": "Series"},
		map[string]string{"Last success (age)": "s", "Interval": "s", "Avg duration": "s"},
		qt(`max by (collector) (dnac2otel_collector_success)`),
		qt(`time() - max by (collector) (dnac2otel_collector_last_success_timestamp_seconds)`),
		qt(`max by (collector) (dnac2otel_collector_interval_seconds) and on (collector) (dnac2otel_collector_enabled == 1)`),
		qt(`sum by (collector) (dnac2otel_collector_duration_seconds_sum) / sum by (collector) (dnac2otel_collector_duration_seconds_count)`),
		qt(`max by (collector) (dnac2otel_collector_series)`))
	colorCells(t, "Success", thresholds(thr{"red", nil}, thr{"green", 1}))
	g.add(t, 24, 9)
	g.add(timeseries("Collector duration (avg per run, 30m window)", "Collectors run every 5-15 minutes, so a 30 minute window is used.", "s",
		q(`sum by (collector) (increase(dnac2otel_collector_duration_seconds_sum[30m])) / sum by (collector) (increase(dnac2otel_collector_duration_seconds_count[30m]))`, "{{collector}}")), 12, 8)
	g.add(timeseries("Collector errors", "Errors by collector and type (optional_* = optional endpoint failed, run continued). Empty while there are no errors.", "short",
		q(`sum by (collector, type) (increase(dnac2otel_collector_errors_total[$__rate_interval]))`, "{{collector}} {{type}}")), 12, 8)
	g.add(timeseries("Series per collector", "", "short", q(`dnac2otel_collector_series`, "{{collector}}")), 12, 8)
	g.add(timeseries("Time since last success", "", "s", q(`time() - dnac2otel_collector_last_success_timestamp_seconds`, "{{collector}}")), 12, 8)

	g.row("Catalyst Center API")
	g.add(timeseries("Requests by endpoint", "", "reqps", q(`sum by (endpoint) (rate(dnac2otel_api_requests_total[$__rate_interval]))`, "{{endpoint}}")), 12, 8)
	g.add(timeseries("Requests by status code", "", "reqps", q(`sum by (code) (rate(dnac2otel_api_requests_total[$__rate_interval]))`, "{{code}}")), 12, 8)
	g.add(timeseries("Request duration p95 (30m window)", "", "s",
		q(`histogram_quantile(0.95, sum by (le, endpoint) (increase(dnac2otel_api_request_duration_seconds_bucket[30m])))`, "{{endpoint}}")), 12, 8)
	g.add(timeseries("Rate limiting", "Local limiter waits and HTTP 429 answers.", "short",
		q(`sum(rate(dnac2otel_api_rate_limit_wait_seconds_total[$__rate_interval]))`, "limiter wait (s/s)"),
		q(`sum(rate(dnac2otel_api_throttled_total[$__rate_interval])) or vector(0)`, "429 / s")), 6, 8)
	g.add(timeseries("Token refreshes", "", "short", q(`sum by (result) (increase(dnac2otel_token_refreshes_total[$__rate_interval]))`, "{{result}}")), 6, 8)

	g.row("OTLP export (empty when only /metrics is scraped)")
	g.add(stat("Points in last export", "Data points sent in the last OTLP export.", "short", plain, qi(`max(dnac2otel_otlp_export_points)`, "")), 6, 5)
	g.add(stat("Failed exports (1h)", "OTLP exports with at least one rejected request in the last hour; the exporter log has the reason.", "short",
		thresholds(thr{"green", nil}, thr{"red", 1}), qi(`sum(increase(dnac2otel_otlp_exports_total{result="error"}[1h])) or vector(0)`, "")), 6, 5)
	g.add(timeseries("OTLP requests by result", "Large exports are split into requests of --otlp.max-batch-series points.", "short",
		q(`sum by (result) (increase(dnac2otel_otlp_requests_total[$__rate_interval]))`, "{{result}}")), 12, 5)

	return dashboard("dnac2otel-exporter-health", "Catalyst Center / Exporter Health", "Self metrics of the dnac2otel exporter.", []string{"exporter"}, nil, g)
}
