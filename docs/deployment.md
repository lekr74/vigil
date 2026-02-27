# Déploiement CI/CD

Vigil se déploie automatiquement sur la VM cible à chaque merge sur `main`, via le pipeline GitLab CI et un playbook Ansible.

## Pipeline

```
push/MR (toute branche)          merge sur main
       │                                │
   ┌───▼───┐   ┌───────┐        ┌──────▼──────┐   ┌───────┐
   │ test  │──▶│ build │        │   deploy    │   │ pages │
   │ go    │   │ go    │        │  ansible    │   │ mkdocs│
   └───────┘   └───┬───┘        └─────────────┘   └───────┘
                   │                    ▲
                   │  artifacts: bin/   │
                   └────────────────────┘
```

- **test** — `go test ./...` (toutes les branches)
- **build** — compile les binaires statiques (toutes les branches)
- **deploy** — provisionne la VM et déploie le binaire via Ansible (main uniquement)
- **pages** — publie la documentation mkdocs (main uniquement)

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
5. Copie `vigil.service` → `/etc/systemd/system/`
6. Active et redémarre le service (uniquement si le binaire ou le service file a changé)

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

## Premier déploiement

Après avoir configuré les variables CI/CD :

1. Mergez votre branche dans `main`
2. Le pipeline lance test → build → deploy (Ansible)
3. Vérifiez sur la VM :

```bash
systemctl status vigil
journalctl -u vigil -f
```
