---
title: Policy model
weight: 21
description: How the class, the owner policy and the request narrow each other.
---

Policy narrows from the top down. Each level can only restrict what the level above allows.

```mermaid
flowchart TD
  class[TenantBackupClass<br/>platform administrator] --> policy[TenantBackupPolicy<br/>Tenant owner] --> request[TenantBackup, TenantSchedule, TenantRestore<br/>Tenant user]
```

| Setting | Class (frame) | Owner policy | Request |
| --- | --- | --- | --- |
| Retention | `retention.default` and `retention.max` | `retention`, up to the maximum | `ttl`, up to the maximum |
| Storage | `storage.allowedModes` and `defaultMode` | `storage.mode` among the allowed modes | Fixed by the policy |
| Secrets | `secrets.allowedModes` and `defaultMode` | `secrets.mode` and per-namespace overrides | `secretsMode` can narrow; widening needs the `secrets-widen` role |
| Volumes | `volumes.allowedMethods` and `defaultMethod` | `volumeMethod` among the allowed methods | `volumeMethod` among the allowed methods |
| Hooks | `hooks.allowed` and `maxTimeout` | `enableHooks`, only if allowed | Pods declare hooks within the frame |
| Frequency | `scheduling.minInterval` and `maxSchedulesPerTenant` | | Schedules respect both |
| Concurrency | `concurrency.maxOperationsPerTenant` | | Operations beyond the cap are queued |

When the owner leaves a value empty, the class default applies. The admission webhook refuses a
policy that does not fit its class, and the controller validates it again before it places the
Tenant: a policy that does not fit gets a `Ready` condition `False` with the reason
`InvalidPolicy`.

## Classes are chosen like StorageClasses

`TenantBackupPolicy.spec.className` names a `TenantBackupClass`. A class can select the instances
that may host its Tenants with `instanceSelector`, a label selector over `VeleroInstance`
objects. An empty selector selects every instance.

## Placement

When a policy becomes ready, the controller places the Tenant on a Velero instance: among the
instances the class selects, that are not cordoned and have free capacity, the least loaded
relative to its capacity. Ties are broken by name, so placement is deterministic. When no
instance fits, the policy is not ready with the reason `NoCapacity`.

Placed Tenants stay where they are when an instance is cordoned. The instance lists them in its
status.

## Concurrency

Two caps apply. A Tenant never runs more than `maxOperationsPerTenant` backups and restores at
once, and an instance never runs more than `maxConcurrentOperations`. Further operations wait in
the `Queued` phase.
