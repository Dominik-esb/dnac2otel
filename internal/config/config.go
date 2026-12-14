// Package config parses dnac2otel flags. Every flag can also be set with an
// environment variable: DNAC2OTEL_ + the flag name in upper case with dots and
// dashes replaced by underscores (--dnac.url -> DNAC2OTEL_DNAC_URL,
// --collector.clients -> DNAC2OTEL_COLLECTOR_CLIENTS). Flags win over env.
package config

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// CollectorConfig holds the common settings of one collector.
type CollectorConfig struct {
	Enabled     bool
	Interval    time.Duration
	Timeout     time.Duration
	Concurrency int
}

// CollectorDefault describes a collector for flag registration.
type CollectorDefault struct {
	Name     string
	Enabled  bool
	Interval time.Duration
	Help     string
}

// Defaults lists every collector with its default state and interval.
var Defaults = []CollectorDefault{
	{"network_health", true, 5 * time.Minute, "overall network health"},
	{"client_health", true, 5 * time.Minute, "overall client health"},
	{"site_health", true, 10 * time.Minute, "per-site health summaries"},
	{"devices", true, 5 * time.Minute, "network devices (aggregated by default)"},
	{"clients", true, 15 * time.Minute, "client details aggregated per site (heavy)"},
	{"interfaces", false, 15 * time.Minute, "interfaces aggregated per site and role (heavy)"},
	{"issues", true, 5 * time.Minute, "assurance issues"},
	{"services", true, 10 * time.Minute, "AAA, DHCP and DNS service health"},
	{"system", true, 5 * time.Minute, "Catalyst Center system health and performance"},
	{"inventory", true, 15 * time.Minute, "inventory, compliance, EoX and licences"},
	{"fabric", false, 10 * time.Minute, "SD-Access fabric site, VN and transit health"},
	{"applications", false, 15 * time.Minute, "application health per site (top N)"},
}

// Config is the full runtime configuration.
type Config struct {
	DNACURL            string
	Username           string
	Password           string
	PasswordFile       string
	InsecureSkipVerify bool
	CAFile             string
	Cluster            string

	RateLimit      float64
	Burst          int
	RequestTimeout time.Duration
	MaxRetries     int

	OTLPEndpoint string
	OTLPProtocol string
	OTLPInterval time.Duration
	OTLPInsecure bool
	// OTLPCompression is "gzip" or "none".
	OTLPCompression string
	// OTLPMaxBatch is the maximum number of data points per OTLP export
	// request; larger collections are split into several requests.
	OTLPMaxBatch int

	ListenAddress string
	MetricsPath   string
	LogLevel      string
	LogFormat     string

	Collectors map[string]*CollectorConfig

	DevicesPerDevice      bool
	DevicesSiteDepth      int
	SiteHealthDeviceRoles bool
	SiteHealthMaxDepth    int
	// ClientsWindow is the startTime/endTime window of client list queries.
	ClientsWindow         time.Duration
	SiteHealthSiteTypes   []string
	ClientsSiteDepth      int
	ClientsSSID           bool
	ClientsMaxSSIDs       int
	ClientsFailureReasons int
	ClientsMaxPages       int
	InterfacesSiteDepth   int
	InterfacesMaxPages    int
	IssuesMaxPages        int
	IssuesSiteDepth       int
	ApplicationsTopN      int
	ApplicationsMaxSites  int
	ApplicationsMaxPages  int
}

// EnvName returns the environment variable for a flag name.
func EnvName(flagName string) string {
	r := strings.NewReplacer(".", "_", "-", "_")
	return "DNAC2OTEL_" + strings.ToUpper(r.Replace(flagName))
}

type stringList struct{ v *[]string }

func (s stringList) String() string {
	if s.v == nil {
		return ""
	}
	return strings.Join(*s.v, ",")
}

func (s stringList) Set(v string) error {
	*s.v = nil
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(strings.ToLower(p)); p != "" {
			*s.v = append(*s.v, p)
		}
	}
	return nil
}

// Parse parses args (without the program name) and the environment.
func Parse(args []string, getenv func(string) string) (*Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	c := &Config{Collectors: map[string]*CollectorConfig{}, SiteHealthSiteTypes: []string{"area"}}
	fs := flag.NewFlagSet("dnac2otel", flag.ContinueOnError)
	fs.StringVar(&c.DNACURL, "dnac.url", "", "Catalyst Center base URL, e.g. https://dnac.example.com")
	fs.StringVar(&c.Username, "dnac.username", "", "API user (read-only role recommended)")
	fs.StringVar(&c.PasswordFile, "password-file", "", "file containing the API password (env DNAC2OTEL_PASSWORD_FILE)")
	fs.BoolVar(&c.InsecureSkipVerify, "dnac.insecure-skip-verify", false, "skip TLS certificate verification")
	fs.StringVar(&c.CAFile, "dnac.ca-file", "", "PEM CA bundle to verify the Catalyst Center certificate")
	fs.StringVar(&c.Cluster, "dnac.cluster", "", "value of the dnac.cluster resource attribute (default: URL host name)")
	fs.Float64Var(&c.RateLimit, "client.rate-limit", 1, "global API request rate (requests per second)")
	fs.IntVar(&c.Burst, "client.burst", 3, "global API request burst")
	fs.DurationVar(&c.RequestTimeout, "client.timeout", 60*time.Second, "timeout of a single API request")
	fs.IntVar(&c.MaxRetries, "client.max-retries", 3, "retries for 429, 5xx and network errors (0 = no retries; negative values are rejected)")
	fs.StringVar(&c.OTLPEndpoint, "otlp.endpoint", "", "OTLP endpoint (host:port for grpc, host:port or URL for http); empty disables OTLP push")
	fs.StringVar(&c.OTLPProtocol, "otlp.protocol", "grpc", "OTLP protocol: grpc or http")
	fs.DurationVar(&c.OTLPInterval, "otlp.interval", 60*time.Second, "OTLP export interval")
	fs.BoolVar(&c.OTLPInsecure, "otlp.insecure", false, "use plaintext (no TLS) for OTLP")
	fs.StringVar(&c.OTLPCompression, "otlp.compression", "gzip", "OTLP compression: gzip or none")
	fs.IntVar(&c.OTLPMaxBatch, "otlp.max-batch-series", 2000, "maximum data points per OTLP export request (larger exports are split; 0 = no limit)")
	fs.StringVar(&c.ListenAddress, "web.listen-address", ":9877", "address for /metrics, /healthz, /readyz and the status page")
	fs.StringVar(&c.MetricsPath, "web.telemetry-path", "/metrics", "path of the Prometheus endpoint")
	fs.StringVar(&c.LogLevel, "log.level", "info", "log level: debug, info, warn, error")
	fs.StringVar(&c.LogFormat, "log.format", "text", "log format: text or json")

	for _, d := range Defaults {
		cc := &CollectorConfig{}
		c.Collectors[d.Name] = cc
		fs.BoolVar(&cc.Enabled, "collector."+d.Name, d.Enabled, "enable the "+d.Name+" collector: "+d.Help)
		fs.DurationVar(&cc.Interval, "collector."+d.Name+".interval", d.Interval, "poll interval of the "+d.Name+" collector")
		fs.DurationVar(&cc.Timeout, "collector."+d.Name+".timeout", 0, "hard timeout of one "+d.Name+" run (default: 90% of the interval)")
		fs.IntVar(&cc.Concurrency, "collector."+d.Name+".concurrency", 2, "parallel API requests of the "+d.Name+" collector")
	}
	fs.BoolVar(&c.DevicesPerDevice, "collector.devices.per-device", false, "also export per-device series (health, CPU, memory, uptime, clients, temperature)")
	fs.IntVar(&c.DevicesSiteDepth, "collector.devices.site-depth", 3, "site hierarchy depth used to aggregate devices and AP radios (3 = Global/Region/Country, 4 = building)")
	fs.BoolVar(&c.SiteHealthDeviceRoles, "collector.site_health.device-roles", false, "export site device counts and health per device role (9 roles; multiplies series per site)")
	fs.Var(stringList{&c.SiteHealthSiteTypes}, "collector.site_health.site-types", "site types requested and exported by site_health (comma list of area,building,floor; buildings and floors multiply series)")
	fs.IntVar(&c.SiteHealthMaxDepth, "collector.site_health.max-depth", 3, "export only area sites at most this deep in the hierarchy (3 = Global/Region/Country; 0 = unlimited); buildings and floors are not affected")
	fs.DurationVar(&c.ClientsWindow, "collector.clients.window", 10*time.Minute, "clients seen in this window before now are listed (startTime/endTime); without a window the API returns the last 24 hours")
	fs.IntVar(&c.ClientsSiteDepth, "collector.clients.site-depth", 3, "site hierarchy depth used to aggregate clients (3 = Global/Region/Country)")
	fs.BoolVar(&c.ClientsSSID, "collector.clients.ssid", true, "add the ssid label to client metrics")
	fs.IntVar(&c.ClientsMaxSSIDs, "collector.clients.max-ssids", 20, "keep the N largest SSIDs, group the rest as \"other\"")
	fs.IntVar(&c.ClientsFailureReasons, "collector.clients.failure-reasons", 10, "keep the N most common failure reasons, group the rest as \"other\"")
	fs.IntVar(&c.ClientsMaxPages, "collector.clients.max-pages", 200, "maximum number of 500-client pages per run")
	fs.IntVar(&c.InterfacesSiteDepth, "collector.interfaces.site-depth", 3, "site hierarchy depth used to aggregate interfaces")
	fs.IntVar(&c.InterfacesMaxPages, "collector.interfaces.max-pages", 200, "maximum number of 1000-interface pages per run")
	fs.IntVar(&c.IssuesMaxPages, "collector.issues.max-pages", 40, "maximum number of 25-issue pages per run")
	fs.IntVar(&c.IssuesSiteDepth, "collector.issues.site-depth", 3, "site hierarchy depth used to aggregate issues")
	fs.IntVar(&c.ApplicationsTopN, "collector.applications.top", 10, "applications exported per site (by usage)")
	fs.IntVar(&c.ApplicationsMaxSites, "collector.applications.max-sites", 50, "maximum number of building sites queried per run")
	fs.IntVar(&c.ApplicationsMaxPages, "collector.applications.max-pages", 10, "maximum pages of 100 applications fetched per site; the top N ranking covers only the fetched pages when a site has more (dnac_applications_truncated)")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	var envErr []error
	fs.VisitAll(func(f *flag.Flag) {
		if set[f.Name] {
			return
		}
		if v := getenv(EnvName(f.Name)); v != "" {
			if err := fs.Set(f.Name, v); err != nil {
				envErr = append(envErr, fmt.Errorf("%s: %w", EnvName(f.Name), err))
			}
		}
	})
	if len(envErr) > 0 {
		return nil, errors.Join(envErr...)
	}
	if c.PasswordFile != "" {
		b, err := os.ReadFile(c.PasswordFile)
		if err != nil {
			return nil, fmt.Errorf("read password file: %w", err)
		}
		c.Password = strings.TrimRight(string(b), "\r\n")
	} else {
		c.Password = getenv("DNAC2OTEL_PASSWORD")
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	return c, c.validate()
}

func (c *Config) validate() error {
	var errs []error
	if c.DNACURL == "" {
		errs = append(errs, errors.New("--dnac.url (DNAC2OTEL_DNAC_URL) is required"))
	} else if u, err := url.Parse(c.DNACURL); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		errs = append(errs, fmt.Errorf("--dnac.url %q must be an http(s) URL", c.DNACURL))
	} else if c.Cluster == "" {
		c.Cluster = u.Hostname()
	}
	if c.Username == "" {
		errs = append(errs, errors.New("--dnac.username (DNAC2OTEL_DNAC_USERNAME) is required"))
	}
	if c.Password == "" {
		errs = append(errs, errors.New("password missing: set DNAC2OTEL_PASSWORD or DNAC2OTEL_PASSWORD_FILE"))
	}
	if c.OTLPProtocol != "grpc" && c.OTLPProtocol != "http" {
		errs = append(errs, fmt.Errorf("--otlp.protocol must be grpc or http, got %q", c.OTLPProtocol))
	}
	if c.OTLPCompression != "gzip" && c.OTLPCompression != "none" {
		errs = append(errs, fmt.Errorf("--otlp.compression must be gzip or none, got %q", c.OTLPCompression))
	}
	if c.OTLPMaxBatch < 0 {
		errs = append(errs, errors.New("--otlp.max-batch-series must not be negative"))
	}
	if c.RateLimit <= 0 || c.Burst <= 0 {
		errs = append(errs, errors.New("--client.rate-limit and --client.burst must be positive"))
	}
	for _, t := range c.SiteHealthSiteTypes {
		if t != "area" && t != "building" && t != "floor" {
			errs = append(errs, fmt.Errorf("--collector.site_health.site-types: unknown site type %q", t))
		}
	}
	for name, cc := range c.Collectors {
		if cc.Interval < 10*time.Second {
			errs = append(errs, fmt.Errorf("--collector.%s.interval must be at least 10s", name))
		}
		if cc.Concurrency < 1 {
			cc.Concurrency = 1
		}
		if cc.Timeout <= 0 {
			cc.Timeout = cc.Interval * 9 / 10
		}
	}
	if c.ApplicationsMaxPages < 1 {
		errs = append(errs, errors.New("--collector.applications.max-pages must be at least 1"))
	}
	if c.MaxRetries < 0 {
		errs = append(errs, fmt.Errorf("--client.max-retries must not be negative, got %d", c.MaxRetries))
	}
	if c.SiteHealthMaxDepth < 0 {
		errs = append(errs, errors.New("--collector.site_health.max-depth must not be negative"))
	}
	if c.ClientsWindow < time.Minute || c.ClientsWindow > 24*time.Hour {
		errs = append(errs, errors.New("--collector.clients.window must be between 1m and 24h"))
	}
	if c.ClientsSiteDepth < 1 || c.DevicesSiteDepth < 1 || c.InterfacesSiteDepth < 1 || c.IssuesSiteDepth < 1 {
		errs = append(errs, errors.New("site depth flags must be at least 1"))
	}
	return errors.Join(errs...)
}

// Enabled returns the names of enabled collectors, sorted.
func (c *Config) Enabled() []string {
	var out []string
	for n, cc := range c.Collectors {
		if cc.Enabled {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Usage prints flag help to stderr.
func Usage() {
	_, _ = Parse([]string{"-h"}, func(string) string { return "" })
}
