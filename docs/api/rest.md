# REST API Reference

All endpoints are under `/api/v1/`. Responses are JSON (`Content-Type: application/json`).
Errors return `{"error": "message"}` with the appropriate HTTP status code.

## Authentication

Vigil supports two authentication methods:

1. **OIDC** — Browser-based login via OpenID Connect (Authentik, Authelia, Keycloak, etc.)
2. **API Tokens** — Bearer token for CLI/automation. Tokens use the `vigil_` prefix and are checked before OIDC cookies.

```
Authorization: Bearer vigil_abc123...
```

In dev mode (`auth.dev_mode: true`), no authentication is required.

---

## Version

### `GET /version`

Returns the running Vigil version.

**Response** `200 OK`

```json
{
  "version": "1.0.0",
  "commit": "abc1234",
  "date": "2026-02-27"
}
```

---

## Hosts

### `GET /hosts`

List hosts, with optional filters.

| Query Param | Description |
|-------------|-------------|
| `search` | Search in hostname and display_name |
| `tag` | Filter by tag |
| `group` | Filter by service group name |

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "hostname": "pve1-moji",
    "display_name": "Proxmox Node 1",
    "description": "Hyperviseur principal",
    "tags": "proxmox, moji, production",
    "created_at": "2026-01-15T10:30:00Z",
    "updated_at": "2026-02-27T14:30:00Z"
  }
]
```

### `POST /hosts`

Create a host. Automatically creates expectations for all provider services.

**Request**

```json
{
  "hostname": "pve1-moji",
  "display_name": "Proxmox Node 1",
  "description": "Hyperviseur principal",
  "tags": "proxmox, moji, production"
}
```

| Field | Type | Required | Validation |
|-------|------|----------|------------|
| `hostname` | string | yes | Regex `^[a-zA-Z0-9][a-zA-Z0-9.\-]{0,252}$` |
| `display_name` | string | no | Max 1000 chars |
| `description` | string | no | Max 1000 chars |
| `tags` | string | no | CSV string |

**Response** `201 Created` — the created Host object.

### `GET /hosts/{id}`

Get a host with all related data.

**Response** `200 OK`

```json
{
  "host": { "id": 1, "hostname": "pve1-moji", "..." : "..." },
  "aliases": [
    { "id": 1, "host_id": 1, "alias": "10.0.0.1", "source": "librenms" }
  ],
  "checks": [
    {
      "host_id": 1,
      "service_id": 1,
      "present": true,
      "metadata": "{\"ip\":\"10.0.0.1\",\"device_url\":\"https://librenms.example.com/device/device=42/\"}",
      "checked_at": "2026-02-27T15:00:00Z"
    }
  ],
  "active_checks": [
    {
      "host_id": 1,
      "service_id": 2,
      "sentinel_id": 1,
      "success": true,
      "latency_ms": 45.5,
      "message": "OK",
      "checked_at": "2026-02-27T15:00:00Z"
    }
  ],
  "expectations": [
    { "host_id": 1, "service_id": 1, "expected": true }
  ]
}
```

### `PUT /hosts/{id}`

Update a host. Same body as `POST /hosts`.

**Response** `200 OK` — the updated Host object.

### `DELETE /hosts/{id}`

Delete a host and all associated data (aliases, expectations, checks).

**Response** `204 No Content`

---

## Aliases

### `GET /hosts/{id}/aliases`

**Response** `200 OK`

```json
[
  { "id": 1, "host_id": 1, "alias": "10.0.0.1", "source": "librenms" },
  { "id": 2, "host_id": 1, "alias": "pve1.local", "source": "dns" }
]
```

### `POST /hosts/{id}/aliases`

**Request**

```json
{
  "alias": "10.0.0.1",
  "source": "manual"
}
```

| Field | Type | Required |
|-------|------|----------|
| `alias` | string | yes |
| `source` | string | no |

**Response** `201 Created` — the created HostAlias object.

### `DELETE /hosts/{id}/aliases/{aid}`

**Response** `204 No Content`

---

## Expectations

### `GET /hosts/{id}/expectations`

**Response** `200 OK`

```json
[
  { "host_id": 1, "service_id": 1, "expected": true },
  { "host_id": 1, "service_id": 2, "expected": false }
]
```

### `PUT /hosts/{id}/expectations`

Bulk set expectations for a host.

**Request**

```json
[
  { "host_id": 1, "service_id": 1, "expected": true },
  { "host_id": 1, "service_id": 2, "expected": false }
]
```

**Response** `200 OK` — the updated expectations array.

---

## Service Groups

### `GET /groups`

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "name": "network",
    "display_name": "Network Services",
    "description": "Monitoring network connectivity",
    "icon": "network_icon",
    "sort_order": 1,
    "created_at": "2026-01-15T10:30:00Z"
  }
]
```

### `POST /groups`

**Request**

```json
{
  "name": "network",
  "display_name": "Network Services",
  "description": "Monitoring network connectivity",
  "icon": "network_icon",
  "sort_order": 1
}
```

**Response** `201 Created` — the created ServiceGroup object.

### `PUT /groups/{id}`

Same body as `POST /groups`.

**Response** `200 OK` — the updated ServiceGroup object.

### `DELETE /groups/{id}`

**Response** `204 No Content`

### `GET /groups/{id}/services`

**Response** `200 OK` — array of ServiceDefinition objects in this group.

---

## Service Definitions

### `GET /services`

| Query Param | Description |
|-------------|-------------|
| `category` | Filter by category: `passive`, `active`, `provider` |
| `group_id` | Filter by group ID |

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "name": "librenms-prod",
    "type": "librenms",
    "category": "provider",
    "group_id": 1,
    "display_name": "LibreNMS Production",
    "config": "{\"api_token\":\"***\",\"url\":\"https://librenms.example.com\"}",
    "enabled": true,
    "check_interval": 300,
    "created_at": "2026-01-15T10:30:00Z"
  }
]
```

> **Note**: Sensitive values in `config` (keys containing `token`, `password`, `secret`, `key`, `auth`) are masked with `***` in GET responses.

### `POST /services`

**Request**

```json
{
  "name": "ssh-manager",
  "type": "sshmanager",
  "category": "provider",
  "group_id": 1,
  "display_name": "SSH Manager",
  "config": "{\"url\":\"http://sshman.local:8080\",\"api_token\":\"secret\"}",
  "enabled": true,
  "check_interval": 300
}
```

| Field | Type | Required | Validation |
|-------|------|----------|------------|
| `name` | string | yes | Max 253 chars |
| `type` | string | yes | Registered provider type (`librenms`, `sshmanager`, `zerotier`, `prometheus`) |
| `category` | string | no | `passive`, `active`, or `provider` (default: `passive`) |
| `group_id` | int64 | no | Must reference existing group |
| `display_name` | string | no | |
| `config` | string | no | Valid JSON string |
| `enabled` | bool | no | Default: `false` |
| `check_interval` | int | no | Seconds, must be > 0 (default: 300) |

If `category` is `provider`, expectations are auto-created for all existing hosts.

**Response** `201 Created` — the created ServiceDefinition object (config masked).

### `PUT /services/{id}`

Same body as `POST /services`. If `config` is empty, the existing config is preserved.

**Response** `200 OK` — the updated ServiceDefinition object.

### `DELETE /services/{id}`

**Response** `204 No Content`

---

## Checks (Passive)

### `GET /checks/latest`

Latest passive check results for all host/service pairs.

**Response** `200 OK`

```json
[
  {
    "host_id": 1,
    "service_id": 1,
    "present": true,
    "metadata": "{\"ip\":\"10.0.0.1\",\"os\":\"linux\"}",
    "checked_at": "2026-02-27T15:00:00Z"
  }
]
```

### `GET /checks/gaps`

Current compliance gaps (host expected on service but not present).

**Response** `200 OK`

```json
[
  {
    "host_id": 1,
    "hostname": "pve1-moji",
    "service_id": 2,
    "service_name": "SSH Manager",
    "group_name": "network"
  }
]
```

### `POST /checks/trigger`

Trigger an immediate provider check cycle.

| Query Param | Description |
|-------------|-------------|
| `service_id` | (optional) Run only this service. If omitted, runs all. |

**Response** `200 OK`

```json
{ "status": "ok" }
```

---

## Checks (Active)

### `GET /active/latest`

Latest active check results from sentinels.

**Response** `200 OK`

```json
[
  {
    "host_id": 1,
    "service_id": 2,
    "sentinel_id": 1,
    "success": true,
    "latency_ms": 45.5,
    "message": "OK",
    "checked_at": "2026-02-27T15:00:00Z"
  }
]
```

### `GET /active/failing`

Currently failing active checks only.

**Response** `200 OK` — same format as `/active/latest`.

---

## Sentinels

### `GET /sentinels`

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "name": "sentinel-eu-west",
    "display_name": "EU West Sentinel",
    "location": "eu-west-1",
    "last_seen": "2026-02-27T15:00:00Z",
    "enabled": true,
    "created_at": "2026-01-15T10:30:00Z"
  }
]
```

> **Note**: `auth_token` is never returned in list responses.

### `POST /sentinels`

**Request**

```json
{
  "name": "sentinel-eu-west",
  "display_name": "EU West Sentinel",
  "location": "eu-west-1",
  "ip": "203.0.113.10",
  "ssh_user": "root",
  "arch": "amd64"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `name` | string | yes | Unique identifier |
| `display_name` | string | no | Human-friendly name |
| `location` | string | no | Geographic or logical location |
| `ip` | string | no | IP address for SSH deployment and push-registration |
| `ssh_user` | string | no | SSH user for deployment (default: `root`) |
| `arch` | string | no | CPU architecture: `amd64` or `arm64` (default: `amd64`) |

A dedicated API token (`sentinel:<name>`) is automatically created. The token is also encrypted and stored for automated deployment.

**Response** `201 Created` — includes `token` (only visible on creation):

```json
{
  "id": 1,
  "name": "sentinel-eu-west",
  "token": "vigil_abc123...",
  "push_result": ""
}
```

If `ip` is provided, Vigil attempts push-registration to `http://<ip>:8080/setup`. The `push_result` field contains the outcome.

### `PUT /sentinels/{id}`

**Response** `200 OK` — updated Sentinel.

### `DELETE /sentinels/{id}`

**Response** `204 No Content`

### `GET /sentinels/{id}/exclusions`

List check IDs excluded from this sentinel.

**Response** `200 OK`

```json
[42, 57]
```

### `POST /sentinels/{id}/exclusions`

Exclude a check from this sentinel.

**Request**

```json
{ "check_id": 42 }
```

**Response** `201 Created`

### `DELETE /sentinels/{id}/exclusions/{check_id}`

Remove an exclusion.

**Response** `204 No Content`

### `POST /sentinels/deploy`

Deploy all enabled sentinels that have an IP and deploy token configured. Triggers a GitLab CI pipeline.

**Response** `200 OK`

```json
{
  "pipeline_id": 42,
  "pipeline_url": "https://gitlab.example.com/group/vigil/-/pipelines/42",
  "sentinels": 3
}
```

**Errors**: `400` if no trigger token or GitLab not configured. `404` if no deployable sentinels found.

### `POST /sentinels/{id}/deploy`

Deploy a single sentinel. Same response format as above.

---

## Settings

System-level settings stored in the database (encrypted).

### `GET /settings/{key}`

Check if a setting is configured (never returns the actual value).

**Response** `200 OK`

```json
{
  "key": "gitlab_trigger_token",
  "configured": true
}
```

### `PUT /settings/{key}`

Set a system setting. The value is encrypted at rest using the `encryption_key`.

**Request**

```json
{
  "value": "glptt-xxxxx"
}
```

**Response** `200 OK`

```json
{ "status": "ok" }
```

Currently supported keys:

| Key | Description |
|-----|-------------|
| `gitlab_trigger_token` | GitLab CI/CD trigger token for automated sentinel deployment |

---

### Sentinel Internal API

These endpoints are used by the sentinel binary itself.

#### `GET /sentinel/config?name={name}`

Returns the sentinel's details and the list of active checks it should execute. Authenticated via API token (Bearer).

**Response** `200 OK`

```json
{
  "sentinel": { "id": 1, "name": "sentinel-eu-west", "..." : "..." },
  "checks": [
    {
      "id": 1,
      "host_id": 1,
      "plugin_type": "http",
      "target": "https://example.com/health",
      "config": {"method": "GET"},
      "conditions": "Status == 200",
      "check_interval": 300,
      "timeout": 10
    }
  ]
}
```

#### `POST /sentinel/results`

Push check results from a sentinel.

**Request**

```json
{
  "sentinel_name": "sentinel-eu-west",
  "results": [
    {
      "check_id": 1,
      "status": "up",
      "latency_ms": 145,
      "message": "HTTP 200 OK",
      "details": {"Status": 200, "ResponseTime": 145},
      "conditions_met": true
    }
  ]
}
```

**Response** `200 OK`

```json
{ "inserted": 3, "total": 3 }
```

---

## Active Checks (Plugin)

Plugin-based active checks run HTTP, TCP, Ping, DNS, or TLS checks against a target on a schedule.

### `GET /active-checks`

List all active checks.

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "host_id": 1,
    "service_id": 2,
    "plugin_type": "http",
    "target": "https://example.com/health",
    "config": {"method": "GET", "headers": {}, "follow_redirects": true, "insecure_skip_verify": false},
    "conditions": "Status == 200 && ResponseTime < 500",
    "check_interval": 300,
    "timeout": 10,
    "enabled": true,
    "next_run_at": "2026-03-01T12:05:00Z",
    "created_at": "2026-02-28T10:00:00Z",
    "updated_at": "2026-02-28T10:00:00Z"
  }
]
```

### `POST /active-checks`

Create an active check.

**Request**

```json
{
  "host_id": 1,
  "service_id": 2,
  "plugin_type": "http",
  "target": "https://example.com/health",
  "config": {"method": "GET"},
  "conditions": "Status == 200",
  "check_interval": 300,
  "timeout": 10,
  "enabled": true
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `host_id` | int64 | yes | Host to associate the check with |
| `service_id` | int64 | yes | Service to associate the check with |
| `plugin_type` | string | yes | Plugin type: `http`, `tcp`, `ping`, `dns`, `tls` |
| `target` | string | yes | Target address (URL, host:port, hostname, etc.) |
| `config` | object | no | Plugin-specific configuration (JSON). Defaults to plugin defaults. |
| `conditions` | string | no | Expression evaluated against check results. See [Conditions](../active-checks/conditions.md). |
| `check_interval` | int | no | Seconds between runs (default: 300) |
| `timeout` | int | no | Seconds before check times out (default: 10) |
| `enabled` | bool | no | Whether the check is active |

**Response** `201 Created` — the created ActiveCheck object.

**Errors**: `409 Conflict` if an active check already exists for this host/service/plugin combination.

### `GET /active-checks/plugins`

List available plugin types with their default configurations.

**Response** `200 OK`

```json
[
  {
    "type": "dns",
    "default_config": {"record_type": "A", "resolver": "", "expected_value": ""}
  },
  {
    "type": "http",
    "default_config": {"method": "GET", "headers": {}, "body": "", "follow_redirects": true, "insecure_skip_verify": false}
  },
  {
    "type": "ping",
    "default_config": {"count": 4, "interval_ms": 500, "privileged": false}
  },
  {
    "type": "tcp",
    "default_config": {"banner_check": "", "send_data": ""}
  },
  {
    "type": "tls",
    "default_config": {"warning_days": 30, "critical_days": 7, "check_chain": true, "expected_issuer": ""}
  }
]
```

### `GET /active-checks/{id}`

Get a single active check by ID.

**Response** `200 OK` — ActiveCheck object.

### `PUT /active-checks/{id}`

Update an active check. Same body as `POST /active-checks`.

**Response** `200 OK` — the updated ActiveCheck object.

### `DELETE /active-checks/{id}`

Delete an active check and all its results.

**Response** `204 No Content`

### `GET /active-checks/{id}/results`

List check results (most recent first).

| Query Param | Description |
|-------------|-------------|
| `limit` | Max results to return (default: 50, max: 1000) |

**Response** `200 OK`

```json
[
  {
    "id": 42,
    "check_id": 1,
    "timestamp": "2026-03-01T12:00:00Z",
    "status": "up",
    "latency_ms": 123,
    "message": "HTTP 200 OK",
    "details": {"Status": 200, "ResponseTime": 123, "Body": "..."},
    "conditions_met": true
  }
]
```

### `POST /active-checks/{id}/trigger`

Trigger an active check to run immediately (bypasses scheduler).

**Response** `200 OK`

```json
{ "status": "triggered" }
```

### `GET /hosts/{id}/active-checks`

List all active checks associated with a specific host.

**Response** `200 OK` — array of ActiveCheck objects.

---

## Discovered Hosts

Hosts found by providers that don't match any known host or alias.

### `GET /discovered`

Returns undismissed discovered hosts.

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "identifier": "unknown-host-01",
    "service_id": 2,
    "metadata": "{\"ip\":\"10.0.1.50\"}",
    "first_seen": "2026-02-27T15:00:00Z",
    "dismissed": false
  }
]
```

### `POST /discovered/{id}/adopt`

Create a host from a discovered entry. Auto-expects all provider services.

**Response** `201 Created` — the created Host object.

### `POST /discovered/{id}/dismiss`

Mark a discovered host as dismissed (won't appear in list).

**Response** `200 OK`

```json
{ "status": "dismissed" }
```

---

## Dashboard

### `GET /dashboard/summary`

**Response** `200 OK`

```json
{
  "total_hosts": 50,
  "total_services": 15,
  "total_groups": 4,
  "total_gaps": 2,
  "total_sentinels": 3,
  "total_discovered": 1,
  "total_expectations": 750,
  "failing_active_checks": 0,
  "groups": [
    {
      "id": 1,
      "name": "network",
      "display_name": "Network Services",
      "icon": "network_icon",
      "host_count": 20,
      "gap_count": 1,
      "service_count": 5
    }
  ]
}
```

---

## Audit Log

### `GET /audit`

| Query Param | Description |
|-------------|-------------|
| `username` | Filter by user |
| `action` | Filter by action (e.g. `create_host`, `delete_service`) |
| `since` | ISO datetime, entries after this date |
| `until` | ISO datetime, entries before this date |

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "username": "admin",
    "action": "create_host",
    "target": "pve1-moji",
    "details": "id=1",
    "created_at": "2026-02-27T15:00:00Z"
  }
]
```

---

## API Tokens

### `GET /tokens`

List your API tokens (token hashes are never returned).

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "name": "ci-pipeline",
    "username": "admin",
    "last_used_at": "2026-03-01T12:00:00Z",
    "expires_at": "2027-01-01T00:00:00Z",
    "created_at": "2026-02-15T10:00:00Z"
  }
]
```

### `POST /tokens`

Create a new API token.

**Request**

```json
{
  "name": "ci-pipeline",
  "expires_at": "2027-01-01T00:00:00Z"
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `name` | string | yes | Descriptive name |
| `expires_at` | string | no | RFC3339 expiration date (must be in the future) |

**Response** `201 Created` — includes the plaintext `token` (only shown once):

```json
{
  "id": 1,
  "name": "ci-pipeline",
  "token": "vigil_a1b2c3d4e5f6..."
}
```

### `DELETE /tokens/{id}`

Revoke a token. Takes effect immediately.

**Response** `204 No Content`

---

## Notification Channels

Channels are scoped to the authenticated user.

### `GET /channels`

List your notification channels. URLs are always masked with `***`.

**Response** `200 OK`

```json
[
  {
    "id": 1,
    "name": "Ops Telegram",
    "type": "telegram",
    "url": "***",
    "enabled": true,
    "username": "admin",
    "created_at": "2026-03-01T10:00:00Z"
  }
]
```

### `POST /channels`

Create a notification channel.

**Request**

```json
{
  "name": "Ops Telegram",
  "type": "telegram",
  "url": "telegram://bot123:token@telegram?chats=-100123",
  "enabled": true
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `name` | string | yes | Unique name for the channel |
| `type` | string | no | Channel type (default: `generic`) |
| `url` | string | yes | Shoutrrr URL |
| `enabled` | bool | no | Default: `true` |

The URL is encrypted at rest if `encryption_key` is configured.

**Response** `201 Created` — channel with URL masked.

**Errors**: `409 Conflict` if a channel with the same name already exists.

### `PUT /channels/{id}`

Update a channel. Send `url: "***"` to keep the existing URL unchanged.

**Response** `200 OK` — updated channel with URL masked.

### `DELETE /channels/{id}`

**Response** `204 No Content`

### `POST /channels/{id}/test`

Send a test notification through this channel.

**Response** `200 OK`

```json
{ "status": "sent" }
```

**Errors**: `502 Bad Gateway` if the notification delivery fails (with error details).

---

## Host Channels

Assign notification channels to a host. All active checks on that host inherit its channels.

### `GET /hosts/{id}/channels`

List channel IDs assigned to this host.

**Response** `200 OK`

```json
[1, 3]
```

### `PUT /hosts/{id}/channels`

Set the channels for a host (replaces existing assignments).

**Request**

```json
{ "channel_ids": [1, 3] }
```

**Response** `200 OK`

```json
{ "status": "ok" }
```

---

## Error Responses

| Status | Meaning |
|--------|---------|
| `400` | Invalid request body or parameters |
| `404` | Resource not found |
| `409` | Conflict (e.g. duplicate hostname) |
| `500` | Internal server error |
| `503` | Checker not available |

```json
{ "error": "description of the error" }
```
