// Package clients rebuilds the Catalyst Center "Client Health" page from the
// client list (GET /dna/data/api/v1/clients). Clients are never exported
// individually: every metric is aggregated per site (truncated to a
// configurable depth), client type, band and SSID. Distributions (histograms)
// carry only site, type and band (band "none" for wired clients); the SSID
// label is limited to the client counts and onboarding failures.
package clients

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the clients collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "clients" }

// Metric names.
const (
	MClients          = "dnac_clients"
	MAPICount         = "dnac_clients_reported"
	MHealth           = "dnac_clients_health_score"
	MRSSI             = "dnac_clients_rssi_dbm"
	MSNR              = "dnac_clients_snr_db"
	MOnboarding       = "dnac_clients_onboarding_duration_seconds"
	MOnboardFail      = "dnac_clients_onboarding_failures"
	MStepDuration     = "dnac_clients_onboarding_step_duration_seconds"
	MRoamAttempts     = "dnac_clients_roaming_attempts"
	MRoamSuccess      = "dnac_clients_roaming_successes"
	MRoamFailed       = "dnac_clients_roaming_failures"
	MRoamDuration     = "dnac_clients_roaming_duration_seconds"
	MFailureReason    = "dnac_clients_failure_reasons"
	MDataRate         = "dnac_clients_data_rate_mbps"
	MUsage            = "dnac_clients_usage_bytes"
	MLinkError        = "dnac_clients_link_error_percent"
	MTruncated        = "dnac_clients_list_truncated"
	MListed           = "dnac_clients_listed"
	MWindow           = "dnac_clients_window_seconds"
	unitClients       = "{client}"
	descClients       = "Clients seen in the collector window (--collector.clients.window) by site, type, band, SSID and connection status (connected, connecting, disconnected)."
	descHealth        = "Distribution of client overall health scores, clients with a score only (buckets: no data <=0, poor 1-3, fair 4-7, good 8-10)."
	descRSSI          = "Distribution of RSSI of connected wireless clients (Catalyst Center UI buckets)."
	descSNR           = "Distribution of SNR of connected wireless clients (Catalyst Center UI buckets)."
	descOnboarding    = "Distribution of onboarding time (association to IP address) of connected clients."
	descOnboardFail   = "Clients in the window that are not connected and report a failure reason, by site, type, SSID and failure stage."
	descStep          = "Distribution of onboarding step durations (association, authentication, DHCP) by client type."
	descRoamAttempts  = "Sum of roaming attempts reported for current wireless clients, per site."
	descRoamSuccess   = "Sum of successful roams reported for current wireless clients, per site."
	descRoamFailed    = "Sum of failed roams reported for current wireless clients, per site."
	descRoamDuration  = "Distribution of the maximum roaming duration per wireless client, per site."
	descFailureReason = "Failed clients by latest failure reason (top N, rest grouped as other)."
	descDataRate      = "Distribution of data rate / link speed of connected clients."
	descUsage         = "Client traffic (usage bytes) summed over current clients."
	descLinkError     = "Distribution of the client link error percentage (max of rx and tx), per site and type."
)

// Histogram buckets. RSSI and SNR match the Catalyst Center Client Health page:
// RSSI <-72, -72..-65, -64..-55, -54..-45, >-45 dBm; SNR <10, 10-14, 15-19,
// 20-39, >=40 dB; onboarding <2, 2-4, 4-6, 6-8, 8-10, >10 s.
var (
	HealthBounds     = []float64{0, 3, 7, 10}
	RSSIBounds       = []float64{-72, -65, -55, -45}
	SNRBounds        = []float64{9, 14, 19, 39}
	OnboardingBounds = []float64{2, 4, 6, 8, 10}
	StepBounds       = []float64{0.5, 1, 2, 5}
	RoamBounds       = []float64{0.1, 0.5, 1, 2}
	DataRateBounds   = []float64{12, 54, 200, 600, 1200}
	LinkErrorBounds  = []float64{1, 5, 10}
)

// noReason lists failure reason values that mean "no failure". 2.3.7.x
// reports latestFailureReason "SUCCESS" even for some failed clients.
var noReason = map[string]bool{"": true, "n/a": true, "na": true, "none": true, "null": true, "-": true, "unknown": true, "success": true}

// reasonNames maps the root-cause codes of latestFailureReason (2.3.7.x) to
// readable label values. Unknown values are kept as reported.
var reasonNames = map[string]string{
	"assocrootcause": "association",
	"aaarootcause":   "authentication",
	"dhcprootcause":  "dhcp",
	"otherrootcause": "other",
}

// ReasonLabel returns the failure reason label for a client that failed in
// stage: the readable latestFailureReason, or "unspecified (<stage>)" when
// it is empty or means no failure (SUCCESS).
func ReasonLabel(o *api.ClientOnboarding, stage string) string {
	r := strings.TrimSpace(collector.Deref(o.LatestFailureReason))
	if noReason[strings.ToLower(r)] {
		return "unspecified (" + stage + ")"
	}
	if n, ok := reasonNames[strings.ToLower(r)]; ok {
		return n
	}
	return r
}

// Stage returns the onboarding stage a client failed in, or "" if the client
// did not fail onboarding. Only clients that are not connected can have
// failed; the stage comes from the stage-specific reason field that is set,
// else from the wording of latestFailureReason. A disconnected client
// without any reason simply left (it is inactive, not failed).
func Stage(o *api.ClientOnboarding, connected bool) string {
	if o == nil || connected {
		return ""
	}
	switch {
	case !noReason[strings.ToLower(collector.Deref(o.AssocFailureReason))]:
		return "association"
	case !noReason[strings.ToLower(collector.Deref(o.AAAFailureReason))]:
		return "authentication"
	case !noReason[strings.ToLower(collector.Deref(o.DHCPFailureReason))]:
		return "dhcp"
	case !noReason[strings.ToLower(collector.Deref(o.OtherFailureReason))]:
		return "other"
	}
	r := strings.ToLower(collector.Deref(o.LatestFailureReason))
	switch {
	case noReason[r]:
		return ""
	case strings.Contains(r, "assoc"):
		return "association"
	case strings.Contains(r, "auth") || strings.Contains(r, "aaa") || strings.Contains(r, "eap") ||
		strings.Contains(r, "psk") || strings.Contains(r, "mab") || strings.Contains(r, "802.1x"):
		return "authentication"
	case strings.Contains(r, "dhcp") || strings.Contains(r, "ip address"):
		return "dhcp"
	default:
		return "other"
	}
}

func isConnected(c api.Client) bool { return strings.EqualFold(c.ConnectionStatus, "connected") }

func ms(p *float64) (float64, bool) {
	v, ok := collector.V(p)
	if !ok || v < 0 {
		return 0, false
	}
	return v / 1000, true
}

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	cfg := env.Config
	// Without startTime/endTime the API returns every client seen in the
	// last 24 hours, mostly long gone. Always ask for the window.
	now := time.Now()
	window := map[string][]string{
		"startTime": {strconv.FormatInt(now.Add(-cfg.ClientsWindow).UnixMilli(), 10)},
		"endTime":   {strconv.FormatInt(now.UnixMilli(), 10)},
	}
	s.Set(MWindow, "Time window of the client list (--collector.clients.window).", "s", cfg.ClientsWindow.Seconds())
	// Reported counts (the type filter works on 2.3.7.x; connectionStatus and
	// other filters are ignored by clients/count).
	for _, t := range []struct{ label, q string }{{"all", ""}, {"wired", "Wired"}, {"wireless", "Wireless"}} {
		var cr client.CountResponse
		q := map[string][]string{"startTime": window["startTime"], "endTime": window["endTime"]}
		if t.q != "" {
			q["type"] = []string{t.q}
		}
		if err := env.Client.Get(ctx, api.PathClientsCount, q, &cr); err != nil {
			env.Soft(api.PathClientsCount, err)
			continue
		}
		s.Set(MAPICount, "Client count reported by the clients/count endpoint for the window, by type.", unitClients, float64(cr.Response.Count), attribute.String("type", t.label))
	}

	res, err := client.GetAllPages[api.Client](ctx, env.Client, api.PathClients, window, client.PageOptions{
		PageSize: api.MaxPageClients, Concurrency: env.Concurrency, MaxPages: cfg.ClientsMaxPages,
	})
	if err != nil {
		return err
	}
	truncated := 0.0
	if res.Truncated {
		truncated = 1
		env.Log.Warn("client list truncated by --collector.clients.max-pages", "total", res.Total, "fetched", len(res.Items))
	}
	s.Set(MTruncated, "1 if the client list was cut by --collector.clients.max-pages.", "", truncated)
	s.Set(MListed, "Clients fetched from the client list in the last run.", unitClients, float64(len(res.Items)))

	// Bounded label sets: top SSIDs and top failure reasons.
	ssidCount, reasonCount := map[string]int{}, map[string]int{}
	for _, c := range res.Items {
		if c.Connection != nil && c.Connection.SSID != "" {
			ssidCount[c.Connection.SSID]++
		}
		if st := Stage(c.Onboarding, isConnected(c)); st != "" {
			reasonCount[ReasonLabel(c.Onboarding, st)]++
		}
	}
	ssidOf := collector.TopN(ssidCount, cfg.ClientsMaxSSIDs)
	reasonOf := collector.TopN(reasonCount, cfg.ClientsFailureReasons)

	// Declare histograms so empty distributions still exist.
	s.DeclareHistogram(MRSSI, descRSSI, "{dBm}", RSSIBounds)
	s.DeclareHistogram(MSNR, descSNR, "{dB}", SNRBounds)
	s.DeclareHistogram(MOnboarding, descOnboarding, "s", OnboardingBounds)

	for _, c := range res.Items {
		typ := collector.Label(c.Type)
		wireless := typ == "wireless"
		band, ssid := "none", ""
		if c.Connection != nil {
			if wireless {
				band = collector.Band(c.Connection.Band)
			}
			if c.Connection.SSID != "" {
				ssid = ssidOf(c.Connection.SSID)
			}
		}
		if !cfg.ClientsSSID {
			ssid = ""
		}
		site := attribute.String("site", collector.SiteAtDepth(c.SiteHierarchy, cfg.ClientsSiteDepth))
		// attrs: distributions and sums (no SSID).
		attrs := []attribute.KeyValue{site, attribute.String("type", typ), attribute.String("band", band)}
		// siteType: site and type only (roaming, link errors, failures).
		siteType := attrs[:2:2]
		// counted: client counts (site, type, band, SSID).
		counted := attrs
		// failed: onboarding failures (site, type, SSID; no band, a failed
		// client often has none).
		failed := siteType
		if cfg.ClientsSSID {
			counted = append(counted[:len(counted):len(counted)], attribute.String("ssid", ssid))
			failed = append(failed[:len(failed):len(failed)], attribute.String("ssid", ssid))
		}
		with := func(base []attribute.KeyValue, kv ...attribute.KeyValue) []attribute.KeyValue {
			out := make([]attribute.KeyValue, 0, len(base)+len(kv))
			return append(append(out, base...), kv...)
		}
		connected := isConnected(c)
		s.Add(MClients, descClients, unitClients, 1, with(counted, attribute.String("status", collector.Label(c.ConnectionStatus)))...)

		// Nulls are skipped everywhere: a missing value is not a zero.
		if c.Health != nil {
			if v, ok := collector.V(c.Health.OverallScore); ok {
				s.Observe(MHealth, descHealth, "{score}", HealthBounds, v, attrs...)
			}
		}

		// Radio and speed distributions describe connected clients only.
		if cn := c.Connection; cn != nil && connected {
			if wireless {
				if v, ok := collector.V(cn.RSSI); ok && v < 0 {
					s.Observe(MRSSI, descRSSI, "{dBm}", RSSIBounds, v, attrs...)
				}
				if v, ok := collector.V(cn.SNR); ok {
					s.Observe(MSNR, descSNR, "{dB}", SNRBounds, v, attrs...)
				}
			}
			if v, ok := collector.V(cn.DataRate); ok && v > 0 {
				s.Observe(MDataRate, descDataRate, "{Mbps}", DataRateBounds, v, attrs...)
			}
		}

		if o := c.Onboarding; o != nil {
			if stage := Stage(o, connected); stage != "" {
				s.Add(MOnboardFail, descOnboardFail, unitClients, 1, with(failed, attribute.String("stage", stage))...)
				s.Add(MFailureReason, descFailureReason, unitClients, 1,
					attribute.String("reason", reasonOf(ReasonLabel(o, stage))), attribute.String("type", typ))
			}
			if connected {
				if v, ok := ms(o.AvgRunDuration); ok && v > 0 {
					s.Observe(MOnboarding, descOnboarding, "s", OnboardingBounds, v, attrs...)
				}
				for step, p := range map[string]*float64{"association": o.AvgAssocDuration, "authentication": o.AvgAuthDuration, "dhcp": o.AvgDhcpDuration} {
					if v, ok := ms(p); ok && v > 0 {
						s.Observe(MStepDuration, descStep, "s", StepBounds, v, attribute.String("type", typ), attribute.String("step", step))
					}
				}
			}
			if wireless {
				if att, ok := collector.V(o.TotalRoamingAttempts); ok {
					suc, _ := collector.V(o.SuccessfulRoamingCount)
					fail, _ := collector.V(o.FailedRoamingCount)
					s.Add(MRoamAttempts, descRoamAttempts, "{roam}", att, site)
					s.Add(MRoamSuccess, descRoamSuccess, "{roam}", suc, site)
					s.Add(MRoamFailed, descRoamFailed, "{roam}", fail, site)
					if v, ok := ms(o.MaxRoamingDuration); ok && v > 0 && att > 0 {
						s.Observe(MRoamDuration, descRoamDuration, "s", RoamBounds, v, site)
					}
				}
			}
		}
		if t := c.Traffic; t != nil {
			if v, ok := collector.V(t.Usage); ok {
				s.Add(MUsage, descUsage, "By", v, attrs...)
			}
			rx, okr := collector.V(t.RxLinkErrorPercentage)
			tx, okt := collector.V(t.TxLinkErrorPercentage)
			if okr || okt {
				s.Observe(MLinkError, descLinkError, "%", LinkErrorBounds, math.Max(rx, tx), siteType...)
			}
		}
	}
	return nil
}
