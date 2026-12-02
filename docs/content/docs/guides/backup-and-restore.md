---
title: Back up and restore
weight: 35
description: Declare backups, schedules and restores in your namespaces, or use the kubectl plugin.
---

Tenant users work in the namespaces of their Tenant, through the Kubernetes API or
[`kubectl capsule-backup`]({{< relref "/docs/reference/cli" >}}). They need the
[roles]({{< relref "roles" >}}) of the operations they use, granted by an owner.

The complete manifests below are `examples/03-user.yaml`.

{{< manifest "03-user.yaml" >}}

## Backups

A `TenantBackup` backs up namespaces of the Tenant now. Its spec is immutable.

| Field | Purpose |
| --- | --- |
| `includedNamespaces` | Namespaces of the Tenant to back up. Defaults to the namespace of the object. You need the right to back up every listed namespace. |
| `includedResources`, `excludedResources` | Resources in the Velero syntax, for example `deployments`. |
| `labelSelector` | Only objects matching the selector are backed up. |
| `ttl` | Retention, up to the class maximum. |
| `secretsMode` | Secrets mode of the backup. It can narrow the mode of the namespaces. Widening needs the `secrets-widen` role. |
| `volumeMethod` | `csiDataMover`, `fileSystem` or `none`. Defaults to the Tenant policy. |

```shell
kubectl capsule-backup create backup before-upgrade -n acme-prod \
  --include-namespaces acme-prod,acme-dev --ttl 168h --wait
```

The effective scope is derived from the Tenant by the controller and reported in
`status.namespaces`, with the effective Secrets modes in `status.secretsModes`.

### Phases

| Phase | Meaning |
| --- | --- |
| `Pending` | Waiting, for example for the storage of the Tenant. |
| `Queued` | Waiting for a free slot under the concurrency caps. |
| `InProgress` | Velero is running the backup. |
| `Completed` | Done. The backup can be restored. |
| `PartiallyFailed` | Done with errors. It can still be restored. |
| `Failed` | Refused or failed: `status.failureReason` and the conditions say why. |
| `Deleting` | The backup and its data are being deleted. |

## Schedules

A `TenantSchedule` starts a backup at every run, from its `template`, which has the fields of a
backup. `schedule` is a cron expression in the Velero syntax, such as `0 2 * * *` or `@every 6h`.
Runs cannot be closer than the class `minInterval`, and a Tenant holds at most
`maxSchedulesPerTenant` schedules. Set `paused: true` to suspend it.

```shell
kubectl capsule-backup create schedule nightly -n acme-prod --schedule "0 2 * * *" --ttl 168h
kubectl capsule-backup get schedules -n acme-prod
```

The backups of a schedule appear as `TenantBackup` objects with the origin `Schedule`. When a Pod
in its scope declares hooks outside the frame, the schedule goes to the phase `Failed` with the
reason `HooksNotAllowed`, and the addon pauses its Velero schedule until the Pods are fixed.

## Restores

A `TenantRestore` restores a backup into namespaces of the Tenant. **Every restore starts with a dry
run.** Its report lists what would happen, and `onConflict` decides whether the restore goes on.

```shell
kubectl capsule-backup create restore clone -n acme-prod --from-backup before-upgrade \
  --include-namespaces acme-prod --namespace-mapping acme-prod:acme-staging --dry-run --wait
kubectl capsule-backup describe restore clone -n acme-prod
```

A namespace of the backup that is neither mapped nor left out by `includedNamespaces` is restored
in place, so its existing objects are reported as conflicts.

| Field | Purpose |
| --- | --- |
| `source.backup` | A `TenantBackup` of the same Tenant. Its `namespace` defaults to the one of the restore. |
| `source.transfer` | A [transfer]({{< relref "transfers" >}}) offered by another Tenant. Exactly one of `backup` or `transfer` is set. |
| `includedNamespaces` | Backed up namespaces to restore. Defaults to all of them. |
| `namespaceMapping` | Restores a backed up namespace into another namespace of the Tenant. |
| `includedResources`, `excludedResources`, `labelSelector` | Narrow what is restored. |
| `existingResourcePolicy` | `none` keeps existing objects. `update` overwrites them and needs the `restores-overwrite` role. |
| `onConflict` | `Proceed` (default) or `Abort` when the dry run reports conflicts. |
| `dryRun` | Stops after the dry run, without restoring anything. |
| `storageClassMapping` | Maps a backed up StorageClass to a StorageClass of this environment. |
| `registryMapping` | Maps a backed up image registry to a registry of this environment. |
| `restoreVolumes` | Restores volume contents. Defaults to true. |

The spec of a restore is immutable. To restore for real after a dry run, create a new restore.

### The dry run report

`status.dryRun` lists:

- the number of items and the resources the restore selects;
- the conflicts, the objects already present in the targets (the first 100), with their count. The
  `kube-root-ca.crt` ConfigMap and the `default` ServiceAccount, which Kubernetes creates in every
  namespace, are never conflicts;
- the target namespaces to create, which the restore creates with the rights of the requester,
  with the Tenant label and owner reference, only if the requester owns the Tenant;
- the resources the requester cannot create, which are not restored;
- the resources excluded by policy, such as Secrets in a transfer between Tenants.

### Phases

`Pending`, `Queued`, `DryRunInProgress`, `DryRunCompleted`, `InProgress`, `Completed`,
`PartiallyFailed` and `Failed`. `DryRunCompleted` is final: it is where a restore with `dryRun: true`
stops.

### Restore on another cluster

Backups found in the storage of the Tenant are mirrored into their origin namespace once it exists
in the Tenant. Create that namespace first, then restore from the mirrored `TenantBackup`.
See [backup data]({{< relref "/docs/concepts/backup-data" >}}).
