package sitehealth_test

import (
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/sitehealth"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestSiteHealthDefaultTypes(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 400}, nil)
	s := h.Run(t, sitehealth.Collector{})
	for _, set := range s.Points(sitehealth.MClientCount) {
		st, _ := set.Value("site_type")
		if v := st.AsString(); v != "area" && v != "global" {
			t.Fatalf("site type %s exported although only areas are selected by default", v)
		}
	}
	// Ground truth: clients under the DE area.
	want := 0
	for _, c := range h.Mock.Dataset().Clients {
		if c.ConnectionStatus == "connected" && strings.HasPrefix(c.SiteHierarchy, "Global/EMEA/DE/") {
			want++
		}
	}
	got := s.Sum(sitehealth.MClientCount, attribute.String("site", "Global/EMEA/DE"), attribute.String("type", "all"))
	if int(got) != want {
		t.Fatalf("DE clients %v, want %d", got, want)
	}
	// Only role="all" by default; 4 issue priorities.
	for _, set := range s.Points(sitehealth.MDeviceCount) {
		if r, _ := set.Value("role"); r.AsString() != "all" {
			t.Fatalf("role %s exported without --collector.site_health.device-roles", r.AsString())
		}
	}
	// The mock must only have served areas (siteType filter).
	for _, ref := range h.Env.Shared.Sites() {
		if ref.Type != "area" {
			t.Fatalf("site type %s requested", ref.Type)
		}
	}
	connected := 0
	for _, c := range h.Mock.Dataset().Clients {
		if c.ConnectionStatus == "connected" {
			connected++
		}
	}
	if g := s.Sum(sitehealth.MClientCount, attribute.String("site", "Global"), attribute.String("type", "all")); int(g) != connected {
		t.Fatalf("global summary clients %v", g)
	}
	if len(h.Env.Shared.Sites()) == 0 {
		t.Fatal("sites not shared")
	}
	if s.Sum(sitehealth.MIssues, attribute.String("site", "Global")) == 0 {
		t.Fatal("no issues in global summary")
	}
}

func TestSiteHealthFloors(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 50}, map[string]string{"DNAC2OTEL_COLLECTOR_SITE_HEALTH_SITE_TYPES": "floor"})
	s := h.Run(t, sitehealth.Collector{})
	for _, set := range s.Points(sitehealth.MDeviceCount) {
		st, _ := set.Value("site_type")
		if v := st.AsString(); v != "floor" && v != "global" {
			t.Fatalf("unexpected site type %s", v)
		}
	}
}

func TestSiteHealthDeviceRoles(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 50}, map[string]string{
		"DNAC2OTEL_COLLECTOR_SITE_HEALTH_DEVICE_ROLES": "true", "DNAC2OTEL_COLLECTOR_SITE_HEALTH_SITE_TYPES": "building",
	})
	s := h.Run(t, sitehealth.Collector{})
	if s.Sum(sitehealth.MDeviceCount, attribute.String("site", "Global/EMEA/DE/Site-A"), attribute.String("role", "access")) == 0 {
		t.Fatal("no access role series with device-roles enabled")
	}
}

func TestSiteHealthMaxDepth(t *testing.T) {
	// The mock has nested areas (Zone-A/Room-N) below country level.
	for _, tc := range []struct {
		depth string
		max   int
	}{{"", 3}, {"2", 2}, {"0", 5}} {
		env := map[string]string{}
		if tc.depth != "" {
			env["DNAC2OTEL_COLLECTOR_SITE_HEALTH_MAX_DEPTH"] = tc.depth
		}
		h := collectortest.New(t, mock.Options{Clients: 50}, env)
		s := h.Run(t, sitehealth.Collector{})
		deepest := 0
		for _, set := range s.Points(sitehealth.MDeviceCount) {
			v, _ := set.Value("site")
			deepest = max(deepest, strings.Count(v.AsString(), "/")+1)
		}
		if deepest != tc.max {
			t.Fatalf("max-depth %q: deepest exported site has depth %d, want %d", tc.depth, deepest, tc.max)
		}
	}
}
