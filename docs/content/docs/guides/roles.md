---
title: Roles
weight: 37
description: The ClusterRoles the chart installs, and how owners delegate them.
---

The chart installs fourteen unit ClusterRoles, four aggregated roles that bundle them and two
roles for administration. Bind them with a `RoleBinding` in the namespaces of a Tenant.

## Unit roles

| Role | Rights |
| --- | --- |
| `capsule-backup:backups-view` | Get, list and watch `tenantbackups`. |
| `capsule-backup:backups-create` | Create `tenantbackups`. |
| `capsule-backup:backups-delete` | Delete `tenantbackups`, which deletes their data. |
| `capsule-backup:schedules-view` | Get, list and watch `tenantschedules`. |
| `capsule-backup:schedules-edit` | Create, update and patch `tenantschedules`. |
| `capsule-backup:schedules-delete` | Delete `tenantschedules`. |
| `capsule-backup:restores-view` | Get, list and watch `tenantrestores`. |
| `capsule-backup:restores-create` | Create `tenantrestores`. |
| `capsule-backup:restores-delete` | Delete `tenantrestores`. |
| `capsule-backup:restores-overwrite` | The `overwrite` verb on `tenantrestores`: restore with `existingResourcePolicy: update`. |
| `capsule-backup:secrets-widen` | The `widen` verb on `tenantbackups/secrets`: widen the Secrets mode of a backup. |
| `capsule-backup:transfers-view` | Get, list and watch `tenantbackuptransfers`. |
| `capsule-backup:transfers-manage` | Create and delete `tenantbackuptransfers`. |
| `capsule-backup:transfers-accept` | The `accept` verb on `tenantbackuptransfers`: accept a transfer through a restore. |

## Aggregated roles

| Role | Contains |
| --- | --- |
| `capsule-backup:viewer` | The `view` roles of backups, schedules, restores and transfers. |
| `capsule-backup:operator` | `viewer`, plus `backups-create`, `schedules-edit` and `restores-create`. |
| `capsule-backup:maintainer` | `operator`, plus `backups-delete`, `schedules-delete`, `restores-delete`, `restores-overwrite` and `secrets-widen`. |
| `capsule-backup:owner` | `maintainer`, plus `transfers-manage` and `transfers-accept`. |

Each unit role carries the labels `backup.capsule.clastix.io/aggregate-to-<bundle>` of the bundles
it belongs to.

## Delegation by owners

The `owner` bundle aggregates into the built-in `admin` ClusterRole, which Capsule binds to Tenant
owners in their namespaces. Owners therefore hold every right they delegate, and can bind any
unit or aggregated role to their users. Set `rbac.aggregateToAdmin: false` to turn this off.

```shell
kubectl create rolebinding backup-viewers -n acme-prod \
  --clusterrole=capsule-backup:viewer --group=acme-support
```

## Administration roles

| Role | Rights |
| --- | --- |
| `capsule-backup:tenant-policy-editor` | Manage `tenantbackuppolicies` and read `tenantbackupclasses`. Bound to the groups of `rbac.tenantOwnerGroups`. The webhook restricts each user to the policies of the Tenants it owns. |
| `capsule-backup:platform-admin` | Every verb on `veleroinstances`, `tenantbackupclasses` and `tenantbackuppolicies`, and read access to the backups, schedules, restores and transfers of every Tenant. |
