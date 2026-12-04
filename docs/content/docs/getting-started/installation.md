---
title: Installation
weight: 12
description: Install the addon with Helm and load its plugin into every shared Velero instance.
---

## Prerequisites

- Capsule 0.14 or 0.15, with Tenants and their owners configured.
- [cert-manager](https://cert-manager.io/), which issues the serving certificate of the
  admission webhooks.
- The [External Secrets Operator](https://external-secrets.io/) with a store backed by
  [OpenBao](https://openbao.org/). It delivers the repository key of each Velero instance and,
  on platform storage, the credentials of each Tenant.
- One or more Velero instances deployed with the official chart, running Velero 1.18.3 or later:
  the chart can default to an older release, so set `image.tag`. The first instance installs the
  Velero CRDs: install the following ones with `helm install --skip-crds`, or the CRDs conflict.
- For the volume contents of the Tenants, the instances need what Velero itself needs. The addon
  deploys none of it:
  - the node agent (`deployNodeAgent: true` in the Velero chart), for the `csiDataMover` and
    `fileSystem` volume methods;
  - for `csiDataMover`, the external-snapshotter CRDs and a CSI driver with a `VolumeSnapshotClass`
    labelled `velero.io/csi-volumesnapshot-class: "true"`.

  See the Velero documentation on [CSI snapshot data movement](https://velero.io/docs/main/csi-snapshot-data-movement/).
  Without them, backups still capture the Kubernetes objects, and a class can allow only
  `volumes.allowedMethods: [none]`.

## Install the addon

The release workflow publishes the chart to `ghcr.io/projectcapsule/charts` and signs it.

```shell
helm install capsule-addon-velero \
  oci://ghcr.io/projectcapsule/charts/capsule-addon-velero \
  --version <version> \
  --namespace capsule-system
```

From a checkout of the repository, install the local chart instead. Its `appVersion` is `0.0.0`:
point `image.tag` at an image you built (`task image:build:manager`) or published.

```shell
helm install capsule-addon-velero charts/capsule-addon-velero \
  --namespace capsule-system --set image.tag=<tag>
```

The chart installs the CRDs, the manager with its admission webhooks and the Tenant roles.
See the [chart values]({{< relref "/docs/reference/chart" >}}) for the options.

{{< callout context="caution" icon="outline/alert-triangle" >}}
The ServiceAccount of the addon may impersonate any user, group, ServiceAccount and UID: it
reads the conflicts of a restore and creates its namespaces as the requester. Treat it as you
would cluster-admin. It also lists Pods, metadata only, to check Velero hooks.
{{< /callout >}}

The webhooks guard the addon API and are a security barrier. The default failure policy is
`Fail`: keep it, or requests can bypass admission when the manager is down.

## Load the plugin into Velero

Add the plugin to every Velero instance with the values of the Velero chart:

```yaml
initContainers:
  - name: capsule-velero-plugin
    image: ghcr.io/projectcapsule/capsule-addon-velero-plugin:<version>
    volumeMounts:
      - name: plugins
        mountPath: /target
```

The plugin image has no shell. When the binary starts without the Velero plugin handshake, it
copies itself into `/target`, which is how the init container installs it. It registers the
`capsule.clastix.io/backup-scope` and `capsule.clastix.io/restore-scope` plugins.

The Velero ServiceAccount must be allowed to impersonate users, groups, ServiceAccounts and
UIDs, because the plugin replays each restored item as the requester. The default
cluster-admin binding of the Velero chart is enough.

## Verify

```shell
kubectl -n capsule-system rollout status deployment/capsule-addon-velero
kubectl get crds | grep backup.capsule.clastix.io
kubectl get clusterroles | grep capsule-backup
```

Then [publish the service frame]({{< relref "/docs/guides/platform-administrators" >}}).

## Install the kubectl plugin

`kubectl capsule-backup` is built from the same repository. Place the binary
`kubectl-capsule_backup` on your `PATH`: kubectl finds it as a plugin.

```shell
task build
install bin/kubectl-capsule_backup /usr/local/bin/
kubectl capsule-backup version
```
