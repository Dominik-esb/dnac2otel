// Package mock is a synthetic Cisco Catalyst Center API used by the tests,
// by `dnac2otel mock` and by the compose "mock" profile. All data is
// generated; nothing comes from a real system.
package mock

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dominik-esb/dnac2otel/internal/api"
)

// Options configures the mock server.
type Options struct {
	Username string
	Password string
	// Clients is the number of synthetic clients (default 2000).
	Clients int
	// Buildings is the number of buildings (default and minimum 5); more
	// buildings simulate a large deployment.
	Buildings int
	// Seed makes the dataset reproducible (default 1).
	Seed uint64
	// TokenTTL is the lifetime of issued tokens (default 60m).
	TokenTTL time.Duration
	// Epoch is how often measured values change (default 5m).
	Epoch time.Duration
	// ThrottleEvery answers every Nth API request with 429 (0 = never).
	ThrottleEvery int
	// RetryAfter is the Retry-After header value sent with 429 ("" = none).
	RetryAfter string
	// ApplicationsPerSite, if set, replaces the applications of every
	// building with this many, named app-0001 and up, whose usage equals
	// their number (the busiest is last).
	ApplicationsPerSite int
	// PageDelay is added to every list request (simulates slow pages).
	PageDelay time.Duration
	// Now overrides the clock (tests).
	Now func() time.Time
}

// Server implements http.Handler.
type Server struct {
	opts Options

	mu       sync.Mutex
	tokens   map[string]time.Time
	data     *Dataset
	epoch    uint64
	requests map[string]int
	methods  map[string]int
	total    int
}

// New returns a mock server.
func New(opts Options) *Server {
	if opts.Username == "" {
		opts.Username = "admin"
	}
	if opts.Password == "" {
		opts.Password = "mock-password"
	}
	if opts.Clients <= 0 {
		opts.Clients = 2000
	}
	if opts.Seed == 0 {
		opts.Seed = 1
	}
	if opts.TokenTTL <= 0 {
		opts.TokenTTL = 60 * time.Minute
	}
	if opts.Epoch <= 0 {
		opts.Epoch = 5 * time.Minute
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Server{opts: opts, tokens: map[string]time.Time{}, requests: map[string]int{}, methods: map[string]int{}}
}

// Dataset returns the current dataset (generating it if needed).
func (s *Server) Dataset() *Dataset {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dataset()
}

func (s *Server) dataset() *Dataset {
	now := s.opts.Now()
	ep := uint64(now.UnixNano() / int64(s.opts.Epoch))
	if s.data == nil || ep != s.epoch {
		s.data = Generate(s.opts.Seed, s.opts.Clients, s.opts.Buildings, ep, now)
		if n := s.opts.ApplicationsPerSite; n > 0 {
			for site := range s.data.Applications {
				apps := make([]api.NetworkApplication, n)
				for i := range apps {
					usage, score := float64(i+1), 8.0
					apps[i] = api.NetworkApplication{ID: fmt.Sprintf("%s-app-%04d", site, i+1), ApplicationName: fmt.Sprintf("app-%04d", i+1),
						BusinessRelevance: "default", SiteID: site, Usage: &usage, HealthScore: &score}
				}
				s.data.Applications[site] = apps
			}
		}
		s.epoch = ep
	}
	return s.data
}

// Requests returns how often each path was requested.
func (s *Server) Requests(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[path]
}

// Methods returns how often each HTTP method was seen.
func (s *Server) Methods() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for k, v := range s.methods {
		out[k] = v
	}
	return out
}

// ExpireTokens invalidates all issued tokens (tests).
func (s *Server) ExpireTokens() {
	s.mu.Lock()
	s.tokens = map[string]time.Time{}
	s.mu.Unlock()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"response": []map[string]any{{"errorCode": status, "message": msg, "detail": nil}},
		"version":  "1.0",
	})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.methods[r.Method]++
	s.requests[r.URL.Path]++
	s.mu.Unlock()

	if r.URL.Path == api.PathAuthToken {
		s.auth(w, r)
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method Not Allowed"})
		return
	}
	tok := r.Header.Get("X-Auth-Token")
	s.mu.Lock()
	exp, ok := s.tokens[tok]
	valid := ok && s.opts.Now().Before(exp)
	s.total++
	throttle := s.opts.ThrottleEvery > 0 && s.total%s.opts.ThrottleEvery == 0
	d := s.dataset()
	s.mu.Unlock()
	if !valid {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	if throttle {
		if s.opts.RetryAfter != "" {
			w.Header().Set("Retry-After", s.opts.RetryAfter)
		}
		apiError(w, http.StatusTooManyRequests, "Too many requests")
		return
	}
	h, ok := routes[r.URL.Path]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not Found"})
		return
	}
	if s.opts.PageDelay > 0 && r.URL.Query().Get("limit") != "" {
		time.Sleep(s.opts.PageDelay)
	}
	h(w, r, d)
}

func (s *Server) auth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method Not Allowed"})
		return
	}
	u, p, ok := r.BasicAuth()
	if !ok || u != s.opts.Username || p != s.opts.Password {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication has failed. Please provide valid credentials."})
		return
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	tok := "mock-" + hex.EncodeToString(b)
	s.mu.Lock()
	s.tokens[tok] = s.opts.Now().Add(s.opts.TokenTTL)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"Token": tok})
}

type handler func(w http.ResponseWriter, r *http.Request, d *Dataset)

var routes = map[string]handler{
	api.PathNetworkHealth: func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		writeJSON(w, 200, d.networkHealth())
	},
	api.PathClientHealth: func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		writeJSON(w, 200, d.clientHealth())
	},
	api.PathSiteHealthSummaries: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		var rows []api.SiteHealthSummary
		types := r.URL.Query()["siteType"]
		for _, st := range d.Sites {
			if st.Type == "global" || (len(types) > 0 && !slices.Contains(types, st.Type)) {
				continue
			}
			rows = append(rows, d.siteSummary(st))
		}
		page(w, r, rows, limitSiteHealth)
	},
	"/dna/data/api/v1/siteHealthSummaries/count": func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		count(w, len(d.Sites)-1)
	},
	api.PathSiteHealthAnalytics: func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		writeJSON(w, 200, map[string]any{"response": d.siteSummary(nil), "version": "1.0"})
	},
	api.PathNetworkDevices: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, d.Devices, limitDevices)
	},
	"/dna/data/api/v1/networkDevices/count": func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		count(w, len(d.Devices))
	},
	api.PathClients: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		in, ok := clientWindow(w, r, d.Clients)
		if !ok {
			return
		}
		page(w, r, filterClients(in, r.URL.Query().Get("type")), limitClients)
	},
	api.PathClientsCount: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		q := r.URL.Query()
		if b := q.Get("band"); b != "" && b != "2.4GHZ" && b != "5GHZ" && b != "6GHZ" {
			apiError(w, 400, "Invalid band value. Allowed values are 2.4GHZ, 5GHZ, 6GHZ")
			return
		}
		in, ok := clientWindow(w, r, d.Clients)
		if !ok {
			return
		}
		// Like the real system, only the type filter and the time window are
		// honoured here (connectionStatus, band, ssid, ... are ignored).
		count(w, len(filterClients(in, q.Get("type"))))
	},
	api.PathInterfaces: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, d.Interfaces, limitInterfaces)
	},
	"/dna/data/api/v1/interfaces/count": func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		count(w, len(d.Interfaces))
	},
	api.PathIssues: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, filterIssues(d.Issues, r), limitIssues)
	},
	api.PathIssuesCount: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		count(w, len(filterIssues(d.Issues, r)))
	},
	api.PathAAAServices: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, d.AAA, limitServices)
	},
	api.PathDHCPServices: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, d.DHCP, limitServices)
	},
	api.PathDNSServices: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, d.DNS, limitServices)
	},
	api.PathSystemHealth: func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		ts := d.Generated.UTC().Format(time.RFC3339)
		writeJSON(w, 200, api.SystemHealth{Hostname: "cc-node-01", Version: "2.3.7.11", HealthEvents: []api.SystemHealthEvent{
			{Severity: 1, Hostname: "cc-node-01", Domain: "infrastructure", SubDomain: "compute", State: "healthy", Status: "healthy", Description: "Node is healthy", Timestamp: ts},
			{Severity: 1, Hostname: "cc-node-01", Domain: "infrastructure", SubDomain: "storage", State: "healthy", Status: "healthy", Description: "Disk usage normal", Timestamp: ts},
			{Severity: 3, Hostname: "cc-node-01", Domain: "platform", SubDomain: "services", State: "warning", Status: "degraded", Description: "Service restart detected", Timestamp: ts},
			{Severity: 2, Hostname: "cc-node-01", Domain: "network", SubDomain: "interfaces", State: "info", Status: "healthy", Description: "Cluster link up", Timestamp: ts},
		}})
	},
	api.PathSystemPerformance: func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		m := d.Generated.Minute()
		writeJSON(w, 200, api.SystemPerformance{HostName: "cc-node-01", Version: "2.3.7.11", KPIs: map[string]api.KPI{
			"cpu":             {Utilization: fmt.Sprintf("%.2f", 20+float64(m%17)), Units: "%"},
			"memory":          {Utilization: fmt.Sprintf("%.2f", 61+float64(m%7)/2), Units: "%"},
			"network tx_rate": {Utilization: fmt.Sprintf("%.2f", 1800+float64(m*37%900)), Units: "Kbps"},
			"network rx_rate": {Utilization: fmt.Sprintf("%.2f", 2600+float64(m*53%1100)), Units: "Kbps"},
		}})
	},
	api.PathDeviceCount: func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		writeJSON(w, 200, map[string]any{"response": len(d.Devices), "version": "1.0"})
	},
	api.PathSiteCount: func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		writeJSON(w, 200, map[string]any{"response": len(d.Sites), "version": "1.0"})
	},
	api.PathComplianceCount: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		want := r.URL.Query().Get("complianceStatus")
		overall := map[string]string{}
		for _, c := range d.Compliance {
			cur := overall[c.DeviceUUID]
			switch {
			case c.Status == "NON_COMPLIANT":
				overall[c.DeviceUUID] = "NON_COMPLIANT"
			case c.Status == "ERROR" && cur != "NON_COMPLIANT":
				overall[c.DeviceUUID] = "ERROR"
			case cur == "":
				overall[c.DeviceUUID] = "COMPLIANT"
			}
		}
		n := 0
		for _, st := range overall {
			if want == "" || strings.EqualFold(want, st) {
				n++
			}
		}
		writeJSON(w, 200, map[string]any{"response": n, "version": "1.0"})
	},
	api.PathComplianceDetail: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		items, ok := slice(w, r, d.Compliance, limitCompliance)
		if ok {
			writeJSON(w, 200, map[string]any{"response": items, "version": "1.0"})
		}
	},
	api.PathEoXSummary: func(w http.ResponseWriter, _ *http.Request, d *Dataset) {
		hw, sw := 0, 0
		for _, dev := range d.Devices {
			if strings.HasPrefix(dev.Name, "rtr") {
				hw++
			}
			if strings.HasPrefix(dev.Name, "sw-access-a") {
				sw++
			}
		}
		writeJSON(w, 200, api.EoXSummary{Response: api.EoXCounts{HardwareCount: hw, SoftwareCount: sw, ModuleCount: 2, TotalCount: hw + sw + 2}})
	},
	api.PathLicenseSummary: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		q := r.URL.Query()
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > limitLicenses {
			apiError(w, 400, "limit must be between 1 and 500")
			return
		}
		pn, _ := strconv.Atoi(q.Get("page_number"))
		if pn < 1 {
			pn = 1
		}
		start := (pn - 1) * limit
		end := min(start+limit, len(d.Licenses))
		rows := []api.LicenseRow{}
		if start < len(d.Licenses) {
			rows = d.Licenses[start:end]
		}
		writeJSON(w, 200, api.LicenseSummary{Response: rows})
	},
	api.PathFabricSiteHealth: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, d.FabricSites, limitFabric)
	},
	api.PathVirtualNetworkHealth: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, d.VNs, limitFabric)
	},
	api.PathTransitNetworkHealth: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		page(w, r, d.Transits, limitFabric)
	},
	api.PathNetworkApplications: func(w http.ResponseWriter, r *http.Request, d *Dataset) {
		ids := r.URL.Query()["siteId"]
		if len(ids) == 0 {
			apiError(w, 400, "siteId is mandatory")
			return
		}
		var rows []api.NetworkApplication
		for _, idv := range ids {
			for _, one := range strings.Split(idv, ",") {
				rows = append(rows, d.Applications[one]...)
			}
		}
		page(w, r, rows, limitApplications)
	},
}

// clientWindow keeps the clients whose lastUpdatedTime lies in
// [startTime, endTime] (epoch milliseconds). Without a window the whole
// 24-hour population is returned, like the real API.
func clientWindow(w http.ResponseWriter, r *http.Request, in []api.Client) ([]api.Client, bool) {
	q := r.URL.Query()
	if q.Get("startTime") == "" && q.Get("endTime") == "" {
		return in, true
	}
	start, err1 := strconv.ParseInt(q.Get("startTime"), 10, 64)
	end, err2 := strconv.ParseInt(q.Get("endTime"), 10, 64)
	if err1 != nil || err2 != nil || start > end {
		apiError(w, 400, "Invalid startTime/endTime: both are required, in epoch milliseconds, startTime <= endTime")
		return nil, false
	}
	var out []api.Client
	for _, c := range in {
		if c.LastUpdatedTime >= start && c.LastUpdatedTime <= end {
			out = append(out, c)
		}
	}
	return out, true
}

func filterClients(in []api.Client, typ string) []api.Client {
	if typ == "" {
		return in
	}
	var out []api.Client
	for _, c := range in {
		if strings.EqualFold(c.Type, typ) {
			out = append(out, c)
		}
	}
	return out
}

func filterIssues(in []api.Issue, r *http.Request) []api.Issue {
	q := r.URL.Query()
	prio, status := q.Get("priority"), q.Get("issueStatus")
	var out []api.Issue
	for _, is := range in {
		if prio != "" && !strings.EqualFold(prio, is.Priority) {
			continue
		}
		if status != "" && !strings.EqualFold(status, is.Status) {
			continue
		}
		out = append(out, is)
	}
	return out
}

func count(w http.ResponseWriter, n int) {
	writeJSON(w, 200, map[string]any{"response": map[string]int{"count": n}, "version": "1.0"})
}

// slice applies limit and the 1-based offset, validating the page size.
func slice[T any](w http.ResponseWriter, r *http.Request, items []T, maxLimit int) ([]T, bool) {
	q := r.URL.Query()
	limit, offset := 25, 1
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			apiError(w, 400, fmt.Sprintf("Invalid limit %q: must be between 1 and %d", v, maxLimit))
			return nil, false
		}
		limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			apiError(w, 400, "Invalid offset: offset is 1-based")
			return nil, false
		}
		offset = n
	}
	start := offset - 1
	if start >= len(items) {
		return []T{}, true
	}
	return items[start:min(start+limit, len(items))], true
}

// Page limits the mock enforces. They are written out here rather than taken
// from internal/api, so that a wrong client constant fails the tests the way
// it fails against a real Catalyst Center (HTTP 400).
const (
	limitClients      = 500
	limitDevices      = 500
	limitInterfaces   = 1000
	limitSiteHealth   = 20
	limitIssues       = 25
	limitServices     = 100 // aaa/dhcp/dnsServices: 1-100 on 2.3.7.x
	limitCompliance   = 500
	limitLicenses     = 500
	limitFabric       = 100
	limitApplications = 100
)

func page[T any](w http.ResponseWriter, r *http.Request, items []T, maxLimit int) {
	out, ok := slice(w, r, items, maxLimit)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	writeJSON(w, 200, map[string]any{
		"response": out,
		"page":     map[string]any{"limit": limit, "offset": max(offset, 1), "count": len(items)},
		"version":  "1.0",
	})
}
