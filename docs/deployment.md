# Déploiement CI/CD

Vigil se déploie automatiquement sur la VM cible à chaque merge sur `main`, via le pipeline GitLab CI et un playbook Ansible.

## Pipeline

```
push/MR (toute branche)          merge sur main                   Trigger depuis Vigil UI
       │                                │                                │
   ┌───▼───┐   ┌───────┐        ┌──────▼──────┐   ┌───────┐    ┌───────▼────────┐
   │ test  │──▶│ build │        │   deploy    │   │ pages │    │ build-sentinels│
   │ go    │   │ go    │        │  ansible    │   │ mkdocs│    │ amd64 + arm64  │
   └───────┘   └───┬───┘        └─────────────┘   └───────┘    └───────┬────────┘
                   │                    ▲                               │
                   │  artifacts: bin/   │                       ┌───────▼────────┐
                   └────────────────────┘                       │deploy-sentinels│
                                                                │  ansible       │
                                                                └────────────────┘
```

- **test** — `go test ./...` (toutes les branches)
- **build** — compile les binaires `vigil` et `vigil-migrate` (toutes les branches)
- **deploy** — provisionne la VM et déploie le binaire via Ansible (main uniquement)
- **pages** — publie la documentation mkdocs (main uniquement)
- **build-sentinels** — compile `vigil-sentinel` pour amd64 et arm64 (main ou trigger)
- **deploy-sentinels** — déploie les sentinelles via Ansible (trigger depuis Vigil ou manuel)

## Variables CI/CD à configurer

Dans **Settings → CI/CD → Variables** du projet GitLab :

| Variable | Type | Protected | Masked | Valeur |
|----------|------|-----------|--------|--------|
| `SSH_PRIVATE_KEY` | Variable | oui | oui | Contenu de la clé privée ed25519 |
| `DEPLOY_HOST` | Variable | oui | oui | IP privée de la VM (ex: `10.0.0.5`) |
| `DEPLOY_USER` | Variable | oui | non | Utilisateur SSH (ex: `root`) |

## Ce que fait le playbook Ansible

Le fichier `deploy/playbook.yml` gère tout le provisionnement de façon idempotente :

1. Crée l'utilisateur système `vigil` (si absent)
2. Crée les répertoires `/var/lib/vigil` et `/etc/vigil`
3. Copie `config.example.yaml` → `/etc/vigil/config.yaml` (uniquement si le fichier n'existe pas — ne jamais écraser la config prod)
4. Copie le binaire `vigil` → `/usr/local/bin/vigil`
5. Copie le binaire `vigil-migrate` → `/usr/local/bin/vigil-migrate`
6. Copie `vigil.service` → `/etc/systemd/system/`
7. Active et redémarre le service (uniquement si le binaire ou le service file a changé)

## Préparation de la VM cible

### 1. Générer et autoriser la clé SSH

Sur votre machine locale :

```bash
ssh-keygen -t ed25519 -C "gitlab-ci-deploy" -f vigil-deploy-key -N ""
```

Sur la VM :

```bash
sudo mkdir -p ~/.ssh  # ou /home/<user>/.ssh
cat vigil-deploy-key.pub >> ~/.ssh/authorized_keys
chmod 700 ~/.ssh
chmod 600 ~/.ssh/authorized_keys
```

Copiez le contenu de `vigil-deploy-key` (clé privée) dans la variable `SSH_PRIVATE_KEY` de GitLab.

### 2. Éditer la config de production

Après le premier déploiement, Ansible copie `config.example.yaml` comme base. Éditez-la :

```bash
sudo vi /etc/vigil/config.yaml
# Modifier les valeurs : listen, database path, auth headers, etc.
sudo systemctl restart vigil
```

Les déploiements suivants ne toucheront plus à ce fichier.

## Cutover SQLite -> PostgreSQL + InfluxDB

Le binaire `vigil-migrate` est déployé avec l’application et permet de migrer
la base SQLite historique vers PostgreSQL + InfluxDB.

### Ordre recommandé

1. Sauvegarder la VM
2. Vérifier que PostgreSQL et InfluxDB sont prêts
3. Préparer une config cible PostgreSQL + InfluxDB
4. Arrêter `vigil`
5. Lancer `vigil-migrate`
6. Démarrer `vigil` avec la nouvelle config
7. Vérifier l’UI, l’API et les métriques

### Exemple de config cible

```yaml
database:
  driver: "postgres"
  postgres:
    host: "127.0.0.1"
    port: 5432
    database: "vigil"
    username: "vigil"
    password: "..."
    sslmode: "disable"

timeseries:
  driver: "influxdb"
  influxdb:
    url: "http://127.0.0.1:8086"
    token: "..."
    org: "support123"
    bucket: "vigil"
```

### Procédure

```bash
sudo systemctl stop vigil
sudo /usr/local/bin/vigil-migrate \
  -config /etc/vigil/config.yaml \
  -source-sqlite /var/lib/vigil/vigil.db
sudo systemctl start vigil
```

### Rerun propre

Si une migration doit être rejouée sur des cibles déjà remplies :

```bash
sudo systemctl stop vigil
sudo /usr/local/bin/vigil-migrate \
  -config /etc/vigil/config.yaml \
  -source-sqlite /var/lib/vigil/vigil.db \
  -truncate-target
sudo systemctl start vigil
```

### Important

- `vigil-migrate` lit la SQLite source en lecture seule
- la migration n’est pas atomique entre PostgreSQL et InfluxDB
- en cas d’échec partiel, relancer depuis des cibles vides ou avec `-truncate-target`
- l’historique des active checks part dans InfluxDB
- `host_metrics` reste en PostgreSQL dans la version actuelle

### Fallback PostgreSQL-Only

Si l’instance InfluxDB cible timeoute pendant le cutover, la procédure de
repli recommandée est :

1. repasser `timeseries.driver` à `sqlite`
2. rejouer `vigil-migrate` vers PostgreSQL
3. redémarrer `vigil` en mode PostgreSQL-only
4. traiter InfluxDB séparément, hors fenêtre de coupure

Ce mode garde `database.driver=postgres` et stocke `active_check_results`
dans PostgreSQL.

### Réparation InfluxDB Si Le Moteur TSM Boucle

Lors du cutover réel du `2026-04-07`, InfluxDB répondait sur `/health` mais
time-outait sur les writes et les queries. La cause racine était un bucket
corrompu (`vigil`) qui relançait une compaction TSM invalide en boucle :

- logs typiques :
  - `Error compacting TSM files`
  - `compaction aborted: bad plan`
- chemin typique :
  - `/var/lib/influxdb/engine/data/<bucket-id>/autogen/<shard-id>/...`

Procédure de réparation utilisée :

```bash
sudo systemctl stop influxdb
sudo mkdir -p /root/influxdb-quarantine-<date>/data /root/influxdb-quarantine-<date>/wal
sudo mv /var/lib/influxdb/engine/data/<bucket-id> /root/influxdb-quarantine-<date>/data/
sudo mv /var/lib/influxdb/engine/wal/<bucket-id> /root/influxdb-quarantine-<date>/wal/
sudo systemctl start influxdb
```

Ensuite :

1. supprimer les métadonnées des buckets cassés et des tentatives ratées
2. créer un bucket neuf
3. rejouer le backfill vers ce bucket
4. basculer `vigil` sur ce bucket neuf

Important :

- cette réparation ne garantit pas à elle seule que la production peut rester
  sur `timeseries.driver=influxdb`
- lors du cutover réel du `2026-04-07`, la réparation a supprimé les timeouts
  moteur, mais le runtime Vigil a ensuite révélé des requêtes InfluxDB trop
  coûteuses pour la charge réelle dashboard + metrics
- la correction finale a consisté à introduire un measurement
  `active_check_latest` dédié aux lectures chaudes et à conserver
  `active_check_results` pour l'historique complet
- lors d'un changement de schéma du measurement `active_check_latest`,
  supprimer ce measurement avant de réactiver la prod :

```bash
curl -X POST \
  "http://127.0.0.1:8086/api/v2/delete?org=<org>&bucket=<bucket>" \
  -H "Authorization: Token <token>" \
  -H "Content-Type: application/json" \
  --data '{"start":"1970-01-01T00:00:00Z","stop":"2100-01-01T00:00:00Z","predicate":"_measurement=\"active_check_latest\""}'
```

- l'état final de production après validation est :
  - `database.driver=postgres`
  - `timeseries.driver=influxdb`

## Premier déploiement

Après avoir configuré les variables CI/CD :

1. Mergez votre branche dans `main`
2. Le pipeline lance test → build → deploy (Ansible)
3. Vérifiez sur la VM :

```bash
systemctl status vigil
journalctl -u vigil -f
```

---

## Déploiement des sentinelles

Les sentinelles sont des agents distribués qui exécutent les active checks depuis des emplacements distants. Leur déploiement peut être entièrement automatisé depuis l'UI de Vigil.

### Flux automatisé (recommandé)

1. Configurez `gitlab.url` et `gitlab.project_id` dans `config.yaml`
2. Dans **Settings > Integrations**, configurez le **GitLab Trigger Token**
3. Dans **Sentinels > + Add**, créez la sentinelle avec son IP, user SSH et architecture
4. Cliquez **Deploy** — Vigil déclenche le pipeline GitLab

Le pipeline :

1. Compile `vigil-sentinel` pour amd64 et arm64
2. Génère un inventaire Ansible dynamique depuis les données JSON
3. Déploie via SSH : binaire, config, service systemd

!!! info "Prérequis"
    La machine cible doit être accessible en SSH via la même clé que `SSH_PRIVATE_KEY`. Connectez-la à votre réseau (ex: ZeroTier) et autorisez la clé publique.

### Flux manuel

```bash
ansible-playbook -i deploy/inventory.yml deploy/playbook-sentinel.yml
```

L'inventaire doit définir les variables per-host :

```yaml
all:
  children:
    sentinels:
      hosts:
        sentinel-paris:
          ansible_host: 10.0.1.42
          ansible_user: root
          sentinel_arch: amd64
          sentinel_token: "vigil_xxx..."
```

### Ce que fait le playbook sentinel

Le fichier `deploy/playbook-sentinel.yml` :

1. Installe `fping` (nécessaire pour les checks ping)
2. Crée l'utilisateur système `vigil-sentinel`
3. Crée le répertoire `/etc/vigil`
4. Copie le binaire `vigil-sentinel` (architecture appropriée : amd64 ou arm64)
5. Génère `/etc/vigil/sentinel.yaml` avec l'URL Vigil et le token
6. Installe et active le service systemd `vigil-sentinel`
