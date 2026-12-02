---
title: Tenant owners
weight: 33
description: Choose and narrow the class of a Tenant, and offer backups to other Tenants.
---

Owners of a Tenant manage its `TenantBackupPolicy` with the `capsule-backup:tenant-policy-editor`
ClusterRole. The admission webhook restricts every user to the policies of the Tenants it owns. The
chart binds the role to the groups listed in `rbac.tenantOwnerGroups`.

## The policy

The policy is cluster scoped and **named after the Tenant**. It names a class and narrows it.

{{< manifest "02-owner.yaml" >}}

| Field | Purpose |
| --- | --- |
| `className` | The `TenantBackupClass` to use (required). |
| `storage` | Storage mode, and the details of bring-your-own storage. See [storage]({{< relref "storage" >}}). Empty means the class default. |
| `retention` | Default retention of the backups, up to the class maximum. Empty means the class default. |
| `volumeMethod` | Default volume method. Empty means the class default. |
| `secrets.mode` | Tenant-wide Secrets mode. Empty means the class default. |
| `secrets.namespaceOverrides` | The mode of specific namespaces, overriding the Tenant-wide one. |
| `secrets.unrebuildable` | In `esoOnly` mode: `warn` flags a Secret ESO cannot rebuild with a warning of the backup, `deny` makes it an error: the backup ends `PartiallyFailed` without that Secret. Defaults to `warn`. |
| `enableHooks` | Enables Velero hooks for the Tenant, if the class allows them. |

The status shows the instance the Tenant is placed on, its storage location and storage mode.

```shell
kubectl get tbp acme
```

Deleting a policy keeps the backups in the storage of the Tenant.

## Delegate to the Tenant users

Owners hold the `owner` bundle through Capsule's `admin` role, because the chart aggregates it into
`admin` (`rbac.aggregateToAdmin`). They can therefore bind any of the
[unit roles]({{< relref "roles" >}}) to their users, in their namespaces:

```shell
kubectl create rolebinding backup-operators -n acme-prod \
  --clusterrole=capsule-backup:operator --group=acme-developers
```

## Offer a backup to another Tenant

Only owners offer the backups of their Tenant. A transfer is an offer: it happens only if an owner
of the receiving Tenant accepts it. See [transfers]({{< relref "transfers" >}}).
