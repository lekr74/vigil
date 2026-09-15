# Déploiement des sondes entre serveurs Exchange

Ce déploiement concerne uniquement `ex1.monmailpro.lu` à `ex5.monmailpro.lu` et la tâche Windows `\Vigil-ExchangePeers`. La mise en production passe par le job manuel GitLab `deploy-exchange-peers`, après le déploiement de Vigil. La présence d'une MR ne signifie pas qu'elle est fusionnée : le job vérifie que le commit demandé est accessible depuis `main` du projet de scripts **30**.

## Variables GitLab du projet Vigil

| Variable | Valeur / rôle |
| --- | --- |
| `DEPLOY_EXCHANGE_PEERS` | `true` pour faire apparaître le job manuel sur la branche par défaut. |
| `EXCHANGE_SCRIPTS_REF` | SHA complet de 40 caractères du projet 30, choisi explicitement. Aucun défaut `main` ou SHA court. |
| `EXCHANGE_SSH_USER` | `administrator`. |
| `EXCHANGE_SSH_KNOWN_HOSTS` | Variable protégée de type **fichier**, avec les clés des cinq hôtes vérifiées indépendamment, plus celle de `vigil.support123.fr` pour le relais. Le contenu littéral est aussi accepté. |
| `EXCHANGE_SSH_VIA_VIGIL` | `true` pour passer par le serveur Vigil. Absente ou `false` conserve la connexion directe. |
| `EXCHANGE_SSH_TARGETS` | En mode via Vigil : objet JSON contenant exactement les cinq FQDN Exchange comme clés et leur IPv4 privée respective comme valeur. |
| `DEPLOY_HOST`, `DEPLOY_USER` | Variables protégées existantes : IPv4 privée du serveur Vigil et utilisateur SSH du relais. |
| `SSH_PRIVATE_KEY` | Clé protégée existante autorisée sur les cinq hôtes ; fichier ou contenu. |
| `CI_JOB_TOKEN`, `CI_API_V4_URL` | Variables natives du job. Le projet 30 doit autoriser le projet Vigil 29 dans sa liste d'accès par job token. |

Le helper utilise uniquement la bibliothèque standard Python et le client OpenSSH. L'image de déploiement existante dispose de Python via Ansible. La connexion SSH utilise IPv4, une clé explicite et `StrictHostKeyChecking=yes`. Aucun `ssh-keyscan` n'est exécuté par ce job.

Lorsque `EXCHANGE_SSH_VIA_VIGIL=true`, un `ProxyCommand` SSH rejoint le relais par son IPv4 privée, puis ouvre uniquement un flux TCP vers l'IPv4 Exchange choisie dans `EXCHANGE_SSH_TARGETS`, sur le port 22. Les deux connexions vérifient les clés connues : alias `vigil.support123.fr` pour le relais et FQDN Exchange pour la cible. La clé reste sur le runner, sans transfert d'agent. Les adresses doivent appartenir aux plages privées RFC 1918 ; les valeurs publiques, loopback, link-local, IPv6 et les clés JSON supplémentaires ou manquantes sont rejetées. L'adresse masquée du relais n'est jamais imprimée.

## Préparation sans modification distante

Depuis un environnement disposant des variables et accès ci-dessus :

```sh
python3 deploy/deploy_exchange_peers.py --preflight
```

Ce mode accepte un SHA de MR non fusionnée pour vérifier les prérequis avant la bascule. Il télécharge l'archive au SHA exact et vérifie les quatre fichiers attendus ; il ne déploie aucun fichier et ne crée aucune tâche. Les fichiers de clé et known_hosts sont temporaires côté client, avec permissions `0600`.

Les cinq contrôles distants vérifient PowerShell 5.1, les droits administrateur, les commandes ScheduledTasks, l'identité de la machine et la présence d'un fichier `C:\Scripts-GL\vigil-config.ps1` non vide. Le contenu de cette configuration n'est jamais lu ni transféré.

## Installation et vérification

Après validation de la bascule et fusion des scripts, lancer une pipeline Vigil sur la branche par défaut avec les variables ci-dessus, attendre `deploy`, puis déclencher manuellement `deploy-exchange-peers`.

Le helper applique les étapes suivantes :

1. Prouver que le SHA des scripts appartient à `main` du projet 30 en parcourant les liens `parent_ids` de l'API commits. Ce parcours est limité à 500 commits ; utiliser un SHA fusionné récent. La preuve est recontrôlée avant chaque hôte.
2. Charger en mémoire uniquement ces fichiers racine de l'archive : `Test-ExchangePeers.ps1`, `Vigil-CollectorCommon.ps1`, `Push-VigilMetrics.ps1`, `Install-ExchangePeerTask.ps1`. Les liens, doublons, chemins dangereux et fichiers manquants sont refusés.
3. Réussir les prérequis en lecture seule sur les cinq serveurs avant toute installation.
4. Copier les quatre fichiers dans `C:\ProgramData\Vigil\collectors\<SHA>`, via une ligne JSON/base64 sur l'entrée SSH. Chaque fichier possède une empreinte SHA-256 vérifiée à destination. Le bootstrap PowerShell utilise `ReadLine` ; aucun contenu de script ou secret n'est placé dans la ligne de commande.
5. Refuser les points de jonction/liens sur les répertoires concernés ; restreindre les ACL de `C:\ProgramData\Vigil`, des collecteurs, de la release et de ses scripts à SYSTEM et aux administrateurs locaux. Une release existante avec un contenu différent est refusée.
6. Exécuter localement l'installateur avec les cinq FQDN, le répertoire versionné et l'identité Vigil locale. L'installateur configure la tâche SYSTEM toutes les 60 secondes, sans modifier les autres tâches.
7. Vérifier l'identité SYSTEM, l'action liée au répertoire demandé, l'intervalle de 60 secondes et une première exécution réussie postérieure à l'installation. Chaque hôte dispose de 150 secondes de vérification, avec des points d'avancement réguliers. Une erreur ou un dépassement de délai fait échouer le job.

La configuration privée Windows reste en place. Seule la liste non secrète des pairs est enregistrée séparément dans `C:\ProgramData\Vigil\exchange-peer-hosts.json` par l'installateur. Les sorties brutes PowerShell/SSH ne sont pas imprimées en CI ; en cas d'échec, inspecter les journaux et la tâche directement sur l'hôte.

Le succès de la tâche doit être complété par la recette fonctionnelle Vigil : fraîcheur des cinq marqueurs de collecte, des vingt métriques de pairs, puis scénario d'alerte autorisé. Un code de sortie nul seul ne prouve pas la réception par l'application.

## Échec partiel et retour arrière

Le job s'arrête au premier échec. Les installations déjà réalisées ne sont pas annulées automatiquement et les anciennes releases restent disponibles. Relancer le même SHA est possible si les fichiers existants correspondent exactement ; une release partielle est complétée avec les seuls fichiers manquants.

Pour revenir à une version antérieure approuvée, relancer le job manuel avec son SHA complet, toujours accessible depuis `main`. L'installateur met à jour la tâche fixe. Aucune suppression de release ou de configuration privée n'est automatisée. La suppression éventuelle de la seule tâche se fait avec `Install-ExchangePeerTask.ps1 -Remove` lors d'une intervention explicitement décidée.

## Tests locaux

```sh
python3 -m unittest discover -s deploy -p 'test_deploy_exchange_peers.py' -v
```

Ces tests utilisent des archives en mémoire et des appels réseau/SSH simulés. Ils n'installent rien sur Windows et n'utilisent aucun secret réel.

Références API : [accès CI_JOB_TOKEN](https://docs.gitlab.com/ci/jobs/ci_job_token/), [lecture d'un commit et de ses parents](https://docs.gitlab.com/api/commits/#retrieve-a-commit), [archive au SHA](https://docs.gitlab.com/api/repositories/#get-file-archive).
