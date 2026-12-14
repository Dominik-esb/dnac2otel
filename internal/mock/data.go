package mock

import (
	"crypto/sha1"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/Dominik-esb/dnac2otel/internal/api"
)

// Site is a synthetic site in the hierarchy.
type Site struct {
	ID          string
	Name        string
	Hierarchy   string
	HierarchyID string
	Type        string // global, area, building, floor
	parent      *Site
}

// Dataset is one consistent synthetic Catalyst Center state.
type Dataset struct {
	Sites        []*Site
	Devices      []api.NetworkDevice
	Clients      []api.Client
	Interfaces   []api.Interface
	Issues       []api.Issue
	AAA          []api.ServiceRow
	DHCP         []api.ServiceRow
	DNS          []api.ServiceRow
	Compliance   []api.ComplianceRow
	Licenses     []api.LicenseRow
	FabricSites  []api.FabricHealth
	VNs          []api.FabricHealth
	Transits     []api.FabricHealth
	Applications map[string][]api.NetworkApplication // by building site id
	Generated    time.Time
}

func id(parts ...string) string {
	h := sha1.Sum([]byte(strings.Join(parts, "/")))
	return fmt.Sprintf("%x-%x-4%x-8%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])[:36]
}

func f(v float64) *float64 { return &v }
func s(v string) *string   { return &v }
func i(v int) *int         { return &v }
func i64(v int64) *int64   { return &v }

func round(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func logNormal(r *rand.Rand, mu, sigma float64) float64 { return math.Exp(mu + sigma*r.NormFloat64()) }

type buildingSpec struct {
	path                                           string
	floors                                         int
	core, dist, access, routers, wlcs, aps, weight int
}

var buildings = []buildingSpec{
	{"Global/EMEA/DE/Site-A", 3, 1, 2, 6, 1, 1, 24, 30},
	{"Global/EMEA/DE/Site-B", 1, 0, 1, 3, 1, 0, 10, 12},
	{"Global/EMEA/UK/Site-C", 2, 0, 1, 3, 1, 0, 8, 10},
	{"Global/AMER/US/Site-D", 2, 1, 2, 5, 1, 1, 20, 28},
	{"Global/APAC/JP/Site-E", 1, 0, 0, 2, 1, 0, 6, 8},
}

// specs returns the building list: the five standard buildings, plus
// synthetic ones up to n buildings in total (Global/<region>/Country-NN/Site-NNNN)
// to simulate large deployments.
func specs(n int) []buildingSpec {
	out := append([]buildingSpec(nil), buildings...)
	regions := []string{"EMEA", "AMER", "APAC"}
	for k := len(out); k < n; k++ {
		country := k / 10
		out = append(out, buildingSpec{
			path:   fmt.Sprintf("Global/%s/Country-%02d/Site-%04d", regions[country%3], country, k),
			floors: 2, dist: 1, access: 6 + k%5, routers: 1, aps: 6 + k%9, weight: 10,
		})
	}
	return out
}

// Generate builds a dataset with the given number of buildings (at least the
// five standard ones). The structure (sites, devices, clients and their
// identities) depends only on seed; measured values change with epoch so that
// dashboards show movement over time.
func Generate(seed uint64, clients, nBuildings int, epoch uint64, now time.Time) *Dataset {
	rs := rand.New(rand.NewPCG(seed, 1))          // structure
	rv := rand.New(rand.NewPCG(seed, 1000+epoch)) // values
	d := &Dataset{Applications: map[string][]api.NetworkApplication{}, Generated: now}
	nowMs := now.UnixMilli()

	// --- sites
	byPath := map[string]*Site{}
	var add func(path, typ string) *Site
	add = func(path, typ string) *Site {
		if st, ok := byPath[path]; ok {
			return st
		}
		parts := strings.Split(path, "/")
		st := &Site{Name: parts[len(parts)-1], Hierarchy: path, Type: typ, ID: id("site", path)}
		if len(parts) > 1 {
			st.parent = add(strings.Join(parts[:len(parts)-1], "/"), "area")
			st.HierarchyID = st.parent.HierarchyID + "/" + st.ID
		} else {
			st.Type = "global"
			st.HierarchyID = st.ID
		}
		byPath[path] = st
		d.Sites = append(d.Sites, st)
		return st
	}
	add("Global", "global")
	type bld struct {
		spec   buildingSpec
		site   *Site
		floors []*Site
	}
	var blds []bld
	for _, b := range specs(nBuildings) {
		st := add(b.path, "building")
		bb := bld{spec: b, site: st}
		for fl := 1; fl <= b.floors; fl++ {
			bb.floors = append(bb.floors, add(fmt.Sprintf("%s/Floor-%d", b.path, fl), "floor"))
		}
		blds = append(blds, bb)
	}

	// Nested areas below country level (zones and rooms modelled as areas,
	// as some deployments do). They hold no buildings.
	for _, b := range blds {
		country := b.site.parent.Hierarchy
		if _, ok := byPath[country+"/Zone-A"]; ok {
			continue
		}
		for r := 1; r <= 3; r++ {
			add(fmt.Sprintf("%s/Zone-A/Room-%d", country, r), "area")
		}
	}

	// --- devices
	ipN := 0
	nextIP := func() string { ipN++; return fmt.Sprintf("10.0.%d.%d", ipN/250, ipN%250+1) }
	healthScore := func(r *rand.Rand) *float64 {
		x := r.Float64()
		switch {
		case x < 0.04:
			return nil // no data
		case x < 0.10:
			return f(float64(1 + r.IntN(3)))
		case x < 0.25:
			return f(float64(4 + r.IntN(4)))
		default:
			return f(float64(8 + r.IntN(3)))
		}
	}
	type wlcRef struct{ name, site string }
	var wlcs []wlcRef
	for bi, b := range blds {
		letter := strings.ToLower(strings.TrimPrefix(b.site.Name, "Site-"))
		mk := func(kind, family, role, typ, series string, n int, siteFor func(k int) *Site) {
			for k := 1; k <= n; k++ {
				name := fmt.Sprintf("%s-%s-%02d", kind, letter, k)
				st := siteFor(k)
				dev := api.NetworkDevice{
					ID: id("dev", name), Name: name, ManagementIPAddress: nextIP(),
					PlatformID: series, DeviceFamily: family, DeviceSeries: series,
					SoftwareVersion: "17.9.4", DeviceRole: role, DeviceType: typ,
					CommunicationState: "REACHABLE", ReachabilityHealthStatus: "Reachable",
					CollectionStatus: "Managed", SiteHierarchy: st.Hierarchy,
					SiteHierarchyID: st.HierarchyID, SiteID: st.ID,
					LastBootTime: nowMs - int64(rs.IntN(90*24))*3600_000,
				}
				up := (nowMs - dev.LastBootTime) / 1000
				dev.UpTime = i64(up)
				// Two separate fields: reachabilityHealthStatus (Assurance)
				// and communicationState (inventory: SNMP/NETCONF or ping).
				switch r := rs.Float64(); {
				case r < 0.03:
					dev.ReachabilityHealthStatus = "Unreachable"
					dev.CommunicationState = "UNREACHABLE"
				case r < 0.04:
					dev.CommunicationState = "PING_REACHABLE"
				case r < 0.045:
					dev.ReachabilityHealthStatus = "Unknown"
					dev.CommunicationState = "UNKNOWN"
				}
				hs := healthScore(rv)
				if dev.ReachabilityHealthStatus == "Unreachable" {
					hs = f(1)
				}
				m := &api.DeviceMetrics{OverallHealthScore: hs}
				if hs != nil {
					m.CPUUtilization = f(round(clamp(rv.NormFloat64()*12+25, 1, 99), 1))
					m.MemoryUtilization = f(round(clamp(rv.NormFloat64()*10+45, 5, 99), 1))
					m.CPUScore = f(10)
					m.MemoryScore = f(10)
					if family != "Unified AP" {
						t := round(clamp(rv.NormFloat64()*5+42, 25, 80), 1)
						m.AvgTemperature = f(t)
						m.MaxTemperature = f(t + 4)
					}
				}
				dev.MetricsDetails = m
				switch family {
				case "Unified AP":
					wl := wlcs[0]
					for _, w := range wlcs {
						if strings.HasPrefix(dev.SiteHierarchy, w.site) {
							wl = w
						}
					}
					apd := &api.APDetails{ConnectedWlcName: wl.name, APOperationalState: "Registered"}
					bands := []string{"2.4 GHz", "5 GHz"}
					if rs.Float64() < 0.35 {
						bands = append(bands, "6 GHz")
					}
					for slot, band := range bands {
						base := -92.0
						if band == "2.4 GHz" {
							base = -88
						}
						apd.Radios = append(apd.Radios, api.Radio{
							Slot: fmt.Sprint(slot), RadioBand: band,
							Noise:        f(round(base+rv.NormFloat64()*3, 0)),
							Interference: f(round(clamp(rv.ExpFloat64()*8, 0, 90), 0)),
							Utilization:  f(round(clamp(rv.NormFloat64()*15+25, 1, 95), 0)),
							TrafficUtil:  f(round(clamp(rv.NormFloat64()*8+10, 0, 90), 0)),
							ClientCount:  f(float64(rv.IntN(15))),
						})
					}
					dev.APDetails = apd
					m.NoiseScore, m.UtilizationScore, m.InterferenceScore = f(9), f(8), f(9)
				case "Wireless Controller":
					wlcs = append(wlcs, wlcRef{name: name, site: "Global/" + strings.Split(dev.SiteHierarchy, "/")[1]})
				}
				d.Devices = append(d.Devices, dev)
			}
		}
		fl1 := func(int) *Site { return b.floors[0] }
		spread := func(k int) *Site { return b.floors[(k-1)%len(b.floors)] }
		mk("rtr", "Routers", "BORDER ROUTER", "Cisco Catalyst 8300", "Cisco Catalyst 8300 Series Edge Platforms", b.spec.routers, fl1)
		mk("sw-core", "Switches and Hubs", "CORE", "Cisco Catalyst 9500", "Cisco Catalyst 9500 Series Switches", b.spec.core, fl1)
		mk("sw-dist", "Switches and Hubs", "DISTRIBUTION", "Cisco Catalyst 9400", "Cisco Catalyst 9400 Series Switches", b.spec.dist, fl1)
		mk("sw-access", "Switches and Hubs", "ACCESS", "Cisco Catalyst 9300", "Cisco Catalyst 9300 Series Switches", b.spec.access, spread)
		mk("wlc", "Wireless Controller", "ACCESS", "Cisco Catalyst 9800-40", "Cisco Catalyst 9800 Series Wireless Controllers", b.spec.wlcs, fl1)
		if len(wlcs) == 0 && bi == 0 {
			wlcs = append(wlcs, wlcRef{name: "wlc-a-01", site: "Global/EMEA"})
		}
		mk("ap", "Unified AP", "ACCESS", "Cisco Catalyst 9130AXI", "Cisco Catalyst 9100AX Series Access Points", b.spec.aps, spread)
	}
	// two devices in maintenance mode
	for k := range d.Devices {
		if strings.HasSuffix(d.Devices[k].Name, "sw-access-b-03") || d.Devices[k].Name == "ap-c-02" {
			d.Devices[k].MaintenanceModeEnabled = true
		}
	}

	// --- clients
	total := 0
	for _, b := range blds {
		total += b.spec.weight
	}
	ssids := []struct {
		name string
		w    float64
	}{{"Corp", 0.6}, {"Guest", 0.25}, {"IoT", 0.15}}
	assocReasons := []string{"Association rejected: AP max clients", "Association timeout", "Client excluded: invalid PMKID"}
	aaaReasons := []string{"AAA server timeout", "Client failed EAP authentication", "Wrong PSK", "MAB authentication failed"}
	dhcpReasons := []string{"DHCP server timeout", "No DHCP offer received", "DHCP address pool exhausted"}
	otherReasons := []string{"Client sent deauthentication", "Idle timeout", "Session timeout"}
	accessByBuilding := map[string][]api.NetworkDevice{}
	for _, dev := range d.Devices {
		if dev.DeviceRole == "ACCESS" && dev.DeviceFamily != "Wireless Controller" {
			b := strings.Join(strings.Split(dev.SiteHierarchy, "/")[:4], "/")
			accessByBuilding[b] = append(accessByBuilding[b], dev)
		}
	}
	for n := 0; n < clients; n++ {
		// structure
		x := rs.IntN(total)
		var b bld
		for _, bb := range blds {
			if x < bb.spec.weight {
				b = bb
				break
			}
			x -= bb.spec.weight
		}
		floor := b.floors[rs.IntN(len(b.floors))]
		wireless := rs.Float64() < 0.7
		mac := fmt.Sprintf("02:00:%02x:%02x:%02x:%02x", byte(n>>16), byte(n>>8), byte(n), byte(rs.IntN(256)))
		band, ssid := "", ""
		if wireless {
			y := rs.Float64()
			switch {
			case y < 0.25:
				band = "2.4GHZ"
			case y < 0.85:
				band = "5GHZ"
			default:
				band = "6GHZ"
			}
			z := rs.Float64()
			for _, sd := range ssids {
				if z < sd.w {
					ssid = sd.name
					break
				}
				z -= sd.w
			}
		}
		// Population as the real API returns it without a time window: every
		// client seen in the last 24 hours. About 28% are connected now, 1%
		// connecting, 6% failed recently; the rest disconnected minutes to
		// hours ago and carry no health, RSSI or failure data any more.
		stateRoll := rs.Float64()
		stageRoll := rs.Float64()
		reasonRoll := rs.IntN(12)

		c := api.Client{
			ID: mac, MACAddress: mac, SiteHierarchy: floor.Hierarchy, SiteHierarchyID: floor.HierarchyID,
			SiteID: floor.ID, ConnectionStatus: "connected", Type: "Wired",
		}
		state, age := "connected", time.Duration(rv.Int64N(int64(4*time.Minute)))
		switch {
		case stateRoll < 0.28:
		case stateRoll < 0.29:
			state, age = "connecting", time.Duration(rv.Int64N(int64(2*time.Minute)))
		case stateRoll < 0.35:
			state, age = "failed", time.Duration(rv.Int64N(int64(9*time.Minute)))
		case stateRoll < 0.45:
			state, age = "gone", 2*time.Minute+time.Duration(rv.Int64N(int64(58*time.Minute)))
		default:
			state, age = "old", 15*time.Minute+time.Duration(rv.Int64N(int64(23*time.Hour+45*time.Minute)))
		}
		c.LastUpdatedTime = nowMs - age.Milliseconds()
		if wireless {
			c.Type = "Wireless"
		}
		// values
		rssi := clamp(math.Round(rv.NormFloat64()*8-60), -90, -30)
		if band == "6GHZ" {
			rssi = clamp(rssi-3, -90, -30)
		}
		snr := clamp(math.Round(rssi+95+rv.NormFloat64()*3), 0, 60)
		onb := &api.ClientOnboarding{}
		failed := state == "failed"
		if failed {
			// The stage fields carry text; latestFailureReason carries a
			// root-cause code, and on some failed clients just "SUCCESS".
			c.ConnectionStatus = "disconnected"
			switch {
			case stageRoll < 0.3 && wireless:
				onb.AssocFailureReason, onb.LatestFailureReason = s(assocReasons[reasonRoll%len(assocReasons)]), s("assocRootCause")
			case stageRoll < 0.7:
				onb.AAAFailureReason, onb.LatestFailureReason = s(aaaReasons[reasonRoll%len(aaaReasons)]), s("aaaRootCause")
			case stageRoll < 0.9:
				onb.DHCPFailureReason, onb.LatestFailureReason = s(dhcpReasons[reasonRoll%len(dhcpReasons)]), s("dhcpRootCause")
			default:
				onb.OtherFailureReason, onb.LatestFailureReason = s(otherReasons[reasonRoll%len(otherReasons)]), s("otherRootCause")
			}
			if reasonRoll%10 == 0 {
				onb.LatestFailureReason = s("SUCCESS")
			}
		}
		assoc := clamp(logNormal(rv, math.Log(120), 0.5), 10, 3000)
		auth := clamp(logNormal(rv, math.Log(600), 0.7), 50, 15000)
		dhcp := clamp(logNormal(rv, math.Log(700), 0.8), 50, 20000)
		if !wireless {
			assoc = 0
		}
		run := assoc + auth + dhcp + rv.Float64()*300
		onb.AvgAssocDuration, onb.AvgAuthDuration, onb.AvgDhcpDuration = f(math.Round(assoc)), f(math.Round(auth)), f(math.Round(dhcp))
		onb.AvgRunDuration, onb.MaxRunDuration = f(math.Round(run)), f(math.Round(run*1.3))
		if wireless {
			att := float64(rv.IntN(9))
			fail := 0.0
			for k := 0; k < int(att); k++ {
				if rv.Float64() < 0.06 {
					fail++
				}
			}
			onb.TotalRoamingAttempts, onb.FailedRoamingCount, onb.SuccessfulRoamingCount = f(att), f(fail), f(att-fail)
			if att > 0 {
				onb.MaxRoamingDuration = f(math.Round(clamp(logNormal(rv, math.Log(150), 0.7), 20, 5000)))
			}
		}
		c.Onboarding = onb

		// health derived from RSSI and failures
		var overall float64
		switch {
		case failed:
			overall = float64(1 + rv.IntN(3))
		case !wireless:
			overall = float64(8 + rv.IntN(3))
			if rv.Float64() < 0.05 {
				overall = float64(4 + rv.IntN(4))
			}
		case rssi >= -67 && snr >= 20:
			overall = float64(8 + rv.IntN(3))
		case rssi >= -75:
			overall = float64(4 + rv.IntN(4))
		default:
			overall = float64(1 + rv.IntN(3))
		}
		hi := &api.ClientHealthInfo{OverallScore: f(overall), OnboardingScore: f(10), ConnectedScore: f(overall)}
		if failed {
			hi.OnboardingScore = f(1)
		}
		if rv.Float64() < 0.02 {
			hi = &api.ClientHealthInfo{OverallScore: f(0)}
		}
		c.Health = hi

		conn := &api.ClientConnection{VLANID: fmt.Sprint(100 + rs.IntN(4)*10), SessionDuration: f(float64(rv.IntN(8 * 3600)))}
		if wireless {
			conn.Band, conn.SSID, conn.AuthType, conn.Protocol = band, ssid, "WPA2/WPA3", "802.11ax"
			conn.RSSI, conn.SNR = f(rssi), f(snr)
			var rate float64
			switch band {
			case "2.4GHZ":
				rate = clamp(rv.NormFloat64()*30+90, 6, 287)
			case "5GHZ":
				rate = clamp(rv.NormFloat64()*200+480, 24, 1201)
			default:
				rate = clamp(rv.NormFloat64()*250+800, 54, 2401)
			}
			if rssi < -75 {
				rate /= 3
			}
			conn.DataRate = f(math.Round(rate))
		} else {
			conn.AuthType = "DOT1X"
			speed := 1000.0
			if rv.Float64() < 0.15 {
				speed = 100
			}
			conn.DataRate, conn.LinkSpeed = f(speed), f(speed*1e6)
		}
		c.Connection = conn
		usage := math.Round(logNormal(rv, math.Log(40e6), 1.2))
		c.Traffic = &api.ClientTraffic{
			Usage: f(usage), TxBytes: f(math.Round(usage * 0.3)), RxBytes: f(math.Round(usage * 0.7)),
			RxRate: f(round(rv.ExpFloat64()*2e5, 0)), TxRate: f(round(rv.ExpFloat64()*8e4, 0)),
			RxLinkErrorPercentage: f(round(clamp(rv.ExpFloat64()*0.8, 0, 50), 2)),
			TxLinkErrorPercentage: f(round(clamp(rv.ExpFloat64()*0.5, 0, 50), 2)),
		}
		switch state {
		case "connecting":
			c.ConnectionStatus = "connecting"
			c.Health = &api.ClientHealthInfo{}
			c.Onboarding = &api.ClientOnboarding{}
			c.Connection.DataRate, c.Connection.LinkSpeed = nil, nil
		case "gone", "old":
			c.ConnectionStatus = "disconnected"
			c.Health = &api.ClientHealthInfo{}
			c.Onboarding = &api.ClientOnboarding{}
			c.Traffic = &api.ClientTraffic{}
			c.Connection.RSSI, c.Connection.SNR, c.Connection.DataRate, c.Connection.LinkSpeed = nil, nil, nil, nil
		}
		d.Clients = append(d.Clients, c)
	}
	// connected client counts per AP / switch
	for k := range d.Devices {
		dev := &d.Devices[k]
		if dev.DeviceFamily == "Unified AP" && dev.APDetails != nil {
			n := 0
			for _, r := range dev.APDetails.Radios {
				n += int(*r.ClientCount)
			}
			dev.WirelessClientCount, dev.ClientCount, dev.WiredClientCount = i(n), i(n), i(0)
		} else if dev.DeviceRole == "ACCESS" && dev.DeviceFamily == "Switches and Hubs" {
			n := 8 + rv.IntN(30)
			dev.WiredClientCount, dev.ClientCount, dev.WirelessClientCount = i(n), i(n), i(0)
		}
	}

	// --- interfaces
	for _, dev := range d.Devices {
		ports := 0
		prefix := "GigabitEthernet1/0/"
		switch {
		case dev.DeviceRole == "ACCESS" && dev.DeviceFamily == "Switches and Hubs":
			ports = 48
		case dev.DeviceRole == "DISTRIBUTION" || dev.DeviceRole == "CORE":
			ports, prefix = 24, "TenGigabitEthernet1/0/"
		case dev.DeviceFamily == "Routers":
			ports, prefix = 8, "GigabitEthernet0/0/"
		case dev.DeviceFamily == "Wireless Controller":
			ports, prefix = 4, "TenGigabitEthernet0/0/"
		default:
			continue
		}
		dev.PortCount = nil
		for p := 1; p <= ports; p++ {
			admin, oper := "UP", "UP"
			if rs.Float64() < 0.05 {
				admin, oper = "DOWN", "DOWN"
			} else if dev.DeviceRole == "ACCESS" && rs.Float64() < 0.35 {
				oper = "DOWN"
			}
			ifc := api.Interface{
				ID: id("if", dev.Name, fmt.Sprint(p)), Name: fmt.Sprintf("%s%d", prefix, p),
				NetworkDeviceID: dev.ID, SiteHierarchy: dev.SiteHierarchy, SiteHierarchyID: dev.SiteHierarchyID,
				AdminStatus: s(admin), OperStatus: s(oper), Speed: s("1000000"), PortType: s("Ethernet Port"),
			}
			if oper == "UP" {
				ifc.RxUtilization = f(round(clamp(rv.ExpFloat64()*8, 0, 100), 2))
				ifc.TxUtilization = f(round(clamp(rv.ExpFloat64()*6, 0, 100), 2))
				ifc.RxRate, ifc.TxRate = f(round(rv.ExpFloat64()*5e6, 0)), f(round(rv.ExpFloat64()*3e6, 0))
				errs := 0.0
				if rv.Float64() < 0.05 {
					errs = float64(rv.IntN(200))
				}
				ifc.RxError, ifc.TxError = f(errs), f(0)
				disc := 0.0
				if rv.Float64() < 0.08 {
					disc = float64(rv.IntN(500))
				}
				ifc.RxDiscards, ifc.TxDiscards = f(0), f(disc)
			}
			d.Interfaces = append(d.Interfaces, ifc)
		}
	}

	// --- issues
	cats := []string{"Connectivity", "Availability", "Device", "Onboarding", "Utilization", "Application"}
	names := map[string][]string{
		"Connectivity": {"Interface flapping", "BGP neighbor down"},
		"Availability": {"Device unreachable", "AP disconnected from WLC"},
		"Device":       {"High CPU utilization", "High memory utilization", "Power supply failure"},
		"Onboarding":   {"Clients failed to authenticate", "DHCP server not responding"},
		"Utilization":  {"High radio utilization", "High interface utilization"},
		"Application":  {"Poor application experience"},
	}
	for n := 0; n < 45; n++ {
		cat := cats[rs.IntN(len(cats))]
		pr := rs.Float64()
		prio := "P4"
		switch {
		case pr < 0.06:
			prio = "P1"
		case pr < 0.22:
			prio = "P2"
		case pr < 0.62:
			prio = "P3"
		}
		sev := map[string]string{"P1": "HIGH", "P2": "HIGH", "P3": "MEDIUM", "P4": "LOW"}[prio]
		status := "ACTIVE"
		if st := rs.Float64(); st < 0.12 {
			status = "RESOLVED"
		} else if st < 0.18 {
			status = "IGNORED"
		}
		is := api.Issue{
			IssueID: id("issue", fmt.Sprint(n)), Name: names[cat][rs.IntN(len(names[cat]))],
			Priority: prio, Severity: sev, Category: cat, EntityType: "networkDevice", Status: status,
			FirstOccurredTime: nowMs - int64(rs.IntN(72))*3600_000, MostRecentOccurredTime: nowMs - int64(rs.IntN(60))*60_000,
		}
		if rs.Float64() < 0.2 {
			is.IsGlobal = true
		} else {
			b := blds[rs.IntN(len(blds))]
			st := b.floors[rs.IntN(len(b.floors))]
			is.SiteID, is.SiteHierarchy = s(st.ID), s(st.Hierarchy)
			fam := []string{"Switches and Hubs", "Unified AP", "Routers"}[rs.IntN(3)]
			is.DeviceFamily = s(fam)
		}
		d.Issues = append(d.Issues, is)
	}

	// --- services (rows per server and observing device)
	observers := []api.NetworkDevice{}
	for _, dev := range d.Devices {
		if dev.DeviceFamily == "Wireless Controller" || dev.DeviceRole == "DISTRIBUTION" {
			observers = append(observers, dev)
		}
	}
	mkSvc := func(kind string, servers []string, latency float64) []api.ServiceRow {
		var out []api.ServiceRow
		for _, srv := range servers {
			for _, ob := range observers {
				tx := float64(200 + rv.IntN(3000))
				fail := math.Round(tx * clamp(rv.ExpFloat64()*0.02, 0, 0.5))
				row := api.ServiceRow{
					ID: id(kind, srv, ob.ID), ServerIP: srv, DeviceID: ob.ID, DeviceName: ob.Name,
					DeviceFamily: ob.DeviceFamily, DeviceSiteHierarchy: ob.SiteHierarchy,
					Transactions: f(tx), FailedTransactions: f(fail), SuccessfulTransactions: f(tx - fail),
					Latency: f(math.Round(clamp(rv.NormFloat64()*latency/4+latency, 1, latency*10))),
				}
				switch kind {
				case "aaa":
					eap := math.Round(tx * 0.8)
					row.EAPTransactions, row.MABTransactions = f(eap), f(tx-eap)
					row.EAPFailedTransactions, row.MABFailedTransactions = f(math.Round(fail*0.7)), f(fail-math.Round(fail*0.7))
					row.EAPLatency, row.MABLatency = f(*row.Latency*1.1), f(*row.Latency*0.6)
				case "dhcp":
					row.DiscoverOfferLatency, row.RequestAckLatency = f(math.Round(*row.Latency*0.6)), f(math.Round(*row.Latency*0.4))
				case "dns":
					row.SSID = "Corp"
				}
				out = append(out, row)
			}
		}
		return out
	}
	d.AAA = mkSvc("aaa", []string{"10.0.100.10", "10.0.100.11"}, 120)
	d.DHCP = mkSvc("dhcp", []string{"10.0.100.20", "10.0.100.21"}, 40)
	d.DNS = mkSvc("dns", []string{"10.0.100.30", "10.0.100.31"}, 15)

	// --- compliance and licences
	ctypes := []string{"NETWORK_PROFILE", "IMAGE", "RUNNING_CONFIG", "PSIRT", "EoX", "NETWORK_SETTINGS"}
	for _, dev := range d.Devices {
		if dev.DeviceFamily == "Unified AP" {
			continue
		}
		for _, ct := range ctypes {
			x := rs.Float64()
			st := "COMPLIANT"
			switch {
			case x < 0.12:
				st = "NON_COMPLIANT"
			case x < 0.15:
				st = "ERROR"
			case x < 0.25:
				st = "NOT_APPLICABLE"
			}
			d.Compliance = append(d.Compliance, api.ComplianceRow{DeviceUUID: dev.ID, ComplianceType: ct, Status: st, State: "SUCCESS"})
		}
		lvl := "Advantage"
		if rs.Float64() < 0.4 {
			lvl = "Essentials"
		}
		reg := "REGISTERED"
		if rs.Float64() < 0.05 {
			reg = "UNREGISTERED"
		}
		d.Licenses = append(d.Licenses, api.LicenseRow{
			DeviceType: dev.DeviceFamily, DNALevel: lvl, NetworkLicense: strings.ToLower(lvl),
			RegistrationStatus: reg, AuthorizationStatus: "AUTHORIZED", LicenseMode: "SMART",
			IsLicenseExpired: rs.Float64() < 0.03,
		})
	}

	// --- fabric
	fab := func(kind, name string) api.FabricHealth {
		tot := float64(4 + rs.IntN(10))
		good := tot - float64(rv.IntN(3))
		return api.FabricHealth{
			ID: id(kind, name), Name: name, TotalDeviceCount: f(tot), GoodHealthDeviceCount: f(good),
			FairHealthDeviceCount: f(tot - good), PoorHealthDeviceCount: f(0),
			GoodHealthPercentage: f(round(good/tot*100, 0)), P1IssueCount: f(0), P2IssueCount: f(float64(rv.IntN(2))), P3IssueCount: f(float64(rv.IntN(4))),
		}
	}
	d.FabricSites = []api.FabricHealth{fab("fabric", "Global/EMEA/DE/Site-A"), fab("fabric", "Global/AMER/US/Site-D")}
	d.VNs = []api.FabricHealth{fab("vn", "VN-Corp"), fab("vn", "VN-Guest"), fab("vn", "VN-IoT")}
	d.Transits = []api.FabricHealth{fab("transit", "Transit-1")}

	// --- applications per building
	apps := []struct{ name, rel, class string }{
		{"ms-teams", "business-relevant", "MULTIMEDIA_CONFERENCING"}, {"webex", "business-relevant", "MULTIMEDIA_CONFERENCING"},
		{"ms-office-365", "business-relevant", "TRANSACTIONAL_DATA"}, {"salesforce", "business-relevant", "TRANSACTIONAL_DATA"},
		{"ssl", "default", "TRANSACTIONAL_DATA"}, {"dns", "business-relevant", "NETWORK_CONTROL"},
		{"http", "default", "TRANSACTIONAL_DATA"}, {"youtube", "business-irrelevant", "MULTIMEDIA_STREAMING"},
		{"netflix", "business-irrelevant", "MULTIMEDIA_STREAMING"}, {"sharepoint", "business-relevant", "BULK_DATA"},
		{"onedrive", "business-relevant", "BULK_DATA"}, {"zoom", "business-relevant", "MULTIMEDIA_CONFERENCING"},
	}
	for _, b := range blds {
		for _, a := range apps {
			d.Applications[b.site.ID] = append(d.Applications[b.site.ID], api.NetworkApplication{
				ID: id("app", b.site.ID, a.name), ApplicationName: a.name, BusinessRelevance: a.rel, SiteID: b.site.ID,
				HealthScore: f(float64(5 + rv.IntN(6))), Usage: f(math.Round(logNormal(rv, math.Log(2e9), 1))),
				Throughput: f(math.Round(logNormal(rv, math.Log(5e6), 1))), PacketLossPercent: f(round(rv.ExpFloat64()*0.5, 2)),
				NetworkLatency: f(round(rv.ExpFloat64()*20+2, 1)), Jitter: f(round(rv.ExpFloat64()*5, 1)), TrafficClass: a.class,
			})
		}
	}
	sort.SliceStable(d.Sites, func(a, b int) bool { return d.Sites[a].Hierarchy < d.Sites[b].Hierarchy })
	return d
}
