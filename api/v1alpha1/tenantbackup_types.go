// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TenantBackupSpec describes what to back up, within the namespaces of a single Tenant.
type TenantBackupSpec struct {
	// Namespaces of the Tenant to back up. Defaults to the namespace of the object.
	// The requester must be allowed to back up every listed namespace.
	// +optional
	// +listType=set
	IncludedNamespaces []string `json:"includedNamespaces,omitempty"`
	// Resources to include, in the Velero syntax (e.g. deployments, configmaps).
	// +optional
	IncludedResources []string `json:"includedResources,omitempty"`
	// Resources to exclude, in the Velero syntax.
	// +optional
	ExcludedResources []string `json:"excludedResources,omitempty"`
	// Only objects matching the selector are backed up.
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`
	// Retention of the backup, bounded by the class maximum.
	// +optional
	TTL *metav1.Duration `json:"ttl,omitempty"`
	// Secrets mode of this backup. It can narrow the effective mode of the namespaces;
	// widening it requires a dedicated role.
	// +optional
	SecretsMode SecretsMode `json:"secretsMode,omitempty"`
	// Volume protection method. Empty means the Tenant default.
	// +optional
	VolumeMethod VolumeMethod `json:"volumeMethod,omitempty"`
}

// BackupPhase is the lifecycle phase of a TenantBackup.
// +kubebuilder:validation:Enum=Pending;Queued;InProgress;Completed;PartiallyFailed;Failed;Deleting
type BackupPhase string

const (
	BackupPhasePending         BackupPhase = "Pending"
	BackupPhaseQueued          BackupPhase = "Queued"
	BackupPhaseInProgress      BackupPhase = "InProgress"
	BackupPhaseCompleted       BackupPhase = "Completed"
	BackupPhasePartiallyFailed BackupPhase = "PartiallyFailed"
	BackupPhaseFailed          BackupPhase = "Failed"
	BackupPhaseDeleting        BackupPhase = "Deleting"
)

// IsTerminal reports whether the phase is final.
func (p BackupPhase) IsTerminal() bool {
	return p == BackupPhaseCompleted || p == BackupPhasePartiallyFailed || p == BackupPhaseFailed
}

// IsRestorable reports whether a backup in this phase can be restored.
func (p BackupPhase) IsRestorable() bool {
	return p == BackupPhaseCompleted || p == BackupPhasePartiallyFailed
}

// BackupOrigin tells how a TenantBackup came to exist.
// +kubebuilder:validation:Enum=Manual;Schedule;Synced
type BackupOrigin string

const (
	// BackupOriginManual is a backup requested by a Tenant user.
	BackupOriginManual BackupOrigin = "Manual"
	// BackupOriginSchedule is a backup started by a TenantSchedule.
	BackupOriginSchedule BackupOrigin = "Schedule"
	// BackupOriginSynced is a backup found in the Tenant storage, e.g. made on another cluster.
	BackupOriginSynced BackupOrigin = "Synced"
)

// TenantBackupStatus is the observed state of a TenantBackup.
type TenantBackupStatus struct {
	// +optional
	Phase BackupPhase `json:"phase,omitempty"`
	// +optional
	Origin BackupOrigin `json:"origin,omitempty"`
	// Tenant owning the backup.
	// +optional
	Tenant string `json:"tenant,omitempty"`
	// VeleroInstance running the backup.
	// +optional
	Instance string `json:"instance,omitempty"`
	// Name of the Velero backup, in the instance namespace.
	// +optional
	VeleroBackup string `json:"veleroBackup,omitempty"`
	// Namespaces actually in scope, enforced by the controller.
	// +optional
	Namespaces []string `json:"namespaces,omitempty"`
	// Effective Secrets mode, per namespace.
	// +optional
	SecretsModes map[string]SecretsMode `json:"secretsModes,omitempty"`
	// +optional
	StartTimestamp *metav1.Time `json:"startTimestamp,omitempty"`
	// +optional
	CompletionTimestamp *metav1.Time `json:"completionTimestamp,omitempty"`
	// When the backup is garbage collected.
	// +optional
	Expiration *metav1.Time `json:"expiration,omitempty"`
	// +optional
	ItemsBackedUp int `json:"itemsBackedUp,omitempty"`
	// +optional
	TotalItems int `json:"totalItems,omitempty"`
	// +optional
	Warnings int `json:"warnings,omitempty"`
	// +optional
	Errors int `json:"errors,omitempty"`
	// +optional
	FailureReason string `json:"failureReason,omitempty"`
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=tb
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Origin",type="string",JSONPath=".status.origin"
// +kubebuilder:printcolumn:name="Items",type="integer",JSONPath=".status.itemsBackedUp"
// +kubebuilder:printcolumn:name="Errors",type="integer",JSONPath=".status.errors"
// +kubebuilder:printcolumn:name="Expires",type="date",JSONPath=".status.expiration"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:validation:XValidation:rule="self.metadata.name.size() <= 63",message="name must be no more than 63 characters"
// +kubebuilder:validation:XValidation:rule="has(self.spec) == has(oldSelf.spec) && (!has(self.spec) || self.spec == oldSelf.spec)",message="spec is immutable"

// TenantBackup is an on-demand backup of namespaces of a Tenant.
type TenantBackup struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// +optional
	Spec TenantBackupSpec `json:"spec,omitzero"`
	// +optional
	Status TenantBackupStatus `json:"status,omitzero"`
}

// Namespaces returns the namespaces requested by the spec, defaulting to the object namespace.
func (in *TenantBackup) Namespaces() []string {
	return in.Spec.NamespacesOrDefault(in.GetNamespace())
}

// NamespacesOrDefault returns the included namespaces, or the given one when none is listed.
func (in *TenantBackupSpec) NamespacesOrDefault(namespace string) []string {
	if len(in.IncludedNamespaces) == 0 {
		return []string{namespace}
	}

	return in.IncludedNamespaces
}

// +kubebuilder:object:root=true

// TenantBackupList contains a list of TenantBackup.
type TenantBackupList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`

	Items []TenantBackup `json:"items"`
}
