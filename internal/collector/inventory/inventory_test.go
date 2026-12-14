package inventory_test

import (
	"net/http"
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/inventory"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestInventory(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	s := h.Run(t, inventory.Collector{})
	d := h.Mock.Dataset()
	if v, _ := s.Value(inventory.MDevices); int(v) != len(d.Devices) {
		t.Fatalf("devices %v", v)
	}
	if v, _ := s.Value(inventory.MSites); int(v) != len(d.Sites) {
		t.Fatalf("sites %v", v)
	}
	all, _ := s.Value(inventory.MCompliance, attribute.String("status", "all"))
	nc, _ := s.Value(inventory.MCompliance, attribute.String("status", "non_compliant"))
	if all == 0 || nc == 0 || nc >= all {
		t.Fatalf("compliance all=%v non_compliant=%v", all, nc)
	}
	if got := s.Sum(inventory.MComplianceChecks); int(got) != len(d.Compliance) {
		t.Fatalf("checks %v, want %d", got, len(d.Compliance))
	}
	if got := s.Sum(inventory.MLicenses); int(got) != len(d.Licenses) {
		t.Fatalf("licences %v, want %d", got, len(d.Licenses))
	}
	if v, _ := s.Value(inventory.MEoX, attribute.String("type", "total")); v == 0 {
		t.Fatal("eox total missing")
	}
}

// ignoreStatusFilter simulates a Catalyst Center that ignores complianceStatus.
func ignoreStatusFilter(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		q.Del("complianceStatus")
		r.URL.RawQuery = q.Encode()
		next.ServeHTTP(w, r)
	})
}

func TestComplianceFallback(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil, ignoreStatusFilter)
	s := h.Run(t, inventory.Collector{})
	all, _ := s.Value(inventory.MCompliance, attribute.String("status", "all"))
	sum := s.Sum(inventory.MCompliance) - all
	if all == 0 || sum != all {
		t.Fatalf("fallback statuses sum %v, all %v", sum, all)
	}
}
