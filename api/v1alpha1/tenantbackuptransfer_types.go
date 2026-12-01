// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TenantBackupTransferSpec offers a backup to another Tenant.
// The transfer happens only when an owner of the receiving Tenant accepts it,
// by creating a TenantRestore referencing this object.
type TenantBackupTransferSpec struct {
	// Name of the TenantBackup offered, in the same namespace.
	// +kubebuilder:validation:MinLength=1
	BackupName string `json:"backupName"`
	// Tenant the backup is offered to.
	// +kubebuilder:validation:MinLength=1
	TargetTenant string `json:"targetTenant"`
	// Secrets are excluded from any transfer, unless explicitly included.
	// +optional
	IncludeSecrets bool `json:"includeSecrets,omitempty"`
	// How long the offer stays valid.
	// +kubebuilder:default="168h"
	// +optional
	ValidFor metav1.Duration `json:"validFor,omitzero"`
}

// TransferPhase is the lifecycle phase of a TenantBackupTransfer.
// +kubebuilder:validation:Enum=Pending;Offered;Expired;Invalid
type TransferPhase string

const (
	TransferPhasePending TransferPhase = "Pending"
	TransferPhaseOffered TransferPhase = "Offered"
	TransferPhaseExpired TransferPhase = "Expired"
	TransferPhaseInvalid TransferPhase = "Invalid"
)

// TransferAcceptance records a TenantRestore which accepted the offer.
type TransferAcceptance struct {
	Namespace string      `json:"namespace"`
	Name      string      `json:"name"`
	Time      metav1.Time `json:"time"`
}

// TenantBackupTransferStatus is the observed state of a TenantBackupTransfer.
type TenantBackupTransferStatus struct {
	// +optional
	Phase TransferPhase `json:"phase,omitempty"`
	// +optional
	SourceTenant string `json:"sourceTenant,omitempty"`
	// +optional
	ExpiresAt *metav1.Time `json:"expiresAt,omitempty"`
	// +optional
	Acceptances []TransferAcceptance `json:"acceptances,omitempty"`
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
// +kubebuilder:resource:shortName=tbt
// +kubebuilder:printcolumn:name="Backup",type="string",JSONPath=".spec.backupName"
// +kubebuilder:printcolumn:name="Target tenant",type="string",JSONPath=".spec.targetTenant"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Expires",type="date",JSONPath=".status.expiresAt"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:validation:XValidation:rule="self.metadata.name.size() <= 63",message="name must be no more than 63 characters"

// TenantBackupTransfer is the offer, by the owners of a Tenant, of one of its backups to another Tenant.
type TenantBackupTransfer struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec is immutable"
	Spec TenantBackupTransferSpec `json:"spec"`
	// +optional
	Status TenantBackupTransferStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// TenantBackupTransferList contains a list of TenantBackupTransfer.
type TenantBackupTransferList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`

	Items []TenantBackupTransfer `json:"items"`
}
