# REST API Reference

All endpoints are under `/api/v1/`. Responses are JSON (`Content-Type: application/json`).
Errors return `{"error": "message"}` with the appropriate HTTP status code.

## Authentication

Vigil uses a configurable HTTP header for user identification (set via `auth.header_username`).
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
  "enabled": true
}
```

**Response** `201 Created` — includes `auth_token` (only visible on creation):

```json
{
  "id": 1,
  "name": "sentinel-eu-west",
  "auth_token": "generated-token-here",
  "..."
}
```

### `PUT /sentinels/{id}`

**Response** `200 OK` — updated Sentinel (without `auth_token`).

### `DELETE /sentinels/{id}`

**Response** `204 No Content`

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
