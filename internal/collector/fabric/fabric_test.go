package fabric_test

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/fabric"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestFabric(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	s := h.Run(t, fabric.Collector{})
	for kind, n := range map[string]float64{"site": 2, "vn": 3, "transit": 1} {
		if v, _ := s.Value(fabric.MEntities, attribute.String("kind", kind)); v != n {
			t.Errorf("%s entities %v, want %v", kind, v, n)
		}
	}
	if len(s.Points(fabric.MHealth)) != 6 {
		t.Fatalf("health series %d", len(s.Points(fabric.MHealth)))
	}
}
