# Active Checks

## Overview

Active checks are plugin-based checks that Vigil runs on a schedule to proactively test infrastructure endpoints. Unlike passive checks (which rely on external providers reporting host presence), active checks directly probe targets using protocols like HTTP, TCP, ICMP, DNS, and TLS.

Each active check is defined per host and service, using one of five built-in plugins. Checks run on their own interval and produce results with a three-state status: **up**, **down**, or **degraded**.

## Concepts

### Plugins

A plugin implements a specific check protocol. Vigil ships with five plugins:

| Plugin | Description | Target format |
|--------|-------------|---------------|
| [`http`](plugins.md#http) | HTTP request with status and body checks | URL (`https://example.com/health`) |
| [`tcp`](plugins.md#tcp) | TCP connection with optional banner check | `host:port` (`db.example.com:5432`) |
| [`ping`](plugins.md#ping) | ICMP ping with packet loss tracking | Hostname or IP (`10.0.0.1`) |
| [`dns`](plugins.md#dns) | DNS record lookup and validation | Domain name (`example.com`) |
| [`tls`](plugins.md#tls) | TLS certificate expiry and chain validation | `host:port` or hostname (`example.com`) |

### Check Status

Every check result has one of three statuses:

| Status | Value | Description |
|--------|-------|-------------|
| `up` | 1 | Check passed — target is healthy |
| `degraded` | 0.5 | Check has warnings (e.g. packet loss, cert expiring soon) |
| `down` | 0 | Check failed — target is unreachable or conditions not met |

### Conditions

An optional expression string evaluated against the check result. When a condition is defined and evaluates to `false`, the status is forced to `down` regardless of the plugin's default determination.

See [Conditions](conditions.md) for full documentation.

## Data Model

### `active_checks` table

| Column | Type | Description |
|--------|------|-------------|
| `id` | INTEGER | Primary key |
| `host_id` | INTEGER | Foreign key to `hosts` |
| `service_id` | INTEGER | Foreign key to `service_definitions` |
| `plugin_type` | TEXT | Plugin name (`http`, `tcp`, `ping`, `dns`, `tls`) |
| `target` | TEXT | Target address for the check |
| `config` | TEXT (JSON) | Plugin-specific configuration |
| `conditions` | TEXT | Condition expression string |
| `check_interval` | INTEGER | Seconds between runs (default: 300) |
| `timeout` | INTEGER | Seconds before check times out (default: 10) |
| `enabled` | BOOLEAN | Whether the check is active |
| `next_run_at` | DATETIME | When the check should next run |
| `created_at` | DATETIME | Creation timestamp |
| `updated_at` | DATETIME | Last update timestamp |

### `active_check_results` storage

When `timeseries.driver=sqlite`, results are stored in the relational
`active_check_results` table with:

| Column | Type | Description |
|--------|------|-------------|
| `id` | INTEGER | Primary key |
| `check_id` | INTEGER | Foreign key to `active_checks` |
| `timestamp` | DATETIME | When the check ran |
| `status` | TEXT | `up`, `down`, or `degraded` |
| `latency_ms` | INTEGER | Round-trip time in milliseconds |
| `message` | TEXT | Human-readable result message |
| `details` | TEXT (JSON) | Plugin-specific result details |
| `conditions_met` | BOOLEAN | Whether the condition expression passed |

When `timeseries.driver=influxdb`, the same history is written to InfluxDB while
`active_checks` definitions remain relational.

## Scheduling

Active checks are integrated into the existing checker tick loop (every 30 seconds). On each tick, Vigil queries for checks whose `next_run_at` is in the past and executes them concurrently. After execution, `next_run_at` is advanced by `check_interval` seconds.

Each check can also be triggered manually via the API:

```
POST /api/v1/active-checks/{id}/trigger
```

## Housekeeping

In relational legacy mode, results older than **30 days** are automatically
purged by the housekeeping pruner. When InfluxDB is enabled, retention is
handled by the bucket policy instead.

## Prometheus Metrics

Active checks expose three gauge metrics, all with labels `host`, `service`, `plugin`, and `target`:

| Metric | Type | Description |
|--------|------|-------------|
| `vigil_active_check_status` | Gauge | Check status: 0=down, 0.5=degraded, 1=up |
| `vigil_active_check_plugin_latency_ms` | Gauge | Last check latency in milliseconds |
| `vigil_active_check_last_run_timestamp` | Gauge | Unix timestamp of the last run |

## Web UI

Active checks are accessible from two places in the web UI:

- **/active-checks** — List page with filters by plugin type and status
- **/active-checks/{id}** — Detail page showing configuration, last result, and result history

The host detail page also includes an active checks section with a trigger button for each check.

## API

See [REST API Reference](../api/rest.md#active-checks-plugin) for all endpoints.
