# capsule-addon-velero

Self-service backup and restore for [Capsule](https://projectcapsule.dev) Tenants, on top of shared
[Velero](https://velero.io) instances, without ever exposing the cluster-admin privileges Velero requires.

Tenants never talk to Velero. They declare backups, schedules and restores in their namespaces; the
addon checks every request through two independent barriers, translates it into Velero orders and
runs it on the Velero instance the Tenant is placed on. Each Tenant has its own storage location and
credentials: limited to its bucket and read from OpenBao through the External Secrets Operator on the
platform storage, or copied from a Secret of the Tenant on storage it provides.

Documentation: <https://velero.addons.projectcapsule.dev>, built from [`docs/`](docs) with `task docs:serve`.

Targets: Capsule 0.14 and 0.15, Velero 1.18.3+, Kubernetes 1.35 to 1.37 (the tests run against 1.36); reference
environment OpenStack Epoxy (Cinder CSI, S3-compatible Swift).

## Components

| Binary | Role |
| --- | --- |
| `cmd/manager` | Controllers and admission webhooks. |
| `cmd/velero-plugin` | Velero plugin (`capsule.clastix.io/backup-scope`, `capsule.clastix.io/restore-scope`): item-by-item scope enforcement, Secret filtering, restore hook checks, mappings, and replay of every restored item as the requester. |
| `cmd/kubectl-capsule_backup` | `kubectl capsule-backup`, everyday command-line use. |

## API (`backup.capsule.clastix.io/v1alpha1`)

| Kind | Scope | Who | Purpose |
| --- | --- | --- | --- |
| `VeleroInstance` | Cluster | Platform admin | A shared Velero server (shard), its capacity and its repository key. |
| `TenantBackupClass` | Cluster | Platform admin | The service frame: retention, frequency, concurrency, storage modes, Secret modes, volume methods, hooks. |
| `TenantBackupPolicy` | Cluster, named after the Tenant | Tenant owners, platform admins | The class chosen for the Tenant, narrowed: storage, Secret mode per namespace, retention, hooks. |
| `TenantBackup` | Namespaced | Tenant users | An on-demand backup of namespaces of the Tenant. Scheduled and storage-synced backups appear as mirrored `TenantBackup`s. |
| `TenantSchedule` | Namespaced | Tenant users | A recurring backup. |
| `TenantRestore` | Namespaced | Tenant users | A restore, always preceded by a dry run listing conflicts. |
| `TenantBackupTransfer` | Namespaced | Tenant owners | The offer of a backup to another Tenant, accepted by an owner of that Tenant through a `TenantRestore`. |

Each level only narrows the level above: class, then owner policy, then request. See `examples/`.

## How isolation is enforced

| Risk | First barrier | Second barrier |
| --- | --- | --- |
| Reaching another Tenant's data | Admission: namespaces must belong to the Tenant, and the requester needs the right on every namespace in scope (SubjectAccessReview). | The controller derives the scope from the Tenant status; the plugin checks every item against the scope and, independently, the namespace's Tenant label and owner reference. |
| Forged backup metadata in a Tenant-controlled bucket | Synced backups are trusted only when read from the storage location of the Tenant they claim. | The restore controller checks the same before any restore. |
| A restore granting more than the requester holds | The dry run reads conflicts with the requester's rights; resources it cannot create are excluded. Missing namespaces are created only for Tenant owners, by impersonating them, with the Tenant label and owner reference: Capsule adopts them and applies every rule of a namespace created by an owner. | The plugin replays each restored item as a server-side dry-run create as the requester: RBAC and every admission rule, Capsule's included, apply. |
| Bypassing rights through a hook | Declaring Velero hooks on Pods or workload templates requires `create pods/exec`, a policy enabling hooks, and a timeout within the class; init restore hooks, which inject containers, are refused. | A backup is refused while a Pod in its scope declares backup hooks outside that frame; a schedule is paused instead, and checked again every 5 minutes. The plugin refuses restored Pods whose restore hooks are outside the frame of the receiving Tenant. |
| Network pivot through bring-your-own storage | HTTPS only; the endpoint must resolve to public addresses (or allowed CIDRs) at admission. | Checked again every 10 minutes and before every backup and restore. An endpoint resolving to a refused address gets the Tenant's storage location removed, so that Velero stops connecting to it, until it passes again. |
| Saturation by one Tenant | Per-Tenant concurrency and schedule frequency caps. | Per-instance concurrency cap and spread across instances. |

The address checks cannot see a DNS change between two of them: filter the egress of the Velero
namespaces as well.

Regenerated objects are never backed up nor restored: ServiceAccount tokens, Secrets managed by ESO or
cert-manager (their sources are), and objects Capsule distributes. RoleBindings are never transferred
between Tenants, and Secrets only on explicit request.

## Backup data

Backups expire with their retention, bounded by the class. Deleting a `TenantBackup` deletes its data;
deleting its namespace does not. When a namespace, or a Tenant with its namespaces, is deleted, its
backups stay in the storage until they expire, and are mirrored again as `TenantBackup`s when the
namespace comes back in the same Tenant. A deleted Tenant must be re-created, under the same name, by a
platform admin; its owners then restore its namespaces. Deleting a `TenantBackupPolicy` keeps the data
too.

Backups found in the storage of a Tenant, e.g. made on another cluster, are mirrored into their origin
namespace once it exists in the Tenant: to restore on a new cluster, create that namespace first.

Volume contents are encrypted by Kopia with the repository key of the Velero instance. Kubernetes
objects, including the Secrets of the `include` mode, are written to the bucket unencrypted: rely on the
server-side encryption of the object store, set in the `config` of the class storage when the Velero
object store plugin supports it.

## Roles

Fourteen unit ClusterRoles (`capsule-backup:backups-view`, `backups-create`, `backups-delete`,
`schedules-view`, `schedules-edit`, `schedules-delete`, `restores-view`, `restores-create`,
`restores-delete`, `restores-overwrite`, `secrets-widen`, `transfers-view`, `transfers-manage`,
`transfers-accept`) and four aggregated ones (`viewer`, `operator`, `maintainer`, `owner`). The `owner`
bundle aggregates into `admin`, which Capsule binds to Tenant owners: owners can then delegate any unit
role in their namespaces. `capsule-backup:tenant-policy-editor` lets Capsule users manage the policy of
the Tenants they own; `capsule-backup:platform-admin` manages instances, classes and the policy of every
Tenant, and reads the backups, schedules, restores and transfers of every Tenant.

## Installation

Prerequisites: Capsule, cert-manager, the External Secrets Operator with a store backed by OpenBao, and
one or more Velero instances deployed with the official chart.

```sh
helm install capsule-addon-velero charts/capsule-addon-velero -n capsule-system
```

The addon needs no Capsule privilege, but its ServiceAccount may impersonate any user, group,
ServiceAccount and UID: it reads the conflicts of a restore and creates its namespaces as the requester.
Treat it as you would cluster-admin. It also lists Pods, metadata only, to check Velero hooks.

Add the plugin to every Velero instance (Velero chart values):

```yaml
initContainers:
  - name: capsule-velero-plugin
    image: ghcr.io/projectcapsule/capsule-addon-velero-plugin:<version>
    volumeMounts:
      - name: plugins
        mountPath: /target
```

The Velero ServiceAccount must be allowed to impersonate users, groups, ServiceAccounts and UIDs (the
default cluster-admin binding of the Velero chart is enough).

## Usage

```sh
kubectl capsule-backup create backup before-upgrade -n acme-prod --include-namespaces acme-prod,acme-dev --wait
kubectl capsule-backup create restore clone -n acme-prod --from-backup before-upgrade \
  --namespace-mapping acme-prod:acme-staging --dry-run --wait
kubectl capsule-backup describe restore clone -n acme-prod
```

## Development

The tools come from [Devbox](https://www.jetify.com/devbox) (`devbox.json`, locked in `devbox.lock`), and the
tasks from [Task](https://taskfile.dev) (`Taskfile.yml`). Enter the environment with `devbox shell`, or prefix a
task with `devbox run --`.

```sh
task build         # the three binaries in bin/
task test          # unit tests, with the race detector
task envtest       # CRDs, defaults and CEL rules against a real API server
task lint          # golangci-lint
task manifests     # CRDs and manager ClusterRole of the chart
task verify        # manifests, lint, unit tests, envtest, chart lint and docs check, then no generated file may change
task docs:check    # documentation: API reference drift, then links (docs:serve to preview, docs:build to build)
task check         # what CI runs besides the cluster: file checks, linters, tests, envtest, chart and docs
task hooks:install # pre-commit and commit-msg hooks (prek): generated files, lint, tests, Conventional Commits
```

`task` alone lists every task. Commit messages and pull request titles follow
[Conventional Commits](https://www.conventionalcommits.org) (`feat`, `fix`, `docs`, `chore`, `ci`, `test`, `sec`).

## Status

Version 1 of the delivery path: backup and restore (same namespace, other namespace, other Tenant on the
same cluster, same Tenant on another cluster), one repository key per Velero instance, declarative API and
kubectl plugin. Not implemented yet: per-Tenant encryption key and key-generation migration (version 1.x,
requires Velero PR #10451), cross-Tenant restore on another cluster and Headlamp interface (version 2),
self-service re-creation of a deleted Tenant, recovery quota allowance, notifications, automatic restore
tests and per-Tenant metrics.
