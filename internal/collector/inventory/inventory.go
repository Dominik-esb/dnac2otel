// Package inventory exports inventory, compliance, EoX and licence counts.
package inventory

import (
	"context"
	"strconv"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the inventory collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "inventory" }

// Metric names.
const (
	MDevices          = "dnac_inventory_devices"
	MSites            = "dnac_inventory_sites"
	MCompliance       = "dnac_compliance_devices"
	MComplianceChecks = "dnac_compliance_checks"
	MEoX              = "dnac_eox_devices"
	MLicenses         = "dnac_license_devices"
)

// ComplianceStatuses are the statuses queried with compliance/count.
var ComplianceStatuses = []string{"COMPLIANT", "NON_COMPLIANT", "IN_PROGRESS", "NOT_AVAILABLE", "NOT_APPLICABLE", "ERROR"}

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	var n client.IntResponse
	if err := env.Client.Get(ctx, api.PathDeviceCount, nil, &n); err != nil {
		return err
	}
	s.Set(MDevices, "Devices in the inventory (network-device/count).", "{device}", float64(n.Response))
	if err := env.Client.Get(ctx, api.PathSiteCount, nil, &n); err == nil {
		s.Set(MSites, "Sites in the site hierarchy (site/count).", "{site}", float64(n.Response))
	} else {
		env.Soft(api.PathSiteCount, err)
	}
	compliance(ctx, env, s)

	var eox api.EoXSummary
	if err := env.Client.Get(ctx, api.PathEoXSummary, nil, &eox); err == nil {
		for t, v := range map[string]int{"hardware": eox.Response.HardwareCount, "software": eox.Response.SoftwareCount, "module": eox.Response.ModuleCount, "total": eox.Response.TotalCount} {
			s.Set(MEoX, "Devices with an End-of-Life / End-of-Sale alert, by alert type.", "{device}", float64(v), attribute.String("type", t))
		}
	} else {
		env.Soft(api.PathEoXSummary, err)
	}
	licenses(ctx, env, s)
	return nil
}

// compliance exports device-level compliance from compliance/count with a
// status filter, after checking that the filter is honoured (some filters are
// silently ignored on 2.3.7.x). Per-type results come from compliance/detail.
func compliance(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) {
	var total client.IntResponse
	if err := env.Client.Get(ctx, api.PathComplianceCount, nil, &total); err != nil {
		env.Soft(api.PathComplianceCount, err)
		return
	}
	per := map[string]int{}
	sum, same := 0, 0
	for _, st := range ComplianceStatuses {
		var c client.IntResponse
		if err := env.Client.Get(ctx, api.PathComplianceCount, map[string][]string{"complianceStatus": {st}}, &c); err != nil {
			env.Soft(api.PathComplianceCount, err)
			return
		}
		per[st] = c.Response
		sum += c.Response
		if c.Response == total.Response {
			same++
		}
	}
	// If every status returns the total, the filter is ignored.
	filterWorks := total.Response <= 0 || same != len(ComplianceStatuses)
	if !filterWorks {
		env.Log.Warn("compliance/count ignores complianceStatus; using compliance/detail only")
	} else {
		s.Set(MCompliance, "Devices by overall compliance status (compliance/count).", "{device}", float64(total.Response), attribute.String("status", "all"))
		for st, v := range per {
			s.Set(MCompliance, "Devices by overall compliance status (compliance/count).", "{device}", float64(v), attribute.String("status", collector.Label(st)))
		}
	}
	// Per-type breakdown, paged with 1-based offsets.
	devices := map[string]string{}
	for page := 0; page < 100; page++ {
		var d api.ComplianceDetail
		q := map[string][]string{"limit": {strconv.Itoa(api.MaxPageCompliance)}, "offset": {strconv.Itoa(page*api.MaxPageCompliance + 1)}}
		if err := env.Client.Get(ctx, api.PathComplianceDetail, q, &d); err != nil {
			env.Soft(api.PathComplianceDetail, err)
			return
		}
		for _, r := range d.Response {
			s.Add(MComplianceChecks, "Compliance checks by type and status (compliance/detail).", "{check}", 1,
				attribute.String("type", collector.Label(r.ComplianceType)), attribute.String("status", collector.Label(r.Status)))
			cur := devices[r.DeviceUUID]
			switch {
			case r.Status == "NON_COMPLIANT":
				devices[r.DeviceUUID] = "NON_COMPLIANT"
			case r.Status == "ERROR" && cur != "NON_COMPLIANT":
				devices[r.DeviceUUID] = "ERROR"
			case cur == "" && r.Status != "NOT_APPLICABLE":
				devices[r.DeviceUUID] = r.Status
			}
		}
		if len(d.Response) < api.MaxPageCompliance {
			break
		}
	}
	if !filterWorks {
		counts := map[string]int{}
		for _, st := range devices {
			counts[st]++
		}
		s.Set(MCompliance, "Devices by overall compliance status (compliance/count).", "{device}", float64(len(devices)), attribute.String("status", "all"))
		for st, v := range counts {
			s.Set(MCompliance, "Devices by overall compliance status (compliance/count).", "{device}", float64(v), attribute.String("status", collector.Label(st)))
		}
	}
}

func licenses(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) {
	for page := 1; page <= 100; page++ {
		var l api.LicenseSummary
		q := map[string][]string{"page_number": {strconv.Itoa(page)}, "limit": {strconv.Itoa(api.MaxPageLicenses)}, "order": {"asc"}}
		if err := env.Client.Get(ctx, api.PathLicenseSummary, q, &l); err != nil {
			env.Soft(api.PathLicenseSummary, err)
			return
		}
		for _, r := range l.Response {
			s.Add(MLicenses, "Devices by licence level, network licence, registration status and expiry.", "{device}", 1,
				attribute.String("device_type", collector.Label(r.DeviceType)),
				attribute.String("dna_level", collector.Label(r.DNALevel)),
				attribute.String("network_license", collector.Label(r.NetworkLicense)),
				attribute.String("registration_status", collector.Label(r.RegistrationStatus)),
				attribute.Bool("expired", r.IsLicenseExpired))
		}
		if len(l.Response) < api.MaxPageLicenses {
			return
		}
	}
}
