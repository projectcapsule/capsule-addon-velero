// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TenantBackupClassSpec is the service frame published by the platform administrator.
// Every level below (Tenant owner, Tenant user) can only narrow what the class allows.
type TenantBackupClassSpec struct {
	// Selects the VeleroInstances which may host Tenants of this class.
	// An empty selector selects every instance.
	// +optional
	InstanceSelector *metav1.LabelSelector `json:"instanceSelector,omitempty"`
	// +kubebuilder:default={}
	// +optional
	Retention RetentionBounds `json:"retention,omitzero"`
	// +kubebuilder:default={}
	// +optional
	Scheduling SchedulingBounds `json:"scheduling,omitzero"`
	// +kubebuilder:default={}
	// +optional
	Concurrency ConcurrencyBounds `json:"concurrency,omitzero"`
	// +kubebuilder:default={}
	// +optional
	Storage StorageBounds `json:"storage,omitzero"`
	// +kubebuilder:default={}
	// +optional
	Secrets SecretsBounds `json:"secrets,omitzero"`
	// +kubebuilder:default={}
	// +optional
	Volumes VolumeBounds `json:"volumes,omitzero"`
	// +kubebuilder:default={}
	// +optional
	Hooks HookBounds `json:"hooks,omitzero"`
}

// RetentionBounds frames how long backups are kept.
// +kubebuilder:validation:XValidation:rule="!has(self.default) || !has(self.max) || duration(self.default) <= duration(self.max)",message="default retention cannot exceed the maximum"
type RetentionBounds struct {
	// Retention applied when neither the owner nor the user sets one.
	// +kubebuilder:default="720h"
	// +optional
	Default metav1.Duration `json:"default,omitzero"`
	// Maximum retention a Tenant can request.
	// +kubebuilder:default="2160h"
	// +optional
	Max metav1.Duration `json:"max,omitzero"`
}

// SchedulingBounds caps the frequency of scheduled backups.
type SchedulingBounds struct {
	// Minimum interval between two runs of a schedule.
	// +kubebuilder:default="1h"
	// +optional
	MinInterval metav1.Duration `json:"minInterval,omitzero"`
	// Maximum number of schedules per Tenant.
	// +kubebuilder:default=10
	// +kubebuilder:validation:Minimum=0
	// +optional
	MaxSchedulesPerTenant int32 `json:"maxSchedulesPerTenant,omitempty"`
}

// ConcurrencyBounds caps the operations a single Tenant can run at once.
type ConcurrencyBounds struct {
	// Maximum number of backups and restores of a Tenant in progress at the same time.
	// +kubebuilder:default=2
	// +kubebuilder:validation:Minimum=1
	// +optional
	MaxOperationsPerTenant int32 `json:"maxOperationsPerTenant,omitempty"`
}

// StorageBounds frames where Tenant backups are stored.
type StorageBounds struct {
	// +kubebuilder:default={s3}
	// +kubebuilder:validation:MinItems=1
	// +optional
	AllowedModes []StorageMode `json:"allowedModes,omitempty"`
	// +kubebuilder:default=s3
	// +optional
	DefaultMode StorageMode `json:"defaultMode,omitempty"`
	// Platform object storage used in s3 mode.
	// +optional
	S3 *ObjectStorageTemplate `json:"s3,omitempty"`
	// Platform object storage used in openstack mode.
	// +optional
	OpenStack *ObjectStorageTemplate `json:"openstack,omitempty"`
	// Per-Tenant credentials of the platform object storage, read from OpenBao by ESO.
	// The remote key is a template, e.g. "capsule-velero/{{ .Tenant }}/storage", so that
	// every Tenant gets credentials limited to its own bucket.
	// +optional
	Credentials *ExternalSecretSource `json:"credentials,omitempty"`
	// Frame of the storage provided by Tenants.
	// +optional
	BringYourOwn *BringYourOwnBounds `json:"bringYourOwn,omitempty"`
}

// ObjectStorageTemplate renders the BackupStorageLocation of a Tenant.
type ObjectStorageTemplate struct {
	// Velero object store provider, e.g. velero.io/aws or community.openstack.org/openstack.
	// +kubebuilder:validation:MinLength=1
	Provider string `json:"provider"`
	// Template of the bucket (Swift container) name, rendered with .Tenant and .Instance.
	// +kubebuilder:default="{{ .Tenant }}"
	// +optional
	BucketTemplate string `json:"bucketTemplate,omitempty"`
	// Prefix inside the bucket.
	// +optional
	Prefix string `json:"prefix,omitempty"`
	// Provider configuration of the BackupStorageLocation, e.g. region or s3Url.
	// +optional
	Config map[string]string `json:"config,omitempty"`
	// CA bundle of the object storage endpoint.
	// +optional
	CACert []byte `json:"caCert,omitempty"`
}

// BringYourOwnBounds frames the storage provided by Tenants.
type BringYourOwnBounds struct {
	// Velero object store provider used for Tenant storage; it must be S3-compatible.
	// +kubebuilder:default="velero.io/aws"
	// +optional
	Provider string `json:"provider,omitempty"`
	// Networks a Tenant endpoint may resolve to, besides public addresses.
	// Private, loopback, link-local and other special-purpose addresses are refused unless listed here.
	// +optional
	AllowedCIDRs []string `json:"allowedCIDRs,omitempty"`
	// Networks always refused, even when public.
	// +optional
	DeniedCIDRs []string `json:"deniedCIDRs,omitempty"`
}

// SecretsBounds frames which Secret modes Tenants may use.
type SecretsBounds struct {
	// +kubebuilder:default={include,esoOnly,exclude}
	// +kubebuilder:validation:MinItems=1
	// +optional
	AllowedModes []SecretsMode `json:"allowedModes,omitempty"`
	// +kubebuilder:default=include
	// +optional
	DefaultMode SecretsMode `json:"defaultMode,omitempty"`
}

// VolumeBounds frames how volumes are protected.
type VolumeBounds struct {
	// +kubebuilder:default={csiDataMover,fileSystem,none}
	// +kubebuilder:validation:MinItems=1
	// +optional
	AllowedMethods []VolumeMethod `json:"allowedMethods,omitempty"`
	// +kubebuilder:default=csiDataMover
	// +optional
	DefaultMethod VolumeMethod `json:"defaultMethod,omitempty"`
	// Name of a Velero resource policies ConfigMap, present in the namespace of every
	// selected VeleroInstance, applied to every backup of the class.
	// Use it to fall back to file-system copy for drivers without snapshot support.
	// +optional
	ResourcePolicy string `json:"resourcePolicy,omitempty"`
	// Timeout of asynchronous item operations, such as data mover uploads.
	// +kubebuilder:default="4h"
	// +optional
	ItemOperationTimeout metav1.Duration `json:"itemOperationTimeout,omitzero"`
}

// HookBounds frames the use of Velero hooks.
type HookBounds struct {
	// Allows Tenants to declare Velero backup and restore hooks through Pod annotations.
	// When false, any hook annotation is refused at admission.
	// +optional
	Allowed bool `json:"allowed,omitempty"`
	// Maximum timeout of a hook.
	// +kubebuilder:default="10m"
	// +optional
	MaxTimeout metav1.Duration `json:"maxTimeout,omitzero"`
}

// AllowsStorageMode reports whether the class allows the given storage mode.
func (in *TenantBackupClass) AllowsStorageMode(m StorageMode) bool {
	return slices.Contains(in.Spec.Storage.AllowedModes, m)
}

// AllowsSecretsMode reports whether the class allows the given Secrets mode.
func (in *TenantBackupClass) AllowsSecretsMode(m SecretsMode) bool {
	return slices.Contains(in.Spec.Secrets.AllowedModes, m)
}

// AllowsVolumeMethod reports whether the class allows the given volume method.
func (in *TenantBackupClass) AllowsVolumeMethod(m VolumeMethod) bool {
	return slices.Contains(in.Spec.Volumes.AllowedMethods, m)
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster,shortName=tbc
// +kubebuilder:printcolumn:name="Storage",type="string",JSONPath=".spec.storage.defaultMode"
// +kubebuilder:printcolumn:name="Secrets",type="string",JSONPath=".spec.secrets.defaultMode"
// +kubebuilder:printcolumn:name="Retention",type="string",JSONPath=".spec.retention.default"
// +kubebuilder:printcolumn:name="Max retention",type="string",JSONPath=".spec.retention.max"
// +kubebuilder:printcolumn:name="Hooks",type="boolean",JSONPath=".spec.hooks.allowed"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// TenantBackupClass is a backup service class published by the platform administrator.
// Tenant owners pick one, much like a StorageClass.
type TenantBackupClass struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	Spec TenantBackupClassSpec `json:"spec"`
}

// +kubebuilder:object:root=true

// TenantBackupClassList contains a list of TenantBackupClass.
type TenantBackupClassList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`

	Items []TenantBackupClass `json:"items"`
}
