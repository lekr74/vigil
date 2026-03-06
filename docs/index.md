# Vigil

**Infrastructure Service Tracker** — a lightweight source-of-truth for hosts, services, and compliance gaps.

## What is Vigil?

Vigil tracks which **services** should be running on which **hosts**, detects **gaps** (missing services), and provides a central dashboard for infrastructure compliance.

Key concepts:

- **Hosts** — servers, VMs, or any infrastructure node identified by hostname
- **Services** — service definitions grouped into logical categories (passive or active checks)
- **Expectations** — the mapping of which services are expected on which hosts
- **Gaps** — hosts where an expected service is not present
- **Sentinels** — remote agents that perform active checks from various locations
- **Discovered Hosts** — hosts detected by providers but not yet tracked

## Features

- Single-binary Go server with embedded SQLite database
- REST API for full CRUD on all entities
- Web UI with dark-themed dashboard (Pico CSS)
- Prometheus metrics endpoint on a separate port
- **OIDC authentication** (Authentik, Authelia, Keycloak) + API tokens for automation
- **Sentinel agents** for distributed active checks from multiple locations
- **Active check plugins** — built-in HTTP, TCP, Ping, DNS, and TLS checks with condition expressions
- **Notification channels** — Telegram, Discord, Slack, Email, Teams, or any webhook with per-host assignment
- **Automated deployment** — one-click sentinel deployment via GitLab CI/CD integration
- **Settings page** — manage integrations, notification channels, API tokens, and status page visibility
- Encryption at rest for sensitive data (notification URLs, configs, tokens)
- Automatic housekeeping (audit log pruning, stale discovery cleanup, result retention)

## Quick Start

```bash
# Build
make build

# Run with example config
./bin/vigil -config config.example.yaml
```

Then open [http://localhost:8080](http://localhost:8080).
