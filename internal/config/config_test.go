package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func base() map[string]string {
	return map[string]string{
		"DNAC2OTEL_DNAC_URL": "https://dnac.example.com", "DNAC2OTEL_DNAC_USERNAME": "monitor", "DNAC2OTEL_PASSWORD": "x",
	}
}

func TestEnvName(t *testing.T) {
	for in, want := range map[string]string{
		"dnac.url":                     "DNAC2OTEL_DNAC_URL",
		"collector.clients":            "DNAC2OTEL_COLLECTOR_CLIENTS",
		"collector.devices.per-device": "DNAC2OTEL_COLLECTOR_DEVICES_PER_DEVICE",
		"dnac.insecure-skip-verify":    "DNAC2OTEL_DNAC_INSECURE_SKIP_VERIFY",
		"collector.network_health":     "DNAC2OTEL_COLLECTOR_NETWORK_HEALTH",
		"password-file":                "DNAC2OTEL_PASSWORD_FILE",
	} {
		if got := EnvName(in); got != want {
			t.Errorf("EnvName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaults(t *testing.T) {
	c, err := Parse(nil, env(base()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Cluster != "dnac.example.com" || c.ListenAddress != ":9877" || c.OTLPProtocol != "grpc" || c.RateLimit != 1 || c.Burst != 3 {
		t.Fatalf("unexpected defaults %+v", c)
	}
	if !c.Collectors["clients"].Enabled || c.Collectors["clients"].Interval != 15*time.Minute {
		t.Fatal("clients defaults")
	}
	if c.Collectors["interfaces"].Enabled || c.Collectors["fabric"].Enabled || c.Collectors["applications"].Enabled {
		t.Fatal("heavy/optional collectors must be off by default")
	}
	if c.Collectors["network_health"].Timeout != 270*time.Second {
		t.Fatalf("timeout default %v", c.Collectors["network_health"].Timeout)
	}
	if strings.Join(c.SiteHealthSiteTypes, ",") != "area" || c.SiteHealthDeviceRoles {
		t.Fatalf("site types %v", c.SiteHealthSiteTypes)
	}
	if c.Collectors["site_health"].Interval != 10*time.Minute || c.DevicesSiteDepth != 3 {
		t.Fatal("site_health interval or devices depth default")
	}
	if c.ClientsWindow != 10*time.Minute || c.SiteHealthMaxDepth != 3 {
		t.Fatalf("clients window %v, site_health max depth %d", c.ClientsWindow, c.SiteHealthMaxDepth)
	}
	if c.OTLPCompression != "gzip" || c.OTLPMaxBatch != 2000 {
		t.Fatalf("otlp defaults %q %d", c.OTLPCompression, c.OTLPMaxBatch)
	}
}

func TestEnvAndFlagPrecedence(t *testing.T) {
	m := base()
	m["DNAC2OTEL_COLLECTOR_CLIENTS"] = "false"
	m["DNAC2OTEL_COLLECTOR_INTERFACES"] = "true"
	m["DNAC2OTEL_COLLECTOR_SITE_HEALTH_SITE_TYPES"] = "Floor, building"
	m["DNAC2OTEL_OTLP_PROTOCOL"] = "http"
	c, err := Parse([]string{"--otlp.protocol=grpc", "--collector.clients.interval=20m"}, env(m))
	if err != nil {
		t.Fatal(err)
	}
	if c.Collectors["clients"].Enabled || !c.Collectors["interfaces"].Enabled {
		t.Fatal("env not applied")
	}
	if c.OTLPProtocol != "grpc" {
		t.Fatal("flag must win over env")
	}
	if c.Collectors["clients"].Interval != 20*time.Minute {
		t.Fatal("interval flag")
	}
	if strings.Join(c.SiteHealthSiteTypes, ",") != "floor,building" {
		t.Fatalf("site types %v", c.SiteHealthSiteTypes)
	}
}

func TestPasswordFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(p, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := base()
	delete(m, "DNAC2OTEL_PASSWORD")
	m["DNAC2OTEL_PASSWORD_FILE"] = p
	c, err := Parse(nil, env(m))
	if err != nil || c.Password != "from-file" {
		t.Fatalf("password file: %v %q", err, c.Password)
	}
}

func TestValidation(t *testing.T) {
	cases := map[string]func(map[string]string){
		"no url":      func(m map[string]string) { delete(m, "DNAC2OTEL_DNAC_URL") },
		"bad url":     func(m map[string]string) { m["DNAC2OTEL_DNAC_URL"] = "dnac.example.com" },
		"no user":     func(m map[string]string) { delete(m, "DNAC2OTEL_DNAC_USERNAME") },
		"no password": func(m map[string]string) { delete(m, "DNAC2OTEL_PASSWORD") },
		"protocol":    func(m map[string]string) { m["DNAC2OTEL_OTLP_PROTOCOL"] = "udp" },
		"site type":   func(m map[string]string) { m["DNAC2OTEL_COLLECTOR_SITE_HEALTH_SITE_TYPES"] = "campus" },
		"interval":    func(m map[string]string) { m["DNAC2OTEL_COLLECTOR_CLIENTS_INTERVAL"] = "1s" },
		"bad bool":    func(m map[string]string) { m["DNAC2OTEL_COLLECTOR_CLIENTS"] = "maybe" },
	}
	for name, mod := range cases {
		m := base()
		mod(m)
		if _, err := Parse(nil, env(m)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestErrorDoesNotContainPassword(t *testing.T) {
	m := base()
	m["DNAC2OTEL_PASSWORD"] = "super-secret-value"
	m["DNAC2OTEL_OTLP_PROTOCOL"] = "udp"
	_, err := Parse(nil, env(m))
	if err == nil || strings.Contains(err.Error(), "super-secret-value") {
		t.Fatalf("unexpected error %v", err)
	}
}
