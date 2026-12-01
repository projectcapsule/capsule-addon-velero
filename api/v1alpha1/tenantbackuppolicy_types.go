// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TenantBackupPolicySpec is the backup policy decided by the owners of a Tenant,
// within the frame of the chosen TenantBackupClass.
type TenantBackupPolicySpec struct {
	// Name of the TenantBackupClass, chosen like a StorageClass.
	// +kubebuilder:validation:MinLength=1
	ClassName string `json:"className"`
	// +kubebuilder:default={}
	// +optional
	Storage TenantStorage `json:"storage,omitzero"`
	// +kubebuilder:default={}
	// +optional
	Secrets TenantSecrets `json:"secrets,omitzero"`
	// Default retention of the Tenant backups, bounded by the class maximum.
	// Empty means the class default.
	// +optional
	Retention *metav1.Duration `json:"retention,omitempty"`
	// Default volume protection method. Empty means the class default.
	// +optional
	VolumeMethod VolumeMethod `json:"volumeMethod,omitempty"`
	// Enables Velero hooks for the Tenant, if the class allows them.
	// +optional
	EnableHooks bool `json:"enableHooks,omitempty"`
}

// TenantStorage selects where the Tenant backups are stored.
// +kubebuilder:validation:XValidation:rule="!has(self.mode) || self.mode != 'bringYourOwn' || has(self.bringYourOwn)",message="bringYourOwn storage requires its configuration"
type TenantStorage struct {
	// Storage mode. Empty means the class default.
	// +optional
	Mode StorageMode `json:"mode,omitempty"`
	// Storage provided by the Tenant, used in bringYourOwn mode.
	// +optional
	BringYourOwn *BringYourOwnStorage `json:"bringYourOwn,omitempty"`
}

// BringYourOwnStorage is an S3-compatible storage provided by the Tenant.
type BringYourOwnStorage struct {
	// HTTPS endpoint of the S3-compatible service. Its resolved addresses are checked
	// against the class frame, at admission and before every use.
	// +kubebuilder:validation:Pattern=`^https://`
	Endpoint string `json:"endpoint"`
	// +kubebuilder:validation:MinLength=3
	Bucket string `json:"bucket"`
	// +optional
	Prefix string `json:"prefix,omitempty"`
	// +optional
	Region string `json:"region,omitempty"`
	// Secret holding the credentials file, in a namespace of the Tenant.
	CredentialsSecretRef TenantSecretKeyReference `json:"credentialsSecretRef"`
	// CA bundle of the endpoint.
	// +optional
	CACert []byte `json:"caCert,omitempty"`
}

// TenantSecretKeyReference points to a key of a Secret in a namespace of the Tenant.
type TenantSecretKeyReference struct {
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +kubebuilder:default=cloud
	// +optional
	Key string `json:"key,omitempty"`
}

// TenantSecrets decides which application Secrets of the Tenant are backed up.
type TenantSecrets struct {
	// Tenant-wide mode. Empty means the class default.
	// +optional
	Mode SecretsMode `json:"mode,omitempty"`
	// Mode of specific namespaces, overriding the Tenant-wide one.
	// +optional
	// +listType=map
	// +listMapKey=namespace
	NamespaceOverrides []NamespaceSecretsMode `json:"namespaceOverrides,omitempty"`
	// In esoOnly mode, what to do with a Secret ESO could not rebuild: flag it or refuse the backup.
	// +kubebuilder:default=warn
	// +optional
	Unrebuildable UnrebuildableSecretsPolicy `json:"unrebuildable,omitempty"`
}

// NamespaceSecretsMode overrides the Secrets mode of a namespace.
type NamespaceSecretsMode struct {
	// +kubebuilder:validation:MinLength=1
	Namespace string      `json:"namespace"`
	Mode      SecretsMode `json:"mode"`
}

// TenantBackupPolicyStatus is the observed state of a TenantBackupPolicy.
type TenantBackupPolicyStatus struct {
	// VeleroInstance the Tenant is placed on.
	// +optional
	Instance string `json:"instance,omitempty"`
	// Namespace of the VeleroInstance.
	// +optional
	InstanceNamespace string `json:"instanceNamespace,omitempty"`
	// BackupStorageLocation of the Tenant, in the instance namespace.
	// +optional
	StorageLocation string `json:"storageLocation,omitempty"`
	// Storage mode in use.
	// +optional
	StorageMode StorageMode `json:"storageMode,omitempty"`
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=tbp
// +kubebuilder:printcolumn:name="Class",type="string",JSONPath=".spec.className"
// +kubebuilder:printcolumn:name="Instance",type="string",JSONPath=".status.instance"
// +kubebuilder:printcolumn:name="Storage",type="string",JSONPath=".status.storageMode"
// +kubebuilder:printcolumn:name="Ready",type="string",JSONPath=".status.conditions[?(@.type==\"Ready\")].status"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// TenantBackupPolicy is the backup policy of a Tenant: its name is the name of the Tenant.
// Only the owners of the Tenant can manage it.
type TenantBackupPolicy struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	Spec TenantBackupPolicySpec `json:"spec"`
	// +optional
	Status TenantBackupPolicyStatus `json:"status,omitzero"`
}

// TenantName returns the name of the Tenant the policy belongs to.
func (in *TenantBackupPolicy) TenantName() string {
	return in.GetName()
}

// NamespaceSecretsMode returns the configured Secrets mode of a namespace, falling back to the Tenant-wide mode.
func (in *TenantBackupPolicy) NamespaceSecretsMode(namespace string) SecretsMode {
	for _, o := range in.Spec.Secrets.NamespaceOverrides {
		if o.Namespace == namespace {
			return o.Mode
		}
	}

	return in.Spec.Secrets.Mode
}

// +kubebuilder:object:root=true

// TenantBackupPolicyList contains a list of TenantBackupPolicy.
type TenantBackupPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`

	Items []TenantBackupPolicy `json:"items"`
}
