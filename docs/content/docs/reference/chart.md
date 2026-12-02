---
title: Chart values
weight: 43
description: Helm values of the capsule-addon-velero chart.
---

Install the chart as described in the [installation]({{< relref "/docs/getting-started/installation" >}}).

| Value | Default | Description |
| --- | --- | --- |
| `replicaCount` | `1` | Number of manager replicas. |
| `image.repository` | `ghcr.io/projectcapsule/capsule-addon-velero` | Image of the manager. |
| `image.tag` | `""` | Overrides the image tag, whose default is the chart `appVersion`. |
| `image.pullPolicy` | `IfNotPresent` | Pull policy. |
| `imagePullSecrets` | `[]` | Pull secrets. |
| `nameOverride`, `fullnameOverride` | `""` | Overrides of the resource names. |
| `serviceAccount.create`, `.automount`, `.annotations`, `.name` | `true`, `true`, `{}`, `""` | The ServiceAccount of the manager. |
| `podAnnotations`, `podSecurityContext`, `securityContext` | | Pod settings. The defaults run as non-root with a read-only root filesystem and no capabilities. |
| `resources` | 100m CPU and 128Mi memory requested, 512Mi memory limit | Resources of the manager. |
| `livenessProbe`, `readinessProbe` | `/healthz`, `/readyz` | Probes, served on `healthProbeBindPort`. |
| `nodeSelector`, `tolerations`, `affinity` | | Scheduling. |
| `extraArgs` | `[]` | Extra arguments of the manager. |
| `metricsBindPort` | `8080` | Port of the metrics endpoint. |
| `healthProbeBindPort` | `8081` | Port of the health probes. |
| `maxConcurrentReconciles` | `4` | Concurrent reconciliations of backups, schedules and restores. |
| `webhooks.port` | `9443` | Port of the admission webhooks. |
| `webhooks.failurePolicy` | `Fail` | Failure policy of the webhooks guarding the addon API. They are a security barrier: keep `Fail`. |
| `webhooks.hooks.enabled` | `true` | Validate the Velero hooks declared on Pods and workloads of Tenant namespaces. |
| `webhooks.hooks.failurePolicy` | `Fail` | Failure policy of that webhook. |
| `webhooks.certManager.enabled` | `true` | Issue the serving certificate with cert-manager. |
| `webhooks.certManager.issuerRef` | `{}` | Existing issuer. A self-signed one is created when empty. |
| `rbac.tenantOwnerGroups` | `[projectcapsule.dev]` | Groups of the Capsule users allowed to manage the `TenantBackupPolicy` of the Tenants they own. Set it to the user groups of your Capsule configuration. |
| `rbac.aggregateToAdmin` | `true` | Aggregate the owner-level backup rights into the built-in `admin` ClusterRole that Capsule binds to Tenant owners. |
