// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package v1alpha1 contains the API of the capsule-velero addon.
//
// Platform administrators publish the service frame (VeleroInstance and
// TenantBackupClass); Tenant owners pick a class and narrow it with a
// TenantBackupPolicy; Tenant users declare TenantBackup, TenantSchedule and
// TenantRestore objects in their namespaces. Tenants never interact with Velero.
//
// +kubebuilder:object:generate=true
// +groupName=backup.capsule.clastix.io
package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var (
	// GroupVersion is group version used to register these objects.
	GroupVersion = schema.GroupVersion{Group: "backup.capsule.clastix.io", Version: "v1alpha1"}

	// SchemeBuilder registers the types of this group-version.
	SchemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)

	// AddToScheme adds the types in this group-version to the given scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)

func addKnownTypes(s *runtime.Scheme) error {
	s.AddKnownTypes(GroupVersion,
		&VeleroInstance{}, &VeleroInstanceList{},
		&TenantBackupClass{}, &TenantBackupClassList{},
		&TenantBackupPolicy{}, &TenantBackupPolicyList{},
		&TenantBackup{}, &TenantBackupList{},
		&TenantSchedule{}, &TenantScheduleList{},
		&TenantRestore{}, &TenantRestoreList{},
		&TenantBackupTransfer{}, &TenantBackupTransferList{},
	)
	metav1.AddToGroupVersion(s, GroupVersion)

	return nil
}
