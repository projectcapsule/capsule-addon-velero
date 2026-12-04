---
title: Isolation model
weight: 22
description: The two independent barriers that keep Tenants apart, and the risks each one covers.
---

Every Tenant-isolation rule is enforced by two independent barriers. A request must pass both,
and neither trusts the other: each re-derives what it checks.

- **First barrier: admission.** The validating webhooks of the manager check requests when they
  are created.
- **Second barrier: the controller and the Velero plugin.** The controller derives the scope of
  every operation from the Tenant status. The plugin, running inside Velero, checks every item
  against that scope.

```mermaid
flowchart LR
  request[Request] --> first{{First barrier<br/>admission webhooks}}
  first --> controller{{Second barrier<br/>controller: scope from the Tenant status}}
  controller --> velero[Velero]
  velero --> plugin{{Second barrier<br/>plugin: every item checked}}
```

## How isolation is enforced

| Risk | First barrier | Second barrier |
| --- | --- | --- |
| Reaching another Tenant's data | Admission: namespaces must belong to the Tenant, and the requester needs the right on every namespace in scope (SubjectAccessReview). | The controller derives the scope from the Tenant status. The plugin checks every item against the scope and, independently, the Tenant label and owner reference of its namespace. |
| Forged backup metadata in a Tenant-controlled bucket | Synced backups are trusted only when read from the storage location of the Tenant they claim. | The restore controller checks the same before any restore. |
| A restore granting more than the requester holds | The dry run reads conflicts with the requester's rights, and resources it cannot create are excluded. Missing namespaces are created only for Tenant owners, by impersonating them, with the Tenant label and owner reference: Capsule adopts them and applies every rule of a namespace created by an owner. | The plugin replays each restored item as a server-side dry-run create as the requester: RBAC and every admission rule, Capsule's included, apply. |
| Bypassing rights through a hook | Declaring Velero hooks on Pods or workload templates requires `create pods/exec`, a policy enabling hooks and a timeout within the class. Init restore hooks, which inject containers, are refused. | A backup is refused while a Pod in its scope declares backup hooks outside that frame. A schedule fails and its Velero schedule is paused instead, and checked again every 5 minutes. The plugin refuses restored Pods whose restore hooks are outside the frame of the receiving Tenant. |
| Network pivot through bring-your-own storage | HTTPS only. The endpoint must resolve to public addresses, or allowed CIDRs, at admission. | Checked again every 10 minutes and before every backup and restore. An endpoint resolving to a refused address gets the Tenant's storage location removed, so that Velero stops connecting to it, until it passes again. |
| Saturation by one Tenant | Per-Tenant concurrency and schedule frequency caps. | Per-instance concurrency cap and spread across instances. |

{{< callout context="caution" icon="outline/alert-triangle" >}}
The address checks cannot see a DNS change between two of them. Filter the egress of the Velero
namespaces as well.
{{< /callout >}}

## What is never backed up or restored

Regenerated objects are never backed up nor restored:

- ServiceAccount tokens.
- Secrets managed by ESO or cert-manager, because their sources are backed up instead.
- Objects Capsule distributes.

RoleBindings are never transferred between Tenants, and Secrets only on explicit request.

## Restores run with the rights of the requester

The addon records the identity of the requester at admission. A restore reads its conflicts, creates
its missing namespaces and replays every item as that identity, so a restore never grants more than
the requester could create by hand. This is why the manager and the Velero ServiceAccount may
impersonate users: see the [installation]({{< relref "/docs/getting-started/installation" >}}).

## Barriers in the code

When you change a check in one barrier, find its counterpart in the other and keep them
independent. The webhooks live in `internal/webhooks`, the controllers in `internal/controllers`
and the plugin in `internal/plugin`. `internal/translate` is pure: it receives an already enforced
scope, and enforcement lives in its callers.
