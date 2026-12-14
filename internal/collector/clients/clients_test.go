package clients_test

import (
	"strings"
	"testing"
	"time"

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
	nowMs := time.Now().UnixMilli()

	// The mock returns the 24-hour population without a window; the
	// collector must only see the clients of the last 10 minutes.
	minIn, maxIn := 0, 0 // definitely inside / possibly inside (boundary)
	connected, wirelessRSSI, failed, scored, onboarded := 0, 0, 0, 0, 0
	for _, c := range d.Clients {
		age := nowMs - c.LastUpdatedTime
		if age < 9*60_000 {
			minIn++
		}
		if age <= 11*60_000 {
			maxIn++
		}
		conn := c.ConnectionStatus == "connected"
		if conn {
			connected++
			if c.Type == "Wireless" && c.Connection.RSSI != nil && *c.Connection.RSSI < 0 {
				wirelessRSSI++
			}
			if c.Onboarding.AvgRunDuration != nil && *c.Onboarding.AvgRunDuration > 0 {
				onboarded++
			}
		}
		if clients.Stage(c.Onboarding, conn) != "" {
			failed++
		}
		if c.Health != nil && c.Health.OverallScore != nil {
			scored++
		}
	}
	got := int(s.Sum(clients.MClients))
	if got < minIn || got > maxIn || maxIn > len(d.Clients)/2 {
		t.Fatalf("clients %d, want between %d and %d of %d (24 h population)", got, minIn, maxIn, len(d.Clients))
	}
	if v, _ := s.Value(clients.MAPICount, attribute.String("type", "all")); int(v) < minIn || int(v) > maxIn {
		t.Fatalf("reported count %v, want the window count", v)
	}
	if v, _ := s.Value(clients.MWindow); v != 600 {
		t.Fatalf("window %v", v)
	}
	if c := s.Sum(clients.MClients, attribute.String("status", "connected")); int(c) != connected {
		t.Fatalf("connected %v, want %d", c, connected)
	}
	for _, st := range []string{"connecting", "disconnected"} {
		if s.Sum(clients.MClients, attribute.String("status", st)) == 0 {
			t.Errorf("no %s clients", st)
		}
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
	if got := s.Sum(clients.MRSSI); int(got) != wirelessRSSI {
		t.Fatalf("RSSI observations %v, want %d (connected wireless with RSSI)", got, wirelessRSSI)
	}
	if got := s.Sum(clients.MOnboardFail); int(got) != failed || failed == 0 {
		t.Fatalf("onboarding failures %v, want %d", got, failed)
	}
	if got := s.Sum(clients.MOnboarding); int(got) != onboarded {
		t.Fatalf("onboarding observations %v, want %d", got, onboarded)
	}
	for _, st := range []string{"association", "authentication", "dhcp", "other"} {
		if s.Sum(clients.MOnboardFail, attribute.String("stage", st)) == 0 {
			t.Errorf("no failures in stage %s", st)
		}
	}
	if got := s.Sum(clients.MHealth); int(got) != scored {
		t.Fatalf("health observations %v, want %d (null scores must be skipped)", got, scored)
	}
	if s.Sum(clients.MRoamAttempts) == 0 || s.Sum(clients.MRoamFailed) == 0 {
		t.Fatal("roaming sums missing")
	}
	if got := s.Sum(clients.MFailureReason); int(got) != failed {
		t.Fatalf("failure reasons %v, want %d", got, failed)
	}
	if v, _ := s.Value(clients.MTruncated); v != 0 {
		t.Fatal("unexpected truncation")
	}
}

func TestFailureReasonLabels(t *testing.T) {
	h := collectortest.New(t, mock.Options{Clients: 3000}, nil)
	s := h.Run(t, clients.Collector{})
	got := map[string]float64{}
	for _, set := range s.Points(clients.MFailureReason) {
		v, _ := set.Value("reason")
		got[v.AsString()] += 1
	}
	for _, want := range []string{"association", "authentication", "dhcp", "other"} {
		if got[want] == 0 {
			t.Errorf("no %q reason series (got %v)", want, got)
		}
	}
	unspecified := false
	for r := range got {
		if strings.EqualFold(r, "success") || strings.HasSuffix(strings.ToLower(r), "rootcause") {
			t.Errorf("raw reason %q exported", r)
		}
		if strings.HasPrefix(r, "unspecified (") {
			unspecified = true
		}
	}
	if !unspecified {
		t.Errorf("failed clients with latestFailureReason SUCCESS not labelled unspecified (got %v)", got)
	}
	str := func(v string) *string { return &v }
	for in, want := range map[string]string{"SUCCESS": "unspecified (dhcp)", "success": "unspecified (dhcp)", "": "unspecified (dhcp)",
		"dhcpRootCause": "dhcp", "otherRootCause": "other", "someNewCause": "someNewCause"} {
		if g := clients.ReasonLabel(&api.ClientOnboarding{LatestFailureReason: str(in)}, "dhcp"); g != want {
			t.Errorf("ReasonLabel(%q) = %q, want %q", in, g, want)
		}
	}
	// SUCCESS alone is not a failure.
	if st := clients.Stage(&api.ClientOnboarding{LatestFailureReason: str("SUCCESS")}, false); st != "" {
		t.Errorf("SUCCESS gave stage %q", st)
	}
}

func TestStageOnlyForClientsThatAreNotConnected(t *testing.T) {
	r := "Client failed EAP authentication"
	if got := clients.Stage(&api.ClientOnboarding{AAAFailureReason: &r}, true); got != "" {
		t.Fatalf("connected client counted as failed (%s)", got)
	}
	if got := clients.Stage(&api.ClientOnboarding{AAAFailureReason: &r}, false); got != "authentication" {
		t.Fatalf("stage %q", got)
	}
	if got := clients.Stage(&api.ClientOnboarding{}, false); got != "" {
		t.Fatalf("disconnected client without a reason counted as failed (%s)", got)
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
	// About a third of the 24-hour population is in the window: > 500.
	h := collectortest.New(t, mock.Options{Clients: 2500}, map[string]string{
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
		{&api.ClientOnboarding{AssocFailureReason: str("x")}, true, ""},
		{&api.ClientOnboarding{AssocFailureReason: str("x")}, false, "association"},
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
