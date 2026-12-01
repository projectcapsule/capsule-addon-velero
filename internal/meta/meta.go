// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package meta holds the labels, annotations, finalizers and naming rules shared
// by the controller, the admission webhooks and the Velero plugin.
package meta

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

const (
	domain = "backup.capsule.clastix.io"

	// TenantLabel marks Velero objects (and mirrored TenantBackups) with the Tenant they belong to.
	TenantLabel = domain + "/tenant"
	// OriginNamespaceLabel is the namespace of the addon object a Velero object was created for.
	OriginNamespaceLabel = domain + "/origin-namespace"
	// OriginNameLabel is the name of the addon object a Velero object was created for.
	OriginNameLabel = domain + "/origin-name"
	// OriginKindLabel is the kind of the addon object a Velero object was created for.
	OriginKindLabel = domain + "/origin-kind"
	// ManagedByLabel marks objects managed by the addon in the Velero instance namespaces.
	ManagedByLabel = "app.kubernetes.io/managed-by"
	// ManagedByValue is the value of ManagedByLabel.
	ManagedByValue = "capsule-velero"

	// ScopeAnnotation lists, comma separated, the namespaces a Velero backup or restore may touch.
	// It is set by the controller and enforced again by the Velero plugin.
	ScopeAnnotation = domain + "/scope"
	// SecretsModesAnnotation is the JSON map of the effective Secrets mode per namespace of a backup.
	SecretsModesAnnotation = domain + "/secrets-modes"
	// UnrebuildableAnnotation is the esoOnly policy for Secrets ESO cannot rebuild.
	UnrebuildableAnnotation = domain + "/unrebuildable-secrets"
	// StorageClassMappingAnnotation is the JSON StorageClass mapping of a restore.
	StorageClassMappingAnnotation = domain + "/storage-class-mapping"
	// RegistryMappingAnnotation is the JSON image registry mapping of a restore.
	RegistryMappingAnnotation = domain + "/registry-mapping"
	// ExcludeSecretsAnnotation asks the plugin to skip every Secret of a restore.
	ExcludeSecretsAnnotation = domain + "/exclude-secrets"
	// HooksAnnotation is the JSON hook frame of the Tenant receiving a restore, enforced by the
	// plugin on the restore hooks of restored Pods.
	HooksAnnotation = domain + "/hooks"
	// RequesterAnnotation records, at admission, the identity which created an addon object.
	RequesterAnnotation = domain + "/requester"
	// VeleroBackupAnnotation binds a mirrored TenantBackup to an existing Velero backup.
	VeleroBackupAnnotation = domain + "/velero-backup"
	// InstanceAnnotation is the VeleroInstance of a mirrored TenantBackup.
	InstanceAnnotation = domain + "/instance"

	// Finalizer guards the deletion of Velero objects created for addon objects.
	Finalizer = domain + "/finalizer"

	// OriginKindBackup is the origin kind of Velero backups created for a TenantBackup.
	OriginKindBackup = "TenantBackup"
	// OriginKindSchedule is the origin kind of Velero objects created for a TenantSchedule.
	OriginKindSchedule = "TenantSchedule"
	// OriginKindRestore is the origin kind of Velero restores created for a TenantRestore.
	OriginKindRestore = "TenantRestore"
)

// Scope encodes a list of namespaces for ScopeAnnotation.
func Scope(namespaces []string) string {
	s := slices.Clone(namespaces)
	slices.Sort(s)

	return strings.Join(slices.Compact(s), ",")
}

// ParseScope decodes ScopeAnnotation.
func ParseScope(value string) map[string]struct{} {
	out := map[string]struct{}{}

	for ns := range strings.SplitSeq(value, ",") {
		if ns = strings.TrimSpace(ns); ns != "" {
			out[ns] = struct{}{}
		}
	}

	return out
}

// VeleroName returns a deterministic name for a Velero object created for an addon object,
// unique within a Velero instance namespace and short enough to be used as a label value.
// The UID makes every incarnation of an object distinct: an object deleted and created again
// never binds to the Velero object of its predecessor, still being deleted.
func VeleroName(tenant, namespace, name string, uid types.UID) string {
	sum := sha256.Sum256([]byte(tenant + "/" + namespace + "/" + name + "/" + string(uid)))
	suffix := hex.EncodeToString(sum[:])[:10]

	prefix := tenant + "-" + name
	if len(prefix) > 52 {
		prefix = prefix[:52]
	}

	return strings.TrimRight(prefix, "-.") + "-" + suffix
}

// ScheduleVeleroName returns the name of a Velero schedule. It is shorter than VeleroName because
// Velero appends a 15 characters timestamp to the backups it starts, and the mirrored TenantBackups
// must keep a name of at most 63 characters.
func ScheduleVeleroName(tenant, namespace, name string) string {
	sum := sha256.Sum256([]byte(tenant + "/" + namespace + "/" + name))
	suffix := hex.EncodeToString(sum[:])[:10]

	prefix := tenant + "-" + name
	if len(prefix) > 37 {
		prefix = prefix[:37]
	}

	return strings.TrimRight(prefix, "-.") + "-" + suffix
}

// StorageLocationName returns the name of the BackupStorageLocation of a Tenant.
func StorageLocationName(tenant string) string {
	return "capsule-" + tenant
}

// StorageSecretName returns the name of the Secret holding the storage credentials of a Tenant.
func StorageSecretName(tenant string) string {
	return "capsule-" + tenant + "-storage"
}

// SetRequester records the requester identity on an object.
func SetRequester(obj client.Object, r v1alpha1.Requester) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}

	annotations := obj.GetAnnotations()
	if annotations == nil {
		annotations = map[string]string{}
	}

	annotations[RequesterAnnotation] = string(raw)
	obj.SetAnnotations(annotations)

	return nil
}

// GetRequester reads the requester identity of an object.
func GetRequester(obj client.Object) (v1alpha1.Requester, error) {
	var r v1alpha1.Requester

	raw, ok := obj.GetAnnotations()[RequesterAnnotation]
	if !ok {
		return r, fmt.Errorf("missing %s annotation", RequesterAnnotation)
	}

	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return r, fmt.Errorf("invalid %s annotation: %w", RequesterAnnotation, err)
	}

	if r.Username == "" {
		return r, fmt.Errorf("invalid %s annotation: empty username", RequesterAnnotation)
	}

	return r, nil
}

// OriginLabels returns the labels binding a Velero object to its addon object.
func OriginLabels(tenant, kind string, obj client.Object) map[string]string {
	return map[string]string{
		TenantLabel:          tenant,
		OriginKindLabel:      kind,
		OriginNamespaceLabel: obj.GetNamespace(),
		OriginNameLabel:      truncateLabel(obj.GetName()),
		ManagedByLabel:       ManagedByValue,
	}
}

func truncateLabel(v string) string {
	if len(v) <= 63 {
		return v
	}

	return strings.TrimRight(v[:63], "-._")
}
