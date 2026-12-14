package interfaces_test

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/devices"
	"github.com/Dominik-esb/dnac2otel/internal/collector/interfaces"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestInterfaces(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	h.Run(t, devices.Collector{}) // learn device roles
	s := h.Run(t, interfaces.Collector{})
	d := h.Mock.Dataset()
	if got := s.Sum(interfaces.MInterfaces); int(got) != len(d.Interfaces) {
		t.Fatalf("interfaces %v, want %d", got, len(d.Interfaces))
	}
	if s.Sum(interfaces.MInterfaces, attribute.String("role", "unknown")) != 0 {
		t.Fatal("roles not resolved from the devices collector")
	}
	if s.Sum(interfaces.MInterfaces, attribute.String("oper_status", "down")) == 0 {
		t.Fatal("no down interfaces")
	}
	if !s.Has(interfaces.MUtilization) || !s.Has(interfaces.MErrors) {
		t.Fatal("statistics missing")
	}
	for _, set := range s.Points(interfaces.MInterfaces) {
		if _, ok := set.Value("interface"); ok {
			t.Fatal("per-interface label")
		}
	}
}

func TestInterfacesWithoutDevices(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	s := h.Run(t, interfaces.Collector{})
	if s.Sum(interfaces.MInterfaces, attribute.String("role", "unknown")) == 0 {
		t.Fatal("expected role=unknown when device roles are not known")
	}
}
