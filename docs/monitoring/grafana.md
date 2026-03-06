# Grafana Dashboard

Vigil includes a pre-built Grafana dashboard for visualizing active check metrics. The dashboard JSON is located at `deploy/grafana-dashboard.json`.

## Prerequisites

- **Grafana** 9.x or later
- **Prometheus** scraping Vigil's metrics endpoint (`:9101/metrics`)

## Import

1. In Grafana, go to **Dashboards → Import**
2. Upload `deploy/grafana-dashboard.json` or paste its content
3. Select your Prometheus datasource
4. Click **Import**

The dashboard UID is `vigil-active-checks`.

## Panels

The dashboard contains three panels:

### Latency (ms) by Source

Time series graph showing active check latency over time. Each line represents a unique combination of host, plugin, target, and source (server or sentinel).

**Metric:** `vigil_active_check_plugin_latency_ms`

The legend table shows last, mean, and max values.

### Status by Source

Table showing the current status of every active check. Status values are color-coded:

| Value | Label | Color |
|-------|-------|-------|
| 1 | UP | Green |
| 0.5 | DEGRADED | Orange |
| 0 | DOWN | Red |

**Metric:** `vigil_active_check_status`

### Time Since Last Run

Table showing how long ago each active check was last executed. Thresholds:

| Threshold | Color |
|-----------|-------|
| < 300s (5 min) | Green |
| 300–600s (5–10 min) | Orange |
| > 600s (10 min) | Red |

**Metric:** `time() - vigil_active_check_last_run_timestamp`

## Variables

The dashboard provides two template variables for filtering:

| Variable | Description |
|----------|-------------|
| `host` | Filter by host (multi-select, default: All) |
| `source` | Filter by source — `server` or a sentinel name (multi-select, default: All) |

## Available Metrics

Vigil exposes the following Prometheus metrics on port `9101`:

### Active Check Metrics

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `vigil_active_check_status` | Gauge | host, service, plugin, target, source | Check status (0 = down, 0.5 = degraded, 1 = up) |
| `vigil_active_check_plugin_latency_ms` | Gauge | host, service, plugin, target, source | Last check latency in milliseconds |
| `vigil_active_check_last_run_timestamp` | Gauge | host, service, plugin, target, source | Unix timestamp of last check execution |
| `vigil_active_check_success` | Gauge | host, service, plugin, target, source | 1 if last check succeeded, 0 otherwise |
| `vigil_active_check_latency_ms` | Gauge | host, service | Legacy latency metric (without plugin detail) |

### Service Compliance Metrics

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `vigil_host_service_present` | Gauge | host, service | 1 if the service is present on the host |
| `vigil_host_service_gap` | Gauge | host, service | 1 if the service is expected but missing |

## Custom Dashboards

The `source` label distinguishes between checks executed by the central server (`server`) and checks executed by sentinels (sentinel name, e.g. `Oracle-ASH`). This allows you to build dashboards comparing latency from different geographic locations.

Example PromQL queries:

```promql
# Average latency per source for a specific host
avg by (source) (vigil_active_check_plugin_latency_ms{host="myhost"})

# Count of down checks per source
count(vigil_active_check_status == 0) by (source)

# Latency difference between two sources
vigil_active_check_plugin_latency_ms{source="server"} - on(host, plugin, target) vigil_active_check_plugin_latency_ms{source="Oracle-ASH"}
```
