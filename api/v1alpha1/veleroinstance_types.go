// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// VeleroInstanceSpec describes a shared Velero server (a shard) run by the platform.
type VeleroInstanceSpec struct {
	// Namespace where the Velero server of this instance runs.
	// The namespace is reserved to the platform: Tenants never access it.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="namespace is immutable"
	Namespace string `json:"namespace"`
	// Maximum number of Tenants placed on this instance.
	// +kubebuilder:default=25
	// +kubebuilder:validation:Minimum=1
	// +optional
	Capacity int32 `json:"capacity,omitempty"`
	// When cordoned, no new Tenant is placed on this instance; Tenants already placed are kept.
	// +optional
	Cordoned bool `json:"cordoned,omitempty"`
	// Maximum number of Velero backups and restores in progress at the same time on this instance.
	// Further operations are queued by the addon.
	// +kubebuilder:default=4
	// +kubebuilder:validation:Minimum=1
	// +optional
	MaxConcurrentOperations int32 `json:"maxConcurrentOperations,omitempty"`
	// Kopia repository password of this instance (version 1: one key per Velero instance),
	// read from OpenBao through ESO. When set, the addon manages the velero-repo-credentials
	// Secret of the instance.
	// +optional
	RepositoryKey *ExternalSecretSource `json:"repositoryKey,omitempty"`
}

// VeleroInstanceStatus is the observed state of a VeleroInstance.
type VeleroInstanceStatus struct {
	// Tenants placed on this instance.
	// +optional
	Tenants []string `json:"tenants,omitempty"`
	// Number of Tenants placed on this instance.
	Size int32 `json:"size"`
	// Number of Velero backups and restores in progress, started by the addon.
	InFlightOperations int32 `json:"inFlightOperations"`
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=vi
// +kubebuilder:printcolumn:name="Namespace",type="string",JSONPath=".spec.namespace"
// +kubebuilder:printcolumn:name="Tenants",type="integer",JSONPath=".status.size"
// +kubebuilder:printcolumn:name="Capacity",type="integer",JSONPath=".spec.capacity"
// +kubebuilder:printcolumn:name="In flight",type="integer",JSONPath=".status.inFlightOperations"
// +kubebuilder:printcolumn:name="Cordoned",type="boolean",JSONPath=".spec.cordoned"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// VeleroInstance declares a Velero server shared by several Tenants.
type VeleroInstance struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	Spec VeleroInstanceSpec `json:"spec"`
	// +optional
	Status VeleroInstanceStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// VeleroInstanceList contains a list of VeleroInstance.
type VeleroInstanceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`

	Items []VeleroInstance `json:"items"`
}
