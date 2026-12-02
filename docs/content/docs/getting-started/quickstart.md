---
title: Quickstart
weight: 13
description: From an empty platform to a restored namespace in five steps.
---

This walk-through follows the manifests of the `examples/` directory. It assumes the
addon is [installed]({{< relref "installation" >}}), a Velero instance runs in the namespace
`velero-shard-1`, a Capsule Tenant `acme` exists with the namespaces `acme-prod` and `acme-dev`,
and a `ClusterSecretStore` named `openbao` serves the repository key of the instance and the
credentials of the Tenant. The bucket `capsule-acme` exists: the addon does not create buckets.

## 1. Publish the service frame

A platform administrator declares one Velero instance and one class. Adapt `s3Url` and the keys of
the secret store to your object storage.

{{< manifest "01-platform.yaml" >}}

```shell
kubectl apply -f examples/01-platform.yaml
kubectl get veleroinstances,tenantbackupclasses
```

## 2. Choose a class for the Tenant

An owner of `acme` creates the policy, named after the Tenant. The addon places the Tenant on
an instance selected by the class and creates its storage location.

```shell
kubectl apply -f examples/02-owner.yaml
kubectl get tenantbackuppolicy acme
```

The policy is ready when its `Ready` condition is `True`. The columns show the instance and
storage mode the Tenant was placed on.

## 3. Back up

An owner of `acme`, or a user holding the `operator` [role]({{< relref "/docs/guides/roles" >}}) in both
namespaces, backs up the two namespaces of the Tenant and waits for the result.

```shell
kubectl capsule-backup create backup before-upgrade -n acme-prod \
  --include-namespaces acme-prod,acme-dev --wait
kubectl capsule-backup get backups -n acme-prod
```

## 4. Check a restore with a dry run

Run steps 4 and 5 as an owner of `acme`. They restore into `acme-staging`, which does not exist yet,
and only owners restore into namespaces that do not exist, even with a dry run. A user who is not an
owner restores into existing namespaces.

```shell
kubectl capsule-backup create restore clone -n acme-prod --from-backup before-upgrade \
  --include-namespaces acme-prod --namespace-mapping acme-prod:acme-staging --dry-run --wait
kubectl capsule-backup describe restore clone -n acme-prod
```

The backup holds two namespaces. A restore takes all of them unless `--include-namespaces`
narrows it, and a namespace without a mapping is restored in place: here `acme-dev`, whose
objects would be reported as conflicts. The report lists the objects already present in the
targets, the namespaces that will be created and the resources you cannot create.

## 5. Restore

Restores are immutable: create a new one, without `--dry-run`, to restore for real.

```shell
kubectl capsule-backup create restore clone-for-real -n acme-prod --from-backup before-upgrade \
  --include-namespaces acme-prod --namespace-mapping acme-prod:acme-staging --on-conflict Abort --wait
kubectl get pods -n acme-staging
```

`acme-staging` did not exist: the restore created it, with the rights of the requester, and Capsule
adopted it into the Tenant.

The same objects can be declared in YAML, which is how GitOps tooling uses the API:

{{< manifest "03-user.yaml" >}}

## Next steps

- [Platform administrators]({{< relref "/docs/guides/platform-administrators" >}})
- [Tenant owners]({{< relref "/docs/guides/tenant-owners" >}})
- [Back up and restore]({{< relref "/docs/guides/backup-and-restore" >}})
