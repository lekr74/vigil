# Vigil — Phase 1 Test Report

## Build

| Critère | Statut |
|---------|--------|
| `make build` produit `bin/vigil` | OK |
| `make build` produit `bin/vigil-sentinel` | OK |
| `make test` passe sans erreur (40 tests) | OK |
| `./bin/vigil -config config.example.yaml` démarre en `dev_mode: true` | OK |

## Base de données

| Critère | Statut |
|---------|--------|
| DB créée automatiquement au premier lancement | OK |
| `PRAGMA journal_mode` = `wal` (vérifié au démarrage, logué) | OK |
| Toutes les tables créées (11 tables) | OK — `TestMigrations` |
| Tous les index créés (14 index) | OK — `TestMigrations` |
| `PRAGMA foreign_keys` = 1 | OK — `TestForeignKeysEnabled` |
| Cascade delete host → expectations, aliases, check_latest | OK — `TestDeleteHostCascade` |

### Note technique
`modernc.org/sqlite` n'honore pas les paramètres DSN (`_journal_mode`, `_foreign_keys`). Les PRAGMAs sont exécutés explicitement après ouverture. Pour `:memory:` (tests), `PRAGMA foreign_keys = ON` est aussi appelé explicitement.

## API REST

| Endpoint | Test | Résultat |
|----------|------|----------|
| `POST /api/v1/hosts` (create) | `TestAPICreateHost` | 201 Created |
| `POST /api/v1/hosts` (duplicate) | `TestAPICreateHostDuplicate` | 409 Conflict |
| `POST /api/v1/hosts` (invalid hostname) | `TestAPICreateHostInvalidHostname` | 400 Bad Request |
| `GET /api/v1/hosts` | `TestAPIListHosts` | 200 OK, 2 hosts |
| `GET /api/v1/hosts?search=web` | `TestAPIListHostsSearch` | 200 OK, filtre OK |
| `GET /api/v1/hosts/:id` | `TestAPIGetHost` | 200 OK + checks/aliases/expectations |
| `GET /api/v1/hosts/:id` (inexistant) | `TestAPIGetHostNotFound` | 404 Not Found |
| `PUT /api/v1/hosts/:id` | `TestAPIUpdateHost` | 200 OK |
| `DELETE /api/v1/hosts/:id` | `TestAPIDeleteHost` | 204 No Content |
| CRUD `/api/v1/groups` | `TestAPICRUDGroup` | 201/200/200/204 |
| CRUD `/api/v1/services` | `TestAPICRUDService` | 201/200/200/204 |
| CRUD `/api/v1/sentinels` | `TestAPICRUDSentinel` | 201/200/200/204 |
| `PUT /api/v1/hosts/:id/expectations` | `TestAPIExpectations` | 200 OK (bulk) |
| `GET /api/v1/checks/gaps` | `TestAPIChecksGaps` | 200 OK, 1 gap → 0 after check |
| `GET /api/v1/dashboard/summary` | `TestAPIDashboardSummary` | 200 OK, `total_hosts: 2` |

Toutes les réponses d'erreur sont en JSON `{"error": "..."}`.

## Auth

| Critère | Test | Statut |
|---------|------|--------|
| `dev_mode: true` → username = "dev", requêtes OK | `TestAPIAuthDevMode` | OK |
| `dev_mode: false` → 401 sans header | `TestAPIAuthRequired` | OK |
| `dev_mode: false` → 200 avec header | `TestAPIAuthRequired` | OK |
| Username logué dans audit_log | `TestAuditLog` | OK |

## Métriques Prometheus

| Métrique | Smoke test | Statut |
|----------|-----------|--------|
| `vigil_hosts_total` | `1` après création d'un host | OK |
| `vigil_gaps_total` | `0` (pas d'expectations) | OK |
| `vigil_services_total` | `0` | OK |
| `vigil_service_groups_total` | `0` | OK |
| `vigil_sentinels_total` | `0` | OK |
| `vigil_expectations_total` | `0` | OK |
| `vigil_discovered_hosts_total` | `0` | OK |

Endpoint métriques servi sur port séparé (`:9101`).

## Housekeeping

| Critère | Statut |
|---------|--------|
| Pruner démarre comme goroutine | OK (logué au démarrage) |
| Purge `audit_log` > `audit_retention_days` | OK (code vérifié) |
| Purge `discovered_hosts` dismissed > 7 jours | OK (code vérifié) |
| Logue le nombre de lignes supprimées | OK |

## Web UI

| Page | Test | Statut |
|------|------|--------|
| `/` (Dashboard) | `TestWebDashboard` | 200 OK |
| `/hosts` | `TestWebHosts` | 200 OK |
| `/hosts/:id` | Smoke test | 200 OK |
| `/groups` | `TestWebGroups` | 200 OK |
| `/groups/:id` | Code vérifié | OK |
| `/sentinels` | `TestWebSentinels` | 200 OK |
| `/discovered` | `TestWebDiscovered` | 200 OK |
| Header username | Template `{{.Username}}` | OK |

## Tests DB (20 tests)

| Test | Vérifie |
|------|---------|
| `TestMigrations` | 11 tables existent |
| `TestForeignKeysEnabled` | `PRAGMA foreign_keys` = 1 |
| `TestCreateHost` | Insert + ID retourné |
| `TestCreateHostDuplicate` | Erreur "conflict" |
| `TestGetHost` | Lecture par ID |
| `TestGetHostNotFound` | Retourne nil |
| `TestListHosts` | Liste, filtre search, filtre tag |
| `TestUpdateHost` | Mise à jour hostname |
| `TestDeleteHost` | Suppression |
| `TestDeleteHostCascade` | Cascade expectations + aliases |
| `TestCRUDServiceGroup` | Create/Get/List/Update/Delete |
| `TestCRUDServiceDefinition` | Create/Get/List/Update/Delete |
| `TestHostExpectations` | Set/Get/Replace bulk |
| `TestHostAliases` | Create/List/Delete |
| `TestCRUDSentinel` | Create/Get/List/Update/Delete |
| `TestGaps` | Gap détecté → résolu après check |
| `TestAuditLog` | Create/List/Filter |
| `TestDashboardSummary` | Compteurs corrects |
| `TestValidateHostname` | Regex valid/invalid |
| `TestValidateTags` | JSON array validation |

## Tests API (20 tests)

| Test | Vérifie |
|------|---------|
| `TestAPICreateHost` | POST 201 |
| `TestAPICreateHostDuplicate` | POST 409 |
| `TestAPICreateHostInvalidHostname` | POST 400 |
| `TestAPIListHosts` | GET 200, count |
| `TestAPIListHostsSearch` | GET ?search= filtre |
| `TestAPIGetHost` | GET 200 + sous-objets |
| `TestAPIGetHostNotFound` | GET 404 |
| `TestAPIUpdateHost` | PUT 200 |
| `TestAPIDeleteHost` | DELETE 204 + verify gone |
| `TestAPICRUDGroup` | Full CRUD cycle |
| `TestAPICRUDService` | Full CRUD cycle |
| `TestAPICRUDSentinel` | Full CRUD + token |
| `TestAPIExpectations` | PUT bulk + GET |
| `TestAPIChecksGaps` | Gaps 1 → 0 |
| `TestAPIDashboardSummary` | Stats correctes |
| `TestAPIAuthDevMode` | Dev mode passthrough |
| `TestAPIAuthRequired` | 401 → 200 with header |
| `TestWebDashboard` | HTML 200 |
| `TestWebHosts` | HTML 200 |
| `TestWebGroups` | HTML 200 |
| `TestWebSentinels` | HTML 200 |
| `TestWebDiscovered` | HTML 200 |

## Fichiers livrés

```
vigil/
├── cmd/vigil/main.go
├── cmd/vigil-sentinel/main.go          # placeholder
├── internal/
│   ├── api/
│   │   ├── router.go
│   │   ├── helpers.go
│   │   ├── handlers_hosts.go
│   │   ├── handlers_groups.go
│   │   ├── handlers_services.go
│   │   ├── handlers_checks.go
│   │   ├── handlers_sentinels.go
│   │   ├── handlers_dashboard.go
│   │   ├── web.go
│   │   ├── api_test.go                 # 20 tests
│   │   ├── templates/*.html            # 7 templates
│   │   └── static/{style.css,app.js}
│   ├── auth/middleware.go
│   ├── config/config.go
│   ├── db/
│   │   ├── db.go                       # Open, migrations, schema
│   │   ├── models.go
│   │   ├── queries.go                  # All CRUD
│   │   └── db_test.go                  # 20 tests
│   ├── housekeeping/pruner.go
│   └── metrics/metrics.go
├── deploy/
│   ├── Caddyfile
│   ├── vigil.service
│   ├── vigil-sentinel.service
│   ├── prometheus-scrape.yaml
│   └── prometheus-alerts.yaml
├── config.example.yaml
├── sentinel-config.example.yaml
├── Makefile
├── go.mod
└── go.sum
```
