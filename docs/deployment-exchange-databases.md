# Déploiement du monitoring des copies DBx

Le job `deploy-exchange-databases` installe seulement la tâche `Vigil-ExchangeDatabases` sur les cinq hôtes Exchange. Les tâches réseau et historiques ont leurs propres scripts et cadences.

## Variables CI

| Variable | Valeur / rôle |
|---|---|
| `DEPLOY_EXCHANGE_DATABASES` | `true` fait apparaître le job manuel sur la branche principale. Remettre à `false` après la mise en service. |
| `EXCHANGE_DATABASE_SCRIPTS_REF` | SHA complet du dépôt de scripts, projet 30, présent dans l’historique de `main`. Indépendant du SHA des sondes réseau. |
| `EXCHANGE_DATABASE_DAG_NAME` | Nom explicite du DAG : `DAG1` pour monmailpro.lu. |
| Variables SSH | Même route privée vérifiée que les collecteurs réseau : `EXCHANGE_SSH_VIA_VIGIL`, `EXCHANGE_SSH_TARGETS`, `EXCHANGE_SSH_USER`, `EXCHANGE_SSH_KNOWN_HOSTS`, `SSH_PRIVATE_KEY`, `DEPLOY_HOST`, `DEPLOY_USER`. |

Le job lit quatre fichiers allowlistés du SHA exact avec `CI_JOB_TOKEN`, termine les cinq contrôles préalables avant toute installation, puis vérifie une exécution SYSTEM récente réussie sur chaque hôte. Aucun secret de configuration Exchange/Vigil n’est livré : la configuration locale `C:\Scripts-GL\vigil-config.ps1` reste utilisée.

Les fichiers immuables sont installés dans `C:\ProgramData\Vigil\database-collectors\<sha>`, avec accès SYSTEM et administrateurs uniquement. La clé SSH reste sur le runner ; les deux connexions vérifient les clés d’hôtes connues. Une erreur d’exécution n’est pas considérée comme une installation réussie.

## Validation du service

La réussite du scheduler ne remplace pas la vérification des données. Attendre deux batches complets : marqueur `exchange_db_collector_health`, compteur `exchange_db_inventory_count`, placements `exchange_db_copy_expected`, et pour chaque copie attendue, état et deux files de réplication. Toutes les métriques d’un batch partagent le même timestamp PostgreSQL. Une collecte partielle doit être signalée comme indisponible, même si quelques anciennes copies étaient saines.

Le collecteur ne considère que les bases non-Recovery dont le nom correspond à `^DB[0-9]+$`, dans le DAG choisi. Il consulte les placements configurés ; aucune copie n’est créée ou supposée sur tous les hôtes. Sur monmailpro.lu, EX5 n’héberge pas de DBx ; ses résultats d’inventaire prouvent explicitement les absences de placement. DB4 n’a des copies que sur EX1 et EX3.

Activer ensuite le collecteur `databases` dans la configuration du monitor Exchange, avec le même canal SMTP et un délai de fraîcheur de 180 secondes. Préserver les paramètres `peer` déjà actifs. Vérifier alerte et rétablissement avec une suspension temporaire du seul collecteur, sans suspendre une vraie copie Exchange.

## Retour arrière ciblé

Retirer d’abord l’attente du collecteur DB de la configuration d’alertes, après sauvegarde et vérification de concurrence. Désactiver ensuite seulement `Vigil-ExchangeDatabases` si nécessaire. Ne pas utiliser le déployeur historique global de tâches pour ce retour arrière.
