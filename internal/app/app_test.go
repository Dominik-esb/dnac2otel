package app

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Dominik-esb/dnac2otel/internal/config"
	"github.com/Dominik-esb/dnac2otel/internal/mock"
)

func newApp(t *testing.T, password string) (*App, *mock.Server) {
	t.Helper()
	m := mock.New(mock.Options{Username: "u", Password: "secret-pw", Clients: 300})
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	cfg, err := config.Parse(nil, func(k string) string {
		return map[string]string{
			"DNAC2OTEL_DNAC_URL": srv.URL, "DNAC2OTEL_DNAC_USERNAME": "u", "DNAC2OTEL_PASSWORD": password,
			"DNAC2OTEL_CLIENT_RATE_LIMIT": "500", "DNAC2OTEL_CLIENT_BURST": "500", "DNAC2OTEL_DNAC_CLUSTER": "lab",
		}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), Build{Version: "test"}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return a, m
}

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

func TestEndToEnd(t *testing.T) {
	a, _ := newApp(t, "secret-pw")
	h := a.Handler()
	if code, _ := get(t, h, "/readyz"); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz before runs: %d", code)
	}
	for _, n := range a.Config.Enabled() {
		if err := a.Runner.RunOnce(context.Background(), n); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
	if code, _ := get(t, h, "/readyz"); code != http.StatusOK {
		t.Fatalf("readyz after runs: %d", code)
	}
	code, body := get(t, h, "/metrics")
	if code != 200 {
		t.Fatalf("/metrics %d", code)
	}
	for _, want := range []string{
		"dnac_network_health_score_percent ",
		`dnac_clients_rssi_dbm_bucket{`,
		`dnac2otel_collector_success{collector="clients"} 1`,
		`dnac2otel_api_requests_total{code="200",endpoint="/dna/data/api/v1/clients"}`,
		`dnac2otel_token_refreshes_total{result="success"} 1`,
		`dnac2otel_build_info{`,
		`service_instance_id="lab"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics lacks %q", want)
		}
	}
	if strings.Contains(body, "secret-pw") {
		t.Fatal("password exposed on /metrics")
	}
	if code, page := get(t, h, "/"); code != 200 || !strings.Contains(page, "client_health") || !strings.Contains(page, "Prometheus series") ||
		!strings.Contains(page, "Total (collector snapshots") || strings.Contains(page, "secret-pw") {
		t.Fatalf("status page %d", code)
	}
	if code, _ := get(t, h, "/healthz"); code != 200 {
		t.Fatal("healthz")
	}
}

func TestFailedRunKeepsServingAndReportsError(t *testing.T) {
	a, _ := newApp(t, "wrong")
	err := a.Runner.RunOnce(context.Background(), "network_health")
	if err == nil {
		t.Fatal("expected auth failure")
	}
	_, body := get(t, a.Handler(), "/metrics")
	if !strings.Contains(body, `dnac2otel_collector_success{collector="network_health"} 0`) ||
		!strings.Contains(body, `dnac2otel_collector_errors_total{collector="network_health",type="auth"} 1`) {
		t.Fatalf("error not reported in self metrics:\n%s", grep(body, "dnac2otel_collector"))
	}
	if strings.Contains(body, "wrong") && strings.Contains(body, "password") {
		t.Fatal("password leaked")
	}
}

func grep(s, sub string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, sub) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func TestDocs(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteDocs(context.Background(), &buf, Build{Version: "test"}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"`dnac_clients_rssi_dbm`", "`dnac2otel_api_requests_total`", "`dnac_device_health_score`", "`dnac_fabric_entities`"} {
		if !strings.Contains(out, want) {
			t.Errorf("docs lack %s", want)
		}
	}
}

// TestDefaultCardinalityBudget guards the default configuration against
// series explosions: a large deployment (400 buildings, about 8,000 devices,
// 40,000 clients) must stay well below 15,000 Prometheus series.
func TestDefaultCardinalityBudget(t *testing.T) {
	ms, err := Collect(context.Background(), Build{Version: "test"}, mock.Options{Buildings: 400, Clients: 40000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, m := range ms {
		total += PromSeries(m)
	}
	t.Logf("default configuration, 400 buildings, 40000 clients: %d Prometheus series", total)
	if total > 15000 {
		t.Fatalf("%d series exceed the 15,000 budget", total)
	}
}
