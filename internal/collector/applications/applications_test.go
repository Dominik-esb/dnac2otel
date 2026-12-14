package applications_test

import (
	"testing"

	"github.com/Dominik-esb/dnac2otel/internal/collector/applications"
	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/sitehealth"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestApplicationsFetchesSites(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, map[string]string{"DNAC2OTEL_COLLECTOR_APPLICATIONS_TOP": "3"})
	s := h.Run(t, applications.Collector{})
	// 5 buildings x top 3
	if got := len(s.Points(applications.MHealth)); got != 15 {
		t.Fatalf("health series %d, want 15", got)
	}
	if h.Mock.Requests("/dna/data/api/v1/siteHealthSummaries") == 0 {
		t.Fatal("sites should be fetched when site_health has not run")
	}
}

func TestApplicationsReusesSites(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, map[string]string{
		"DNAC2OTEL_COLLECTOR_APPLICATIONS_MAX_SITES": "2", "DNAC2OTEL_COLLECTOR_SITE_HEALTH_SITE_TYPES": "area,building",
	})
	h.Run(t, sitehealth.Collector{})
	before := h.Mock.Requests("/dna/data/api/v1/siteHealthSummaries")
	s := h.Run(t, applications.Collector{})
	if h.Mock.Requests("/dna/data/api/v1/siteHealthSummaries") != before {
		t.Fatal("applications re-fetched sites")
	}
	if got := len(s.Points(applications.MApps)); got != 2 {
		t.Fatalf("sites queried %d, want 2", got)
	}
}

func TestApplicationsFetchesBuildingsWhenSiteHealthHasOnlyAreas(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	h.Run(t, sitehealth.Collector{})
	before := h.Mock.Requests("/dna/data/api/v1/siteHealthSummaries")
	s := h.Run(t, applications.Collector{})
	if h.Mock.Requests("/dna/data/api/v1/siteHealthSummaries") == before {
		t.Fatal("buildings were not fetched")
	}
	if got := len(s.Points(applications.MApps)); got != 5 {
		t.Fatalf("sites queried %d, want 5", got)
	}
}
