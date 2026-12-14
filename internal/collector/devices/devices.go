// Package devices exports network device health, aggregated by site, family,
// role, reachability and health bucket (GET /dna/data/api/v1/networkDevices).
// Per-device series are opt-in with --collector.devices.per-device.
package devices

import (
	"context"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the devices collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "devices" }

// Metric names.
const (
	MDevices      = "dnac_devices"
	MMaintenance  = "dnac_devices_maintenance"
	MCommState    = "dnac_devices_communication_state"
	MHealth       = "dnac_devices_health_score"
	MCPU          = "dnac_devices_cpu_utilization_percent"
	MMemory       = "dnac_devices_memory_utilization_percent"
	MAPs          = "dnac_ap_radios"
	MRadioNoise   = "dnac_ap_radio_noise_dbm"
	MRadioInterf  = "dnac_ap_radio_interference_percent"
	MRadioUtil    = "dnac_ap_radio_utilization_percent"
	MRadioClients = "dnac_ap_radio_clients"
	MDevScore     = "dnac_device_health_score"
	MDevCPU       = "dnac_device_cpu_utilization_percent"
	MDevMem       = "dnac_device_memory_utilization_percent"
	MDevUptime    = "dnac_device_uptime_seconds"
	MDevClients   = "dnac_device_clients"
	MDevTemp      = "dnac_device_temperature_celsius"
	MDevReach     = "dnac_device_reachable"
)

var (
	healthBounds = []float64{0, 3, 7, 10}
	pctBounds    = []float64{20, 40, 60, 80}
	noiseBounds  = []float64{-95, -90, -85, -80}
)

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	res, err := client.GetAllPages[api.NetworkDevice](ctx, env.Client, api.PathNetworkDevices, nil, client.PageOptions{
		PageSize: api.MaxPageNetworkDevices, Concurrency: env.Concurrency, MaxPages: 400,
	})
	if err != nil {
		return err
	}
	depth := env.Config.DevicesSiteDepth
	refs := make(map[string]collector.DeviceRef, len(res.Items))
	s.DeclareHistogram(MRadioNoise, "AP radio noise floor distribution per site and band.", "{dBm}", noiseBounds)
	s.DeclareHistogram(MRadioInterf, "AP radio interference distribution per site and band.", "%", pctBounds)
	s.DeclareHistogram(MRadioUtil, "AP radio channel utilisation distribution per site and band.", "%", pctBounds)
	for _, d := range res.Items {
		family, role := collector.Label(d.DeviceFamily), collector.Label(d.DeviceRole)
		refs[d.ID] = collector.DeviceRef{Role: role, Family: family}
		site := collector.SiteAtDepth(d.SiteHierarchy, depth)
		var score *float64
		if d.MetricsDetails != nil {
			score = d.MetricsDetails.OverallHealthScore
		}
		bucket := collector.HealthBucket(score)
		reach := collector.Label(d.ReachabilityHealthStatus)
		siteA, famA, roleA := attribute.String("site", site), attribute.String("family", family), attribute.String("role", role)
		s.Add(MDevices, "Network devices by site, family, role, reachability (Assurance reachabilityHealthStatus) and health bucket (poor 1-3, fair 4-7, good 8-10).", "{device}", 1,
			siteA, famA, roleA, attribute.String("reachability", reach), attribute.String("health", bucket))
		// communicationState is a separate field (how the controller reaches
		// the device: management protocol, ping only, or not at all).
		s.Add(MCommState, "Network devices by site, family and communication state (inventory communicationState, e.g. reachable, ping_reachable, unreachable).", "{device}", 1,
			siteA, famA, attribute.String("communication_state", collector.Label(d.CommunicationState)))
		// Only sites with devices in maintenance get a series.
		if d.MaintenanceModeEnabled {
			s.Add(MMaintenance, "Network devices in maintenance mode (only sites and families with at least one).", "{device}", 1, siteA, famA)
		}
		// Per-site health buckets are in dnac_devices{health}; the histogram is per family.
		if v, ok := collector.V(score); ok {
			s.Observe(MHealth, "Distribution of device health scores by family.", "{score}", healthBounds, v, famA)
		}
		if m := d.MetricsDetails; m != nil {
			if v, ok := collector.V(m.CPUUtilization); ok {
				s.Observe(MCPU, "Distribution of device CPU utilisation by family.", "%", pctBounds, v, famA)
			}
			if v, ok := collector.V(m.MemoryUtilization); ok {
				s.Observe(MMemory, "Distribution of device memory utilisation by family.", "%", pctBounds, v, famA)
			}
		}
		if d.APDetails != nil {
			for _, r := range d.APDetails.Radios {
				band := attribute.String("band", collector.Band(r.RadioBand))
				s.Add(MAPs, "AP radios by site and band.", "{radio}", 1, siteA, band)
				if v, ok := collector.V(r.Noise); ok {
					s.Observe(MRadioNoise, "AP radio noise floor distribution per site and band.", "{dBm}", noiseBounds, v, siteA, band)
				}
				if v, ok := collector.V(r.Interference); ok {
					s.Observe(MRadioInterf, "AP radio interference distribution per site and band.", "%", pctBounds, v, siteA, band)
				}
				if v, ok := collector.V(r.Utilization); ok {
					s.Observe(MRadioUtil, "AP radio channel utilisation distribution per site and band.", "%", pctBounds, v, siteA, band)
				}
				if v, ok := collector.V(r.ClientCount); ok {
					s.Add(MRadioClients, "Clients associated to AP radios per site and band.", "{client}", v, siteA, band)
				}
			}
		}
		if env.Config.DevicesPerDevice {
			perDevice(s, d, family, role, collector.SiteAtDepth(d.SiteHierarchy, 0))
		}
	}
	env.Shared.SetDevices(refs)
	return nil
}

func perDevice(s *snapshot.Snapshot, d api.NetworkDevice, family, role, site string) {
	base := []attribute.KeyValue{
		attribute.String("device", d.Name), attribute.String("family", family),
		attribute.String("role", role), attribute.String("site", site),
	}
	reach := 0.0
	if r := strings.ToLower(d.ReachabilityHealthStatus); r == "reachable" || r == "up" {
		reach = 1
	}
	s.Set(MDevReach, "1 if the device is reachable (reachabilityHealthStatus reachable or up).", "", reach, base...)
	if d.UpTime != nil {
		s.Set(MDevUptime, "Device uptime.", "s", float64(*d.UpTime), base...)
	}
	if m := d.MetricsDetails; m != nil {
		if v, ok := collector.V(m.OverallHealthScore); ok {
			s.Set(MDevScore, "Device health score (1-10).", "{score}", v, base...)
		}
		if v, ok := collector.V(m.CPUUtilization); ok {
			s.Set(MDevCPU, "Device CPU utilisation.", "%", v, base...)
		}
		if v, ok := collector.V(m.MemoryUtilization); ok {
			s.Set(MDevMem, "Device memory utilisation.", "%", v, base...)
		}
		if v, ok := collector.V(m.AvgTemperature); ok {
			s.Set(MDevTemp, "Device temperature.", "Cel", v, append(base, attribute.String("stat", "avg"))...)
		}
		if v, ok := collector.V(m.MaxTemperature); ok {
			s.Set(MDevTemp, "Device temperature.", "Cel", v, append(base, attribute.String("stat", "max"))...)
		}
	}
	if d.WiredClientCount != nil {
		s.Set(MDevClients, "Clients connected to the device.", "{client}", float64(*d.WiredClientCount), append(base, attribute.String("type", "wired"))...)
	}
	if d.WirelessClientCount != nil {
		s.Set(MDevClients, "Clients connected to the device.", "{client}", float64(*d.WirelessClientCount), append(base, attribute.String("type", "wireless"))...)
	}
}
