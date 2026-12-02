---
title: Transfers
weight: 36
description: Move a backup to another Tenant with the consent of an owner of that Tenant.
---

A transfer lets a Tenant share a backup with another Tenant on the same cluster. It takes two
steps by two sets of owners, and nothing moves until the second one.

1. **Offer.** An owner of the source Tenant creates a `TenantBackupTransfer` next to the backup.
2. **Accept.** An owner of the receiving Tenant creates a `TenantRestore` that references the
   transfer. Only an owner can accept.

The manifests are in `examples/02-owner.yaml` (the offer) and `examples/03-user.yaml` (the
acceptance, `from-acme`).

```yaml
apiVersion: backup.capsule.clastix.io/v1alpha1
kind: TenantBackupTransfer
metadata:
  name: to-beta
  namespace: acme-prod
spec:
  backupName: before-upgrade
  targetTenant: beta
  includeSecrets: false
  validFor: 72h
```

```shell
kubectl capsule-backup create transfer to-beta -n acme-prod --backup before-upgrade --to-tenant beta
kubectl capsule-backup create restore from-acme -n beta-prod \
  --from-transfer acme-prod/to-beta --namespace-mapping acme-prod:beta-prod
```

| Field | Purpose |
| --- | --- |
| `backupName` | The `TenantBackup` offered, in the same namespace. |
| `targetTenant` | The Tenant the backup is offered to. |
| `includeSecrets` | Secrets are excluded from any transfer, unless this is true. |
| `validFor` | How long the offer stays valid. Defaults to 168h. |

The transfer phase is `Pending`, `Offered`, `Expired` or `Invalid`, and its status lists the
acceptances. The restore of the receiving Tenant is checked like any other: it runs with the
rights of the accepting owner, only into namespaces of the receiving Tenant. RoleBindings are never
transferred between Tenants.

An offer that is not valid, expired or aimed at another Tenant is refused with the reason
`TransferNotOffered`, and a requester that does not own the receiving Tenant with `NotAnOwner`.
