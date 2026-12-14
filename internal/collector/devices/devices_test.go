package devices_test

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/devices"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestDevicesAggregated(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	s := h.Run(t, devices.Collector{})
	d := h.Mock.Dataset()
	if got := s.Sum(devices.MDevices); int(got) != len(d.Devices) {
		t.Fatalf("devices %v, want %d", got, len(d.Devices))
	}
	if s.Has(devices.MDevScore) || s.Has(devices.MDevCPU) {
		t.Fatal("per-device series exported without --collector.devices.per-device")
	}
	if got := s.Sum(devices.MMaintenance); got != 2 {
		t.Fatalf("maintenance %v", got)
	}
	for _, set := range s.Points(devices.MDevices) {
		if _, ok := set.Value("device"); ok {
			t.Fatal("device label on aggregate metric")
		}
		site, _ := set.Value("site")
		if n := len(site.AsString()); n == 0 {
			t.Fatal("empty site")
		}
	}
	radios := 0
	for _, dev := range d.Devices {
		if dev.APDetails != nil {
			radios += len(dev.APDetails.Radios)
		}
	}
	if got := s.Sum(devices.MAPs); int(got) != radios {
		t.Fatalf("radios %v, want %d", got, radios)
	}
	if got := s.Sum(devices.MRadioNoise, attribute.String("band", "6GHz")); got == 0 {
		t.Fatal("no 6GHz radio noise observations")
	}
	if _, ok := h.Env.Shared.Device(d.Devices[0].ID); !ok {
		t.Fatal("devices not shared")
	}
}

func TestDevicesPerDevice(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, map[string]string{"DNAC2OTEL_COLLECTOR_DEVICES_PER_DEVICE": "true"})
	s := h.Run(t, devices.Collector{})
	d := h.Mock.Dataset()
	if got := len(s.Points(devices.MDevReach)); got != len(d.Devices) {
		t.Fatalf("reachable series %d, want %d", got, len(d.Devices))
	}
	if !s.Has(devices.MDevScore) || !s.Has(devices.MDevTemp) || !s.Has(devices.MDevUptime) {
		t.Fatal("per-device metrics missing")
	}
	name := d.Devices[0].Name
	found := false
	for _, set := range s.Points(devices.MDevReach) {
		if v, _ := set.Value(attribute.Key("device")); v.AsString() == name {
			found = true
		}
	}
	if !found {
		t.Fatalf("device %s not exported", name)
	}
}
