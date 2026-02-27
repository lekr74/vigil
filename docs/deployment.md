# Déploiement CI/CD

Vigil se déploie automatiquement sur la VM cible à chaque merge sur `main`, via le pipeline GitLab CI.

## Pipeline

```
push/MR (toute branche)          merge sur main
       │                                │
   ┌───▼───┐   ┌───────┐        ┌──────▼──────┐   ┌───────┐
   │ test  │──▶│ build │        │   deploy    │   │ pages │
   │ go    │   │ go    │        │ scp + ssh   │   │ mkdocs│
   └───────┘   └───┬───┘        └─────────────┘   └───────┘
                   │                    ▲
                   │  artifacts: bin/   │
                   └────────────────────┘
```

- **test** — `go test ./...` (toutes les branches)
- **build** — compile les binaires statiques (toutes les branches)
- **deploy** — copie le binaire sur la VM et redémarre le service (main uniquement)
- **pages** — publie la documentation mkdocs (main uniquement)

## Variables CI/CD à configurer

Dans **Settings → CI/CD → Variables** du projet GitLab :

| Variable | Type | Protected | Masked | Valeur |
|----------|------|-----------|--------|--------|
| `SSH_PRIVATE_KEY` | Variable | oui | oui | Contenu de la clé privée ed25519 |
| `DEPLOY_HOST` | Variable | oui | oui | IP privée de la VM (ex: `10.0.0.5`) |
| `DEPLOY_USER` | Variable | oui | non | Utilisateur SSH (ex: `deploy`) |

## Préparation de la VM cible

### 1. Créer l'utilisateur de déploiement

```bash
sudo useradd -r -m -s /bin/bash deploy
```

### 2. Générer et autoriser la clé SSH

Sur votre machine locale :

```bash
ssh-keygen -t ed25519 -C "gitlab-ci-deploy" -f vigil-deploy-key -N ""
```

Sur la VM :

```bash
sudo mkdir -p /home/deploy/.ssh
sudo cp vigil-deploy-key.pub /home/deploy/.ssh/authorized_keys
sudo chown -R deploy:deploy /home/deploy/.ssh
sudo chmod 700 /home/deploy/.ssh
sudo chmod 600 /home/deploy/.ssh/authorized_keys
```

Copiez le contenu de `vigil-deploy-key` (clé privée) dans la variable `SSH_PRIVATE_KEY` de GitLab.

### 3. Autoriser le redémarrage du service sans mot de passe

```bash
echo "deploy ALL=(ALL) NOPASSWD: /bin/systemctl restart vigil, /bin/systemctl status vigil" | sudo tee /etc/sudoers.d/vigil-deploy
```

!!! note
    Le job CI exécute `systemctl restart vigil` directement. Si l'utilisateur `deploy` n'est pas root, modifiez la commande dans `.gitlab-ci.yml` pour ajouter `sudo` :
    ```yaml
    - ssh "${DEPLOY_USER}@${DEPLOY_HOST}" "sudo systemctl restart vigil"
    ```

### 4. Installer le service systemd

```bash
sudo cp deploy/vigil.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable vigil
```

### 5. Créer l'utilisateur vigil et le répertoire de données

```bash
sudo useradd -r -s /usr/sbin/nologin vigil
sudo mkdir -p /var/lib/vigil /etc/vigil
sudo cp config.example.yaml /etc/vigil/config.yaml
# Éditer /etc/vigil/config.yaml avec les valeurs de production
sudo chown -R vigil:vigil /var/lib/vigil
```

### 6. Autoriser l'écriture du binaire

```bash
sudo chown deploy /usr/local/bin/vigil
# ou
sudo chmod 775 /usr/local/bin/
```

## Premier déploiement

Après avoir configuré les variables CI/CD et préparé la VM :

1. Mergez votre branche dans `main`
2. Le pipeline lance test → build → deploy
3. Vérifiez sur la VM :

```bash
systemctl status vigil
journalctl -u vigil -f
```
