---
title: Storage
weight: 32
description: The three storage modes, the credentials of each Tenant and bring-your-own storage.
---

Each Tenant has its own Velero `BackupStorageLocation`, with credentials limited to its bucket.
The storage mode decides where the bucket is. The addon does not create buckets nor credentials:
provision the bucket of a Tenant, and its credentials in OpenBao, before its owner picks the class.

| Mode | Where | Credentials |
| --- | --- | --- |
| `s3` | A bucket per Tenant on the platform object storage, through the generic S3 API. | Read from OpenBao by ESO. |
| `openstack` | A Swift container per Tenant, through the native OpenStack provider. | Read from OpenBao by ESO. |
| `bringYourOwn` | An S3-compatible storage the Tenant provides. | A Secret of the Tenant. |

The class lists the modes it allows in `storage.allowedModes` and the one used when the owner
chooses none in `storage.defaultMode`.

## Platform storage

For `s3` and `openstack` the class describes the storage once, with templates rendered per
Tenant. The templates know `.Tenant` and `.Instance`.

```yaml
apiVersion: backup.capsule.clastix.io/v1alpha1
kind: TenantBackupClass
metadata:
  name: swift
spec:
  storage:
    allowedModes: [s3, openstack]
    defaultMode: openstack
    openstack:
      provider: community.openstack.org/openstack
      bucketTemplate: "capsule-{{ .Tenant }}"
    credentials:
      secretStoreRef:
        kind: ClusterSecretStore
        name: openbao
      remoteKey: "capsule-velero/tenants/{{ .Tenant }}/storage"
      property: cloud
```

| Field | Purpose |
| --- | --- |
| `provider` | Velero object store provider, for example `velero.io/aws`. |
| `bucketTemplate` | Name of the bucket or Swift container. Defaults to `{{ .Tenant }}`. |
| `prefix` | Prefix inside the bucket. |
| `config` | Provider configuration of the storage location, such as `region`, `s3Url` or `s3ForcePathStyle`. |
| `caCert` | CA bundle of the endpoint. |

`credentials` makes ESO read the credentials of each Tenant from OpenBao. The remote key is a
template too, so that every Tenant gets credentials limited to its own bucket. `refreshInterval`
sets how often ESO refreshes them, one hour by default.

## Bring your own storage

When the class allows `bringYourOwn`, an owner can use an S3-compatible service of its own. The
policy holds the endpoint and a reference to a Secret of the Tenant.

```yaml
apiVersion: backup.capsule.clastix.io/v1alpha1
kind: TenantBackupPolicy
metadata:
  name: acme
spec:
  className: standard
  storage:
    mode: bringYourOwn
    bringYourOwn:
      endpoint: https://s3.acme.example.com
      bucket: acme-backups
      region: eu-central-1
      credentialsSecretRef:
        namespace: acme-prod
        name: backup-credentials
        key: cloud
```

The Secret must be in a namespace of the Tenant. The key holds the credentials file and defaults
to `cloud`. The policy can also carry a `caCert` for the endpoint and a `prefix`.

The endpoint is a network pivot: a Tenant could point it at an internal service. The addon
therefore applies these rules:

- The endpoint must use HTTPS.
- It must resolve to public addresses at admission. Private, loopback, link-local and other
  special-purpose addresses are refused, unless the class lists them in
  `storage.bringYourOwn.allowedCIDRs`. `deniedCIDRs` are refused even when public.
- The addresses are checked again every 10 minutes and before every backup and restore.
- An endpoint that resolves to a refused address gets the storage location of the Tenant removed, so
  that Velero stops connecting to it, until it passes again. The policy reports `EndpointRefused`.

```yaml
apiVersion: backup.capsule.clastix.io/v1alpha1
kind: TenantBackupClass
metadata:
  name: byo
spec:
  storage:
    allowedModes: [bringYourOwn]
    defaultMode: bringYourOwn
    bringYourOwn:
      provider: velero.io/aws
      allowedCIDRs: ["10.20.0.0/16"]
      deniedCIDRs: ["10.20.99.0/24"]
```

Also filter the egress of the Velero namespaces: a DNS change between two checks is invisible.
