---
title: kubectl plugin
weight: 42
description: Reference of kubectl capsule-backup, the command line of Tenant users.
---

`kubectl capsule-backup` drives the addon: back up namespaces of a Tenant on demand or on a
schedule, restore them (always after a dry run), and transfer backups between Tenants with the
agreement of both owners. It only creates and reads the objects of the API, so it is limited to
the rights of the user.

The plugin accepts the usual kubectl connection flags (`--kubeconfig`, `--context`, `-n`, `--as`,
and so on).

```shell
kubectl capsule-backup version
```

## create backup

```shell
kubectl capsule-backup create backup NAME [flags]
```

Alias: `tb`.

| Flag | Purpose |
| --- | --- |
| `--include-namespaces` | Namespaces of the Tenant to back up. Defaults to the current namespace. |
| `--include-resources`, `--exclude-resources` | Resources to include or exclude, for example `deployments,configmaps`. |
| `-l`, `--selector` | Only back up objects matching this label selector. |
| `--ttl` | Retention, for example `72h`. Defaults to the Tenant policy. |
| `--secrets-mode` | `include`, `esoOnly` or `exclude`. Defaults to the Tenant policy. |
| `--volume-method` | `csiDataMover`, `fileSystem` or `none`. Defaults to the Tenant policy. |
| `--wait` | Wait for a final phase, and exit non-zero if the operation fails. |
| `--timeout` | Maximum time to wait with `--wait`. Defaults to 30m. |

## create schedule

```shell
kubectl capsule-backup create schedule NAME --schedule "0 2 * * *" [flags]
```

Alias: `ts`. It takes the flags of `create backup`, except `--wait` and `--timeout`, plus:

| Flag | Purpose |
| --- | --- |
| `--schedule` | Cron expression, such as `0 2 * * *` or `@every 6h` (required). |
| `--paused` | Create the schedule paused. |

## create restore

```shell
kubectl capsule-backup create restore NAME (--from-backup NAME | --from-transfer NAMESPACE/NAME) [flags]
```

Alias: `tr`. Every restore is preceded by a dry run listing the objects already present
(conflicts), the namespaces to create and the resources you cannot create.

| Flag | Purpose |
| --- | --- |
| `--from-backup` | Name of the `TenantBackup` to restore. |
| `--backup-namespace` | Namespace of the `TenantBackup`. Defaults to the current namespace. |
| `--from-transfer` | A `TenantBackupTransfer` offered by another Tenant, as `NAMESPACE/NAME`. |
| `--include-namespaces` | Backed up namespaces to restore. Defaults to all. |
| `--namespace-mapping` | Restore a namespace into another one, as `source:target[,source:target]`. |
| `--include-resources`, `--exclude-resources` | Resources to restore or not to restore. |
| `-l`, `--selector` | Only restore objects matching this label selector. |
| `--existing-resource-policy` | `none` keeps existing objects. `update` overwrites them and needs the `restores-overwrite` role. |
| `--on-conflict` | `Proceed` or `Abort` when the dry run reports conflicts. |
| `--dry-run` | Stop after the dry run, without restoring anything. |
| `--storage-class-mapping` | Map StorageClasses, as `old:new[,old:new]`. |
| `--registry-mapping` | Map image registries, as `old:new`, or `old=new` when registries carry a port. |
| `--no-volumes` | Do not restore volume contents. |
| `--wait`, `--timeout` | As for `create backup`. |

## create transfer

```shell
kubectl capsule-backup create transfer NAME --backup NAME --to-tenant TENANT [flags]
```

Alias: `tbt`. For owners of the source Tenant.

| Flag | Purpose |
| --- | --- |
| `--backup` | The `TenantBackup` to offer, in the current namespace (required). |
| `--to-tenant` | The Tenant the backup is offered to (required). |
| `--include-secrets` | Include Secrets in the transfer. |
| `--valid-for` | Validity of the offer. Defaults to 168h. |

## get

```shell
kubectl capsule-backup get (backups|schedules|restores|transfers) [NAME] [flags]
```

| Flag | Purpose |
| --- | --- |
| `-A`, `--all-namespaces` | List across every namespace. It needs the right to list the resource cluster-wide, which platform administrators hold. Tenant users reach it through [Capsule Proxy](https://github.com/projectcapsule/capsule-proxy), which limits the listing to the namespaces of their Tenants. |
| `-o`, `--output` | `yaml` or `json`. Defaults to a table. |

## describe

```shell
kubectl capsule-backup describe backup NAME
kubectl capsule-backup describe restore NAME
```

`describe restore` includes the dry run report.

## delete

```shell
kubectl capsule-backup delete (backup|schedule|restore|transfer) NAME
```

Deleting a backup destroys its data in the Tenant storage. Deleting a schedule stops it: the backups
it made are kept until their retention expires.
