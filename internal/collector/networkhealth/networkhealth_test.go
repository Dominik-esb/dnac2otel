package networkhealth_test

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/networkhealth"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestNetworkHealth(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 100}, nil)
	s := h.Run(t, networkhealth.Collector{})
	d := h.Mock.Dataset()
	total, _ := s.Value("dnac_network_health_devices", attribute.String("state", "total"))
	if int(total) != len(d.Devices) {
		t.Fatalf("total devices %v, want %d", total, len(d.Devices))
	}
	score, ok := s.Value("dnac_network_health_score_percent")
	if !ok || score <= 0 || score > 100 {
		t.Fatalf("bad score %v", score)
	}
	good, _ := s.Value("dnac_network_health_devices", attribute.String("state", "good"))
	fair, _ := s.Value("dnac_network_health_devices", attribute.String("state", "fair"))
	poor, _ := s.Value("dnac_network_health_devices", attribute.String("state", "poor"))
	none, _ := s.Value("dnac_network_health_devices", attribute.String("state", "no_health"))
	if good+fair+poor+none != total {
		t.Fatalf("buckets %v+%v+%v+%v != %v", good, fair, poor, none, total)
	}
	if v, ok := s.Value("dnac_network_health_devices", attribute.String("state", "maintenance")); !ok || v != 2 {
		t.Fatalf("maintenance = %v", v)
	}
	if s.Sum("dnac_network_health_category_devices", attribute.String("state", "total")) != total {
		t.Fatal("category totals do not add up")
	}
	if _, ok := s.Value("dnac_network_health_category_score_percent", attribute.String("category", "wireless")); !ok {
		t.Fatal("missing wireless category score")
	}
}
