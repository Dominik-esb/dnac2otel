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
		if st.AsString() == "floor" {
			t.Fatal("floor sites exported although not selected")
		}
	}
	// Ground truth: clients under Site-A.
	want := 0
	for _, c := range h.Mock.Dataset().Clients {
		if strings.HasPrefix(c.SiteHierarchy, "Global/EMEA/DE/Site-A/") {
			want++
		}
	}
	got := s.Sum(sitehealth.MClientCount, attribute.String("site", "Global/EMEA/DE/Site-A"), attribute.String("type", "all"))
	if int(got) != want {
		t.Fatalf("Site-A clients %v, want %d", got, want)
	}
	if g := s.Sum(sitehealth.MClientCount, attribute.String("site", "Global"), attribute.String("type", "all")); g != 400 {
		t.Fatalf("global summary clients %v", g)
	}
	if len(h.Env.Shared.Sites()) == 0 {
		t.Fatal("sites not shared")
	}
	if s.Sum(sitehealth.MIssues, attribute.String("site", "Global"), attribute.String("priority", "all")) == 0 {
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
