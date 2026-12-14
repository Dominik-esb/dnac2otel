# dnac2otel

`dnac2otel` exports Cisco Catalyst Center (formerly DNA Center) Assurance
data as OpenTelemetry metrics. It polls the Catalyst Center REST API on its
own schedule and serves the latest results on a Prometheus `/metrics`
endpoint. It can also push them over OTLP (gRPC or HTTP). It comes with a
mock Catalyst Center and Grafana dashboards, and the dashboards rebuild the
Client Health, Network Health and Site views of the Catalyst Center UI.

It is modelled on [opnsense2otel](https://github.com/rknightion/opnsense2otel).

![Client Health dashboard](docs/client-health.png)
<!-- Screenshot placeholder: add docs/client-health.png from the mock stack. -->

## Features

- **Read-only by design.** The HTTP client sends only `GET` requests. The one
  exception is `POST /dna/system/api/v1/auth/token`, which gets a token. The
  client refuses any other method or path before it reaches the network,
  and a unit test checks this. No `POST` analytics endpoints are used.
- **Gentle on Catalyst Center.** All collectors share one rate limiter
  (default 1 request/s, burst 3). Each collector also has its own
  concurrency limit and interval. A `429` answer waits for `Retry-After`
  (or 20 s) before the retry. Heavy collectors run every 15 minutes.
- **Scrapes never wait on the API.** Each collector publishes a snapshot when
  its run ends. `/metrics` and OTLP export read the latest snapshots. A
  snapshot expires after 3 intervals (at least 15 minutes) if later runs fail.
- **Bounded cardinality.** There are no per-client or per-interface series.
  Clients, devices, interfaces and issues are added up per site at a set
  depth of the site hierarchy. Distributions such as RSSI, SNR, onboarding
  time and health score are exported as histograms that use the Catalyst
  Center buckets. Per-device series are opt-in.
- **Self-observability.** Self metrics cover collector runs, errors, API
  requests by endpoint and status, rate-limiter waits, 429s and token
  refreshes. There is also a status page at `/`.

## Quick start

### Try it with the mock

You need Docker and Docker Compose.

```sh
docker compose -f deploy/compose/docker-compose.yml --profile mock up -d --build
# or: make up-mock
```

Open Grafana at <http://localhost:3000> and look in the **dnac2otel** folder.
The stack runs [grafana/otel-lgtm](https://github.com/grafana/docker-otel-lgtm),
a synthetic Catalyst Center (`dnac2otel mock`) and the exporter. The exporter
pushes OTLP to the collector in the LGTM container. Its own endpoint is at
<http://localhost:9877/metrics>.

### Against a real Catalyst Center

```sh
cd deploy/compose
cp .env.example .env                 # set DNAC2OTEL_DNAC_URL and DNAC2OTEL_DNAC_USERNAME
printf '%s\n' 'the-password' > secrets/dnac_password
docker compose --profile real up -d --build
```

`.env` and `secrets/` are gitignored. Use a dedicated API user with a
read-only role (for example `OBSERVER-ROLE`).

### Binary

```sh
make build
export DNAC2OTEL_PASSWORD_FILE=/run/secrets/dnac_password
bin/dnac2otel --dnac.url https://dnac.example.com --dnac.username monitoring-readonly
```

Other subcommands:

| Command | Purpose |
|---|---|
| `dnac2otel mock` | Synthetic Catalyst Center API on `:8080` (user `admin`, password from `DNAC2OTEL_MOCK_PASSWORD`, default `mock-password`). |
| `dnac2otel docs` | Runs every collector against an in-process mock and prints the metric table below. |
| `dnac2otel version` | Prints version and revision. |

## Configuration

Every flag can also be set as an environment variable. The name is
`DNAC2OTEL_` plus the flag name in upper case, with dots and dashes replaced
by `_`. For example, `--collector.clients.site-depth` becomes
`DNAC2OTEL_COLLECTOR_CLIENTS_SITE_DEPTH`. A flag on the command line wins
over its variable.

The password is read from `DNAC2OTEL_PASSWORD_FILE` (or `--password-file`)
or from `DNAC2OTEL_PASSWORD`. It is never logged, and it is never shown on
the status page or in metrics. The same goes for the API token.

| Flag | Default | Description |
|---|---|---|
| `--dnac.url` | - | Catalyst Center base URL, for example `https://dnac.example.com` |
| `--dnac.username` | - | API user (read-only role recommended) |
| `--password-file` | - | File that holds the password (`DNAC2OTEL_PASSWORD_FILE`) |
| `--dnac.ca-file` | - | PEM CA bundle that verifies the Catalyst Center certificate |
| `--dnac.insecure-skip-verify` | `false` | Skip TLS verification (lab use only) |
| `--dnac.cluster` | URL host | Value of the `dnac.cluster` and `service.instance.id` resource attributes |
| `--client.rate-limit` | `1` | API requests per second, shared by all collectors |
| `--client.burst` | `3` | Rate limiter burst |
| `--client.timeout` | `1m` | Timeout of a single request |
| `--client.max-retries` | `3` | Retries for 429, 5xx and network errors |
| `--otlp.endpoint` | - | OTLP endpoint (empty means no push) |
| `--otlp.protocol` | `grpc` | `grpc` or `http` |
| `--otlp.interval` | `1m` | OTLP export interval |
| `--otlp.insecure` | `false` | Plaintext OTLP |
| `--web.listen-address` | `:9877` | Address for `/metrics`, `/healthz`, `/readyz` and `/` |
| `--web.telemetry-path` | `/metrics` | Prometheus path |
| `--log.level` / `--log.format` | `info` / `text` | Logging |

### Collectors

Each collector has `--collector.<name>` (on or off),
`--collector.<name>.interval`, `--collector.<name>.timeout` (default: 90% of
the interval) and `--collector.<name>.concurrency` (default 2).

| Collector | Default | Interval | Endpoints (GET) |
|---|---|---|---|
| `site_health` | on | 5m | `/dna/data/api/v1/siteHealthSummaries`, `.../summaryAnalytics`, `/dna/intent/api/v1/site` |
| `devices` | on | 5m | `/dna/data/api/v1/networkDevices` (paged, 500) |
| `network_health` | on | 5m | `/dna/intent/api/v1/network-health` |
| `client_health` | on | 5m | `/dna/intent/api/v1/client-health` |
| `clients` | on | 15m | `/dna/data/api/v1/clients` (paged, 500), `.../clients/count` |
| `interfaces` | **off** | 15m | `/dna/data/api/v1/interfaces` (paged, 1000) |
| `issues` | on | 5m | `/dna/data/api/v1/assuranceIssues` (paged, 25), `.../count` |
| `services` | on | 10m | AAA, DHCP and DNS services and server summaries |
| `system` | on | 5m | `/dna/intent/api/v1/diagnostics/system/health` and `/performance` |
| `inventory` | on | 15m | device and site counts, compliance, EoX, licences |
| `fabric` | **off** | 10m | fabric site, virtual network and transit health summaries |
| `applications` | **off** | 15m | `/dna/data/api/v1/networkApplications` per building (top N) |

Options for each collector:

| Flag | Default | Description |
|---|---|---|
| `--collector.devices.per-device` | `false` | Also export per-device series (health, CPU, memory, uptime, clients, temperature) |
| `--collector.devices.site-depth` | `4` | Site depth for device and AP radio totals (4 = building) |
| `--collector.site_health.site-types` | `building,area` | Site types exported |
| `--collector.clients.site-depth` | `3` | Site depth for client totals (3 = `Global/Region/Country`) |
| `--collector.clients.ssid` | `true` | Add the `ssid` label |
| `--collector.clients.max-ssids` | `20` | Keep the N largest SSIDs and group the rest as `other` |
| `--collector.clients.failure-reasons` | `10` | Keep the N most common failure reasons |
| `--collector.clients.max-pages` | `200` | Page cap for each run (`dnac_clients_list_truncated` reports when it is hit) |
| `--collector.interfaces.site-depth` / `.max-pages` | `3` / `200` | |
| `--collector.issues.site-depth` / `.max-pages` | `3` / `40` | |
| `--collector.applications.top` / `.max-sites` | `10` / `50` | |

## Load and rate limits

Catalyst Center limits API calls for each user and for each endpoint. With
the defaults, a site with about 100 devices and 2,000 clients uses about
25 requests every 5 minutes. A clients run adds 1 request per 500 clients.
The rate limiter spreads these out at 1 request per second. Points to keep
in mind:

- The `clients` collector costs the most. For large estates, keep it at 15
  minutes or more and lower `--collector.clients.max-pages` if needed.
- `interfaces` is off by default because large campuses have tens of
  thousands of interfaces.
- `applications` makes one request per building, capped by
  `--collector.applications.max-sites`.
- The Exporter Health dashboard shows requests by endpoint, 429s, time spent
  waiting on the limiter, and how long each collector takes.

## Cardinality

| Metric family | Series bound |
|---|---|
| `dnac_clients*` | sites (at the chosen depth) x type x band x SSIDs (capped) x status |
| `dnac_devices*` | sites (at the chosen depth) x family x role x reachability x health bucket |
| `dnac_site_*` | sites of the chosen types |
| `dnac_issues` | priority x category x severity x status x sites |
| `dnac_device_*` | one per device, only with `--collector.devices.per-device` |

The mock has 2,000 clients, about 100 devices and 5 buildings. With all
collectors on, it produces about 2,100 data points, which is about 6,700
Prometheus series once histogram buckets are counted. Histograms are snapshots of a population, not request counters.
Read them with `sum by (le) (..._bucket)` rather than `rate()`.

## Metrics

Generated with `make docs` from a run against the mock:

<!-- metrics:start -->
| Metric | Type | Unit | Labels | Description |
|---|---|---|---|---|
| `dnac2otel_api_request_duration_seconds` | histogram | s | `endpoint` | Catalyst Center API request duration by endpoint. |
| `dnac2otel_api_requests_total` | counter | {request} | `code`, `endpoint` | Catalyst Center API requests by endpoint and HTTP status code (0 = transport error). |
| `dnac2otel_build_info` | gauge | - | `goversion`, `revision`, `version` | Build information (value is always 1). |
| `dnac2otel_collector_duration_seconds` | histogram | s | `collector` | Duration of collector runs. |
| `dnac2otel_collector_enabled` | gauge | - | `collector` | 1 if the collector is enabled. |
| `dnac2otel_collector_interval_seconds` | gauge | s | `collector` | Configured poll interval of the collector. |
| `dnac2otel_collector_last_success_timestamp_seconds` | gauge | s | `collector` | Unix time of the last successful collector run. |
| `dnac2otel_collector_runs_total` | counter | {run} | `collector`, `result` | Collector runs by result (success, error). |
| `dnac2otel_collector_series` | gauge | {series} | `collector` | Time series exported by the collector's current snapshot. |
| `dnac2otel_collector_success` | gauge | - | `collector` | 1 if the last collector run succeeded. |
| `dnac2otel_token_refreshes_total` | counter | {request} | `result` | API token requests by result. |
| `dnac_ap_radio_clients` | gauge | {client} | `band`, `site` | Clients associated to AP radios per site and band. |
| `dnac_ap_radio_interference_percent` | histogram | % | `band`, `site` | AP radio interference distribution per site and band. |
| `dnac_ap_radio_noise_dbm` | histogram | {dBm} | `band`, `site` | AP radio noise floor distribution per site and band. |
| `dnac_ap_radio_utilization_percent` | histogram | % | `band`, `site` | AP radio channel utilisation distribution per site and band. |
| `dnac_ap_radios` | gauge | {radio} | `band`, `site` | AP radios by site and band. |
| `dnac_application_count` | gauge | {application} | `site` | Applications with data per site. |
| `dnac_application_health_score` | gauge | {score} | `application`, `relevance`, `site` | Application health score (1-10) per site. |
| `dnac_application_jitter_milliseconds` | gauge | ms | `application`, `relevance`, `site` | Application jitter per site. |
| `dnac_application_latency_milliseconds` | gauge | ms | `application`, `relevance`, `site` | Application network latency per site. |
| `dnac_application_packet_loss_percent` | gauge | % | `application`, `relevance`, `site` | Application packet loss per site. |
| `dnac_application_throughput_bps` | gauge | {bps} | `application`, `relevance`, `site` | Application throughput per site (bits per second). |
| `dnac_application_usage_bytes` | gauge | By | `application`, `relevance`, `site` | Application usage per site. |
| `dnac_client_health_category_clients` | gauge | {client} | `category`, `type` | Clients by type and health score category (poor, fair, good, idle, nodata, new). |
| `dnac_client_health_clients` | gauge | {client} | `type` | Clients known to client health, by type. |
| `dnac_client_health_maintenance_affected_clients` | gauge | {client} | `type` | Clients affected by devices in maintenance mode. |
| `dnac_client_health_score_percent` | gauge | % | `type` | Client health score: percentage of clients in good health. |
| `dnac_client_health_unique_clients` | gauge | {client} | `type` | Unique clients known to client health, by type. |
| `dnac_clients` | gauge | {client} | `band`, `site`, `ssid`, `status`, `type` | Clients by site, type, band, SSID and connection status (from the client list). |
| `dnac_clients_data_rate_mbps` | histogram | {Mbps} | `band`, `site`, `ssid`, `type` | Distribution of client data rate / link speed. |
| `dnac_clients_failure_reasons` | gauge | {client} | `reason`, `type` | Clients by latest failure reason (top N, rest grouped as other). |
| `dnac_clients_health_score` | histogram | {score} | `band`, `kind`, `site`, `ssid`, `type` | Distribution of client health scores (kind = overall, onboarding, connected; buckets: no data <=0, poor 1-3, fair 4-7, good 8-10). |
| `dnac_clients_link_error_percent` | histogram | % | `band`, `site`, `ssid`, `type` | Distribution of the client link error percentage (max of rx and tx). |
| `dnac_clients_list_truncated` | gauge | - | - | 1 if the client list was cut by --collector.clients.max-pages. |
| `dnac_clients_listed` | gauge | {client} | - | Clients fetched from the client list in the last run. |
| `dnac_clients_onboarding_duration_seconds` | histogram | s | `band`, `site`, `ssid`, `type` | Distribution of client onboarding time (association to IP address) for clients that onboarded. |
| `dnac_clients_onboarding_failures` | gauge | {client} | `band`, `site`, `ssid`, `stage`, `type` | Clients whose onboarding failed, by failure stage. |
| `dnac_clients_onboarding_step_duration_seconds` | histogram | s | `band`, `site`, `ssid`, `step`, `type` | Distribution of onboarding step durations (association, authentication, DHCP). |
| `dnac_clients_reported` | gauge | {client} | `type` | Client count reported by the clients/count endpoint, by type. |
| `dnac_clients_roaming_attempts` | gauge | {roam} | `band`, `site`, `ssid`, `type` | Sum of roaming attempts reported for current wireless clients. |
| `dnac_clients_roaming_duration_seconds` | histogram | s | `band`, `site`, `ssid`, `type` | Distribution of the maximum roaming duration per wireless client. |
| `dnac_clients_roaming_failures` | gauge | {roam} | `band`, `site`, `ssid`, `type` | Sum of failed roams reported for current wireless clients. |
| `dnac_clients_roaming_successes` | gauge | {roam} | `band`, `site`, `ssid`, `type` | Sum of successful roams reported for current wireless clients. |
| `dnac_clients_rssi_dbm` | histogram | {dBm} | `band`, `site`, `ssid`, `type` | Distribution of wireless client RSSI (Catalyst Center UI buckets). |
| `dnac_clients_snr_db` | histogram | {dB} | `band`, `site`, `ssid`, `type` | Distribution of wireless client SNR (Catalyst Center UI buckets). |
| `dnac_clients_usage_bytes` | gauge | By | `band`, `site`, `ssid`, `type` | Client traffic (usage bytes) summed over current clients. |
| `dnac_compliance_checks` | gauge | {check} | `status`, `type` | Compliance checks by type and status (compliance/detail). |
| `dnac_compliance_devices` | gauge | {device} | `status` | Devices by overall compliance status (compliance/count). |
| `dnac_device_clients` | gauge | {client} | `device`, `family`, `role`, `site`, `type` | Clients connected to the device. |
| `dnac_device_cpu_utilization_percent` | gauge | % | `device`, `family`, `role`, `site` | Device CPU utilisation. |
| `dnac_device_health_score` | gauge | {score} | `device`, `family`, `role`, `site` | Device health score (1-10). |
| `dnac_device_memory_utilization_percent` | gauge | % | `device`, `family`, `role`, `site` | Device memory utilisation. |
| `dnac_device_reachable` | gauge | - | `device`, `family`, `role`, `site` | 1 if the device is reachable. |
| `dnac_device_temperature_celsius` | gauge | Cel | `device`, `family`, `role`, `site`, `stat` | Device temperature. |
| `dnac_device_uptime_seconds` | gauge | s | `device`, `family`, `role`, `site` | Device uptime. |
| `dnac_devices` | gauge | {device} | `family`, `health`, `reachability`, `role`, `site` | Network devices by site, family, role, reachability and health bucket (poor 1-3, fair 4-7, good 8-10). |
| `dnac_devices_cpu_utilization_percent` | histogram | % | `family` | Distribution of device CPU utilisation by family. |
| `dnac_devices_health_score` | histogram | {score} | `family`, `site` | Distribution of device health scores by site and family. |
| `dnac_devices_maintenance` | gauge | {device} | `family`, `site` | Network devices in maintenance mode. |
| `dnac_devices_memory_utilization_percent` | histogram | % | `family` | Distribution of device memory utilisation by family. |
| `dnac_eox_devices` | gauge | {device} | `type` | Devices with an End-of-Life / End-of-Sale alert, by alert type. |
| `dnac_fabric_devices` | gauge | {device} | `kind`, `name`, `state` | Fabric devices per entity and health state. |
| `dnac_fabric_entities` | gauge | {entity} | `kind` | Fabric entities with health data, by kind (site, vn, transit). |
| `dnac_fabric_good_health_percent` | gauge | % | `kind`, `name` | Percentage of fabric devices in good health per fabric entity. |
| `dnac_fabric_issues` | gauge | {issue} | `kind`, `name`, `priority` | Fabric issues per entity and priority. |
| `dnac_interfaces` | gauge | {interface} | `admin_status`, `oper_status`, `role`, `site` | Interfaces by site, device role, admin and oper status. |
| `dnac_interfaces_discards` | gauge | {packet} | `direction`, `role`, `site` | Interface discards in the last Assurance interval, summed by site, role and direction. |
| `dnac_interfaces_errors` | gauge | {error} | `direction`, `role`, `site` | Interface errors in the last Assurance interval, summed by site, role and direction. |
| `dnac_interfaces_list_truncated` | gauge | - | - | 1 if the interface list was cut by --collector.interfaces.max-pages. |
| `dnac_interfaces_utilization_percent` | histogram | % | `direction`, `role`, `site` | Distribution of interface utilisation by site, role and direction. |
| `dnac_interfaces_with_errors` | gauge | {interface} | `role`, `site` | Interfaces with errors in the last Assurance interval. |
| `dnac_inventory_devices` | gauge | {device} | - | Devices in the inventory (network-device/count). |
| `dnac_inventory_sites` | gauge | {site} | - | Sites in the site hierarchy (site/count). |
| `dnac_issues` | gauge | {issue} | `category`, `priority`, `severity`, `site`, `status` | Issues from the issue list by priority, category, severity, status and site. |
| `dnac_issues_list_truncated` | gauge | - | - | 1 if the issue list was cut by --collector.issues.max-pages. |
| `dnac_issues_open` | gauge | {issue} | `priority` | Active issues by priority (assuranceIssues/count). |
| `dnac_issues_reported` | gauge | {issue} | - | Issues reported by assuranceIssues/count without filters. |
| `dnac_license_devices` | gauge | {device} | `device_type`, `dna_level`, `expired`, `network_license`, `registration_status` | Devices by licence level, network licence, registration status and expiry. |
| `dnac_network_health_category_devices` | gauge | {device} | `category`, `state` | Network devices per device category and health state. |
| `dnac_network_health_category_score_percent` | gauge | % | `category` | Network health score per device category. |
| `dnac_network_health_devices` | gauge | {device} | `state` | Network devices by health state as reported by network health. |
| `dnac_network_health_score_percent` | gauge | % | - | Overall network health score (percentage of monitored devices in good health). |
| `dnac_service_aaa_failed_transactions` | gauge | {transaction} | `method`, `server` | Failed AAA transactions per server and method. |
| `dnac_service_aaa_latency_milliseconds` | gauge | ms | `method`, `server` | Average AAA latency per server and method. |
| `dnac_service_aaa_transactions` | gauge | {transaction} | `method`, `server` | AAA transactions per server and method (eap, mab). |
| `dnac_service_failed_transactions` | gauge | {transaction} | `server`, `service` | Failed transactions per service and server in the last Assurance interval. |
| `dnac_service_latency_milliseconds` | gauge | ms | `server`, `service` | Transaction-weighted average latency per service and server. |
| `dnac_service_reporting_devices` | gauge | {device} | `server`, `service` | Network devices reporting transactions for the server. |
| `dnac_service_servers` | gauge | {server} | `service` | Servers seen per service. |
| `dnac_service_transactions` | gauge | {transaction} | `server`, `service` | Transactions per service and server in the last Assurance interval. |
| `dnac_site_client_data_usage_bytes` | gauge | By | `site`, `site_id`, `site_type` | Client data usage per site in the summary window. |
| `dnac_site_clients` | gauge | {client} | `site`, `site_id`, `site_type`, `type` | Clients per site and type (site health summary). |
| `dnac_site_clients_good_health` | gauge | {client} | `site`, `site_id`, `site_type`, `type` | Clients in good health per site and type. |
| `dnac_site_clients_good_health_percent` | gauge | % | `site`, `site_id`, `site_type`, `type` | Percentage of clients in good health per site and type. |
| `dnac_site_devices` | gauge | {device} | `role`, `site`, `site_id`, `site_type` | Network devices per site and role (site health summary). |
| `dnac_site_devices_good_health` | gauge | {device} | `role`, `site`, `site_id`, `site_type` | Network devices in good health per site and role. |
| `dnac_site_devices_good_health_percent` | gauge | % | `role`, `site`, `site_id`, `site_type` | Percentage of network devices in good health per site and role. |
| `dnac_site_health_sites` | gauge | {site} | `site_type` | Sites with health data, by site type. |
| `dnac_site_issues` | gauge | {issue} | `priority`, `site`, `site_id`, `site_type` | Open issues per site and priority (site health summary). |
| `dnac_system_health_events` | gauge | {event} | `domain`, `severity`, `status`, `subdomain` | Catalyst Center system health events by domain, sub-domain, severity and status. |
| `dnac_system_info` | gauge | - | `version` | Catalyst Center version (value is always 1). |
| `dnac_system_performance` | gauge | - | `kpi`, `units` | Catalyst Center appliance KPI (cpu and memory in percent, network rates in the reported units). |
| `dnac2otel_collector_errors_total` | counter | - | `collector`, `type` | Collector errors by type (fatal run errors and optional_* endpoint failures). Appears after the first error. |
| `dnac2otel_api_rate_limit_waits_total` | counter | - | - | Requests delayed by the local rate limiter. Appears after the first wait. |
| `dnac2otel_api_rate_limit_wait_seconds_total` | counter | s | - | Time spent waiting for the local rate limiter. Appears after the first wait. |
| `dnac2otel_api_throttled_total` | counter | - | `endpoint` | HTTP 429 answers from Catalyst Center by endpoint. Appears after the first 429. |
<!-- metrics:end -->

## Dashboards

`grafana/dashboards/` holds six dashboards, made by `make dashboards`
(`tools/dashgen`). Each one has a `datasource` variable, so you can import
them into any Grafana that has a Prometheus data source.

- **Client Health**: health score, client totals, the onboarding funnel,
  failures by stage, RSSI, SNR, onboarding time and connection speed
  histograms, per-site analytics and failure reasons.
- **Network Health**: network health score, devices by health, role and
  family, a per-site table, and the AP RF noise floor, interference and
  utilisation.
- **Sites**: all sites with network and client health, plus a drill-down.
- **Issues & Services**: open issues by priority, category and site, and
  AAA, DHCP and DNS servers.
- **Platform**: appliance CPU and memory, health events, compliance, EoX,
  licences, fabric and applications.
- **Exporter Health**: collector status, API load, rate limiting and tokens.

## Development

```sh
make test        # unit tests (client, collectors against the mock, snapshot, config, app)
make race        # with the race detector
make mock        # mock Catalyst Center on :8080
make docs        # regenerate docs/metrics.md and the table above
make dashboards  # regenerate grafana/dashboards
```

All test data is synthetic and uses example names (`dnac.example.com`,
`Global/EMEA/DE/Site-A`, `10.0.0.x`, `sw-access-01`). Never commit recorded
API answers from a real Catalyst Center.

## Licence

Apache License 2.0. See [LICENSE](LICENSE).
