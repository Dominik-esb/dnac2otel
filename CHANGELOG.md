# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Fixed

- README: the real Catalyst Center quick start creates `secrets/` before
  writing the password file; it does not exist in a fresh clone (#3).
- `applications`: the top N ranking covers every page of a site, up to the
  new `--collector.applications.max-pages` (default 10 pages of 100).
  `dnac_application_count` is the total the API reports. A cut list sets
  `dnac_applications_truncated{site}` to 1 and logs a warning. Before, only
  4 pages were read, silently (#2).
- `--client.max-retries=0` disables retries; before, the client turned 0
  into 3. Negative values are a configuration error (#1).
- Network Health: "Unreachable devices" is now "Device reachability"
  (`reachabilityHealthStatus`) plus a separate "Device communication
  state" panel. The site table counts `unreachable` and `down` as
  unreachable.
- Dashboards: bar gauges use the basic display mode, so a bar takes the
  colour of its own value instead of a red-to-green gradient.
- golangci-lint is pinned: CI and `make lint` both use v2.16.0.
- `clients`: `latestFailureReason` `SUCCESS` (any case) or empty is not a
  failure reason; failed clients with it are labelled `unspecified
  (<stage>)`. Root-cause codes are shown as association, authentication,
  dhcp and other; unknown codes are kept as reported.
- `clients`: the client list and count are requested for a time window
  (`--collector.clients.window`, default 10m). Without one the API returns
  every client seen in the last 24 hours, and most of those long-gone
  clients were counted as failed onboardings.
- `clients`: statuses are lowercase (`connected`, `connecting`,
  `disconnected`).
  - Only clients that are not connected and report a failure reason count
    as onboarding failures; disconnected clients without a reason are
    inactive.
  - RSSI, SNR, data rate and onboarding time come from connected clients
    only.
  - Null values are skipped instead of counted as 0.
  - Failure reasons are counted for failed clients only.
- The mock models the 24-hour client population, honours
  `startTime`/`endTime`, uses lowercase statuses and nulls for old clients,
  and ignores filters the real API ignores.

### Added

- `dnac_devices_communication_state` (site, family, communication_state)
  from the inventory `communicationState` field. `dnac_devices{reachability}`
  stays the Assurance `reachabilityHealthStatus`.
- `--collector.site_health.max-depth` (default 3): area sites deeper than
  this are not exported, for deployments that model zones or rooms as
  nested areas.
- `dnac_clients_window_seconds`.

### Changed

- Lower default cardinality for large deployments (a 400-building, 40,000
  client mock went from about 140,000 to about 13,700 series):
  - `site_health` exports area sites only by default (`siteType` filter on
    the request) and only `role="all"` (`--collector.site_health.device-roles`
    opts in). The `dnac_site_*_good_health` counts and the `priority="all"`
    issue series were removed (use the percentages and `sum`).
  - `devices` aggregates at site depth 3 by default (was 4). The device
    health histogram is per family only, `dnac_devices_maintenance` only
    has series for sites with devices in maintenance, and AP radio
    histograms have 4 buckets.
  - Client histograms have no `ssid` label (counts and onboarding failures
    keep it), and only the overall health score is exported. Onboarding
    failures have no `band`; roaming metrics are per site; step durations
    per client type; link errors per site and type. Data rate, link error,
    step and roaming histograms have fewer buckets.
- `site_health` default interval is 10 minutes (was 5).

### Fixed

- `services`: request at most 100 rows per page (the API answers HTTP 400,
  code 2005, above 100).
- OTLP push to a receiver with the default 4 MiB gRPC limit failed for large
  deployments. Exports are now gzip-compressed (`--otlp.compression`) and
  split into requests of at most `--otlp.max-batch-series` (2,000) points.
  Rejected requests are logged with their size, and counted in
  `dnac2otel_otlp_exports_total` and `dnac2otel_otlp_requests_total`.

### Added

- `dnac2otel sizing` and `dnac2otel mock --buildings` to size a
  configuration for large deployments.
- `dnac2otel_collector_series` counts Prometheus series (histogram buckets
  included); the status page shows OTLP points and Prometheus series per
  collector, with totals.

- Read-only Catalyst Center API client: GET only plus the token request,
  global rate limiter, token refresh, 429 back-off and 1-based paging.
- Collectors: network health, client health, site health, devices (with
  opt-in per-device metrics), clients, interfaces (off by default), issues,
  network services (AAA, DHCP, DNS), system health and performance, inventory
  (compliance, EoX, licences), SD-Access fabric (off by default) and
  applications (off by default).
- Prometheus `/metrics` endpoint and optional OTLP push (gRPC or HTTP).
- Self metrics for collectors, API requests, rate limiting and tokens.
- Synthetic mock Catalyst Center (`dnac2otel mock`) and `dnac2otel docs`.
- Grafana dashboards: Client Health, Network Health, Sites, Issues &
  Services, Platform and Exporter Health.
- Dockerfile (distroless, non-root) and a Compose stack with grafana/otel-lgtm.
