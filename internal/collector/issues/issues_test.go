package issues_test

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/collector/issues"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestIssues(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, nil)
	s := h.Run(t, issues.Collector{})
	d := h.Mock.Dataset()
	want := map[string]int{}
	for _, is := range d.Issues {
		if is.Status == "ACTIVE" {
			want[is.Priority]++
		}
	}
	for p, n := range want {
		if v, _ := s.Value(issues.MOpen, attribute.String("priority", map[string]string{"P1": "p1", "P2": "p2", "P3": "p3", "P4": "p4"}[p])); int(v) != n {
			t.Errorf("open %s = %v, want %d", p, v, n)
		}
	}
	if got := s.Sum(issues.MIssues); int(got) != len(d.Issues) {
		t.Fatalf("listed issues %v, want %d", got, len(d.Issues))
	}
	if v, _ := s.Value(issues.MTotal); int(v) != len(d.Issues) {
		t.Fatalf("reported %v", v)
	}
	if s.Sum(issues.MIssues, attribute.String("site", "global")) == 0 {
		t.Fatal("global issues not labelled")
	}
}

func TestIssuesPageCap(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 10}, map[string]string{"DNAC2OTEL_COLLECTOR_ISSUES_MAX_PAGES": "1"})
	s := h.Run(t, issues.Collector{})
	if v, _ := s.Value(issues.MTruncated); v != 1 {
		t.Fatal("truncation not reported")
	}
	if got := s.Sum(issues.MIssues); got != 25 {
		t.Fatalf("expected 25 issues, got %v", got)
	}
}
