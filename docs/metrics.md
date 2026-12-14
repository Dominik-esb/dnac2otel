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
| `dnac2otel_collector_series` | gauge | {series} | `collector` | Prometheus series exported by the collector's current snapshot (histogram buckets, _sum and _count counted). |
| `dnac2otel_collector_success` | gauge | - | `collector` | 1 if the last collector run succeeded. |
| `dnac2otel_token_refreshes_total` | counter | {request} | `result` | API token requests by result. |
| `dnac_ap_radio_clients` | gauge | {client} | `band`, `site` | Clients associated to AP radios per site and band. |
| `dnac_ap_radio_interference_percent` | histogram | % | `band`, `site` | AP radio interference distribution per site and band. |
| `dnac_ap_radio_noise_dbm` | histogram | {dBm} | `band`, `site` | AP radio noise floor distribution per site and band. |
| `dnac_ap_radio_utilization_percent` | histogram | % | `band`, `site` | AP radio channel utilisation distribution per site and band. |
| `dnac_ap_radios` | gauge | {radio} | `band`, `site` | AP radios by site and band. |
| `dnac_application_count` | gauge | {application} | `site` | Applications with data per site (total reported by the API). |
| `dnac_application_health_score` | gauge | {score} | `application`, `relevance`, `site` | Application health score (1-10) per site. |
| `dnac_application_jitter_milliseconds` | gauge | ms | `application`, `relevance`, `site` | Application jitter per site. |
| `dnac_application_latency_milliseconds` | gauge | ms | `application`, `relevance`, `site` | Application network latency per site. |
| `dnac_application_packet_loss_percent` | gauge | % | `application`, `relevance`, `site` | Application packet loss per site. |
| `dnac_application_throughput_bps` | gauge | {bps} | `application`, `relevance`, `site` | Application throughput per site (bits per second). |
| `dnac_application_usage_bytes` | gauge | By | `application`, `relevance`, `site` | Application usage per site. |
| `dnac_applications_truncated` | gauge | - | `site` | 1 if the application list of the site was cut by --collector.applications.max-pages; the top N ranking then covers only the fetched pages. |
| `dnac_client_health_category_clients` | gauge | {client} | `category`, `type` | Clients by type and health score category (poor, fair, good, idle, nodata, new). |
| `dnac_client_health_clients` | gauge | {client} | `type` | Clients known to client health, by type. |
| `dnac_client_health_maintenance_affected_clients` | gauge | {client} | `type` | Clients affected by devices in maintenance mode. |
| `dnac_client_health_score_percent` | gauge | % | `type` | Client health score: percentage of clients in good health. |
| `dnac_client_health_unique_clients` | gauge | {client} | `type` | Unique clients known to client health, by type. |
| `dnac_clients` | gauge | {client} | `band`, `site`, `ssid`, `status`, `type` | Clients seen in the collector window (--collector.clients.window) by site, type, band, SSID and connection status (connected, connecting, disconnected). |
| `dnac_clients_data_rate_mbps` | histogram | {Mbps} | `band`, `site`, `type` | Distribution of data rate / link speed of connected clients. |
| `dnac_clients_failure_reasons` | gauge | {client} | `reason`, `type` | Failed clients by latest failure reason (top N, rest grouped as other). |
| `dnac_clients_health_score` | histogram | {score} | `band`, `site`, `type` | Distribution of client overall health scores, clients with a score only (buckets: no data <=0, poor 1-3, fair 4-7, good 8-10). |
| `dnac_clients_link_error_percent` | histogram | % | `site`, `type` | Distribution of the client link error percentage (max of rx and tx), per site and type. |
| `dnac_clients_list_truncated` | gauge | - | - | 1 if the client list was cut by --collector.clients.max-pages. |
| `dnac_clients_listed` | gauge | {client} | - | Clients fetched from the client list in the last run. |
| `dnac_clients_onboarding_duration_seconds` | histogram | s | `band`, `site`, `type` | Distribution of onboarding time (association to IP address) of connected clients. |
| `dnac_clients_onboarding_failures` | gauge | {client} | `site`, `ssid`, `stage`, `type` | Clients in the window that are not connected and report a failure reason, by site, type, SSID and failure stage. |
| `dnac_clients_onboarding_step_duration_seconds` | histogram | s | `step`, `type` | Distribution of onboarding step durations (association, authentication, DHCP) by client type. |
| `dnac_clients_reported` | gauge | {client} | `type` | Client count reported by the clients/count endpoint for the window, by type. |
| `dnac_clients_roaming_attempts` | gauge | {roam} | `site` | Sum of roaming attempts reported for current wireless clients, per site. |
| `dnac_clients_roaming_duration_seconds` | histogram | s | `site` | Distribution of the maximum roaming duration per wireless client, per site. |
| `dnac_clients_roaming_failures` | gauge | {roam} | `site` | Sum of failed roams reported for current wireless clients, per site. |
| `dnac_clients_roaming_successes` | gauge | {roam} | `site` | Sum of successful roams reported for current wireless clients, per site. |
| `dnac_clients_rssi_dbm` | histogram | {dBm} | `band`, `site`, `type` | Distribution of RSSI of connected wireless clients (Catalyst Center UI buckets). |
| `dnac_clients_snr_db` | histogram | {dB} | `band`, `site`, `type` | Distribution of SNR of connected wireless clients (Catalyst Center UI buckets). |
| `dnac_clients_usage_bytes` | gauge | By | `band`, `site`, `type` | Client traffic (usage bytes) summed over current clients. |
| `dnac_clients_window_seconds` | gauge | s | - | Time window of the client list (--collector.clients.window). |
| `dnac_compliance_checks` | gauge | {check} | `status`, `type` | Compliance checks by type and status (compliance/detail). |
| `dnac_compliance_devices` | gauge | {device} | `status` | Devices by overall compliance status (compliance/count). |
| `dnac_device_clients` | gauge | {client} | `device`, `family`, `role`, `site`, `type` | Clients connected to the device. |
| `dnac_device_cpu_utilization_percent` | gauge | % | `device`, `family`, `role`, `site` | Device CPU utilisation. |
| `dnac_device_health_score` | gauge | {score} | `device`, `family`, `role`, `site` | Device health score (1-10). |
| `dnac_device_memory_utilization_percent` | gauge | % | `device`, `family`, `role`, `site` | Device memory utilisation. |
| `dnac_device_reachable` | gauge | - | `device`, `family`, `role`, `site` | 1 if the device is reachable (reachabilityHealthStatus reachable or up). |
| `dnac_device_temperature_celsius` | gauge | Cel | `device`, `family`, `role`, `site`, `stat` | Device temperature. |
| `dnac_device_uptime_seconds` | gauge | s | `device`, `family`, `role`, `site` | Device uptime. |
| `dnac_devices` | gauge | {device} | `family`, `health`, `reachability`, `role`, `site` | Network devices by site, family, role, reachability (Assurance reachabilityHealthStatus) and health bucket (poor 1-3, fair 4-7, good 8-10). |
| `dnac_devices_communication_state` | gauge | {device} | `communication_state`, `family`, `site` | Network devices by site, family and communication state (inventory communicationState, e.g. reachable, ping_reachable, unreachable). |
| `dnac_devices_cpu_utilization_percent` | histogram | % | `family` | Distribution of device CPU utilisation by family. |
| `dnac_devices_health_score` | histogram | {score} | `family` | Distribution of device health scores by family. |
| `dnac_devices_maintenance` | gauge | {device} | `family`, `site` | Network devices in maintenance mode (only sites and families with at least one). |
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
| `dnac_site_clients_good_health_percent` | gauge | % | `site`, `site_id`, `site_type`, `type` | Percentage of clients in good health per site and type. |
| `dnac_site_devices` | gauge | {device} | `role`, `site`, `site_id`, `site_type` | Network devices per site and role (site health summary). |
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
| `dnac2otel_otlp_exports_total` | counter | - | `result` | OTLP exports by result (error if any request of the export failed). Only with --otlp.endpoint. |
| `dnac2otel_otlp_requests_total` | counter | - | `result` | OTLP export requests by result (exports are split by --otlp.max-batch-series). Only with --otlp.endpoint. |
| `dnac2otel_otlp_export_points` | gauge | - | - | Data points in the last OTLP export. Only with --otlp.endpoint. |
