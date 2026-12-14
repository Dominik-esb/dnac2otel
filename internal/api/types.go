// Package api contains the Catalyst Center response types used by the
// collectors and by the mock server. Field names follow the JSON keys seen on
// Catalyst Center 2.3.7.x. Nullable numbers are pointers.
package api

// Paths of the GET endpoints used by dnac2otel.
const (
	PathNetworkHealth          = "/dna/intent/api/v1/network-health"
	PathClientHealth           = "/dna/intent/api/v1/client-health"
	PathSiteHealthSummaries    = "/dna/data/api/v1/siteHealthSummaries"
	PathSiteHealthAnalytics    = "/dna/data/api/v1/siteHealthSummaries/summaryAnalytics"
	PathNetworkDevices         = "/dna/data/api/v1/networkDevices"
	PathClients                = "/dna/data/api/v1/clients"
	PathClientsCount           = "/dna/data/api/v1/clients/count"
	PathInterfaces             = "/dna/data/api/v1/interfaces"
	PathIssues                 = "/dna/data/api/v1/assuranceIssues"
	PathIssuesCount            = "/dna/data/api/v1/assuranceIssues/count"
	PathAAAServices            = "/dna/data/api/v1/aaaServices"
	PathDHCPServices           = "/dna/data/api/v1/dhcpServices"
	PathDNSServices            = "/dna/data/api/v1/dnsServices"
	PathSystemHealth           = "/dna/intent/api/v1/diagnostics/system/health"
	PathSystemPerformance      = "/dna/intent/api/v1/diagnostics/system/performance"
	PathDeviceCount            = "/dna/intent/api/v1/network-device/count"
	PathSiteCount              = "/dna/intent/api/v1/site/count"
	PathComplianceCount        = "/dna/intent/api/v1/compliance/count"
	PathComplianceDetail       = "/dna/intent/api/v1/compliance/detail"
	PathEoXSummary             = "/dna/intent/api/v1/eox-status/summary"
	PathLicenseSummary         = "/dna/intent/api/v1/licenses/device/summary"
	PathFabricSiteHealth       = "/dna/data/api/v1/fabricSiteHealthSummaries"
	PathVirtualNetworkHealth   = "/dna/data/api/v1/virtualNetworkHealthSummaries"
	PathTransitNetworkHealth   = "/dna/data/api/v1/transitNetworkHealthSummaries"
	PathNetworkApplications    = "/dna/data/api/v1/networkApplications"
	PathAuthToken              = "/dna/system/api/v1/auth/token"
	MaxPageClients             = 500
	MaxPageNetworkDevices      = 500
	MaxPageInterfaces          = 1000
	MaxPageSiteHealthSummaries = 20
	MaxPageIssues              = 25
	MaxPageServices            = 100 // aaa/dhcp/dnsServices: limit 1-100 (HTTP 400 code 2005 above)
	MaxPageFabric              = 100 // not verified live; 100 is the safe common limit of /dna/data
	MaxPageApplications        = 100 // not verified live
	MaxPageLicenses            = 500
	MaxPageCompliance          = 500
)

// NetworkHealth is GET /dna/intent/api/v1/network-health.
type NetworkHealth struct {
	Response                   []NetworkHealthPoint `json:"response"`
	MeasuredBy                 string               `json:"measuredBy"`
	LatestHealthScore          *int                 `json:"latestHealthScore"`
	MonitoredDevices           int                  `json:"monitoredDevices"`
	MonitoredHealthyDevices    int                  `json:"monitoredHealthyDevices"`
	MonitoredUnHealthyDevices  int                  `json:"monitoredUnHealthyDevices"`
	UnMonitoredDevices         int                  `json:"unMonitoredDevices"`
	NoHealthDevices            int                  `json:"noHealthDevices"`
	NotApplicableDevices       int                  `json:"notApplicableDevices"`
	TotalDevices               int                  `json:"totalDevices"`
	MonitoredPoorHealthDevices int                  `json:"monitoredPoorHealthDevices"`
	MonitoredFairHealthDevices int                  `json:"monitoredFairHealthDevices"`
	HealthContributingDevices  int                  `json:"healthContributingDevices"`
	HealthDistribution         []HealthDistribution `json:"healthDistirubution"` // sic: Catalyst Center spelling
}

// NetworkHealthPoint is one entry of the network health response list.
type NetworkHealthPoint struct {
	Time                 string `json:"time"`
	HealthScore          *int   `json:"healthScore"`
	TotalCount           int    `json:"totalCount"`
	GoodCount            int    `json:"goodCount"`
	NoHealthCount        int    `json:"noHealthCount"`
	FairCount            int    `json:"fairCount"`
	BadCount             int    `json:"badCount"`
	MaintenanceModeCount int    `json:"maintenanceModeCount"`
	TimeinMillis         int64  `json:"timeinMillis"`
}

// HealthDistribution is one device category of the network health response.
type HealthDistribution struct {
	Category              string   `json:"category"`
	TotalCount            float64  `json:"totalCount"`
	HealthScore           *float64 `json:"healthScore"`
	GoodPercentage        float64  `json:"goodPercentage"`
	BadPercentage         float64  `json:"badPercentage"`
	FairPercentage        float64  `json:"fairPercentage"`
	NoHealthPercentage    float64  `json:"noHealthPercentage"`
	GoodCount             float64  `json:"goodCount"`
	BadCount              float64  `json:"badCount"`
	FairCount             float64  `json:"fairCount"`
	NoHealthCount         float64  `json:"noHealthCount"`
	ThirdPartyDeviceCount float64  `json:"thirdPartyDeviceCount"`
}

// ScoreCategory is {"scoreCategory": "CLIENT_TYPE", "value": "WIRED"}.
type ScoreCategory struct {
	ScoreCategory string `json:"scoreCategory"`
	Value         string `json:"value"`
}

// ScoreDetail is one entry of the client health response.
type ScoreDetail struct {
	ScoreCategory                  ScoreCategory `json:"scoreCategory"`
	ScoreValue                     *float64      `json:"scoreValue"`
	ClientCount                    *int          `json:"clientCount"`
	ClientUniqueCount              *int          `json:"clientUniqueCount"`
	MaintenanceAffectedClientCount *int          `json:"maintenanceAffectedClientCount"`
	Starttime                      int64         `json:"starttime"`
	Endtime                        int64         `json:"endtime"`
	ScoreList                      []ScoreDetail `json:"scoreList,omitempty"`
}

// ClientHealth is GET /dna/intent/api/v1/client-health.
type ClientHealth struct {
	Response []ClientHealthSite `json:"response"`
}

// ClientHealthSite is one entry of the client health response.
type ClientHealthSite struct {
	SiteID      string        `json:"siteId"`
	ScoreDetail []ScoreDetail `json:"scoreDetail"`
}

// SiteHealthSummary is one row of /dna/data/api/v1/siteHealthSummaries and
// the body of .../summaryAnalytics. All metric fields are nullable.
type SiteHealthSummary struct {
	ID              string `json:"id"`
	SiteHierarchy   string `json:"siteHierarchy"`
	SiteHierarchyID string `json:"siteHierarchyId"`
	SiteType        string `json:"siteType"`

	NetworkDeviceCount                     *float64 `json:"networkDeviceCount"`
	NetworkDeviceGoodHealthCount           *float64 `json:"networkDeviceGoodHealthCount"`
	NetworkDeviceGoodHealthPercentage      *float64 `json:"networkDeviceGoodHealthPercentage"`
	ClientCount                            *float64 `json:"clientCount"`
	ClientGoodHealthCount                  *float64 `json:"clientGoodHealthCount"`
	ClientGoodHealthPercentage             *float64 `json:"clientGoodHealthPercentage"`
	WiredClientCount                       *float64 `json:"wiredClientCount"`
	WiredClientGoodHealthCount             *float64 `json:"wiredClientGoodHealthCount"`
	WiredClientGoodHealthPercentage        *float64 `json:"wiredClientGoodHealthPercentage"`
	WirelessClientCount                    *float64 `json:"wirelessClientCount"`
	WirelessClientGoodHealthCount          *float64 `json:"wirelessClientGoodHealthCount"`
	WirelessClientGoodHealthPercentage     *float64 `json:"wirelessClientGoodHealthPercentage"`
	AccessDeviceCount                      *float64 `json:"accessDeviceCount"`
	AccessDeviceGoodHealthCount            *float64 `json:"accessDeviceGoodHealthCount"`
	AccessDeviceGoodHealthPercentage       *float64 `json:"accessDeviceGoodHealthPercentage"`
	CoreDeviceCount                        *float64 `json:"coreDeviceCount"`
	CoreDeviceGoodHealthCount              *float64 `json:"coreDeviceGoodHealthCount"`
	CoreDeviceGoodHealthPercentage         *float64 `json:"coreDeviceGoodHealthPercentage"`
	DistributionDeviceCount                *float64 `json:"distributionDeviceCount"`
	DistributionDeviceGoodHealthCount      *float64 `json:"distributionDeviceGoodHealthCount"`
	DistributionDeviceGoodHealthPercentage *float64 `json:"distributionDeviceGoodHealthPercentage"`
	RouterDeviceCount                      *float64 `json:"routerDeviceCount"`
	RouterDeviceGoodHealthCount            *float64 `json:"routerDeviceGoodHealthCount"`
	RouterDeviceGoodHealthPercentage       *float64 `json:"routerDeviceGoodHealthPercentage"`
	WirelessDeviceCount                    *float64 `json:"wirelessDeviceCount"`
	WirelessDeviceGoodHealthCount          *float64 `json:"wirelessDeviceGoodHealthCount"`
	WirelessDeviceGoodHealthPercentage     *float64 `json:"wirelessDeviceGoodHealthPercentage"`
	APDeviceCount                          *float64 `json:"apDeviceCount"`
	APDeviceGoodHealthCount                *float64 `json:"apDeviceGoodHealthCount"`
	APDeviceGoodHealthPercentage           *float64 `json:"apDeviceGoodHealthPercentage"`
	WLCDeviceCount                         *float64 `json:"wlcDeviceCount"`
	WLCDeviceGoodHealthCount               *float64 `json:"wlcDeviceGoodHealthCount"`
	WLCDeviceGoodHealthPercentage          *float64 `json:"wlcDeviceGoodHealthPercentage"`
	SwitchDeviceCount                      *float64 `json:"switchDeviceCount"`
	SwitchDeviceGoodHealthCount            *float64 `json:"switchDeviceGoodHealthCount"`
	SwitchDeviceGoodHealthPercentage       *float64 `json:"switchDeviceGoodHealthPercentage"`
	ClientDataUsage                        *float64 `json:"clientDataUsage"`
	IssueCount                             *float64 `json:"issueCount"`
	P1IssueCount                           *float64 `json:"p1IssueCount"`
	P2IssueCount                           *float64 `json:"p2IssueCount"`
	P3IssueCount                           *float64 `json:"p3IssueCount"`
	P4IssueCount                           *float64 `json:"p4IssueCount"`
}

// SiteHealthAnalytics is GET .../siteHealthSummaries/summaryAnalytics.
type SiteHealthAnalytics struct {
	Response SiteHealthSummary `json:"response"`
}

// Radio is one AP radio in networkDevices apDetails.
type Radio struct {
	Slot         string   `json:"slot"`
	RadioBand    string   `json:"radioBand"`
	Noise        *float64 `json:"noise"`
	AirQuality   *float64 `json:"airQuality"`
	Interference *float64 `json:"interference"`
	TrafficUtil  *float64 `json:"trafficUtil"`
	Utilization  *float64 `json:"utilization"`
	ClientCount  *float64 `json:"clientCount"`
}

// NetworkDevice is one row of /dna/data/api/v1/networkDevices.
type NetworkDevice struct {
	ID                       string         `json:"id"`
	Name                     string         `json:"name"`
	ManagementIPAddress      string         `json:"managementIpAddress"`
	PlatformID               string         `json:"platformId"`
	DeviceFamily             string         `json:"deviceFamily"`
	DeviceSeries             string         `json:"deviceSeries"`
	SoftwareVersion          string         `json:"softwareVersion"`
	DeviceRole               string         `json:"deviceRole"`
	DeviceType               string         `json:"deviceType"`
	CommunicationState       string         `json:"communicationState"`
	ReachabilityHealthStatus string         `json:"reachabilityHealthStatus"`
	CollectionStatus         string         `json:"collectionStatus"`
	LastBootTime             int64          `json:"lastBootTime"`
	SiteHierarchy            string         `json:"siteHierarchy"`
	SiteHierarchyID          string         `json:"siteHierarchyId"`
	SiteID                   string         `json:"siteId"`
	MaintenanceModeEnabled   bool           `json:"maintenanceModeEnabled"`
	UpTime                   *int64         `json:"upTime"`
	WiredClientCount         *int           `json:"wiredClientCount"`
	WirelessClientCount      *int           `json:"wirelessClientCount"`
	ClientCount              *int           `json:"clientCount"`
	PortCount                *int           `json:"portCount"`
	APDetails                *APDetails     `json:"apDetails"`
	MetricsDetails           *DeviceMetrics `json:"metricsDetails"`
}

// APDetails is the apDetails block of an access point.
type APDetails struct {
	ConnectedWlcName   string  `json:"connectedWlcName"`
	APOperationalState string  `json:"apOperationalState"`
	Radios             []Radio `json:"radios"`
}

// DeviceMetrics is the metricsDetails block of a network device.
type DeviceMetrics struct {
	OverallHealthScore *float64 `json:"overallHealthScore"`
	CPUUtilization     *float64 `json:"cpuUtilization"`
	CPUScore           *float64 `json:"cpuScore"`
	MemoryUtilization  *float64 `json:"memoryUtilization"`
	MemoryScore        *float64 `json:"memoryScore"`
	AvgTemperature     *float64 `json:"avgTemperature"`
	MaxTemperature     *float64 `json:"maxTemperature"`
	NoiseScore         *float64 `json:"noiseScore"`
	UtilizationScore   *float64 `json:"utilizationScore"`
	InterferenceScore  *float64 `json:"interferenceScore"`
}

// Client is one row of /dna/data/api/v1/clients (only the fields used).
type Client struct {
	ID               string            `json:"id"`
	MACAddress       string            `json:"macAddress"`
	Type             string            `json:"type"`
	SiteHierarchy    string            `json:"siteHierarchy"`
	SiteHierarchyID  string            `json:"siteHierarchyId"`
	SiteID           string            `json:"siteId"`
	ConnectionStatus string            `json:"connectionStatus"`
	LastUpdatedTime  int64             `json:"lastUpdatedTime"`
	Health           *ClientHealthInfo `json:"health"`
	Traffic          *ClientTraffic    `json:"traffic"`
	Connection       *ClientConnection `json:"connection"`
	Onboarding       *ClientOnboarding `json:"onboarding"`
}

// ClientHealthInfo is the health block of a client.
type ClientHealthInfo struct {
	OverallScore    *float64 `json:"overallScore"`
	OnboardingScore *float64 `json:"onboardingScore"`
	ConnectedScore  *float64 `json:"connectedScore"`
}

// ClientTraffic is the traffic block of a client.
type ClientTraffic struct {
	TxBytes               *float64 `json:"txBytes"`
	RxBytes               *float64 `json:"rxBytes"`
	Usage                 *float64 `json:"usage"`
	RxRate                *float64 `json:"rxRate"`
	TxRate                *float64 `json:"txRate"`
	RxLinkErrorPercentage *float64 `json:"rxLinkErrorPercentage"`
	TxLinkErrorPercentage *float64 `json:"txLinkErrorPercentage"`
}

// ClientConnection is the connection block of a client.
type ClientConnection struct {
	VLANID          string   `json:"vlanId"`
	SessionDuration *float64 `json:"sessionDuration"`
	Band            string   `json:"band"`
	SSID            string   `json:"ssid"`
	AuthType        string   `json:"authType"`
	Protocol        string   `json:"protocol"`
	RSSI            *float64 `json:"rssi"`
	SNR             *float64 `json:"snr"`
	DataRate        *float64 `json:"dataRate"`
	LinkSpeed       *float64 `json:"linkSpeed"`
}

// ClientOnboarding is the onboarding block of a client. Durations are in
// milliseconds.
type ClientOnboarding struct {
	AvgRunDuration         *float64 `json:"avgRunDuration"`
	MaxRunDuration         *float64 `json:"maxRunDuration"`
	AvgAssocDuration       *float64 `json:"avgAssocDuration"`
	AvgAuthDuration        *float64 `json:"avgAuthDuration"`
	AvgDhcpDuration        *float64 `json:"avgDhcpDuration"`
	MaxRoamingDuration     *float64 `json:"maxRoamingDuration"`
	FailedRoamingCount     *float64 `json:"failedRoamingCount"`
	SuccessfulRoamingCount *float64 `json:"successfulRoamingCount"`
	TotalRoamingAttempts   *float64 `json:"totalRoamingAttempts"`
	AssocFailureReason     *string  `json:"assocFailureReason"`
	AAAFailureReason       *string  `json:"aaaFailureReason"`
	DHCPFailureReason      *string  `json:"dhcpFailureReason"`
	OtherFailureReason     *string  `json:"otherFailureReason"`
	LatestFailureReason    *string  `json:"latestFailureReason"`
}

// Interface is one row of /dna/data/api/v1/interfaces.
type Interface struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	NetworkDeviceID string   `json:"networkDeviceId"`
	SiteHierarchy   string   `json:"siteHierarchy"`
	SiteHierarchyID string   `json:"siteHierarchyId"`
	AdminStatus     *string  `json:"adminStatus"`
	OperStatus      *string  `json:"operStatus"`
	Speed           *string  `json:"speed"`
	PortType        *string  `json:"portType"`
	RxUtilization   *float64 `json:"rxUtilization"`
	TxUtilization   *float64 `json:"txUtilization"`
	RxError         *float64 `json:"rxError"`
	TxError         *float64 `json:"txError"`
	RxDiscards      *float64 `json:"rxDiscards"`
	TxDiscards      *float64 `json:"txDiscards"`
	RxRate          *float64 `json:"rxRate"`
	TxRate          *float64 `json:"txRate"`
}

// Issue is one row of /dna/data/api/v1/assuranceIssues.
type Issue struct {
	IssueID                string  `json:"issueId"`
	Name                   string  `json:"name"`
	Priority               string  `json:"priority"`
	Severity               string  `json:"severity"`
	Category               string  `json:"category"`
	EntityType             string  `json:"entityType"`
	Status                 string  `json:"status"`
	IsGlobal               bool    `json:"isGlobal"`
	DeviceFamily           *string `json:"deviceFamily"`
	SiteID                 *string `json:"siteId"`
	SiteHierarchy          *string `json:"siteHierarchy"`
	FirstOccurredTime      int64   `json:"firstOccurredTime"`
	MostRecentOccurredTime int64   `json:"mostRecentOccurredTime"`
}

// ServiceRow is one row of aaaServices / dhcpServices / dnsServices.
type ServiceRow struct {
	ID                     string   `json:"id"`
	ServerIP               string   `json:"serverIp"`
	DeviceID               string   `json:"deviceId"`
	DeviceName             string   `json:"deviceName"`
	DeviceFamily           string   `json:"deviceFamily"`
	DeviceSiteHierarchy    string   `json:"deviceSiteHierarchy"`
	SSID                   string   `json:"ssid,omitempty"`
	Transactions           *float64 `json:"transactions"`
	FailedTransactions     *float64 `json:"failedTransactions"`
	SuccessfulTransactions *float64 `json:"successfulTransactions"`
	Latency                *float64 `json:"latency"`
	EAPTransactions        *float64 `json:"eapTransactions,omitempty"`
	EAPFailedTransactions  *float64 `json:"eapFailedTransactions,omitempty"`
	MABTransactions        *float64 `json:"mabTransactions,omitempty"`
	MABFailedTransactions  *float64 `json:"mabFailedTransactions,omitempty"`
	EAPLatency             *float64 `json:"eapLatency,omitempty"`
	MABLatency             *float64 `json:"mabLatency,omitempty"`
	DiscoverOfferLatency   *float64 `json:"discoverOfferLatency,omitempty"`
	RequestAckLatency      *float64 `json:"requestAcknowledgeLatency,omitempty"`
}

// SystemHealth is GET /dna/intent/api/v1/diagnostics/system/health.
type SystemHealth struct {
	HealthEvents []SystemHealthEvent `json:"healthEvents"`
	Hostname     string              `json:"hostname"`
	Version      string              `json:"version"`
}

// SystemHealthEvent is one Catalyst Center health event.
type SystemHealthEvent struct {
	Severity    int    `json:"severity"`
	Hostname    string `json:"hostname"`
	Instance    string `json:"instance"`
	SubDomain   string `json:"subDomain"`
	Domain      string `json:"domain"`
	Description string `json:"description"`
	State       string `json:"state"`
	Timestamp   string `json:"timestamp"`
	Status      string `json:"status"`
}

// SystemPerformance is GET /dna/intent/api/v1/diagnostics/system/performance.
type SystemPerformance struct {
	HostName string         `json:"hostName"`
	Version  string         `json:"version"`
	KPIs     map[string]KPI `json:"kpis"`
}

// KPI is one system performance KPI. Values are strings on the wire.
type KPI struct {
	Utilization string `json:"utilization"`
	Units       string `json:"units"`
}

// EoXSummary is GET /dna/intent/api/v1/eox-status/summary.
type EoXSummary struct {
	Response EoXCounts `json:"response"`
}

// EoXCounts is the body of the EoX summary.
type EoXCounts struct {
	HardwareCount int `json:"hardwareCount"`
	SoftwareCount int `json:"softwareCount"`
	ModuleCount   int `json:"moduleCount"`
	TotalCount    int `json:"totalCount"`
}

// LicenseSummary is GET /dna/intent/api/v1/licenses/device/summary.
type LicenseSummary struct {
	Response []LicenseRow `json:"response"`
}

// LicenseRow is one device of the licence summary.
type LicenseRow struct {
	DeviceType          string `json:"device_type"`
	DNALevel            string `json:"dna_level"`
	NetworkLicense      string `json:"network_license"`
	RegistrationStatus  string `json:"registration_status"`
	AuthorizationStatus string `json:"authorization_status"`
	LicenseMode         string `json:"license_mode"`
	IsLicenseExpired    bool   `json:"is_license_expired"`
}

// ComplianceDetail is GET /dna/intent/api/v1/compliance/detail.
type ComplianceDetail struct {
	Response []ComplianceRow `json:"response"`
}

// ComplianceRow is one device/type compliance entry.
type ComplianceRow struct {
	DeviceUUID     string   `json:"deviceUuid"`
	ComplianceType string   `json:"complianceType"`
	Status         string   `json:"status"`
	State          string   `json:"state"`
	LastSyncTime   *float64 `json:"lastSyncTime"`
	LastUpdateTime *float64 `json:"lastUpdateTime"`
}

// FabricHealth is one row of the fabric site / VN / transit health summaries.
type FabricHealth struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	GoodHealthPercentage  *float64 `json:"goodHealthPercentage"`
	TotalDeviceCount      *float64 `json:"totalDeviceCount"`
	GoodHealthDeviceCount *float64 `json:"goodHealthDeviceCount"`
	FairHealthDeviceCount *float64 `json:"fairHealthDeviceCount"`
	PoorHealthDeviceCount *float64 `json:"poorHealthDeviceCount"`
	P1IssueCount          *float64 `json:"p1IssueCount"`
	P2IssueCount          *float64 `json:"p2IssueCount"`
	P3IssueCount          *float64 `json:"p3IssueCount"`
}

// NetworkApplication is one row of /dna/data/api/v1/networkApplications.
type NetworkApplication struct {
	ID                string   `json:"id"`
	ApplicationName   string   `json:"applicationName"`
	BusinessRelevance string   `json:"businessRelevance"`
	SiteID            string   `json:"siteId"`
	HealthScore       *float64 `json:"healthScore"`
	Usage             *float64 `json:"usage"`
	Throughput        *float64 `json:"throughput"`
	PacketLossPercent *float64 `json:"packetLossPercent"`
	NetworkLatency    *float64 `json:"networkLatency"`
	Jitter            *float64 `json:"jitter"`
	TrafficClass      string   `json:"trafficClass"`
}
