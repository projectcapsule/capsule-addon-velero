// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TenantScheduleSpec describes a recurring backup.
type TenantScheduleSpec struct {
	// Cron expression, in the Velero schedule syntax (e.g. "0 2 * * *" or "@every 6h").
	// Runs cannot be closer than the class minimum interval.
	// +kubebuilder:validation:MinLength=1
	Schedule string `json:"schedule"`
	// Suspends the schedule.
	// +optional
	Paused bool `json:"paused,omitempty"`
	// Backup started at every run.
	// +optional
	Template TenantBackupSpec `json:"template,omitzero"`
}

// SchedulePhase is the lifecycle phase of a TenantSchedule.
// +kubebuilder:validation:Enum=Pending;Enabled;Paused;Failed
type SchedulePhase string

const (
	SchedulePhasePending SchedulePhase = "Pending"
	SchedulePhaseEnabled SchedulePhase = "Enabled"
	SchedulePhasePaused  SchedulePhase = "Paused"
	SchedulePhaseFailed  SchedulePhase = "Failed"
)

// TenantScheduleStatus is the observed state of a TenantSchedule.
type TenantScheduleStatus struct {
	// +optional
	Phase SchedulePhase `json:"phase,omitempty"`
	// +optional
	Tenant string `json:"tenant,omitempty"`
	// +optional
	Instance string `json:"instance,omitempty"`
	// Name of the Velero schedule, in the instance namespace.
	// +optional
	VeleroSchedule string `json:"veleroSchedule,omitempty"`
	// +optional
	LastBackup *metav1.Time `json:"lastBackup,omitempty"`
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
// +kubebuilder:resource:shortName=ts
// +kubebuilder:printcolumn:name="Schedule",type="string",JSONPath=".spec.schedule"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Last backup",type="date",JSONPath=".status.lastBackup"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:validation:XValidation:rule="self.metadata.name.size() <= 63",message="name must be no more than 63 characters"

// TenantSchedule backs up namespaces of a Tenant on a schedule.
type TenantSchedule struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitzero"`

	Spec TenantScheduleSpec `json:"spec"`
	// +optional
	Status TenantScheduleStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// TenantScheduleList contains a list of TenantSchedule.
type TenantScheduleList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`

	Items []TenantSchedule `json:"items"`
}
