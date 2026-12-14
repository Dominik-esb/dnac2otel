// Package interfaces aggregates interface state and statistics per site and
// device role (GET /dna/data/api/v1/interfaces). Interfaces are never
// exported individually. Off by default: large deployments have >100k
// interfaces.
package interfaces

import (
	"context"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the interfaces collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "interfaces" }

// Metric names.
const (
	MInterfaces  = "dnac_interfaces"
	MUtilization = "dnac_interfaces_utilization_percent"
	MErrors      = "dnac_interfaces_errors"
	MDiscards    = "dnac_interfaces_discards"
	MWithErrors  = "dnac_interfaces_with_errors"
	MTruncated   = "dnac_interfaces_list_truncated"
)

var utilBounds = []float64{1, 5, 10, 25, 50, 75, 90}

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	q := map[string][]string{"view": {"configuration,statistics"}}
	res, err := client.GetAllPages[api.Interface](ctx, env.Client, api.PathInterfaces, q, client.PageOptions{
		PageSize: api.MaxPageInterfaces, Concurrency: env.Concurrency, MaxPages: env.Config.InterfacesMaxPages,
	})
	if err != nil {
		return err
	}
	tr := 0.0
	if res.Truncated {
		tr = 1
	}
	s.Set(MTruncated, "1 if the interface list was cut by --collector.interfaces.max-pages.", "", tr)
	for _, ifc := range res.Items {
		role := "unknown"
		if d, ok := env.Shared.Device(ifc.NetworkDeviceID); ok {
			role = d.Role
		}
		site := attribute.String("site", collector.SiteAtDepth(ifc.SiteHierarchy, env.Config.InterfacesSiteDepth))
		roleA := attribute.String("role", role)
		s.Add(MInterfaces, "Interfaces by site, device role, admin and oper status.", "{interface}", 1, site, roleA,
			attribute.String("admin_status", collector.Label(collector.Deref(ifc.AdminStatus))),
			attribute.String("oper_status", collector.Label(collector.Deref(ifc.OperStatus))))
		for dir, p := range map[string]*float64{"rx": ifc.RxUtilization, "tx": ifc.TxUtilization} {
			if v, ok := collector.V(p); ok {
				s.Observe(MUtilization, "Distribution of interface utilisation by site, role and direction.", "%", utilBounds, v,
					site, roleA, attribute.String("direction", dir))
			}
		}
		hasErr := false
		for dir, p := range map[string]*float64{"rx": ifc.RxError, "tx": ifc.TxError} {
			if v, ok := collector.V(p); ok {
				s.Add(MErrors, "Interface errors in the last Assurance interval, summed by site, role and direction.", "{error}", v, site, roleA, attribute.String("direction", dir))
				hasErr = hasErr || v > 0
			}
		}
		for dir, p := range map[string]*float64{"rx": ifc.RxDiscards, "tx": ifc.TxDiscards} {
			if v, ok := collector.V(p); ok {
				s.Add(MDiscards, "Interface discards in the last Assurance interval, summed by site, role and direction.", "{packet}", v, site, roleA, attribute.String("direction", dir))
			}
		}
		e := 0.0
		if hasErr {
			e = 1
		}
		s.Add(MWithErrors, "Interfaces with errors in the last Assurance interval.", "{interface}", e, site, roleA)
	}
	return nil
}
