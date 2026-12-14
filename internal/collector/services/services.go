// Package services exports AAA, DHCP and DNS service health per server
// (GET /dna/data/api/v1/{aaa,dhcp,dns}Services). Rows are reported per
// server and observing device; they are summed per server.
package services

import (
	"context"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/client"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the services collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "services" }

// Metric names.
const (
	MTransactions = "dnac_service_transactions"
	MFailed       = "dnac_service_failed_transactions"
	MLatency      = "dnac_service_latency_milliseconds"
	MObservers    = "dnac_service_reporting_devices"
	MAAAMethod    = "dnac_service_aaa_transactions"
	MAAAMethodErr = "dnac_service_aaa_failed_transactions"
	MAAALatency   = "dnac_service_aaa_latency_milliseconds"
	MServers      = "dnac_service_servers"
)

type agg struct {
	tx, failed, latSum, latW, observers float64
	eap, eapF, mab, mabF                float64
	eapLat, eapW, mabLat, mabW          float64
}

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	ok := 0
	var lastErr error
	for _, svc := range []struct{ name, path string }{{"aaa", api.PathAAAServices}, {"dhcp", api.PathDHCPServices}, {"dns", api.PathDNSServices}} {
		res, err := client.GetAllPages[api.ServiceRow](ctx, env.Client, svc.path, nil, client.PageOptions{
			PageSize: api.MaxPageServices, Concurrency: env.Concurrency, MaxPages: 20,
		})
		if err != nil {
			env.Soft(svc.path, err)
			lastErr = err
			continue
		}
		ok++
		by := map[string]*agg{}
		for _, r := range res.Items {
			a := by[r.ServerIP]
			if a == nil {
				a = &agg{}
				by[r.ServerIP] = a
			}
			a.observers++
			tx, _ := collector.V(r.Transactions)
			fail, _ := collector.V(r.FailedTransactions)
			a.tx += tx
			a.failed += fail
			if v, ok := collector.V(r.Latency); ok {
				w := tx
				if w <= 0 {
					w = 1
				}
				a.latSum += v * w
				a.latW += w
			}
			if svc.name == "aaa" {
				e, _ := collector.V(r.EAPTransactions)
				ef, _ := collector.V(r.EAPFailedTransactions)
				m, _ := collector.V(r.MABTransactions)
				mf, _ := collector.V(r.MABFailedTransactions)
				a.eap, a.eapF, a.mab, a.mabF = a.eap+e, a.eapF+ef, a.mab+m, a.mabF+mf
				if v, ok := collector.V(r.EAPLatency); ok && e > 0 {
					a.eapLat, a.eapW = a.eapLat+v*e, a.eapW+e
				}
				if v, ok := collector.V(r.MABLatency); ok && m > 0 {
					a.mabLat, a.mabW = a.mabLat+v*m, a.mabW+m
				}
			}
		}
		svcA := attribute.String("service", svc.name)
		s.Set(MServers, "Servers seen per service.", "{server}", float64(len(by)), svcA)
		for ip, a := range by {
			at := []attribute.KeyValue{svcA, attribute.String("server", ip)}
			s.Set(MTransactions, "Transactions per service and server in the last Assurance interval.", "{transaction}", a.tx, at...)
			s.Set(MFailed, "Failed transactions per service and server in the last Assurance interval.", "{transaction}", a.failed, at...)
			s.Set(MObservers, "Network devices reporting transactions for the server.", "{device}", a.observers, at...)
			if a.latW > 0 {
				s.Set(MLatency, "Transaction-weighted average latency per service and server.", "ms", a.latSum/a.latW, at...)
			}
			if svc.name == "aaa" {
				for _, m := range []struct {
					method          string
					tx, fail, l, lw float64
				}{{"eap", a.eap, a.eapF, a.eapLat, a.eapW}, {"mab", a.mab, a.mabF, a.mabLat, a.mabW}} {
					ma := attribute.String("method", m.method)
					s.Set(MAAAMethod, "AAA transactions per server and method (eap, mab).", "{transaction}", m.tx, at[1], ma)
					s.Set(MAAAMethodErr, "Failed AAA transactions per server and method.", "{transaction}", m.fail, at[1], ma)
					if m.lw > 0 {
						s.Set(MAAALatency, "Average AAA latency per server and method.", "ms", m.l/m.lw, at[1], ma)
					}
				}
			}
		}
	}
	if ok == 0 && lastErr != nil {
		return lastErr
	}
	return nil
}
