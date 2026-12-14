package clienthealth_test

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/clienthealth"
	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestClientHealth(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 300}, nil)
	s := h.Run(t, clienthealth.Collector{})
	all, _ := s.Value("dnac_client_health_clients", attribute.String("type", "all"))
	wired, _ := s.Value("dnac_client_health_clients", attribute.String("type", "wired"))
	wl, _ := s.Value("dnac_client_health_clients", attribute.String("type", "wireless"))
	// The client-health API counts connected clients, not the 24-hour list.
	connected := 0
	for _, c := range h.Mock.Dataset().Clients {
		if c.ConnectionStatus == "connected" {
			connected++
		}
	}
	if int(all) != connected || connected == 0 || wired+wl != all {
		t.Fatalf("all=%v wired=%v wireless=%v", all, wired, wl)
	}
	if got := s.Sum("dnac_client_health_category_clients"); got != all {
		t.Fatalf("category sum %v != %v", got, all)
	}
	for _, typ := range []string{"all", "wired", "wireless"} {
		if v, ok := s.Value("dnac_client_health_score_percent", attribute.String("type", typ)); !ok || v < 0 || v > 100 {
			t.Fatalf("score %s = %v", typ, v)
		}
	}
}
