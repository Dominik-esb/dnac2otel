package system_test

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/system"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestSystem(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	s := h.Run(t, system.Collector{})
	if v, ok := s.Value(system.MPerformance, attribute.String("kpi", "cpu"), attribute.String("units", "%")); !ok || v <= 0 {
		t.Fatalf("cpu %v", v)
	}
	if _, ok := s.Value(system.MPerformance, attribute.String("kpi", "network_tx_rate"), attribute.String("units", "Kbps")); !ok {
		t.Fatal("network kpi missing")
	}
	if got := s.Sum(system.MEvents); got != 4 {
		t.Fatalf("events %v", got)
	}
	if v, _ := s.Value(system.MInfo, attribute.String("version", "2.3.7.11")); v != 1 {
		t.Fatal("version info missing")
	}
}
