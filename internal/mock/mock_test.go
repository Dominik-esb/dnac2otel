package mock

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDeterministicStructure(t *testing.T) {
	now := time.Now()
	a := Generate(1, 500, 0, 1, now)
	b := Generate(1, 500, 0, 2, now)
	if len(a.Devices) != len(b.Devices) || len(a.Clients) != len(b.Clients) || len(a.Interfaces) != len(b.Interfaces) {
		t.Fatal("structure must not depend on the epoch")
	}
	for i := range a.Clients {
		if a.Clients[i].ID != b.Clients[i].ID || a.Clients[i].SiteHierarchy != b.Clients[i].SiteHierarchy {
			t.Fatal("client identity changed between epochs")
		}
	}
}

func TestSyntheticOnly(t *testing.T) {
	d := Generate(1, 2000, 0, 1, time.Now())
	for _, dev := range d.Devices {
		if !strings.HasPrefix(dev.ManagementIPAddress, "10.0.") {
			t.Fatalf("device IP %s outside 10.0.0.0/16", dev.ManagementIPAddress)
		}
	}
	for _, s := range d.Sites {
		if !strings.HasPrefix(s.Hierarchy, "Global") {
			t.Fatalf("site %s", s.Hierarchy)
		}
	}
	for _, c := range d.Clients {
		if !strings.HasPrefix(c.MACAddress, "02:00:") { // locally administered
			t.Fatalf("client MAC %s is not locally administered", c.MACAddress)
		}
	}
}

func TestAuthAndMethods(t *testing.T) {
	srv := httptest.NewServer(New(Options{Username: "u", Password: "p"}))
	defer srv.Close()
	resp, _ := http.Get(srv.URL + "/dna/intent/api/v1/site/count")
	if resp.StatusCode != 401 {
		t.Fatalf("no token: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/dna/system/api/v1/auth/token", nil)
	req.SetBasicAuth("u", "p")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("login: %v %d", err, resp.StatusCode)
	}
	var tok struct{ Token string }
	_ = json.NewDecoder(resp.Body).Decode(&tok)
	req, _ = http.NewRequest(http.MethodPut, srv.URL+"/dna/intent/api/v1/site/count", nil)
	req.Header.Set("X-Auth-Token", tok.Token)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("PUT: %d", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/dna/data/api/v1/networkApplications", nil)
	req.Header.Set("X-Auth-Token", tok.Token)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != 400 {
		t.Fatalf("networkApplications without siteId: %d", resp.StatusCode)
	}
}

func TestScale(t *testing.T) {
	d := Generate(1, 1000, 40, 1, time.Now())
	b := 0
	for _, s := range d.Sites {
		if s.Type == "building" {
			b++
		}
	}
	if b != 40 {
		t.Fatalf("buildings = %d, want 40", b)
	}
	names := map[string]bool{}
	for _, dev := range d.Devices {
		if names[dev.Name] {
			t.Fatalf("duplicate device name %s", dev.Name)
		}
		names[dev.Name] = true
	}
}

func TestServicesPageLimit(t *testing.T) {
	srv := httptest.NewServer(New(Options{Username: "u", Password: "p"}))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/dna/system/api/v1/auth/token", nil)
	req.SetBasicAuth("u", "p")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var tok struct{ Token string }
	_ = json.NewDecoder(resp.Body).Decode(&tok)
	for limit, want := range map[string]int{"100": 200, "500": 400} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/dna/data/api/v1/aaaServices?limit="+limit+"&offset=1", nil)
		req.Header.Set("X-Auth-Token", tok.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("aaaServices limit=%s: HTTP %d, want %d", limit, resp.StatusCode, want)
		}
	}
}
