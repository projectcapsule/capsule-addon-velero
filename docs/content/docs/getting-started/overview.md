---
title: Overview
weight: 11
description: What the addon does, who uses it and how its APIs fit together.
---

The Velero addon gives the users of a shared cluster self-service backup and restore,
without the cluster-admin privileges Velero requires. Tenants declare what they want
in their namespaces. The addon checks every request, translates it into Velero orders
and runs it on the Velero instance the Tenant is placed on.

Each Tenant has its own storage location and credentials, limited to its bucket. The
credentials are read from OpenBao through the External Secrets Operator (ESO) on the
platform storage, or copied from a Secret of the Tenant on storage it provides.

## Who does what

| Role | Works with | Purpose |
| --- | --- | --- |
| Platform administrator | `VeleroInstance`, `TenantBackupClass` | Publishes the shared Velero servers and the service frame: retention, frequency, concurrency, storage, Secrets, volumes and hooks. |
| Tenant owner | `TenantBackupPolicy`, `TenantBackupTransfer` | Chooses a class for the Tenant and narrows it. Offers backups to other Tenants. |
| Tenant user | `TenantBackup`, `TenantSchedule`, `TenantRestore` | Backs up and restores namespaces of the Tenant. |

Each level only narrows the level above: class, then owner policy, then request. See
the [policy model]({{< relref "/docs/concepts/policy" >}}).

## Components

| Binary | Role |
| --- | --- |
| `manager` | Controllers and admission webhooks. |
| `velero-plugin` | Velero plugin that enforces the scope of every backup and restore inside Velero. It runs as an init container of each Velero instance. |
| `kubectl-capsule_backup` | The `kubectl capsule-backup` plugin for everyday command-line use. |

## APIs

All kinds belong to `backup.capsule.clastix.io/v1alpha1`.

| Kind | Scope | Short name | Purpose |
| --- | --- | --- | --- |
| `VeleroInstance` | Cluster | | A shared Velero server (shard), its capacity and its repository key. |
| `TenantBackupClass` | Cluster | | The service frame published by platform administrators. |
| `TenantBackupPolicy` | Cluster, named after the Tenant | `tbp` | The class chosen for the Tenant, narrowed. |
| `TenantBackup` | Namespaced | `tb` | An on-demand backup. Scheduled and storage-synced backups appear as mirrored `TenantBackup` objects. |
| `TenantSchedule` | Namespaced | `ts` | A recurring backup. |
| `TenantRestore` | Namespaced | `tr` | A restore, always preceded by a dry run that lists conflicts. |
| `TenantBackupTransfer` | Namespaced | | The offer of a backup to another Tenant. |

The [generated API reference]({{< relref "/docs/reference/api" >}}) lists every field.

## Supported versions

Capsule 0.14 and 0.15, Velero 1.18.3 or later and Kubernetes 1.35 to 1.37. The tests run against
Kubernetes 1.36. The reference environment is OpenStack Epoxy, with Cinder CSI and
S3-compatible Swift.

## Status

This is version 1 of the delivery path: backup and restore into the same namespace, another
namespace, another Tenant on the same cluster, or the same Tenant on another cluster. It has
one repository key per Velero instance, a declarative API and a kubectl plugin.

Not implemented yet: a per-Tenant encryption key and key-generation migration (version 1.x,
which needs Velero PR #10451), cross-Tenant restore on another cluster and a Headlamp interface
(version 2), self-service re-creation of a deleted Tenant, recovery quota allowance,
notifications, automatic restore tests and per-Tenant metrics.

Continue with the [installation]({{< relref "installation" >}}) and the
[quickstart]({{< relref "quickstart" >}}).
