package services_test

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/services"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestServices(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	s := h.Run(t, services.Collector{})
	d := h.Mock.Dataset()
	var tx float64
	for _, r := range d.AAA {
		if r.ServerIP == "10.0.100.10" {
			tx += *r.Transactions
		}
	}
	got, _ := s.Value(services.MTransactions, attribute.String("service", "aaa"), attribute.String("server", "10.0.100.10"))
	if got != tx {
		t.Fatalf("aaa transactions %v, want %v", got, tx)
	}
	for _, svc := range []string{"aaa", "dhcp", "dns"} {
		if v, _ := s.Value(services.MServers, attribute.String("service", svc)); v != 2 {
			t.Errorf("%s servers %v", svc, v)
		}
	}
	if s.Sum(services.MAAAMethod, attribute.String("method", "eap")) == 0 {
		t.Fatal("eap transactions missing")
	}
	if len(s.Points(services.MLatency)) != 6 {
		t.Fatalf("latency series %d", len(s.Points(services.MLatency)))
	}
}
