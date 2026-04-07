# Architecture Overview

## Components

```
┌─────────────┐     ┌──────────────┐     ┌─────────────┐
│  Web UI     │     │  REST API    │     │  Prometheus  │
│  :8080      │────▶│  /api/v1/*   │     │  :9101      │
│  Pico CSS   │     │  chi router  │     │  /metrics   │
└─────────────┘     └──────┬───────┘     └──────┬──────┘
                           │                     │
                    ┌──────▼──────────────────────────────┐
                    │    Relational Store (SQLite/PG)     │
                    │  hosts, services, expectations,     │
                    │  active_checks, sentinels, audit    │
                    └──────────────┬──────────────────────┘
                                   │
                    ┌──────────────▼──────────────┐
                    │   InfluxDB (optional)       │
                    │ active check history        │
                    └─────────────────────────────┘
                          ▲               ▲
          ┌───────────────┘               └───────────────┐
          │                                               │
  ┌───────┴───────┐                             ┌─────────┴─────────┐
  │   Sentinels   │  (remote agents)            │  Plugin Scheduler │
  │   POST /check │                             │  HTTP/TCP/Ping/   │
  └───────────────┘                             │  DNS/TLS plugins  │
                                                └───────────────────┘
```

## Tech Stack

| Layer | Technology |
|-------|-----------|
| Language | Go 1.25+ |
| Router | chi v5 |
| Relational Database | SQLite via `modernc.org/sqlite` or PostgreSQL via `pgx/v5/stdlib` |
| Time-Series | Relational tables in legacy mode, or InfluxDB OSS 2.x for active check history |
| Frontend | Custom dark theme, vanilla JavaScript |
| Metrics | `prometheus/client_golang` |
| Auth | OIDC (Authentik, Authelia, Keycloak) + API tokens |
| Ping | `fping` (external binary, must be installed) |
| Conditions | `expr-lang/expr` for check condition expressions |
| Notifications | `containrrr/shoutrrr` (Telegram, Discord, Slack, Email, Teams) |
| Deployment | GitLab CI/CD + Ansible |

## Data Model

### Core Entities

- **Host** — identified by unique hostname, with tags and aliases
- **ServiceGroup** — logical grouping with icon and sort order
- **ServiceDefinition** — a check type (passive/active) belonging to a group
- **HostExpectation** — links a host to a service it should have
- **HostAlias** — alternative identifiers for a host

### Check Data

- **CheckLatest** — most recent passive check result per host+service
- **ActiveCheckLatest** — most recent active check from a sentinel
- **ActiveCheck** — plugin-based active check definition (HTTP, TCP, Ping, DNS, TLS)
- **ActiveCheckResult** — historical result for a plugin check (status, latency, conditions)
- **Gap** — computed view of expected services not yet confirmed present

### Infrastructure

- **Sentinel** — remote agent with auth token, SSH info, and deploy token for automated deployment
- **Setting** — encrypted key-value store for system settings (e.g. GitLab trigger token)
- **DiscoveredHost** — untracked host found by a provider
- **AuditLog** — who did what and when

## Request Flow

1. Reverse proxy (Caddy) handles TLS and forwards auth headers
2. Auth middleware extracts username from header (or `dev` in dev mode)
3. Chi router dispatches to API handler or web handler
4. Handler interacts with the active backend through `internal/store`
5. Metrics are refreshed after mutations
6. Audit log entry is created for write operations

See [Storage Migration Phase 1](./storage-migration-phase1.md) for the abstraction work, [Storage Migration Phase 2](./storage-migration-phase2.md) for the PostgreSQL backend status, [Storage Migration Phase 3](./storage-migration-phase3.md) for the InfluxDB history split, and [Storage Migration Phase 4](./storage-migration-phase4.md) for the cutover tooling.

## Active Check Plugin System

The checker scheduler (30-second tick) runs both provider checks and plugin-based active checks. Each active check is defined per host/service and uses one of five built-in plugins:

- **HTTP** — HTTP request with status code and body validation
- **TCP** — TCP connection test with optional banner check
- **Ping** — ICMP ping with packet loss tracking
- **DNS** — DNS record lookup and validation
- **TLS** — TLS certificate expiry and chain validation

Plugins are registered at startup via an `init()` function and looked up from a global registry. Each check has its own `check_interval` (default 300s) and `timeout` (default 10s). A `conditions` expression (powered by `expr-lang/expr`) can override the plugin's default status determination.

In legacy mode, results are stored in the relational `active_check_results` table. When `timeseries.driver=influxdb`, result history is stored in InfluxDB while active check definitions remain relational. Retention is then handled by the InfluxDB bucket policy instead of SQL pruning.

See [Active Checks](../active-checks/overview.md) for full documentation.
