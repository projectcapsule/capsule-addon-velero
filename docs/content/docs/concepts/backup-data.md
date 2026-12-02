---
title: Backup data
weight: 23
description: Retention, deletion, synchronization and encryption of Tenant backups.
---

## Retention and deletion

Backups expire with their retention, bounded by the class maximum. The expiration is in the
`status.expiration` field of the `TenantBackup`.

- Deleting a `TenantBackup` deletes its data.
- Deleting a namespace does not delete its backups.
- Deleting a Tenant with its namespaces keeps the backups in the storage until they expire.
  They are mirrored again as `TenantBackup` objects when the namespace comes back in the same
  Tenant.
- Deleting a `TenantBackupPolicy` keeps the data too.

A deleted Tenant must be re-created, under the same name, by a platform administrator. Its owners
then restore its namespaces.

## Mirrored backups

A `TenantBackup` has an origin in its status: `Manual` for a backup requested by a user,
`Schedule` for a backup started by a `TenantSchedule`, and `Synced` for a backup found in the
storage of the Tenant, for example one made on another cluster.

Backups found in the storage of a Tenant are mirrored into their origin namespace once it exists
in the Tenant. To restore on a new cluster, create that namespace first. A synced backup is trusted
only when read from the storage location of the Tenant it claims to belong to.

## Encryption

Volume contents are encrypted by Kopia with the repository key of the Velero instance.

{{< callout context="caution" icon="outline/alert-triangle" >}}
Kubernetes objects, including the Secrets of the `include` mode, are written to the bucket
unencrypted. Rely on the server-side encryption of the object store, set in the `config` of the
class storage when the Velero object store plugin supports it.
{{< /callout >}}

Version 1 has one repository key per Velero instance, read from OpenBao. A per-Tenant key is not
implemented yet.

## Secrets

The class and the policy decide which application Secrets leave the cluster:

| Mode | Effect |
| --- | --- |
| `include` | Secrets are backed up, protected by the server-side encryption of the bucket. |
| `esoOnly` | Only `ExternalSecret` definitions are backed up. ESO regenerates the values from OpenBao. |
| `exclude` | No Secret is backed up. |

In every mode, Secrets regenerated automatically (ESO, cert-manager) are replaced by their source
definition, and ServiceAccount tokens are never backed up. In `esoOnly` mode, the policy field
`secrets.unrebuildable` decides what happens to a Secret ESO cannot rebuild, which is never backed
up: `warn` counts a warning in the backup, and `deny` an error, so that the backup ends
`PartiallyFailed`.

## Volumes

| Method | Effect |
| --- | --- |
| `csiDataMover` | A CSI snapshot is copied by the Kopia data mover into the storage of the Tenant, so the backup survives the loss of the primary storage. This is the default. |
| `fileSystem` | A file-by-file copy, for volumes without snapshot support. |
| `none` | Volume contents are not backed up. |

The class can name a Velero resource policies ConfigMap in `volumes.resourcePolicy`, present in the
namespace of every selected instance, to fall back to the file-system copy for drivers without
snapshot support. `volumes.itemOperationTimeout` bounds asynchronous operations such as data mover
uploads, four hours by default.
