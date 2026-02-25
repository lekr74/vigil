# Architecture Overview

## Components

```
┌─────────────┐     ┌──────────────┐     ┌─────────────┐
│  Web UI     │     │  REST API    │     │  Prometheus  │
│  :8080      │────▶│  /api/v1/*   │     │  :9101      │
│  Pico CSS   │     │  chi router  │     │  /metrics   │
└─────────────┘     └──────┬───────┘     └──────┬──────┘
                           │                     │
                    ┌──────▼─────────────────────▼──────┐
                    │           SQLite (WAL)            │
                    │  hosts, services, expectations,   │
                    │  checks, sentinels, audit_log     │
                    └──────────────────────────────────┘
                                    ▲
                    ┌───────────────┘
                    │
            ┌───────┴───────┐
            │   Sentinels   │  (remote agents)
            │   POST /check │
            └───────────────┘
```

## Tech Stack

| Layer | Technology |
|-------|-----------|
| Language | Go 1.22+ |
| Router | chi v5 |
| Database | SQLite via `modernc.org/sqlite` (pure Go, no CGO) |
| Frontend | Pico CSS v2 (dark theme), vanilla JavaScript |
| Metrics | `prometheus/client_golang` |
| Auth | Forward-auth headers (Authentik/Authelia) |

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
- **Gap** — computed view of expected services not yet confirmed present

### Infrastructure

- **Sentinel** — remote agent with auth token, tracks last-seen
- **DiscoveredHost** — untracked host found by a provider
- **AuditLog** — who did what and when

## Request Flow

1. Reverse proxy (Caddy) handles TLS and forwards auth headers
2. Auth middleware extracts username from header (or `dev` in dev mode)
3. Chi router dispatches to API handler or web handler
4. Handler interacts with SQLite via `internal/db` query functions
5. Metrics are refreshed after mutations
6. Audit log entry is created for write operations
