---
title: Platform administrators
weight: 31
description: Publish Velero instances and backup classes, the service frame Tenants work in.
---

Platform administrators publish the frame: which Velero servers exist and what each class of
service allows. They hold the `capsule-backup:platform-admin` ClusterRole, which manages
instances, classes and the policy of every Tenant, and reads the backups, schedules, restores and
transfers of every Tenant.

The complete manifests below are `examples/01-platform.yaml`.

{{< manifest "01-platform.yaml" >}}

## Velero instances

A `VeleroInstance` represents one Velero server (a shard) deployed with the official chart. About
20 to 25 Tenants fit on one instance.

| Field | Purpose |
| --- | --- |
| `namespace` | Namespace where the Velero server runs. Immutable. The namespace is reserved to the platform: Tenants never access it. |
| `capacity` | Maximum number of Tenants placed on the instance. Defaults to 25. |
| `cordoned` | No new Tenant is placed on the instance. Tenants already placed are kept. |
| `maxConcurrentOperations` | Maximum number of backups and restores in progress at once on the instance. Defaults to 4. Further operations are queued. |
| `repositoryKey` | Kopia repository password of the instance, read from OpenBao through ESO. When set, the addon manages the `velero-repo-credentials` Secret of the instance. |
| `labels` of the object | Matched by the `instanceSelector` of the classes. |

The status reports the Tenants placed on the instance, their number and the operations in flight.

```shell
kubectl get veleroinstances
kubectl get veleroinstance shard-1 -o jsonpath='{.status}'
```

To drain an instance for maintenance, set `cordoned: true`. New Tenants go elsewhere and existing
ones stay.

## Backup classes

A `TenantBackupClass` is the service frame, chosen by owners like a StorageClass. Every field has
a default, so an empty `spec` is a valid class.

| Section | Fields |
| --- | --- |
| `instanceSelector` | Label selector over the instances that may host the Tenants of the class. Empty selects every instance. |
| `retention` | `default` (720h) and `max` (2160h). |
| `scheduling` | `minInterval` between two runs (1h) and `maxSchedulesPerTenant` (10). |
| `concurrency` | `maxOperationsPerTenant` (2). |
| `storage` | `allowedModes` (`s3`), `defaultMode`, the platform object storage (`s3` or `openstack`), the per-Tenant `credentials` and the frame of `bringYourOwn` storage. |
| `secrets` | `allowedModes` (`include`, `esoOnly`, `exclude`) and `defaultMode` (`include`). |
| `volumes` | `allowedMethods` (`csiDataMover`, `fileSystem`, `none`), `defaultMethod` (`csiDataMover`), `resourcePolicy` and `itemOperationTimeout` (4h). |
| `hooks` | `allowed` (false) and `maxTimeout` (10m). |

The [storage guide]({{< relref "storage" >}}) explains the storage section in detail and the
[hooks guide]({{< relref "hooks" >}}) the hooks.

## Check that a Tenant is served

When a Tenant owner creates its policy, the addon places the Tenant and creates its storage
location. The policy reports the result:

```shell
kubectl get tenantbackuppolicies
kubectl describe tenantbackuppolicy acme
```

The `Ready` condition explains a failure with a reason such as `ClassNotFound`, `InvalidPolicy`,
`NoCapacity` or `InvalidStorage`: see [troubleshooting]({{< relref "troubleshooting" >}}).

## Operate

- Keep the egress of the Velero namespaces filtered: address checks cannot see a DNS change between
  two checks.
- Server-side encryption of the object store protects Kubernetes objects, including Secrets of the
  `include` mode. Set it in the `config` of the class storage when the Velero object store plugin
  supports it.
- Recreate a deleted Tenant under the same name yourself: its owners then restore its namespaces.
  See [backup data]({{< relref "/docs/concepts/backup-data" >}}).
