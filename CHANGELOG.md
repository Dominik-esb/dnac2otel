# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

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
