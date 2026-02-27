# Phase 2 — Providers (checks passifs) — Rapport

## Résumé

Branche `feat/phase2-providers` — **47 tests, 0 failures, build OK**.

Le système de providers interroge des sources externes (LibreNMS, ZeroTier, Prometheus) pour vérifier la présence des hosts, corrèle les résultats avec la base, et expose les métriques per-host/service dans Prometheus.

---

## Composants livrés

| Composant | Fichiers | Tests |
|-----------|----------|-------|
| Interface Provider + registre | `internal/providers/provider.go` | — |
| Provider LibreNMS | `internal/providers/librenms.go` | 4 tests (validate, collect, device_group, error) |
| Provider ZeroTier | `internal/providers/zerotier.go` | 3 tests (validate, collect, error) |
| Provider Prometheus | `internal/providers/prometheus.go` | 4 tests (validate, collect, error, stripPort) |
| Corrélation | `internal/checker/correlate.go` | 4 tests (hostname, alias, not found, mixed) |
| Scheduler | `internal/checker/checker.go` | 2 tests (RunAll, RunService) |
| Fonctions DB (5 nouvelles) | `internal/db/queries.go` | 5 tests |
| Métriques per-host/service | `internal/metrics/metrics.go` | — (intégré dans Refresh) |
| API trigger | `internal/api/handlers_checks.go` | — (intégré dans tests checker) |
| Wiring | `cmd/vigil/main.go`, `internal/api/router.go` | — |

---

## Flux de données

```
Provider (LibreNMS/ZeroTier/Prometheus)
    │  Collect() → []HostResult
    ▼
Correlate(db, serviceID, results)
    ├── FindHostByIdentifier (hostname exact → alias JOIN → nil)
    │       ├── match → UpsertCheckLatest(present=true/false)
    │       └── no match → UpsertDiscoveredHost
    ▼
MarkHostsAbsentForService (hosts non retournés → present=false)
    ▼
Metrics.Refresh()
    ├── vigil_host_service_present{hostname, service, group} = 0|1
    └── vigil_host_service_gap{hostname, service, group} = 1
```

---

## Nouvelles fonctions DB

| Fonction | Rôle |
|----------|------|
| `UpsertCheckLatest` | INSERT ON CONFLICT UPDATE sur check_latest |
| `UpsertDiscoveredHost` | INSERT ON CONFLICT UPDATE sur discovered_hosts |
| `FindHostByIdentifier` | hostname exact → alias JOIN → nil |
| `ListEnabledProviderServices` | WHERE category='provider' AND enabled=true |
| `MarkHostsAbsentForService` | UPDATE present=false pour hosts non trouvés |

---

## Nouvel endpoint API

```
POST /api/v1/checks/trigger           → run tous les providers
POST /api/v1/checks/trigger?service_id=3  → run un provider spécifique
```

Retourne `{"status":"ok"}`, crée une entrée audit_log, rafraîchit les métriques.

---

## Scheduler

- Tick toutes les 30s
- Vérifie le `check_interval` de chaque service (défaut 300s)
- Crée une entrée audit_log `check_run` avec matched/discovered/absent/duration
- Expose `vigil_check_duration_seconds` et `vigil_check_last_run_timestamp` par service

---

## Déféré (Phase ultérieure)

Les providers **Grafana** et **Bastion** sont documentés dans `docs/TODO-providers.md` avec les questions ouvertes à résoudre avant implémentation.
