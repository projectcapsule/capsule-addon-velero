// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RestoreSource selects the backup to restore: a backup of the same Tenant, or
// a backup another Tenant offered through a TenantBackupTransfer.
// +kubebuilder:validation:XValidation:rule="has(self.backup) != has(self.transfer)",message="exactly one of backup or transfer must be set"
type RestoreSource struct {
	// A TenantBackup of the same Tenant.
	// +optional
	Backup *BackupReference `json:"backup,omitempty"`
	// A TenantBackupTransfer offered to the Tenant by another Tenant.
	// Only an owner of the receiving Tenant can accept it.
	// +optional
	Transfer *TransferReference `json:"transfer,omitempty"`
}

// BackupReference points to a TenantBackup.
type BackupReference struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// Namespace of the TenantBackup; defaults to the namespace of the TenantRestore.
	// +optional
	Namespace string `json:"namespace,omitempty"`
}

// TransferReference points to a TenantBackupTransfer of another Tenant.
type TransferReference struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`
}

// ExistingResourcePolicy tells what to do with objects already present in the target namespace.
//
//   - none: existing objects are kept, the backed up version is skipped.
//   - update: existing objects are overwritten; it requires a dedicated role.
//
// +kubebuilder:validation:Enum=none;update
type ExistingResourcePolicy string

const (
	ExistingResourcePolicyNone   ExistingResourcePolicy = "none"
	ExistingResourcePolicyUpdate ExistingResourcePolicy = "update"
)

// ConflictPolicy tells whether the restore proceeds when its dry run reports conflicts.
// +kubebuilder:validation:Enum=Proceed;Abort
type ConflictPolicy string

const (
	ConflictPolicyProceed ConflictPolicy = "Proceed"
	ConflictPolicyAbort   ConflictPolicy = "Abort"
)

// TenantRestoreSpec describes a restore into namespaces of the Tenant.
type TenantRestoreSpec struct {
	Source RestoreSource `json:"source"`
	// Namespaces of the backup to restore. Defaults to every namespace of the backup.
	// +optional
	// +listType=set
	IncludedNamespaces []string `json:"includedNamespaces,omitempty"`
	// Restores a backed up namespace (key) into another namespace of the Tenant (value).
	// Missing target namespaces are created with the rights of the requester,
	// under the same rules as a manual creation.
	// +optional
	NamespaceMapping map[string]string `json:"namespaceMapping,omitempty"`
	// +optional
	IncludedResources []string `json:"includedResources,omitempty"`
	// +optional
	ExcludedResources []string `json:"excludedResources,omitempty"`
	// +optional
	LabelSelector *metav1.LabelSelector `json:"labelSelector,omitempty"`
	// +kubebuilder:default=none
	// +optional
	ExistingResourcePolicy ExistingResourcePolicy `json:"existingResourcePolicy,omitempty"`
	// What to do when the dry run reports conflicts.
	// +kubebuilder:default=Proceed
	// +optional
	OnConflict ConflictPolicy `json:"onConflict,omitempty"`
	// Stops after the dry run, without restoring anything.
	// +optional
	DryRun bool `json:"dryRun,omitempty"`
	// Maps a backed up StorageClass (key) to a StorageClass of this environment (value).
	// +optional
	StorageClassMapping map[string]string `json:"storageClassMapping,omitempty"`
	// Maps a backed up image registry (key) to a registry of this environment (value).
	// +optional
	RegistryMapping map[string]string `json:"registryMapping,omitempty"`
	// Restores volume contents.
	// +kubebuilder:default=true
	// +optional
	RestoreVolumes *bool `json:"restoreVolumes,omitempty"`
}

// RestorePhase is the lifecycle phase of a TenantRestore.
// +kubebuilder:validation:Enum=Pending;Queued;DryRunInProgress;DryRunCompleted;InProgress;Completed;PartiallyFailed;Failed
type RestorePhase string

const (
	RestorePhasePending          RestorePhase = "Pending"
	RestorePhaseQueued           RestorePhase = "Queued"
	RestorePhaseDryRunInProgress RestorePhase = "DryRunInProgress"
	RestorePhaseDryRunCompleted  RestorePhase = "DryRunCompleted"
	RestorePhaseInProgress       RestorePhase = "InProgress"
	RestorePhaseCompleted        RestorePhase = "Completed"
	RestorePhasePartiallyFailed  RestorePhase = "PartiallyFailed"
	RestorePhaseFailed           RestorePhase = "Failed"
)

// IsTerminal reports whether the phase is final.
func (p RestorePhase) IsTerminal() bool {
	switch p {
	case RestorePhaseDryRunCompleted, RestorePhaseCompleted, RestorePhasePartiallyFailed, RestorePhaseFailed:
		return true
	default:
		return false
	}
}

// DryRunReport lists what a restore would do, before it runs.
type DryRunReport struct {
	// Number of objects in the backup selected by the restore.
	Items int `json:"items"`
	// Resources selected by the restore, in the Velero syntax (e.g. deployments.apps).
	// +optional
	Resources []string `json:"resources,omitempty"`
	// Number of objects already present in the target namespaces.
	ConflictCount int `json:"conflictCount"`
	// Objects already present in the target namespaces (truncated to the first 100).
	// +optional
	Conflicts []ObjectReference `json:"conflicts,omitempty"`
	// Target namespaces that do not exist yet and are created by the restore.
	// +optional
	NamespacesToCreate []string `json:"namespacesToCreate,omitempty"`
	// Resources the requester cannot create in a target namespace: they are not restored.
	// +optional
	DeniedResources []string `json:"deniedResources,omitempty"`
	// Resources excluded by policy, such as Secrets in a transfer between Tenants.
	// +optional
	PolicyExcludedResources []string `json:"policyExcludedResources,omitempty"`
	// When the dry run completed.
	CompletionTimestamp metav1.Time `json:"completionTimestamp"`
}

// TenantRestoreStatus is the observed state of a TenantRestore.
type TenantRestoreStatus struct {
	// +optional
	Phase RestorePhase `json:"phase,omitempty"`
	// Tenant receiving the restore.
	// +optional
	Tenant string `json:"tenant,omitempty"`
	// Tenant owning the backup.
	// +optional
	SourceTenant string `json:"sourceTenant,omitempty"`
	// VeleroInstance running the restore.
	// +optional
	Instance string `json:"instance,omitempty"`
	// +optional
	VeleroBackup string `json:"veleroBackup,omitempty"`
	// +optional
	VeleroRestore string `json:"veleroRestore,omitempty"`
	// Effective mapping of backed up namespaces to target namespaces.
	// +optional
	NamespaceMapping map[string]string `json:"namespaceMapping,omitempty"`
	// +optional
	DryRun *DryRunReport `json:"dryRun,omitempty"`
	// +optional
	StartTimestamp *metav1.Time `json:"startTimestamp,omitempty"`
	// +optional
	CompletionTimestamp *metav1.Time `json:"completionTimestamp,omitempty"`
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
// +kubebuilder:resource:shortName=tr
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Conflicts",type="integer",JSONPath=".status.dryRun.conflictCount"
// +kubebuilder:printcolumn:name="Errors",type="integer",JSONPath=".status.errors"
// +kubebuilder:printcolumn:name="Source tenant",type="string",JSONPath=".status.sourceTenant",priority=1
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:validation:XValidation:rule="self.metadata.name.size() <= 63",message="name must be no more than 63 characters"

// TenantRestore restores a backup into namespaces of the Tenant.
// Every restore is preceded by a dry run listing conflicts.
type TenantRestore struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec is immutable"
	Spec TenantRestoreSpec `json:"spec"`
	// +optional
	Status TenantRestoreStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// TenantRestoreList contains a list of TenantRestore.
type TenantRestoreList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`

	Items []TenantRestore `json:"items"`
}
