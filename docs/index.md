---
title: Vigil
hide:
  - navigation
  - toc
---

<style>
.md-typeset h1 { display: none; }
</style>

<div class="hero" markdown>

<div class="hero-logo">
  <img src="assets/vigil-logo.png" alt="Vigil" width="400">
</div>

<p class="hero-tagline">Source-of-truth for hosts, services, and compliance gaps</p>

<div class="hero-buttons" markdown>

[Get Started](getting-started/installation.md){ .md-button .md-button--primary }
[API Reference](api/rest.md){ .md-button }

</div>

</div>

---

<div class="grid cards" markdown>

-   :material-server-network:{ .lg .middle } **Host & Service Tracking**

    ---

    Track which services should be running on which hosts. Detect gaps where expected services are missing. Single source of truth for your infrastructure compliance.

-   :material-check-network:{ .lg .middle } **Active Check Plugins**

    ---

    Built-in **HTTP**, **TCP**, **Ping**, **DNS**, and **TLS** plugins with customizable condition expressions. Monitor response times, certificate expiry, packet loss, and more.

-   :material-satellite-uplink:{ .lg .middle } **Sentinel Agents**

    ---

    Deploy distributed probes across multiple locations. Sentinels pull their configuration from Vigil and execute active checks locally, providing multi-site visibility.

-   :material-bell-ring:{ .lg .middle } **Notifications**

    ---

    Get alerted on Telegram, Discord, Slack, Email, or Teams when checks fail. Per-host channel assignment with configurable thresholds.

-   :material-chart-line:{ .lg .middle } **Prometheus Metrics**

    ---

    All check results exported as Prometheus gauges. Pre-built Grafana dashboard included for latency, status, and freshness visualization.

-   :material-rocket-launch:{ .lg .middle } **Automated Deployment**

    ---

    One-click sentinel deployment via GitLab CI/CD. Cross-compile for amd64 and arm64, generate Ansible inventory dynamically, deploy automatically.

</div>

---

## Quick Start

```bash
# Build
make build

# Run with example config
./bin/vigil -config config.example.yaml
```

Then open [http://localhost:8080](http://localhost:8080).

## Architecture at a Glance

```
                    ┌─────────────┐
                    │   Web UI    │
                    │   :8080     │
                    └──────┬──────┘
                           │
  ┌────────────────────────┼────────────────────────┐
  │                   REST API                      │
  │                  /api/v1/*                       │
  └───────┬────────────────┬────────────────┬───────┘
          │                │                │
  ┌───────▼──────┐  ┌──────▼──────┐  ┌──────▼──────┐
  │    SQLite    │  │  Prometheus │  │  Sentinels  │
  │    (WAL)     │  │   :9101     │  │  (remote)   │
  └──────────────┘  └─────────────┘  └─────────────┘
```

Single Go binary. No external database. Embedded SQLite with WAL mode.
