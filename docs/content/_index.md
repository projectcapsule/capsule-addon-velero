---
title: Capsule Velero Addon
weight: 1
description: Self-service backup and restore for Capsule Tenants on shared Velero instances, without cluster-admin privileges.
---

## What is the Velero addon?

Velero needs cluster-admin privileges, so it cannot be handed to the users of a shared
cluster. The addon lets [Capsule](https://projectcapsule.dev/) Tenants declare backups,
schedules and restores in their own namespaces, and runs them on the
[Velero](https://velero.io) instance the Tenant is placed on. Tenants never talk to Velero.

```mermaid
flowchart LR
  user[Tenant user] -->|TenantBackup, TenantSchedule, TenantRestore| admission[Admission webhooks<br/>first barrier]
  admission --> controller[Controller<br/>second barrier]
  controller -->|Velero orders| velero[Shared Velero instance]
  velero --> plugin[Velero plugin<br/>second barrier]
  plugin --> bucket[(Bucket of the Tenant)]
```

Each request passes two independent barriers: admission, then the controller and the
Velero plugin, which re-derive every check instead of trusting admission. Each Tenant
has its own storage location and credentials, limited to its bucket.

## Part of Project Capsule

The addon is developed under the [Project Capsule](https://projectcapsule.dev/)
umbrella. Capsule is a [CNCF Sandbox project](https://www.cncf.io/projects/capsule/).
It targets Capsule 0.14 and 0.15, Velero 1.18.3 or later and Kubernetes 1.35 to 1.37.
