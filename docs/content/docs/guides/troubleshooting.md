---
title: Troubleshooting
weight: 38
description: Read the conditions, phases and reasons that explain a stuck or refused operation.
---

Every object reports its state in `status`. Start with the conditions and the failure reason:

```shell
kubectl describe tenantbackuppolicy acme
kubectl capsule-backup describe backup before-upgrade -n acme-prod
kubectl capsule-backup describe restore clone -n acme-prod
```

The controllers also emit Kubernetes events on the objects.

## Policy

The `Ready` condition of a `TenantBackupPolicy` is `False` with one of these reasons.

| Reason | Meaning |
| --- | --- |
| `ClassNotFound` | The `TenantBackupClass` of `spec.className` does not exist. |
| `InvalidPolicy` | The policy does not fit the frame of its class. The message lists every violation. |
| `NoCapacity` | No instance selected by the class is uncordoned with free capacity. Add an instance, raise `capacity` or uncordon one. |
| `EndpointRefused` | The bring-your-own endpoint resolves to a refused address. The storage location is removed until it passes again. |
| `InvalidStorage` | The storage configuration of the Tenant could not be applied. The message names the cause. |
| `StorageUnavailable` | Velero reports the storage location as unavailable. The message comes from Velero. |
| `StorageValidating` | Velero is still validating the storage location (`Unknown`). |

## Backups and schedules

| Reason | Meaning |
| --- | --- |
| `OutOfScope` | A requested namespace is not part of the Tenant. |
| `PolicyViolation` | The request does not fit the effective policy, for example a retention above the class maximum. |
| `Queued` | A concurrency cap is reached. The backup waits for a free slot. |
| `StorageUnavailable` | The storage location of the Tenant is not usable yet. The backup stays `Pending` and is retried. |
| `InvalidStorage` | The bring-your-own endpoint resolves to a refused address. |
| `TenantMismatch` | The Velero backup belongs to another Tenant. |
| `HooksNotAllowed` | A Pod in the scope declares Velero hooks the Tenant may not use. The message names the Pod and the annotation. |

A schedule in the phase `Failed` with the reason `HooksNotAllowed` is paused in Velero until the Pods
that declare hooks outside the frame are fixed: see [hooks]({{< relref "hooks" >}}). Other reasons
of a schedule are `InvalidSchedule`, `TooFrequent`, `OutOfScope` and `PolicyViolation`.

## Restores

| Reason | Meaning |
| --- | --- |
| `OutOfScope` | A target namespace is not part of the Tenant. |
| `TenantMismatch` | The backup does not belong to the Tenant its storage location says. |
| `TransferNotOffered` | The transfer is not offered to the Tenant, or it is expired or invalid. |
| `NotAnOwner` | Only an owner of the receiving Tenant can accept a transfer. |
| `NamespaceCreationDenied` | A target namespace is missing and the requester is not an owner, or the Tenant is cordoned. |
| `NamespaceQuotaExceeded` | The namespaces to create do not fit the namespace quota of the Tenant. |
| `InvalidStorage` | The bring-your-own endpoint resolves to a refused address. |

## Admission refusals

Admission errors come back from `kubectl apply` directly and name the rule. The usual ones are a
namespace outside the Tenant, a missing right on a namespace in scope (the webhook runs a
SubjectAccessReview as you), a spec outside the class frame and hooks that are not enabled.
