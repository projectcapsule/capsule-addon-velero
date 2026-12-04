---
title: Velero hooks
weight: 34
description: Let Tenants run commands around backups and restores, within a frame.
---

Velero reads hooks from the annotations of Pods and runs them with its own rights, which is a way
around the rights of the Tenant. The addon therefore refuses hooks unless the platform and the
Tenant owners both enable them.

## Enable hooks

1. The platform administrator allows them in the class, with a maximum timeout:

   ```yaml
   apiVersion: backup.capsule.clastix.io/v1alpha1
   kind: TenantBackupClass
   metadata:
     name: standard
   spec:
     hooks:
       allowed: true
       maxTimeout: 10m
   ```

2. The Tenant owners enable them in the policy with `enableHooks: true`.

When the class does not allow hooks, any hook annotation is refused at admission.

## What is allowed

Hooks are declared with the Velero annotations on Pods and on the Pod templates of workloads, for
example `hook.backup.velero.io/command` and `hook.restore.velero.io/command`.

- The user needs the right `create pods/exec` on the namespace.
- The hooks must be enabled by both the class and the policy.
- A `timeout` annotation must not exceed the class `maxTimeout`.
- Init restore hooks (`init.hook.restore.velero.io/`) are always refused: they inject containers.

## Second barrier

Hooks can also appear after a backup was admitted, for example by editing a Pod. A backup is
therefore refused while a Pod in its scope declares backup hooks outside the frame (reason
`HooksNotAllowed`). A schedule goes to the phase `Failed` with that reason and its Velero schedule
is paused instead, and checked again every 5 minutes. When restoring, the Velero plugin refuses
Pods whose restore hooks are outside the frame of the receiving Tenant.

The validation of the hooks declared on Pods and workloads is a separate webhook,
`webhooks.hooks`, enabled by default in the chart.
