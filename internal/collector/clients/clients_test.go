package clients_test

import (
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/collector/clients"
	"github.com/Dominik-esb/dnac2otel/internal/collector/collectortest"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func TestClientsAggregation(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 2000}, nil)
	s := h.Run(t, clients.Collector{})
	d := h.Mock.Dataset()
	if got := s.Sum(clients.MClients); int(got) != len(d.Clients) {
		t.Fatalf("clients %v, want %d", got, len(d.Clients))
	}
	if v, _ := s.Value(clients.MAPICount, attribute.String("type", "all")); int(v) != len(d.Clients) {
		t.Fatalf("reported count %v", v)
	}
	// Site depth 3: no building or floor names in labels.
	for _, set := range s.Points(clients.MClients) {
		site, _ := set.Value("site")
		if strings.Count(site.AsString(), "/") != 2 {
			t.Fatalf("site %q is not at depth 3", site.AsString())
		}
		if _, ok := set.Value("mac"); ok {
			t.Fatal("per-client label found")
		}
	}
	wireless, failed := 0, 0
	for _, c := range d.Clients {
		if c.Type == "Wireless" {
			wireless++
		}
		if clients.Stage(c.Onboarding, c.ConnectionStatus == "CONNECTED") != "" {
			failed++
		}
	}
	if got := s.Sum(clients.MRSSI); int(got) != wireless {
		t.Fatalf("RSSI observations %v, want %d", got, wireless)
	}
	if got := s.Sum(clients.MOnboardFail); int(got) != failed || failed == 0 {
		t.Fatalf("onboarding failures %v, want %d", got, failed)
	}
	if got := s.Sum(clients.MOnboarding) + s.Sum(clients.MOnboardFail); int(got) != len(d.Clients) {
		t.Fatalf("onboarded + failed = %v, want %d", got, len(d.Clients))
	}
	for _, st := range []string{"association", "authentication", "dhcp", "other"} {
		if s.Sum(clients.MOnboardFail, attribute.String("stage", st)) == 0 {
			t.Errorf("no failures in stage %s", st)
		}
	}
	if s.Sum(clients.MHealth) != float64(len(d.Clients)) {
		t.Fatal("overall health histogram does not cover every client")
	}
	if s.Sum(clients.MRoamAttempts) == 0 || s.Sum(clients.MRoamFailed) == 0 {
		t.Fatal("roaming sums missing")
	}
	if s.Sum(clients.MFailureReason) == 0 {
		t.Fatal("failure reasons missing")
	}
	if v, _ := s.Value(clients.MTruncated); v != 0 {
		t.Fatal("unexpected truncation")
	}
}

func TestClientsBoundedLabels(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 600}, map[string]string{
		"DNAC2OTEL_COLLECTOR_CLIENTS_MAX_SSIDS":       "1",
		"DNAC2OTEL_COLLECTOR_CLIENTS_FAILURE_REASONS": "2",
		"DNAC2OTEL_COLLECTOR_CLIENTS_SITE_DEPTH":      "2",
	})
	s := h.Run(t, clients.Collector{})
	ssids, reasons := map[string]bool{}, map[string]bool{}
	for _, set := range s.Points(clients.MClients) {
		v, _ := set.Value("ssid")
		ssids[v.AsString()] = true
		site, _ := set.Value("site")
		if strings.Count(site.AsString(), "/") != 1 {
			t.Fatalf("site %q not at depth 2", site.AsString())
		}
	}
	for _, set := range s.Points(clients.MFailureReason) {
		v, _ := set.Value("reason")
		reasons[v.AsString()] = true
	}
	// "" (wired), the top SSID and "other"
	if len(ssids) != 3 || !ssids["other"] {
		t.Fatalf("ssid values %v", ssids)
	}
	if len(reasons) != 3 || !reasons["other"] {
		t.Fatalf("reason values %v", reasons)
	}
}

func TestClientsSSIDOptOutAndTruncation(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 700}, map[string]string{
		"DNAC2OTEL_COLLECTOR_CLIENTS_SSID":      "false",
		"DNAC2OTEL_COLLECTOR_CLIENTS_MAX_PAGES": "1",
	})
	s := h.Run(t, clients.Collector{})
	for _, set := range s.Points(clients.MClients) {
		if _, ok := set.Value("ssid"); ok {
			t.Fatal("ssid label present after opt-out")
		}
	}
	if v, _ := s.Value(clients.MTruncated); v != 1 {
		t.Fatal("truncation not reported")
	}
	if got := s.Sum(clients.MClients); got != 500 {
		t.Fatalf("expected one page of 500 clients, got %v", got)
	}
}

func TestStage(t *testing.T) {
	str := func(v string) *string { return &v }
	cases := []struct {
		o         *api.ClientOnboarding
		connected bool
		want      string
	}{
		{nil, false, ""},
		{&api.ClientOnboarding{}, false, ""},
		{&api.ClientOnboarding{AssocFailureReason: str("x")}, true, "association"},
		{&api.ClientOnboarding{AAAFailureReason: str("x")}, false, "authentication"},
		{&api.ClientOnboarding{DHCPFailureReason: str("x")}, false, "dhcp"},
		{&api.ClientOnboarding{OtherFailureReason: str("x")}, false, "other"},
		{&api.ClientOnboarding{LatestFailureReason: str("N/A")}, false, ""},
		{&api.ClientOnboarding{LatestFailureReason: str("EAP timeout")}, false, "authentication"},
		{&api.ClientOnboarding{LatestFailureReason: str("DHCP timeout")}, false, "dhcp"},
		{&api.ClientOnboarding{LatestFailureReason: str("Association rejected")}, false, "association"},
		{&api.ClientOnboarding{LatestFailureReason: str("Something")}, false, "other"},
		{&api.ClientOnboarding{LatestFailureReason: str("Something")}, true, ""},
	}
	for i, c := range cases {
		if got := clients.Stage(c.o, c.connected); got != c.want {
			t.Errorf("case %d: got %q want %q", i, got, c.want)
		}
	}
}

func TestClientsHistogramsHaveNoSSID(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 300}, nil)
	s := h.Run(t, clients.Collector{})
	for _, m := range []string{clients.MHealth, clients.MRSSI, clients.MSNR, clients.MOnboarding, clients.MDataRate, clients.MStepDuration} {
		for _, set := range s.Points(m) {
			if _, ok := set.Value("ssid"); ok {
				t.Fatalf("%s has an ssid label", m)
			}
		}
	}
	ssid := false
	for _, set := range s.Points(clients.MClients) {
		if _, ok := set.Value("ssid"); ok {
			ssid = true
		}
	}
	if !ssid {
		t.Fatal("dnac_clients lost the ssid label")
	}
}
