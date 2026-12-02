---
title: API reference
weight: 41
description: Generated reference for the backup.capsule.clastix.io APIs of the Capsule Velero addon.
---

Packages:

- [backup.capsule.clastix.io/v1alpha1](#backupcapsuleclastixiov1alpha1)

# backup.capsule.clastix.io/v1alpha1

Resource Types:

- [VeleroInstance](#veleroinstance)

- [TenantBackupClass](#tenantbackupclass)

- [TenantBackupPolicy](#tenantbackuppolicy)

- [TenantBackup](#tenantbackup)

- [TenantSchedule](#tenantschedule)

- [TenantRestore](#tenantrestore)

- [TenantBackupTransfer](#tenantbackuptransfer)




## VeleroInstance
<sup><sup>[↩ Parent](#backupcapsuleclastixiov1alpha1 )</sup></sup>






VeleroInstance declares a Velero server shared by several Tenants.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
      <td><b>apiVersion</b></td>
      <td>string</td>
      <td>backup.capsule.clastix.io/v1alpha1</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b>kind</b></td>
      <td>string</td>
      <td>VeleroInstance</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b><a href="https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.27/#objectmeta-v1-meta">metadata</a></b></td>
      <td>object</td>
      <td>Refer to the Kubernetes API documentation for the fields of the `metadata` field.</td>
      <td>true</td>
      </tr><tr>
        <td><b><a href="#veleroinstancespec">spec</a></b></td>
        <td>object</td>
        <td>
          VeleroInstanceSpec describes a shared Velero server (a shard) run by the platform.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#veleroinstancestatus">status</a></b></td>
        <td>object</td>
        <td>
          VeleroInstanceStatus is the observed state of a VeleroInstance.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### VeleroInstance.spec
<sup><sup>[↩ Parent](#veleroinstance)</sup></sup>



VeleroInstanceSpec describes a shared Velero server (a shard) run by the platform.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>namespace</b></td>
        <td>string</td>
        <td>
          Namespace where the Velero server of this instance runs.
The namespace is reserved to the platform: Tenants never access it.<br/>
          <br/>
            <i>Validations</i>:<li>self == oldSelf: namespace is immutable</li>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>capacity</b></td>
        <td>integer</td>
        <td>
          Maximum number of Tenants placed on this instance.<br/>
          <br/>
            <i>Format</i>: int32<br/>
            <i>Default</i>: 25<br/>
            <i>Minimum</i>: 1<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>cordoned</b></td>
        <td>boolean</td>
        <td>
          When cordoned, no new Tenant is placed on this instance; Tenants already placed are kept.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>maxConcurrentOperations</b></td>
        <td>integer</td>
        <td>
          Maximum number of Velero backups and restores in progress at the same time on this instance.
Further operations are queued by the addon.<br/>
          <br/>
            <i>Format</i>: int32<br/>
            <i>Default</i>: 4<br/>
            <i>Minimum</i>: 1<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#veleroinstancespecrepositorykey">repositoryKey</a></b></td>
        <td>object</td>
        <td>
          Kopia repository password of this instance (version 1: one key per Velero instance),
read from OpenBao through ESO. When set, the addon manages the velero-repo-credentials
Secret of the instance.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### VeleroInstance.spec.repositoryKey
<sup><sup>[↩ Parent](#veleroinstancespec)</sup></sup>



Kopia repository password of this instance (version 1: one key per Velero instance),
read from OpenBao through ESO. When set, the addon manages the velero-repo-credentials
Secret of the instance.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>remoteKey</b></td>
        <td>string</td>
        <td>
          Key of the secret in the store.
For Tenant credentials, it is a Go template rendered with .Tenant and .Instance.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#veleroinstancespecrepositorykeysecretstoreref">secretStoreRef</a></b></td>
        <td>object</td>
        <td>
          Store backed by OpenBao.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>property</b></td>
        <td>string</td>
        <td>
          Property of the remote secret holding the value.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>refreshInterval</b></td>
        <td>string</td>
        <td>
          How often ESO refreshes the value.<br/>
          <br/>
            <i>Default</i>: 1h<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### VeleroInstance.spec.repositoryKey.secretStoreRef
<sup><sup>[↩ Parent](#veleroinstancespecrepositorykey)</sup></sup>



Store backed by OpenBao.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>name</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>kind</b></td>
        <td>enum</td>
        <td>
          <br/>
          <br/>
            <i>Enum</i>: SecretStore, ClusterSecretStore<br/>
            <i>Default</i>: ClusterSecretStore<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### VeleroInstance.status
<sup><sup>[↩ Parent](#veleroinstance)</sup></sup>



VeleroInstanceStatus is the observed state of a VeleroInstance.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>inFlightOperations</b></td>
        <td>integer</td>
        <td>
          Number of Velero backups and restores in progress, started by the addon.<br/>
          <br/>
            <i>Format</i>: int32<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>size</b></td>
        <td>integer</td>
        <td>
          Number of Tenants placed on this instance.<br/>
          <br/>
            <i>Format</i>: int32<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#veleroinstancestatusconditionsindex">conditions</a></b></td>
        <td>[]object</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: int64<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>tenants</b></td>
        <td>[]string</td>
        <td>
          Tenants placed on this instance.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### VeleroInstance.status.conditions[index]
<sup><sup>[↩ Parent](#veleroinstancestatus)</sup></sup>



Condition contains details for one aspect of the current state of this API Resource.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>lastTransitionTime</b></td>
        <td>string</td>
        <td>
          lastTransitionTime is the last time the condition transitioned from one status to another.
This should be when the underlying condition changed.  If that is not known, then using the time when the API field changed is acceptable.<br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>message</b></td>
        <td>string</td>
        <td>
          message is a human readable message indicating details about the transition.
This may be an empty string.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>reason</b></td>
        <td>string</td>
        <td>
          reason contains a programmatic identifier indicating the reason for the condition's last transition.
Producers of specific condition types may define expected values and meanings for this field,
and whether the values are considered a guaranteed API.
The value should be a CamelCase string.
This field may not be empty.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>status</b></td>
        <td>enum</td>
        <td>
          status of the condition, one of True, False, Unknown.<br/>
          <br/>
            <i>Enum</i>: True, False, Unknown<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>type</b></td>
        <td>string</td>
        <td>
          type of condition in CamelCase or in foo.example.com/CamelCase.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          observedGeneration represents the .metadata.generation that the condition was set based upon.
For instance, if .metadata.generation is currently 12, but the .status.conditions[x].observedGeneration is 9, the condition is out of date
with respect to the current state of the instance.<br/>
          <br/>
            <i>Format</i>: int64<br/>
            <i>Minimum</i>: 0<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>

## TenantBackupClass
<sup><sup>[↩ Parent](#backupcapsuleclastixiov1alpha1 )</sup></sup>






TenantBackupClass is a backup service class published by the platform administrator.
Tenant owners pick one, much like a StorageClass.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
      <td><b>apiVersion</b></td>
      <td>string</td>
      <td>backup.capsule.clastix.io/v1alpha1</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b>kind</b></td>
      <td>string</td>
      <td>TenantBackupClass</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b><a href="https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.27/#objectmeta-v1-meta">metadata</a></b></td>
      <td>object</td>
      <td>Refer to the Kubernetes API documentation for the fields of the `metadata` field.</td>
      <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspec">spec</a></b></td>
        <td>object</td>
        <td>
          TenantBackupClassSpec is the service frame published by the platform administrator.
Every level below (Tenant owner, Tenant user) can only narrow what the class allows.<br/>
        </td>
        <td>true</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec
<sup><sup>[↩ Parent](#tenantbackupclass)</sup></sup>



TenantBackupClassSpec is the service frame published by the platform administrator.
Every level below (Tenant owner, Tenant user) can only narrow what the class allows.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantbackupclassspecconcurrency">concurrency</a></b></td>
        <td>object</td>
        <td>
          ConcurrencyBounds caps the operations a single Tenant can run at once.<br/>
          <br/>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspechooks">hooks</a></b></td>
        <td>object</td>
        <td>
          HookBounds frames the use of Velero hooks.<br/>
          <br/>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecinstanceselector">instanceSelector</a></b></td>
        <td>object</td>
        <td>
          Selects the VeleroInstances which may host Tenants of this class.
An empty selector selects every instance.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecretention">retention</a></b></td>
        <td>object</td>
        <td>
          RetentionBounds frames how long backups are kept.<br/>
          <br/>
            <i>Validations</i>:<li>!has(self.default) || !has(self.max) || duration(self.default) <= duration(self.max): default retention cannot exceed the maximum</li>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecscheduling">scheduling</a></b></td>
        <td>object</td>
        <td>
          SchedulingBounds caps the frequency of scheduled backups.<br/>
          <br/>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecsecrets">secrets</a></b></td>
        <td>object</td>
        <td>
          SecretsBounds frames which Secret modes Tenants may use.<br/>
          <br/>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecstorage">storage</a></b></td>
        <td>object</td>
        <td>
          StorageBounds frames where Tenant backups are stored.<br/>
          <br/>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecvolumes">volumes</a></b></td>
        <td>object</td>
        <td>
          VolumeBounds frames how volumes are protected.<br/>
          <br/>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.concurrency
<sup><sup>[↩ Parent](#tenantbackupclassspec)</sup></sup>



ConcurrencyBounds caps the operations a single Tenant can run at once.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>maxOperationsPerTenant</b></td>
        <td>integer</td>
        <td>
          Maximum number of backups and restores of a Tenant in progress at the same time.<br/>
          <br/>
            <i>Format</i>: int32<br/>
            <i>Default</i>: 2<br/>
            <i>Minimum</i>: 1<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.hooks
<sup><sup>[↩ Parent](#tenantbackupclassspec)</sup></sup>



HookBounds frames the use of Velero hooks.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>allowed</b></td>
        <td>boolean</td>
        <td>
          Allows Tenants to declare Velero backup and restore hooks through Pod annotations.
When false, any hook annotation is refused at admission.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>maxTimeout</b></td>
        <td>string</td>
        <td>
          Maximum timeout of a hook.<br/>
          <br/>
            <i>Default</i>: 10m<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.instanceSelector
<sup><sup>[↩ Parent](#tenantbackupclassspec)</sup></sup>



Selects the VeleroInstances which may host Tenants of this class.
An empty selector selects every instance.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantbackupclassspecinstanceselectormatchexpressionsindex">matchExpressions</a></b></td>
        <td>[]object</td>
        <td>
          matchExpressions is a list of label selector requirements. The requirements are ANDed.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>matchLabels</b></td>
        <td>map[string]string</td>
        <td>
          matchLabels is a map of {key,value} pairs. A single {key,value} in the matchLabels
map is equivalent to an element of matchExpressions, whose key field is "key", the
operator is "In", and the values array contains only "value". The requirements are ANDed.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.instanceSelector.matchExpressions[index]
<sup><sup>[↩ Parent](#tenantbackupclassspecinstanceselector)</sup></sup>



A label selector requirement is a selector that contains values, a key, and an operator that
relates the key and values.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>key</b></td>
        <td>string</td>
        <td>
          key is the label key that the selector applies to.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>operator</b></td>
        <td>string</td>
        <td>
          operator represents a key's relationship to a set of values.
Valid operators are In, NotIn, Exists and DoesNotExist.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>values</b></td>
        <td>[]string</td>
        <td>
          values is an array of string values. If the operator is In or NotIn,
the values array must be non-empty. If the operator is Exists or DoesNotExist,
the values array must be empty. This array is replaced during a strategic
merge patch.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.retention
<sup><sup>[↩ Parent](#tenantbackupclassspec)</sup></sup>



RetentionBounds frames how long backups are kept.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>default</b></td>
        <td>string</td>
        <td>
          Retention applied when neither the owner nor the user sets one.<br/>
          <br/>
            <i>Default</i>: 720h<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>max</b></td>
        <td>string</td>
        <td>
          Maximum retention a Tenant can request.<br/>
          <br/>
            <i>Default</i>: 2160h<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.scheduling
<sup><sup>[↩ Parent](#tenantbackupclassspec)</sup></sup>



SchedulingBounds caps the frequency of scheduled backups.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>maxSchedulesPerTenant</b></td>
        <td>integer</td>
        <td>
          Maximum number of schedules per Tenant.<br/>
          <br/>
            <i>Format</i>: int32<br/>
            <i>Default</i>: 10<br/>
            <i>Minimum</i>: 0<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>minInterval</b></td>
        <td>string</td>
        <td>
          Minimum interval between two runs of a schedule.<br/>
          <br/>
            <i>Default</i>: 1h<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.secrets
<sup><sup>[↩ Parent](#tenantbackupclassspec)</sup></sup>



SecretsBounds frames which Secret modes Tenants may use.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>allowedModes</b></td>
        <td>[]enum</td>
        <td>
          <br/>
          <br/>
            <i>Enum</i>: include, esoOnly, exclude<br/>
            <i>Default</i>: [include esoOnly exclude]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>defaultMode</b></td>
        <td>enum</td>
        <td>
          SecretsMode governs which application Secrets leave the cluster.

  - include: Secrets are backed up, protected by server-side bucket encryption.
  - esoOnly: only ExternalSecret definitions are backed up, values are regenerated by ESO from OpenBao.
  - exclude: no Secret is backed up.

In every mode, Secrets regenerated automatically (ESO, cert-manager) are replaced by
their source definition, and ServiceAccount tokens are never backed up.<br/>
          <br/>
            <i>Enum</i>: include, esoOnly, exclude<br/>
            <i>Default</i>: include<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.storage
<sup><sup>[↩ Parent](#tenantbackupclassspec)</sup></sup>



StorageBounds frames where Tenant backups are stored.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>allowedModes</b></td>
        <td>[]enum</td>
        <td>
          <br/>
          <br/>
            <i>Enum</i>: s3, openstack, bringYourOwn<br/>
            <i>Default</i>: [s3]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecstoragebringyourown">bringYourOwn</a></b></td>
        <td>object</td>
        <td>
          Frame of the storage provided by Tenants.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecstoragecredentials">credentials</a></b></td>
        <td>object</td>
        <td>
          Per-Tenant credentials of the platform object storage, read from OpenBao by ESO.
The remote key is a template, e.g. "capsule-velero/{{ .Tenant }}/storage", so that
every Tenant gets credentials limited to its own bucket.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>defaultMode</b></td>
        <td>enum</td>
        <td>
          StorageMode selects where the backups of a Tenant are stored.

  - s3: generic S3 mode, a bucket per Tenant on the platform object storage.
  - openstack: native OpenStack mode, a Swift container per Tenant.
  - bringYourOwn: an S3-compatible storage provided by the Tenant.<br/>
          <br/>
            <i>Enum</i>: s3, openstack, bringYourOwn<br/>
            <i>Default</i>: s3<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecstorageopenstack">openstack</a></b></td>
        <td>object</td>
        <td>
          Platform object storage used in openstack mode.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecstorages3">s3</a></b></td>
        <td>object</td>
        <td>
          Platform object storage used in s3 mode.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.storage.bringYourOwn
<sup><sup>[↩ Parent](#tenantbackupclassspecstorage)</sup></sup>



Frame of the storage provided by Tenants.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>allowedCIDRs</b></td>
        <td>[]string</td>
        <td>
          Networks a Tenant endpoint may resolve to, besides public addresses.
Private, loopback, link-local and other special-purpose addresses are refused unless listed here.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>deniedCIDRs</b></td>
        <td>[]string</td>
        <td>
          Networks always refused, even when public.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>provider</b></td>
        <td>string</td>
        <td>
          Velero object store provider used for Tenant storage; it must be S3-compatible.<br/>
          <br/>
            <i>Default</i>: velero.io/aws<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.storage.credentials
<sup><sup>[↩ Parent](#tenantbackupclassspecstorage)</sup></sup>



Per-Tenant credentials of the platform object storage, read from OpenBao by ESO.
The remote key is a template, e.g. "capsule-velero/{{ .Tenant }}/storage", so that
every Tenant gets credentials limited to its own bucket.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>remoteKey</b></td>
        <td>string</td>
        <td>
          Key of the secret in the store.
For Tenant credentials, it is a Go template rendered with .Tenant and .Instance.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantbackupclassspecstoragecredentialssecretstoreref">secretStoreRef</a></b></td>
        <td>object</td>
        <td>
          Store backed by OpenBao.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>property</b></td>
        <td>string</td>
        <td>
          Property of the remote secret holding the value.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>refreshInterval</b></td>
        <td>string</td>
        <td>
          How often ESO refreshes the value.<br/>
          <br/>
            <i>Default</i>: 1h<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.storage.credentials.secretStoreRef
<sup><sup>[↩ Parent](#tenantbackupclassspecstoragecredentials)</sup></sup>



Store backed by OpenBao.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>name</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>kind</b></td>
        <td>enum</td>
        <td>
          <br/>
          <br/>
            <i>Enum</i>: SecretStore, ClusterSecretStore<br/>
            <i>Default</i>: ClusterSecretStore<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.storage.openstack
<sup><sup>[↩ Parent](#tenantbackupclassspecstorage)</sup></sup>



Platform object storage used in openstack mode.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>provider</b></td>
        <td>string</td>
        <td>
          Velero object store provider, e.g. velero.io/aws or community.openstack.org/openstack.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>bucketTemplate</b></td>
        <td>string</td>
        <td>
          Template of the bucket (Swift container) name, rendered with .Tenant and .Instance.<br/>
          <br/>
            <i>Default</i>: {{ .Tenant }}<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>caCert</b></td>
        <td>string</td>
        <td>
          CA bundle of the object storage endpoint.<br/>
          <br/>
            <i>Format</i>: byte<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>config</b></td>
        <td>map[string]string</td>
        <td>
          Provider configuration of the BackupStorageLocation, e.g. region or s3Url.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>prefix</b></td>
        <td>string</td>
        <td>
          Prefix inside the bucket.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.storage.s3
<sup><sup>[↩ Parent](#tenantbackupclassspecstorage)</sup></sup>



Platform object storage used in s3 mode.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>provider</b></td>
        <td>string</td>
        <td>
          Velero object store provider, e.g. velero.io/aws or community.openstack.org/openstack.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>bucketTemplate</b></td>
        <td>string</td>
        <td>
          Template of the bucket (Swift container) name, rendered with .Tenant and .Instance.<br/>
          <br/>
            <i>Default</i>: {{ .Tenant }}<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>caCert</b></td>
        <td>string</td>
        <td>
          CA bundle of the object storage endpoint.<br/>
          <br/>
            <i>Format</i>: byte<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>config</b></td>
        <td>map[string]string</td>
        <td>
          Provider configuration of the BackupStorageLocation, e.g. region or s3Url.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>prefix</b></td>
        <td>string</td>
        <td>
          Prefix inside the bucket.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupClass.spec.volumes
<sup><sup>[↩ Parent](#tenantbackupclassspec)</sup></sup>



VolumeBounds frames how volumes are protected.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>allowedMethods</b></td>
        <td>[]enum</td>
        <td>
          <br/>
          <br/>
            <i>Enum</i>: csiDataMover, fileSystem, none<br/>
            <i>Default</i>: [csiDataMover fileSystem none]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>defaultMethod</b></td>
        <td>enum</td>
        <td>
          VolumeMethod selects how volume contents are protected.

  - csiDataMover: CSI snapshot copied by the Kopia data mover into the Tenant storage (default),
    so that the backup survives the loss of the primary storage.
  - fileSystem: file-by-file copy, for volumes without snapshot support.
  - none: volume contents are not backed up.<br/>
          <br/>
            <i>Enum</i>: csiDataMover, fileSystem, none<br/>
            <i>Default</i>: csiDataMover<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>itemOperationTimeout</b></td>
        <td>string</td>
        <td>
          Timeout of asynchronous item operations, such as data mover uploads.<br/>
          <br/>
            <i>Default</i>: 4h<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>resourcePolicy</b></td>
        <td>string</td>
        <td>
          Name of a Velero resource policies ConfigMap, present in the namespace of every
selected VeleroInstance, applied to every backup of the class.
Use it to fall back to file-system copy for drivers without snapshot support.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>

## TenantBackupPolicy
<sup><sup>[↩ Parent](#backupcapsuleclastixiov1alpha1 )</sup></sup>






TenantBackupPolicy is the backup policy of a Tenant: its name is the name of the Tenant.
Only the owners of the Tenant can manage it.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
      <td><b>apiVersion</b></td>
      <td>string</td>
      <td>backup.capsule.clastix.io/v1alpha1</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b>kind</b></td>
      <td>string</td>
      <td>TenantBackupPolicy</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b><a href="https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.27/#objectmeta-v1-meta">metadata</a></b></td>
      <td>object</td>
      <td>Refer to the Kubernetes API documentation for the fields of the `metadata` field.</td>
      <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantbackuppolicyspec">spec</a></b></td>
        <td>object</td>
        <td>
          TenantBackupPolicySpec is the backup policy decided by the owners of a Tenant,
within the frame of the chosen TenantBackupClass.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantbackuppolicystatus">status</a></b></td>
        <td>object</td>
        <td>
          TenantBackupPolicyStatus is the observed state of a TenantBackupPolicy.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupPolicy.spec
<sup><sup>[↩ Parent](#tenantbackuppolicy)</sup></sup>



TenantBackupPolicySpec is the backup policy decided by the owners of a Tenant,
within the frame of the chosen TenantBackupClass.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>className</b></td>
        <td>string</td>
        <td>
          Name of the TenantBackupClass, chosen like a StorageClass.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>enableHooks</b></td>
        <td>boolean</td>
        <td>
          Enables Velero hooks for the Tenant, if the class allows them.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>retention</b></td>
        <td>string</td>
        <td>
          Default retention of the Tenant backups, bounded by the class maximum.
Empty means the class default.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackuppolicyspecsecrets">secrets</a></b></td>
        <td>object</td>
        <td>
          TenantSecrets decides which application Secrets of the Tenant are backed up.<br/>
          <br/>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackuppolicyspecstorage">storage</a></b></td>
        <td>object</td>
        <td>
          TenantStorage selects where the Tenant backups are stored.<br/>
          <br/>
            <i>Validations</i>:<li>!has(self.mode) || self.mode != 'bringYourOwn' || has(self.bringYourOwn): bringYourOwn storage requires its configuration</li>
            <i>Default</i>: map[]<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>volumeMethod</b></td>
        <td>enum</td>
        <td>
          Default volume protection method. Empty means the class default.<br/>
          <br/>
            <i>Enum</i>: csiDataMover, fileSystem, none<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupPolicy.spec.secrets
<sup><sup>[↩ Parent](#tenantbackuppolicyspec)</sup></sup>



TenantSecrets decides which application Secrets of the Tenant are backed up.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>mode</b></td>
        <td>enum</td>
        <td>
          Tenant-wide mode. Empty means the class default.<br/>
          <br/>
            <i>Enum</i>: include, esoOnly, exclude<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackuppolicyspecsecretsnamespaceoverridesindex">namespaceOverrides</a></b></td>
        <td>[]object</td>
        <td>
          Mode of specific namespaces, overriding the Tenant-wide one.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>unrebuildable</b></td>
        <td>enum</td>
        <td>
          In esoOnly mode, what to do with a Secret ESO could not rebuild: flag it or refuse the backup.<br/>
          <br/>
            <i>Enum</i>: warn, deny<br/>
            <i>Default</i>: warn<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupPolicy.spec.secrets.namespaceOverrides[index]
<sup><sup>[↩ Parent](#tenantbackuppolicyspecsecrets)</sup></sup>



NamespaceSecretsMode overrides the Secrets mode of a namespace.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>mode</b></td>
        <td>enum</td>
        <td>
          SecretsMode governs which application Secrets leave the cluster.

  - include: Secrets are backed up, protected by server-side bucket encryption.
  - esoOnly: only ExternalSecret definitions are backed up, values are regenerated by ESO from OpenBao.
  - exclude: no Secret is backed up.

In every mode, Secrets regenerated automatically (ESO, cert-manager) are replaced by
their source definition, and ServiceAccount tokens are never backed up.<br/>
          <br/>
            <i>Enum</i>: include, esoOnly, exclude<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>namespace</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr></tbody>
</table>


### TenantBackupPolicy.spec.storage
<sup><sup>[↩ Parent](#tenantbackuppolicyspec)</sup></sup>



TenantStorage selects where the Tenant backups are stored.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantbackuppolicyspecstoragebringyourown">bringYourOwn</a></b></td>
        <td>object</td>
        <td>
          Storage provided by the Tenant, used in bringYourOwn mode.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>mode</b></td>
        <td>enum</td>
        <td>
          Storage mode. Empty means the class default.<br/>
          <br/>
            <i>Enum</i>: s3, openstack, bringYourOwn<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupPolicy.spec.storage.bringYourOwn
<sup><sup>[↩ Parent](#tenantbackuppolicyspecstorage)</sup></sup>



Storage provided by the Tenant, used in bringYourOwn mode.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>bucket</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantbackuppolicyspecstoragebringyourowncredentialssecretref">credentialsSecretRef</a></b></td>
        <td>object</td>
        <td>
          Secret holding the credentials file, in a namespace of the Tenant.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>endpoint</b></td>
        <td>string</td>
        <td>
          HTTPS endpoint of the S3-compatible service. Its resolved addresses are checked
against the class frame, at admission and before every use.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>caCert</b></td>
        <td>string</td>
        <td>
          CA bundle of the endpoint.<br/>
          <br/>
            <i>Format</i>: byte<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>prefix</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>region</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupPolicy.spec.storage.bringYourOwn.credentialsSecretRef
<sup><sup>[↩ Parent](#tenantbackuppolicyspecstoragebringyourown)</sup></sup>



Secret holding the credentials file, in a namespace of the Tenant.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>name</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>namespace</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>key</b></td>
        <td>string</td>
        <td>
          <br/>
          <br/>
            <i>Default</i>: cloud<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupPolicy.status
<sup><sup>[↩ Parent](#tenantbackuppolicy)</sup></sup>



TenantBackupPolicyStatus is the observed state of a TenantBackupPolicy.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantbackuppolicystatusconditionsindex">conditions</a></b></td>
        <td>[]object</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>instance</b></td>
        <td>string</td>
        <td>
          VeleroInstance the Tenant is placed on.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>instanceNamespace</b></td>
        <td>string</td>
        <td>
          Namespace of the VeleroInstance.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: int64<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>storageLocation</b></td>
        <td>string</td>
        <td>
          BackupStorageLocation of the Tenant, in the instance namespace.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>storageMode</b></td>
        <td>enum</td>
        <td>
          Storage mode in use.<br/>
          <br/>
            <i>Enum</i>: s3, openstack, bringYourOwn<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupPolicy.status.conditions[index]
<sup><sup>[↩ Parent](#tenantbackuppolicystatus)</sup></sup>



Condition contains details for one aspect of the current state of this API Resource.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>lastTransitionTime</b></td>
        <td>string</td>
        <td>
          lastTransitionTime is the last time the condition transitioned from one status to another.
This should be when the underlying condition changed.  If that is not known, then using the time when the API field changed is acceptable.<br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>message</b></td>
        <td>string</td>
        <td>
          message is a human readable message indicating details about the transition.
This may be an empty string.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>reason</b></td>
        <td>string</td>
        <td>
          reason contains a programmatic identifier indicating the reason for the condition's last transition.
Producers of specific condition types may define expected values and meanings for this field,
and whether the values are considered a guaranteed API.
The value should be a CamelCase string.
This field may not be empty.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>status</b></td>
        <td>enum</td>
        <td>
          status of the condition, one of True, False, Unknown.<br/>
          <br/>
            <i>Enum</i>: True, False, Unknown<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>type</b></td>
        <td>string</td>
        <td>
          type of condition in CamelCase or in foo.example.com/CamelCase.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          observedGeneration represents the .metadata.generation that the condition was set based upon.
For instance, if .metadata.generation is currently 12, but the .status.conditions[x].observedGeneration is 9, the condition is out of date
with respect to the current state of the instance.<br/>
          <br/>
            <i>Format</i>: int64<br/>
            <i>Minimum</i>: 0<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>

## TenantBackup
<sup><sup>[↩ Parent](#backupcapsuleclastixiov1alpha1 )</sup></sup>






TenantBackup is an on-demand backup of namespaces of a Tenant.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
      <td><b>apiVersion</b></td>
      <td>string</td>
      <td>backup.capsule.clastix.io/v1alpha1</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b>kind</b></td>
      <td>string</td>
      <td>TenantBackup</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b><a href="https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.27/#objectmeta-v1-meta">metadata</a></b></td>
      <td>object</td>
      <td>Refer to the Kubernetes API documentation for the fields of the `metadata` field.</td>
      <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantbackupspec">spec</a></b></td>
        <td>object</td>
        <td>
          TenantBackupSpec describes what to back up, within the namespaces of a single Tenant.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupstatus">status</a></b></td>
        <td>object</td>
        <td>
          TenantBackupStatus is the observed state of a TenantBackup.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackup.spec
<sup><sup>[↩ Parent](#tenantbackup)</sup></sup>



TenantBackupSpec describes what to back up, within the namespaces of a single Tenant.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>excludedResources</b></td>
        <td>[]string</td>
        <td>
          Resources to exclude, in the Velero syntax.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>includedNamespaces</b></td>
        <td>[]string</td>
        <td>
          Namespaces of the Tenant to back up. Defaults to the namespace of the object.
The requester must be allowed to back up every listed namespace.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>includedResources</b></td>
        <td>[]string</td>
        <td>
          Resources to include, in the Velero syntax (e.g. deployments, configmaps).<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupspeclabelselector">labelSelector</a></b></td>
        <td>object</td>
        <td>
          Only objects matching the selector are backed up.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>secretsMode</b></td>
        <td>enum</td>
        <td>
          Secrets mode of this backup. It can narrow the effective mode of the namespaces;
widening it requires a dedicated role.<br/>
          <br/>
            <i>Enum</i>: include, esoOnly, exclude<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>ttl</b></td>
        <td>string</td>
        <td>
          Retention of the backup, bounded by the class maximum.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>volumeMethod</b></td>
        <td>enum</td>
        <td>
          Volume protection method. Empty means the Tenant default.<br/>
          <br/>
            <i>Enum</i>: csiDataMover, fileSystem, none<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackup.spec.labelSelector
<sup><sup>[↩ Parent](#tenantbackupspec)</sup></sup>



Only objects matching the selector are backed up.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantbackupspeclabelselectormatchexpressionsindex">matchExpressions</a></b></td>
        <td>[]object</td>
        <td>
          matchExpressions is a list of label selector requirements. The requirements are ANDed.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>matchLabels</b></td>
        <td>map[string]string</td>
        <td>
          matchLabels is a map of {key,value} pairs. A single {key,value} in the matchLabels
map is equivalent to an element of matchExpressions, whose key field is "key", the
operator is "In", and the values array contains only "value". The requirements are ANDed.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackup.spec.labelSelector.matchExpressions[index]
<sup><sup>[↩ Parent](#tenantbackupspeclabelselector)</sup></sup>



A label selector requirement is a selector that contains values, a key, and an operator that
relates the key and values.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>key</b></td>
        <td>string</td>
        <td>
          key is the label key that the selector applies to.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>operator</b></td>
        <td>string</td>
        <td>
          operator represents a key's relationship to a set of values.
Valid operators are In, NotIn, Exists and DoesNotExist.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>values</b></td>
        <td>[]string</td>
        <td>
          values is an array of string values. If the operator is In or NotIn,
the values array must be non-empty. If the operator is Exists or DoesNotExist,
the values array must be empty. This array is replaced during a strategic
merge patch.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackup.status
<sup><sup>[↩ Parent](#tenantbackup)</sup></sup>



TenantBackupStatus is the observed state of a TenantBackup.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>completionTimestamp</b></td>
        <td>string</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackupstatusconditionsindex">conditions</a></b></td>
        <td>[]object</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>errors</b></td>
        <td>integer</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>expiration</b></td>
        <td>string</td>
        <td>
          When the backup is garbage collected.<br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>failureReason</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>instance</b></td>
        <td>string</td>
        <td>
          VeleroInstance running the backup.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>itemsBackedUp</b></td>
        <td>integer</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>namespaces</b></td>
        <td>[]string</td>
        <td>
          Namespaces actually in scope, enforced by the controller.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: int64<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>origin</b></td>
        <td>enum</td>
        <td>
          BackupOrigin tells how a TenantBackup came to exist.<br/>
          <br/>
            <i>Enum</i>: Manual, Schedule, Synced<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>phase</b></td>
        <td>enum</td>
        <td>
          BackupPhase is the lifecycle phase of a TenantBackup.<br/>
          <br/>
            <i>Enum</i>: Pending, Queued, InProgress, Completed, PartiallyFailed, Failed, Deleting<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>secretsModes</b></td>
        <td>map[string]enum</td>
        <td>
          Effective Secrets mode, per namespace.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>startTimestamp</b></td>
        <td>string</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>tenant</b></td>
        <td>string</td>
        <td>
          Tenant owning the backup.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>totalItems</b></td>
        <td>integer</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>veleroBackup</b></td>
        <td>string</td>
        <td>
          Name of the Velero backup, in the instance namespace.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>warnings</b></td>
        <td>integer</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackup.status.conditions[index]
<sup><sup>[↩ Parent](#tenantbackupstatus)</sup></sup>



Condition contains details for one aspect of the current state of this API Resource.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>lastTransitionTime</b></td>
        <td>string</td>
        <td>
          lastTransitionTime is the last time the condition transitioned from one status to another.
This should be when the underlying condition changed.  If that is not known, then using the time when the API field changed is acceptable.<br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>message</b></td>
        <td>string</td>
        <td>
          message is a human readable message indicating details about the transition.
This may be an empty string.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>reason</b></td>
        <td>string</td>
        <td>
          reason contains a programmatic identifier indicating the reason for the condition's last transition.
Producers of specific condition types may define expected values and meanings for this field,
and whether the values are considered a guaranteed API.
The value should be a CamelCase string.
This field may not be empty.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>status</b></td>
        <td>enum</td>
        <td>
          status of the condition, one of True, False, Unknown.<br/>
          <br/>
            <i>Enum</i>: True, False, Unknown<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>type</b></td>
        <td>string</td>
        <td>
          type of condition in CamelCase or in foo.example.com/CamelCase.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          observedGeneration represents the .metadata.generation that the condition was set based upon.
For instance, if .metadata.generation is currently 12, but the .status.conditions[x].observedGeneration is 9, the condition is out of date
with respect to the current state of the instance.<br/>
          <br/>
            <i>Format</i>: int64<br/>
            <i>Minimum</i>: 0<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>

## TenantSchedule
<sup><sup>[↩ Parent](#backupcapsuleclastixiov1alpha1 )</sup></sup>






TenantSchedule backs up namespaces of a Tenant on a schedule.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
      <td><b>apiVersion</b></td>
      <td>string</td>
      <td>backup.capsule.clastix.io/v1alpha1</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b>kind</b></td>
      <td>string</td>
      <td>TenantSchedule</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b><a href="https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.27/#objectmeta-v1-meta">metadata</a></b></td>
      <td>object</td>
      <td>Refer to the Kubernetes API documentation for the fields of the `metadata` field.</td>
      <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantschedulespec">spec</a></b></td>
        <td>object</td>
        <td>
          TenantScheduleSpec describes a recurring backup.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantschedulestatus">status</a></b></td>
        <td>object</td>
        <td>
          TenantScheduleStatus is the observed state of a TenantSchedule.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantSchedule.spec
<sup><sup>[↩ Parent](#tenantschedule)</sup></sup>



TenantScheduleSpec describes a recurring backup.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>schedule</b></td>
        <td>string</td>
        <td>
          Cron expression, in the Velero schedule syntax (e.g. "0 2 * * *" or "@every 6h").
Runs cannot be closer than the class minimum interval.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>paused</b></td>
        <td>boolean</td>
        <td>
          Suspends the schedule.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantschedulespectemplate">template</a></b></td>
        <td>object</td>
        <td>
          Backup started at every run.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantSchedule.spec.template
<sup><sup>[↩ Parent](#tenantschedulespec)</sup></sup>



Backup started at every run.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>excludedResources</b></td>
        <td>[]string</td>
        <td>
          Resources to exclude, in the Velero syntax.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>includedNamespaces</b></td>
        <td>[]string</td>
        <td>
          Namespaces of the Tenant to back up. Defaults to the namespace of the object.
The requester must be allowed to back up every listed namespace.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>includedResources</b></td>
        <td>[]string</td>
        <td>
          Resources to include, in the Velero syntax (e.g. deployments, configmaps).<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantschedulespectemplatelabelselector">labelSelector</a></b></td>
        <td>object</td>
        <td>
          Only objects matching the selector are backed up.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>secretsMode</b></td>
        <td>enum</td>
        <td>
          Secrets mode of this backup. It can narrow the effective mode of the namespaces;
widening it requires a dedicated role.<br/>
          <br/>
            <i>Enum</i>: include, esoOnly, exclude<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>ttl</b></td>
        <td>string</td>
        <td>
          Retention of the backup, bounded by the class maximum.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>volumeMethod</b></td>
        <td>enum</td>
        <td>
          Volume protection method. Empty means the Tenant default.<br/>
          <br/>
            <i>Enum</i>: csiDataMover, fileSystem, none<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantSchedule.spec.template.labelSelector
<sup><sup>[↩ Parent](#tenantschedulespectemplate)</sup></sup>



Only objects matching the selector are backed up.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantschedulespectemplatelabelselectormatchexpressionsindex">matchExpressions</a></b></td>
        <td>[]object</td>
        <td>
          matchExpressions is a list of label selector requirements. The requirements are ANDed.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>matchLabels</b></td>
        <td>map[string]string</td>
        <td>
          matchLabels is a map of {key,value} pairs. A single {key,value} in the matchLabels
map is equivalent to an element of matchExpressions, whose key field is "key", the
operator is "In", and the values array contains only "value". The requirements are ANDed.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantSchedule.spec.template.labelSelector.matchExpressions[index]
<sup><sup>[↩ Parent](#tenantschedulespectemplatelabelselector)</sup></sup>



A label selector requirement is a selector that contains values, a key, and an operator that
relates the key and values.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>key</b></td>
        <td>string</td>
        <td>
          key is the label key that the selector applies to.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>operator</b></td>
        <td>string</td>
        <td>
          operator represents a key's relationship to a set of values.
Valid operators are In, NotIn, Exists and DoesNotExist.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>values</b></td>
        <td>[]string</td>
        <td>
          values is an array of string values. If the operator is In or NotIn,
the values array must be non-empty. If the operator is Exists or DoesNotExist,
the values array must be empty. This array is replaced during a strategic
merge patch.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantSchedule.status
<sup><sup>[↩ Parent](#tenantschedule)</sup></sup>



TenantScheduleStatus is the observed state of a TenantSchedule.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantschedulestatusconditionsindex">conditions</a></b></td>
        <td>[]object</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>failureReason</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>instance</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>lastBackup</b></td>
        <td>string</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: int64<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>phase</b></td>
        <td>enum</td>
        <td>
          SchedulePhase is the lifecycle phase of a TenantSchedule.<br/>
          <br/>
            <i>Enum</i>: Pending, Enabled, Paused, Failed<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>tenant</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>veleroSchedule</b></td>
        <td>string</td>
        <td>
          Name of the Velero schedule, in the instance namespace.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantSchedule.status.conditions[index]
<sup><sup>[↩ Parent](#tenantschedulestatus)</sup></sup>



Condition contains details for one aspect of the current state of this API Resource.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>lastTransitionTime</b></td>
        <td>string</td>
        <td>
          lastTransitionTime is the last time the condition transitioned from one status to another.
This should be when the underlying condition changed.  If that is not known, then using the time when the API field changed is acceptable.<br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>message</b></td>
        <td>string</td>
        <td>
          message is a human readable message indicating details about the transition.
This may be an empty string.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>reason</b></td>
        <td>string</td>
        <td>
          reason contains a programmatic identifier indicating the reason for the condition's last transition.
Producers of specific condition types may define expected values and meanings for this field,
and whether the values are considered a guaranteed API.
The value should be a CamelCase string.
This field may not be empty.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>status</b></td>
        <td>enum</td>
        <td>
          status of the condition, one of True, False, Unknown.<br/>
          <br/>
            <i>Enum</i>: True, False, Unknown<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>type</b></td>
        <td>string</td>
        <td>
          type of condition in CamelCase or in foo.example.com/CamelCase.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          observedGeneration represents the .metadata.generation that the condition was set based upon.
For instance, if .metadata.generation is currently 12, but the .status.conditions[x].observedGeneration is 9, the condition is out of date
with respect to the current state of the instance.<br/>
          <br/>
            <i>Format</i>: int64<br/>
            <i>Minimum</i>: 0<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>

## TenantRestore
<sup><sup>[↩ Parent](#backupcapsuleclastixiov1alpha1 )</sup></sup>






TenantRestore restores a backup into namespaces of the Tenant.
Every restore is preceded by a dry run listing conflicts.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
      <td><b>apiVersion</b></td>
      <td>string</td>
      <td>backup.capsule.clastix.io/v1alpha1</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b>kind</b></td>
      <td>string</td>
      <td>TenantRestore</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b><a href="https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.27/#objectmeta-v1-meta">metadata</a></b></td>
      <td>object</td>
      <td>Refer to the Kubernetes API documentation for the fields of the `metadata` field.</td>
      <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantrestorespec">spec</a></b></td>
        <td>object</td>
        <td>
          TenantRestoreSpec describes a restore into namespaces of the Tenant.<br/>
          <br/>
            <i>Validations</i>:<li>self == oldSelf: spec is immutable</li>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantrestorestatus">status</a></b></td>
        <td>object</td>
        <td>
          TenantRestoreStatus is the observed state of a TenantRestore.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.spec
<sup><sup>[↩ Parent](#tenantrestore)</sup></sup>



TenantRestoreSpec describes a restore into namespaces of the Tenant.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantrestorespecsource">source</a></b></td>
        <td>object</td>
        <td>
          RestoreSource selects the backup to restore: a backup of the same Tenant, or
a backup another Tenant offered through a TenantBackupTransfer.<br/>
          <br/>
            <i>Validations</i>:<li>has(self.backup) != has(self.transfer): exactly one of backup or transfer must be set</li>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>dryRun</b></td>
        <td>boolean</td>
        <td>
          Stops after the dry run, without restoring anything.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>excludedResources</b></td>
        <td>[]string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>existingResourcePolicy</b></td>
        <td>enum</td>
        <td>
          ExistingResourcePolicy tells what to do with objects already present in the target namespace.

  - none: existing objects are kept, the backed up version is skipped.
  - update: existing objects are overwritten; it requires a dedicated role.<br/>
          <br/>
            <i>Enum</i>: none, update<br/>
            <i>Default</i>: none<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>includedNamespaces</b></td>
        <td>[]string</td>
        <td>
          Namespaces of the backup to restore. Defaults to every namespace of the backup.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>includedResources</b></td>
        <td>[]string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantrestorespeclabelselector">labelSelector</a></b></td>
        <td>object</td>
        <td>
          A label selector is a label query over a set of resources. The result of matchLabels and
matchExpressions are ANDed. An empty label selector matches all objects. A null
label selector matches no objects.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>namespaceMapping</b></td>
        <td>map[string]string</td>
        <td>
          Restores a backed up namespace (key) into another namespace of the Tenant (value).
Missing target namespaces are created with the rights of the requester,
under the same rules as a manual creation.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>onConflict</b></td>
        <td>enum</td>
        <td>
          What to do when the dry run reports conflicts.<br/>
          <br/>
            <i>Enum</i>: Proceed, Abort<br/>
            <i>Default</i>: Proceed<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>registryMapping</b></td>
        <td>map[string]string</td>
        <td>
          Maps a backed up image registry (key) to a registry of this environment (value).<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>restoreVolumes</b></td>
        <td>boolean</td>
        <td>
          Restores volume contents.<br/>
          <br/>
            <i>Default</i>: true<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>storageClassMapping</b></td>
        <td>map[string]string</td>
        <td>
          Maps a backed up StorageClass (key) to a StorageClass of this environment (value).<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.spec.source
<sup><sup>[↩ Parent](#tenantrestorespec)</sup></sup>



RestoreSource selects the backup to restore: a backup of the same Tenant, or
a backup another Tenant offered through a TenantBackupTransfer.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantrestorespecsourcebackup">backup</a></b></td>
        <td>object</td>
        <td>
          A TenantBackup of the same Tenant.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantrestorespecsourcetransfer">transfer</a></b></td>
        <td>object</td>
        <td>
          A TenantBackupTransfer offered to the Tenant by another Tenant.
Only an owner of the receiving Tenant can accept it.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.spec.source.backup
<sup><sup>[↩ Parent](#tenantrestorespecsource)</sup></sup>



A TenantBackup of the same Tenant.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>name</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>namespace</b></td>
        <td>string</td>
        <td>
          Namespace of the TenantBackup; defaults to the namespace of the TenantRestore.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.spec.source.transfer
<sup><sup>[↩ Parent](#tenantrestorespecsource)</sup></sup>



A TenantBackupTransfer offered to the Tenant by another Tenant.
Only an owner of the receiving Tenant can accept it.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>name</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>namespace</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr></tbody>
</table>


### TenantRestore.spec.labelSelector
<sup><sup>[↩ Parent](#tenantrestorespec)</sup></sup>



A label selector is a label query over a set of resources. The result of matchLabels and
matchExpressions are ANDed. An empty label selector matches all objects. A null
label selector matches no objects.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantrestorespeclabelselectormatchexpressionsindex">matchExpressions</a></b></td>
        <td>[]object</td>
        <td>
          matchExpressions is a list of label selector requirements. The requirements are ANDed.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>matchLabels</b></td>
        <td>map[string]string</td>
        <td>
          matchLabels is a map of {key,value} pairs. A single {key,value} in the matchLabels
map is equivalent to an element of matchExpressions, whose key field is "key", the
operator is "In", and the values array contains only "value". The requirements are ANDed.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.spec.labelSelector.matchExpressions[index]
<sup><sup>[↩ Parent](#tenantrestorespeclabelselector)</sup></sup>



A label selector requirement is a selector that contains values, a key, and an operator that
relates the key and values.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>key</b></td>
        <td>string</td>
        <td>
          key is the label key that the selector applies to.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>operator</b></td>
        <td>string</td>
        <td>
          operator represents a key's relationship to a set of values.
Valid operators are In, NotIn, Exists and DoesNotExist.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>values</b></td>
        <td>[]string</td>
        <td>
          values is an array of string values. If the operator is In or NotIn,
the values array must be non-empty. If the operator is Exists or DoesNotExist,
the values array must be empty. This array is replaced during a strategic
merge patch.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.status
<sup><sup>[↩ Parent](#tenantrestore)</sup></sup>



TenantRestoreStatus is the observed state of a TenantRestore.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>completionTimestamp</b></td>
        <td>string</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantrestorestatusconditionsindex">conditions</a></b></td>
        <td>[]object</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantrestorestatusdryrun">dryRun</a></b></td>
        <td>object</td>
        <td>
          DryRunReport lists what a restore would do, before it runs.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>errors</b></td>
        <td>integer</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>failureReason</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>instance</b></td>
        <td>string</td>
        <td>
          VeleroInstance running the restore.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>namespaceMapping</b></td>
        <td>map[string]string</td>
        <td>
          Effective mapping of backed up namespaces to target namespaces.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: int64<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>phase</b></td>
        <td>enum</td>
        <td>
          RestorePhase is the lifecycle phase of a TenantRestore.<br/>
          <br/>
            <i>Enum</i>: Pending, Queued, DryRunInProgress, DryRunCompleted, InProgress, Completed, PartiallyFailed, Failed<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>sourceTenant</b></td>
        <td>string</td>
        <td>
          Tenant owning the backup.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>startTimestamp</b></td>
        <td>string</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>tenant</b></td>
        <td>string</td>
        <td>
          Tenant receiving the restore.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>veleroBackup</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>veleroRestore</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>warnings</b></td>
        <td>integer</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.status.conditions[index]
<sup><sup>[↩ Parent](#tenantrestorestatus)</sup></sup>



Condition contains details for one aspect of the current state of this API Resource.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>lastTransitionTime</b></td>
        <td>string</td>
        <td>
          lastTransitionTime is the last time the condition transitioned from one status to another.
This should be when the underlying condition changed.  If that is not known, then using the time when the API field changed is acceptable.<br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>message</b></td>
        <td>string</td>
        <td>
          message is a human readable message indicating details about the transition.
This may be an empty string.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>reason</b></td>
        <td>string</td>
        <td>
          reason contains a programmatic identifier indicating the reason for the condition's last transition.
Producers of specific condition types may define expected values and meanings for this field,
and whether the values are considered a guaranteed API.
The value should be a CamelCase string.
This field may not be empty.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>status</b></td>
        <td>enum</td>
        <td>
          status of the condition, one of True, False, Unknown.<br/>
          <br/>
            <i>Enum</i>: True, False, Unknown<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>type</b></td>
        <td>string</td>
        <td>
          type of condition in CamelCase or in foo.example.com/CamelCase.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          observedGeneration represents the .metadata.generation that the condition was set based upon.
For instance, if .metadata.generation is currently 12, but the .status.conditions[x].observedGeneration is 9, the condition is out of date
with respect to the current state of the instance.<br/>
          <br/>
            <i>Format</i>: int64<br/>
            <i>Minimum</i>: 0<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.status.dryRun
<sup><sup>[↩ Parent](#tenantrestorestatus)</sup></sup>



DryRunReport lists what a restore would do, before it runs.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>completionTimestamp</b></td>
        <td>string</td>
        <td>
          When the dry run completed.<br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>conflictCount</b></td>
        <td>integer</td>
        <td>
          Number of objects already present in the target namespaces.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>items</b></td>
        <td>integer</td>
        <td>
          Number of objects in the backup selected by the restore.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantrestorestatusdryrunconflictsindex">conflicts</a></b></td>
        <td>[]object</td>
        <td>
          Objects already present in the target namespaces (truncated to the first 100).<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>deniedResources</b></td>
        <td>[]string</td>
        <td>
          Resources the requester cannot create in a target namespace: they are not restored.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>namespacesToCreate</b></td>
        <td>[]string</td>
        <td>
          Target namespaces that do not exist yet and are created by the restore.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>policyExcludedResources</b></td>
        <td>[]string</td>
        <td>
          Resources excluded by policy, such as Secrets in a transfer between Tenants.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>resources</b></td>
        <td>[]string</td>
        <td>
          Resources selected by the restore, in the Velero syntax (e.g. deployments.apps).<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantRestore.status.dryRun.conflicts[index]
<sup><sup>[↩ Parent](#tenantrestorestatusdryrun)</sup></sup>



ObjectReference identifies a Kubernetes object in a report.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>apiVersion</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>kind</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>name</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>namespace</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>

## TenantBackupTransfer
<sup><sup>[↩ Parent](#backupcapsuleclastixiov1alpha1 )</sup></sup>






TenantBackupTransfer is the offer, by the owners of a Tenant, of one of its backups to another Tenant.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
      <td><b>apiVersion</b></td>
      <td>string</td>
      <td>backup.capsule.clastix.io/v1alpha1</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b>kind</b></td>
      <td>string</td>
      <td>TenantBackupTransfer</td>
      <td>true</td>
      </tr>
      <tr>
      <td><b><a href="https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.27/#objectmeta-v1-meta">metadata</a></b></td>
      <td>object</td>
      <td>Refer to the Kubernetes API documentation for the fields of the `metadata` field.</td>
      <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantbackuptransferspec">spec</a></b></td>
        <td>object</td>
        <td>
          TenantBackupTransferSpec offers a backup to another Tenant.
The transfer happens only when an owner of the receiving Tenant accepts it,
by creating a TenantRestore referencing this object.<br/>
          <br/>
            <i>Validations</i>:<li>self == oldSelf: spec is immutable</li>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b><a href="#tenantbackuptransferstatus">status</a></b></td>
        <td>object</td>
        <td>
          TenantBackupTransferStatus is the observed state of a TenantBackupTransfer.<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupTransfer.spec
<sup><sup>[↩ Parent](#tenantbackuptransfer)</sup></sup>



TenantBackupTransferSpec offers a backup to another Tenant.
The transfer happens only when an owner of the receiving Tenant accepts it,
by creating a TenantRestore referencing this object.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>backupName</b></td>
        <td>string</td>
        <td>
          Name of the TenantBackup offered, in the same namespace.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>targetTenant</b></td>
        <td>string</td>
        <td>
          Tenant the backup is offered to.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>includeSecrets</b></td>
        <td>boolean</td>
        <td>
          Secrets are excluded from any transfer, unless explicitly included.<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>validFor</b></td>
        <td>string</td>
        <td>
          How long the offer stays valid.<br/>
          <br/>
            <i>Default</i>: 168h<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupTransfer.status
<sup><sup>[↩ Parent](#tenantbackuptransfer)</sup></sup>



TenantBackupTransferStatus is the observed state of a TenantBackupTransfer.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b><a href="#tenantbackuptransferstatusacceptancesindex">acceptances</a></b></td>
        <td>[]object</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b><a href="#tenantbackuptransferstatusconditionsindex">conditions</a></b></td>
        <td>[]object</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>expiresAt</b></td>
        <td>string</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>failureReason</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: int64<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>phase</b></td>
        <td>enum</td>
        <td>
          TransferPhase is the lifecycle phase of a TenantBackupTransfer.<br/>
          <br/>
            <i>Enum</i>: Pending, Offered, Expired, Invalid<br/>
        </td>
        <td>false</td>
      </tr><tr>
        <td><b>sourceTenant</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>


### TenantBackupTransfer.status.acceptances[index]
<sup><sup>[↩ Parent](#tenantbackuptransferstatus)</sup></sup>



TransferAcceptance records a TenantRestore which accepted the offer.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>name</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>namespace</b></td>
        <td>string</td>
        <td>
          <br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>time</b></td>
        <td>string</td>
        <td>
          <br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>true</td>
      </tr></tbody>
</table>


### TenantBackupTransfer.status.conditions[index]
<sup><sup>[↩ Parent](#tenantbackuptransferstatus)</sup></sup>



Condition contains details for one aspect of the current state of this API Resource.

<table>
    <thead>
        <tr>
            <th>Name</th>
            <th>Type</th>
            <th>Description</th>
            <th>Required</th>
        </tr>
    </thead>
    <tbody><tr>
        <td><b>lastTransitionTime</b></td>
        <td>string</td>
        <td>
          lastTransitionTime is the last time the condition transitioned from one status to another.
This should be when the underlying condition changed.  If that is not known, then using the time when the API field changed is acceptable.<br/>
          <br/>
            <i>Format</i>: date-time<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>message</b></td>
        <td>string</td>
        <td>
          message is a human readable message indicating details about the transition.
This may be an empty string.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>reason</b></td>
        <td>string</td>
        <td>
          reason contains a programmatic identifier indicating the reason for the condition's last transition.
Producers of specific condition types may define expected values and meanings for this field,
and whether the values are considered a guaranteed API.
The value should be a CamelCase string.
This field may not be empty.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>status</b></td>
        <td>enum</td>
        <td>
          status of the condition, one of True, False, Unknown.<br/>
          <br/>
            <i>Enum</i>: True, False, Unknown<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>type</b></td>
        <td>string</td>
        <td>
          type of condition in CamelCase or in foo.example.com/CamelCase.<br/>
        </td>
        <td>true</td>
      </tr><tr>
        <td><b>observedGeneration</b></td>
        <td>integer</td>
        <td>
          observedGeneration represents the .metadata.generation that the condition was set based upon.
For instance, if .metadata.generation is currently 12, but the .status.conditions[x].observedGeneration is 9, the condition is out of date
with respect to the current state of the instance.<br/>
          <br/>
            <i>Format</i>: int64<br/>
            <i>Minimum</i>: 0<br/>
        </td>
        <td>false</td>
      </tr></tbody>
</table>
