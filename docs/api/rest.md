# REST API Reference

All endpoints are under `/api/v1/`. Responses are JSON. Errors return `{"error": "..."}`.

## Hosts

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/hosts` | List hosts (query: `?search=`, `?tag=`, `?group=`) |
| `POST` | `/hosts` | Create a host |
| `GET` | `/hosts/:id` | Get host with aliases, expectations, checks |
| `PUT` | `/hosts/:id` | Update a host |
| `DELETE` | `/hosts/:id` | Delete a host (cascades) |

### Aliases

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/hosts/:id/aliases` | List aliases for a host |
| `POST` | `/hosts/:id/aliases` | Add an alias |
| `DELETE` | `/hosts/:id/aliases/:aid` | Delete an alias |

### Expectations

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/hosts/:id/expectations` | Get expectations for a host |
| `PUT` | `/hosts/:id/expectations` | Bulk set expectations |

## Service Groups

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/groups` | List all groups |
| `POST` | `/groups` | Create a group |
| `PUT` | `/groups/:id` | Update a group |
| `DELETE` | `/groups/:id` | Delete a group |
| `GET` | `/groups/:id/services` | List services in a group |

## Service Definitions

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/services` | List services (query: `?category=`, `?group_id=`) |
| `POST` | `/services` | Create a service |
| `PUT` | `/services/:id` | Update a service |
| `DELETE` | `/services/:id` | Delete a service |

## Checks

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/checks/latest` | Latest passive check results |
| `GET` | `/checks/gaps` | Current compliance gaps |
| `POST` | `/checks/trigger` | Trigger provider checks (query: `?service_id=`) |
| `GET` | `/active/latest` | Latest active check results |
| `GET` | `/active/failing` | Currently failing active checks |

## Sentinels

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/sentinels` | List sentinels |
| `POST` | `/sentinels` | Create sentinel (returns `auth_token`) |
| `PUT` | `/sentinels/:id` | Update a sentinel |
| `DELETE` | `/sentinels/:id` | Delete a sentinel |

## Discovered Hosts

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/discovered` | List undismissed discovered hosts |
| `POST` | `/discovered/:id/adopt` | Adopt a discovered host |
| `POST` | `/discovered/:id/dismiss` | Dismiss a discovered host |

## Dashboard

| Method | Endpoint | Description |
|--------|----------|-------------|
| `GET` | `/dashboard/summary` | Aggregate stats (hosts, services, gaps, sentinels) |
| `GET` | `/audit` | Audit log entries (query: `?action=`, `?target=`) |
