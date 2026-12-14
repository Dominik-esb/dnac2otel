package applications_test

import (
	"testing"

	"github.com/Dominik-esb/dnac2otel/internal/collector/applications"
	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/sitehealth"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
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

// Regression test for issue #2: 401 applications with increasing usage, so
// the busiest one is the only row on page five.
func TestApplicationsRankOverAllPages(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10, ApplicationsPerSite: 401}, map[string]string{
		"DNAC2OTEL_COLLECTOR_APPLICATIONS_TOP": "1", "DNAC2OTEL_COLLECTOR_APPLICATIONS_MAX_SITES": "1",
	})
	s := h.Run(t, applications.Collector{})
	if got := topApp(t, s); got != "app-0401" {
		t.Fatalf("top application %q, want app-0401 from page five", got)
	}
	if v := single(t, s, applications.MApps); v != 401 {
		t.Fatalf("application count %v, want 401", v)
	}
	if v := single(t, s, applications.MTruncated); v != 0 {
		t.Fatal("truncation reported although every page was fetched")
	}
	if got := h.Mock.Requests("/dna/data/api/v1/networkApplications"); got != 5 {
		t.Fatalf("%d application pages requested, want 5", got)
	}
}

func TestApplicationsTruncationIsReported(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10, ApplicationsPerSite: 401}, map[string]string{
		"DNAC2OTEL_COLLECTOR_APPLICATIONS_TOP": "1", "DNAC2OTEL_COLLECTOR_APPLICATIONS_MAX_SITES": "1",
		"DNAC2OTEL_COLLECTOR_APPLICATIONS_MAX_PAGES": "4",
	})
	s := h.Run(t, applications.Collector{})
	if v := single(t, s, applications.MTruncated); v != 1 {
		t.Fatal("truncation not reported")
	}
	// The count still comes from page.count; the ranking is partial.
	if v := single(t, s, applications.MApps); v != 401 {
		t.Fatalf("application count %v, want the reported 401", v)
	}
	if got := topApp(t, s); got != "app-0400" {
		t.Fatalf("partial top application %q, want app-0400", got)
	}
}

func single(t *testing.T, s *snapshot.Snapshot, metric string) float64 {
	t.Helper()
	pts := s.Points(metric)
	if len(pts) != 1 {
		t.Fatalf("%s: %d series, want 1", metric, len(pts))
	}
	return s.Sum(metric)
}

func topApp(t *testing.T, s *snapshot.Snapshot) string {
	t.Helper()
	pts := s.Points(applications.MUsage)
	if len(pts) != 1 {
		t.Fatalf("%d usage series, want 1", len(pts))
	}
	v, _ := pts[0].Value("application")
	return v.AsString()
}
