# Capsulor — spécification

Version 0.8, 23/12/2026. Statut : v1 en service.

Capsulor donne à chaque job de Forgejo Actions une VM Proxmox remise à neuf, puis l'éteint.

## 1. Vocabulaire

| Mot | Dans le code | Sens |
|---|---|---|
| Capsule | `Capsule` | Une VM Proxmox préparée à l'avance, éteinte entre deux jobs |
| État propre | `CleanState` | Instantané à froid (VM éteinte, sans mémoire) auquel la capsule revient avant chaque job |
| Tentative | `Attempt` | Une exécution d'un job. Forgejo l'identifie par un `handle` ; relancer un job crée une nouvelle tentative |
| Runner éphémère | `Runner` | Inscription Forgejo valable pour un seul job, avec son jeton |
| Lancement | `Launch` | Séquence complète : retour à l'état propre, allumage, runner, dépôt |
| Arrêt | `Stop`, `StopReason` | Extinction forcée d'une capsule, avec sa raison |
| File d'attente | `waitingQueue` | Tentatives en attente, de la plus ancienne à la plus récente |
| Passage | `Cycle` | Un tour de boucle : lire l'état réel, décider, agir |

## 2. Périmètre

**Compris** : une instance Forgejo (≥ 15.0), Forgejo Runner (≥ 12.8) dans les capsules, un nœud Proxmox VE, une liste de capsules, un job par capsule, **une seule instance de Capsulor**.

**Exclu de la v1** :

- création, destruction et mise à jour des VM (OpenTofu et Ansible) ;
- exécution des jobs (`forgejo-runner`) et file d'attente (Forgejo) ;
- interface web, webhooks, autres forges, autres hyperviseurs ;
- mesures pour Prometheus (page `/metrics`), prévues juste après la v1 ;
- contrôle de la RAM de l'hôte (utile à partir de deux capsules).

## 3. Cas d'usage

| N° | En tant que | Je veux | Pour |
|---|---|---|---|
| U1 | développeur | pousser du code et voir mon job démarrer seul | ne rien allumer à la main |
| U2 | administrateur | que chaque job parte d'une VM neuve | qu'un job piégé ne touche pas les suivants |
| U3 | administrateur | que chaque panne détectée ramène la capsule à l'état éteint, dès que Proxmox et Forgejo répondent | ne laisser ni VM ni jeton actif |
| U4 | administrateur | ajouter une capsule dans la configuration | traiter plus de jobs à la fois |
| U5 | administrateur | lire dans les journaux chaque décision et sa raison | comprendre un blocage |

## 4. Déroulement normal

```mermaid
sequenceDiagram
  participant C as Capsulor
  participant F as Forgejo
  participant P as Proxmox
  participant V as Capsule (VM)
  C->>F: Jobs en attente ?
  F-->>C: Une tentative (handle)
  C->>P: Revenir à l'état propre
  P-->>C: Tâche réussie
  C->>P: Allumer
  C->>F: Créer un runner éphémère
  F-->>C: uuid, jeton
  C->>P: Déposer jeton et handle dans la VM
  P->>V: Écriture par l'agent QEMU
  V->>F: one-job : exécuter cette tentative
  V->>V: S'éteindre
  C->>P: Capsule éteinte ?
  C->>F: Runner encore inscrit ? Le supprimer
```

Le runner n'est créé qu'une fois la VM allumée : un démarrage raté ne laisse pas de jeton derrière lui.

## 5. Règles

Chaque règle donne au moins un test.

| N° | Règle |
|---|---|
| R1 | Une capsule n'est allumée que si le retour à l'état propre **vient de réussir**, dans la même séquence |
| R2 | Une capsule reçoit au plus un job entre deux retours à l'état propre |
| R3 | Une tentative n'est confiée qu'à une seule capsule à la fois |
| R4 | Seuls les jobs dont **tous** les labels figurent dans la configuration sont pris ; un job sans label est ignoré |
| R5 | Capsulor n'agit que sur les VM de sa configuration, et ne supprime un runner que s'il est éphémère, inscrit dans son organisation et nommé `capsulor-<capsule configurée>-<handle>` ; la suppression se fait par identifiant |
| R6 | Une capsule allumée sans occupant identifiable est éteinte |
| R7 | Si Forgejo ou Proxmox ne répond pas, aucune nouvelle capsule n'est lancée ; l'absence de réponse ne vaut jamais « aucun job ». Sans Forgejo, seule la durée maximale (P4) arrête une capsule ; sans Proxmox, aucune action |
| R8 | Un jeton n'apparaît ni dans un journal, ni dans un message d'erreur, ni dans une ligne de commande |
| R9 | L'arrêt d'une capsule par Capsulor est immédiat, sans attendre le système de la VM : son disque sera de toute façon effacé |
| R10 | Les labels de Capsulor lui sont réservés : si un autre runner de l'organisation porte l'un d'eux, Capsulor le signale et ne prend plus de job. Contrôle étendu aux runners de toute l'instance ; un runner inscrit sur un seul dépôt n'apparaît pas dans cette liste |
| R11 | Les tentatives sont servies de la plus ancienne à la plus récente (`id` croissant) : Forgejo les liste dans l'ordre inverse |

## 6. États d'une capsule

```mermaid
stateDiagram-v2
  [*] --> Libre
  Libre --> Preparation : job en attente
  Preparation --> Demarrage : état propre rétabli
  Demarrage --> Attente : jeton déposé
  Attente --> Occupee : job commencé
  Occupee --> Libre : VM éteinte
  Attente --> Libre : VM éteinte
  Preparation --> Arret : échec
  Demarrage --> Arret : échec ou délai
  Attente --> Arret : délai dépassé
  Occupee --> Arret : durée maximale
  Arret --> Libre : éteinte, runner supprimé
```

« Libre » veut dire éteinte et disponible, pas propre : le retour à l'état propre a lieu au début du job suivant (R1).

## 7. Pannes

| N° | Panne | Réponse |
|---|---|---|
| P1 | Le retour à l'état propre échoue | Ne pas allumer ; réessayer après un délai croissant |
| P2 | La VM ne démarre pas, ou l'agent ne répond pas | Éteindre après le délai de démarrage |
| P3 | Le job ne commence pas (annulé, ou retenu par un groupe de concurrence) | Éteindre et supprimer le runner après le délai d'attente, compté depuis le dépôt du jeton |
| P4 | Le job dépasse la durée maximale | Éteindre et supprimer le runner. Durée comptée depuis l'allumage de la VM (`uptime`), donc connue même après un redémarrage de Capsulor. Forgejo marque le job en échec |
| P5 | Le job est fini, la VM reste allumée | Éteindre après 2 minutes |
| P6 | Capsulor redémarre alors qu'une capsule est allumée | Appliquer le tableau de reprise (§ 8) |
| P7 | Un runner `capsulor-…` n'a plus de capsule allumée | Le supprimer |
| P8 | Une même tentative échoue plusieurs fois à démarrer | Attendre 1, 2, 4… minutes, au plus 1 heure, entre deux essais |

Capsulor ne relance jamais un job commencé : Forgejo le marque en échec et l'utilisateur décide.

## 8. État après un redémarrage

Pas de base de données. À chaque passage, Capsulor relit l'état réel :

| Information | Source |
|---|---|
| Capsule allumée, et depuis quand | Proxmox (`status`, `uptime`) |
| Occupant et tentative confiée | Nom du runner : `capsulor-<capsule>-<handle>` |
| Tentative en attente, en cours ou finie | Liste des jobs de Forgejo |

Reprise, pour une capsule trouvée allumée au démarrage de Capsulor :

| Moment de l'arrêt | Ce que Capsulor observe | Décision |
|---|---|---|
| Avant l'allumage | Capsule éteinte | Rien : elle est libre |
| Après l'allumage, avant la création du runner | Allumée, aucun runner | Éteindre |
| Après la création du runner, jeton déposé ou non | Allumée, runner présent, tentative **en attente** pendant deux passages de suite | Éteindre et supprimer le runner : aucun job n'a commencé, la tentative repart sur une VM neuve |
| Pendant le job | Allumée, tentative **en cours** | Continuer à surveiller |
| Après le job | Allumée, tentative finie | Éteindre : tout de suite si le runner a disparu (R6), sinon après le délai de P5 |

La liste des jobs de Forgejo ne dit pas quel runner exécute une tentative. R10 lève le doute : une tentative en cours est forcément celle de la capsule qui porte son `handle`. L'état affiché du runner (`active`, `idle`) ne sert pas à décider : Forgejo 15 le passe à `idle` après 10 secondes sans activité, même pendant un job.

Perdus au redémarrage : les délais croissants (P1, P8) et le compte du délai d'attente (P3). Conséquence : un essai supplémentaire **à chaque** redémarrage, sans risque pour R1. L'attente ne peut pas se prolonger ainsi, puisqu'une tentative encore en attente est abandonnée à la reprise. Le service systemd espace ses propres redémarrages pour éviter une boucle.

## 9. Accès nécessaires

### Proxmox

Un jeton d'API avec séparation des privilèges, sur les seules VM de la configuration :

| Privilège | Usage |
|---|---|
| `VM.Audit` | Lire l'état |
| `VM.PowerMgmt` | Allumer, éteindre |
| `VM.Snapshot.Rollback` | Revenir à l'état propre, sans pouvoir créer ni supprimer d'instantané |
| `VM.GuestAgent.FileWrite` | Déposer le jeton. Droit fort : il écrit n'importe quel fichier de la VM avec les droits de l'agent, sans restriction de chemin. Sa portée se limite donc aux capsules |

### Forgejo

| Portée | Jeton nécessaire en version 15 | Effet si le jeton est volé |
|---|---|---|
| **Organisation (retenue)** | Propriétaire de l'organisation, `write:organization` | Gérer secrets, équipes et dépôts de l'organisation, suppression comprise |
| Dépôt | Propriétaire du dépôt, `write:repository` | Modifier le code |

Ce jeton appartient à un **compte dédié à Capsulor**, sans autre usage, propriétaire de la seule organisation dont il traite les jobs. Forgejo n'a pas de droit limité aux runners ([demande ouverte](https://codeberg.org/forgejo/design/issues/80)). Au démarrage, Capsulor vérifie que les deux jetons sont acceptés et que celui de Proxmox a ses quatre privilèges sur chaque capsule ; il s'arrête avec un message clair sinon. Le droit d'écriture du jeton Forgejo n'est pas vérifiable sans agir : son absence apparaît au premier lancement.

## 10. Contrat avec la VM

Capsulor dépose trois fichiers dans `/run/capsulor/` (en mémoire, effacé à l'extinction) :

1. `token` : le jeton du runner ;
2. `job.env` : l'`uuid` et le `handle` ;
3. `pret` : contenu ignoré, écrit **en dernier**. Sa présence déclenche le job. Une erreur sur ce dépôt ne prouve pas que le job n'est pas parti : la suite se juge sur l'état de la VM et de la tentative.

La VM, configurée par Ansible, doit :

- avoir l'agent QEMU actif et le dossier `/run/capsulor/` réservé à root ;
- surveiller la **présence** de `pret` par une unité systemd, arrêter la surveillance dès le lancement, puis exécuter `forgejo-runner one-job --handle … --wait` ;
- ignorer un second déclenchement ; Forgejo refuse de toute façon un second job à un runner éphémère ;
- s'éteindre quand `one-job` se termine, réussi ou non ;
- ne contenir ni jeton permanent ni service `daemon` dans son état propre.

Capsulor ne lit rien de ce que la VM produit : une capsule compromise ne peut rien lui envoyer, hors son état allumé ou éteint.

## 11. Configuration

Un fichier JSON : adresses de Forgejo et de Proxmox, autorité TLS, organisation, labels acceptés, capsules (nom, VMID, nom de l'instantané), délais. Les deux jetons sont lus dans des fichiers séparés.

| Délai | Valeur par défaut |
|---|---|
| Entre deux passages | 10 s |
| Démarrage de la VM | 3 min |
| Attente du job (P3), entre le dépôt du jeton et le début du job | 10 min |
| Durée maximale d'un job (P4) | 2 h |
| Extinction de la VM après son job (P5) | 2 min |

Une configuration invalide empêche le démarrage. TLS est toujours vérifié ; aucune option ne le désactive.

### Journaux

Une ligne JSON par événement (`log/slog`) sur la sortie standard, reprise par le journal de systemd. Un agent peut l'envoyer à Loki ; Capsulor ne dépend ni de l'un ni de l'autre. Chaque décision donne sa raison, avec la capsule et le `handle` dans des champs séparés. Une panne de Forgejo ou de Proxmox est signalée à son début, quand l'autre se tait ou revient, puis à la fin avec sa durée ; pas à chaque passage.

## 12. Architecture

| Paquet | Rôle | Tests |
|---|---|---|
| `internal/decision` | Reçoit l'état observé et l'heure, renvoie les actions. Aucun appel réseau | Unitaires, une ligne de table par règle et par panne |
| `internal/forgejo` | Client de l'API Forgejo | Faux serveur HTTP |
| `internal/proxmox` | Client de l'API Proxmox, attente des tâches | Faux serveur HTTP |
| `internal/cycle` | Boucle : observer, décider, agir | Forgejo et Proxmox simulés en mémoire, horloge simulée |
| `cmd/capsulor` | Configuration, journaux, arrêt propre | Démarrage avec configuration valide et invalide |

Bibliothèque standard de Go uniquement en v1. Noms du code et des paquets en anglais ; commentaires, noms des cas de test et documentation en français. Messages de commit en anglais.

Tests de mutation sur `internal/decision` à chaque commit : une erreur introduite volontairement doit faire échouer un test. Une erreur non détectée est corrigée par un test, ou justifiée si elle ne change pas le résultat. Outil : [Gremlins](https://github.com/go-gremlins/gremlins).

## 13. Décisions

| Décision | Raison | Écarté |
|---|---|---|
| Fichier `pret` déposé en dernier | L'agent crée un fichier, puis l'écrit : un fichier surveillé peut être lu vide. Le contenu de `pret` ne compte pas | Surveiller `job.env` (`PathChanged`) : déclenché dès la création, essai du 22/12/2026 |
| Dépôt du jeton par l'agent QEMU | Aucune connexion de Capsulor vers une VM qui exécute du code non sûr, aucune clé SSH à garder | SSH : flux réseau, clé privée et lecture de sorties produites par la VM. Exécution par l'agent : exige `VM.GuestAgent.Unrestricted` |
| La VM s'éteint seule en fin de job | Fin de job visible sans lire la VM ; le délai maximum couvre l'échec | Compte rendu envoyé par la VM |
| Pas de base de données | Forgejo et Proxmox détiennent déjà l'état ; une copie peut se tromper après une panne | SQLite |
| Retour à un instantané | VMID, adresse et MAC fixes ; droits Proxmox réduits | Clone puis destruction : exige de créer et supprimer des VM |
| Runner inscrit au niveau de l'organisation | Un jeton volé peut supprimer des dépôts (une sauvegarde les rétablit), mais ne donne pas accès au code | Jeton limité à des dépôts précis, avec `write:repository` : il pourrait modifier un workflow, donc atteindre les secrets de déploiement ; liste de dépôts à tenir à jour |
| Interrogation périodique | Suffisante pour quelques jobs | Webhooks de job : à partir de Forgejo 17 selon la documentation de kuiper-forge ; l'interrogation resterait nécessaire en secours |

## 14. À prouver avant de coder

Essais à la main sur une VM réelle, le 22/12/2026 (Forgejo 15.0.14, Runner 13.3.0, Proxmox VE 9.3.1).

| N° | Hypothèse | Résultat |
|---|---|---|
| H1 | Les quatre privilèges Proxmox suffisent pour tout le cycle, suivi des tâches compris | **Prouvé.** Exécution dans la VM, instantané, configuration et autre VM refusés (403) |
| H2 | L'agent écrit dans `/run/capsulor/`, et l'unité systemd se déclenche une seule fois | **Prouvé**, après l'ajout de `pret` (§ 13) |
| H3 | Le jeton déposé n'apparaît pas dans les journaux de Proxmox | **Prouvé** (`journalctl`, `/var/log`), en clair comme en base64 |
| H4 | Un runner d'organisation exécute la tentative visée par `--handle` | **Prouvé** : avec deux tentatives en attente, la plus récente a été prise et la plus ancienne est restée dans la file |
| H5 | Le nom du runner, `handle` compris, est accepté et reste inchangé pendant le job | **Prouvé** |
| H6 | Le délai entre le push et le début du job est acceptable | **16 s** du retour à l'état propre au début du job, plus 10 s au plus pour un passage |
| H7 | Le compte dédié ne voit ni ne modifie rien hors de son organisation | Compte, administration et dépôt refusés (403) ; compte membre d'une seule organisation |

## 15. Critères d'acceptation de la v1

- [x] Un push démarre un job sans intervention, et la VM s'éteint à la fin. *Essai réel du 22/12/2026.*
- [x] Un fichier laissé par un job dans la VM est absent au job suivant. *Essai réel du 22/12/2026, avec contrôle : sans remise à neuf, le fichier est toujours là.*
- [x] **Après chacune des pannes P1 à P7, aucun job ne démarre sur une VM qui n'a pas été remise à neuf.** *Simulé, chaque panne seule puis avec un arrêt brutal de Capsulor.*
- [x] Capsulor arrêté brutalement **entre chaque étape du § 4**, puis relancé : ni VM allumée sans job, ni runner orphelin. *Simulé à chaque appel ; essais réels juste après l'allumage et pendant un job.*
- [x] Deux passages successifs ne lancent pas deux fois la même tentative. *Tests automatiques.*
- [x] Un runner `capsulor-…` d'une capsule inconnue ou d'une autre portée n'est pas supprimé. *Tests automatiques.*
- [x] Forgejo ou Proxmox indisponible pendant une heure : aucune action en boucle, reprise normale ensuite. *Simulé, avec des jobs de 10 secondes et de 30 minutes ; essai réel du 23/12/2026, Forgejo arrêté 5 minutes.*
- [x] Aucun jeton dans les journaux de Capsulor. *Tests automatiques.*
- [x] Une seconde capsule s'ajoute par la configuration seule. *Simulé : deux jobs en même temps ; pas encore essayé avec deux VM réelles.*

## 16. Plan de commits

| N° | Contenu |
|---|---|
| 1 | Spécification et module Go |
| 2 | Décision : cas normal, d'un job en attente à la capsule libre (R1 à R5, R10, R11) |
| 3 | Décision : pannes et délais (R6, R7, P1 à P5, P8) |
| 4 | Décision : reprise après redémarrage et nettoyage (P6, P7, § 8) |
| 5 | Client Forgejo |
| 6 | Client Proxmox |
| 7 | Boucle complète sur Forgejo et Proxmox simulés |
| 8 | Configuration, journaux, programme |
| 9 | Corrections issues de l'essai réel |

Les essais du § 14 précèdent le commit 2.
