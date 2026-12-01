// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package translate turns the requests of Tenants into Velero orders.
// Every function is pure: the scope it receives has already been enforced by the caller.
package translate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
)

// AlwaysExcluded lists resources never backed up nor restored for Tenants:
// events are noise, and the addon objects must go through admission to be created.
var AlwaysExcluded = []string{
	"events",
	"events.events.k8s.io",
	"tenantbackups.backup.capsule.clastix.io",
	"tenantschedules.backup.capsule.clastix.io",
	"tenantrestores.backup.capsule.clastix.io",
	"tenantbackuptransfers.backup.capsule.clastix.io",
}

// TransferExcluded lists resources never transferred between Tenants:
// a RoleBinding restored by Velero would bypass the RBAC escalation checks.
var TransferExcluded = []string{
	"rolebindings.rbac.authorization.k8s.io",
}

// CredentialsKey is the key of the storage credentials file in Secrets.
const CredentialsKey = "cloud"

// BackupInput gathers what is needed to build a Velero backup.
type BackupInput struct {
	Tenant          string
	InstanceNS      string
	StorageLocation string
	Class           *v1alpha1.TenantBackupClass
	Spec            *v1alpha1.TenantBackupSpec
	Effective       *policy.Backup
	Origin          client.Object
	OriginKind      string
}

// BackupSpec builds the spec of a Velero backup.
func BackupSpec(in *BackupInput) velerov1.BackupSpec {
	excluded := append(slices.Clone(in.Spec.ExcludedResources), AlwaysExcluded...)
	if !in.Effective.AnySecretsIncluded() {
		// No namespace backs up Secret values: let Velero skip them altogether.
		// Otherwise, the plugin filters Secrets namespace by namespace.
		excluded = append(excluded, "secrets")
	}

	spec := velerov1.BackupSpec{
		IncludedNamespaces:      in.Effective.SortedNamespaces(),
		IncludedResources:       slices.Clone(in.Spec.IncludedResources),
		ExcludedResources:       dedup(excluded),
		LabelSelector:           in.Spec.LabelSelector.DeepCopy(),
		IncludeClusterResources: new(false),
		StorageLocation:         in.StorageLocation,
		TTL:                     metav1.Duration{Duration: in.Effective.TTL},
		ItemOperationTimeout:    in.Class.Spec.Volumes.ItemOperationTimeout,
		Metadata:                velerov1.Metadata{Labels: meta.OriginLabels(in.Tenant, in.OriginKind, in.Origin)},
	}

	switch in.Effective.VolumeMethod {
	case v1alpha1.VolumeMethodFileSystem:
		spec.SnapshotVolumes = new(false)
		spec.DefaultVolumesToFsBackup = new(true)
	case v1alpha1.VolumeMethodNone:
		spec.SnapshotVolumes = new(false)
		spec.DefaultVolumesToFsBackup = new(false)
	default:
		spec.SnapshotVolumes = new(true)
		spec.SnapshotMoveData = new(true)
		spec.DefaultVolumesToFsBackup = new(false)
	}

	if rp := in.Class.Spec.Volumes.ResourcePolicy; rp != "" {
		spec.ResourcePolicy = &corev1.TypedLocalObjectReference{Kind: "configmap", Name: rp}
	}

	return spec
}

func backupAnnotations(in *BackupInput) (map[string]string, error) {
	modes, err := json.Marshal(in.Effective.SecretsModes)
	if err != nil {
		return nil, err
	}

	return map[string]string{
		meta.ScopeAnnotation:         meta.Scope(in.Effective.SortedNamespaces()),
		meta.SecretsModesAnnotation:  string(modes),
		meta.UnrebuildableAnnotation: string(in.Effective.Unrebuildable),
	}, nil
}

// Backup builds a Velero backup.
func Backup(in *BackupInput, name string) (*velerov1.Backup, error) {
	annotations, err := backupAnnotations(in)
	if err != nil {
		return nil, err
	}

	return &velerov1.Backup{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   in.InstanceNS,
			Labels:      meta.OriginLabels(in.Tenant, in.OriginKind, in.Origin),
			Annotations: annotations,
		},
		Spec: BackupSpec(in),
	}, nil
}

// Schedule builds a Velero schedule. Its annotations are copied by Velero to every backup it starts,
// so that the plugin enforces the same scope on scheduled backups.
func Schedule(in *BackupInput, name, cron string, paused bool) (*velerov1.Schedule, error) {
	annotations, err := backupAnnotations(in)
	if err != nil {
		return nil, err
	}

	return &velerov1.Schedule{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   in.InstanceNS,
			Labels:      meta.OriginLabels(in.Tenant, in.OriginKind, in.Origin),
			Annotations: annotations,
		},
		Spec: velerov1.ScheduleSpec{
			Template:                   BackupSpec(in),
			Schedule:                   cron,
			Paused:                     paused,
			UseOwnerReferencesInBackup: new(false),
		},
	}, nil
}

// RestoreInput gathers what is needed to build a Velero restore.
type RestoreInput struct {
	Tenant       string
	InstanceNS   string
	VeleroBackup string
	Spec         *v1alpha1.TenantRestoreSpec
	// Mapping maps every restored source namespace to its target namespace.
	Mapping map[string]string
	// Excluded lists resources excluded by the dry run or by policy.
	Excluded       []string
	ExcludeSecrets bool
	Origin         client.Object
	Timeout        metav1.Duration
	// Requester is replayed by the plugin: every restored item must be creatable by it.
	Requester v1alpha1.Requester
	// Hooks is the hook frame of the Tenant receiving the restore, enforced by the plugin.
	Hooks policy.HookFrame
}

// Restore builds a Velero restore.
func Restore(in *RestoreInput, name string) (*velerov1.Restore, error) {
	sources := slices.Sorted(maps.Keys(in.Mapping))
	targets := make([]string, 0, len(in.Mapping))
	mapping := map[string]string{}

	for _, src := range sources {
		dst := in.Mapping[src]
		targets = append(targets, dst)

		if dst != src {
			mapping[src] = dst
		}
	}

	excluded := slices.Concat(in.Spec.ExcludedResources, in.Excluded, AlwaysExcluded)
	if in.ExcludeSecrets {
		excluded = append(excluded, "secrets")
	}

	policyType := velerov1.PolicyTypeNone
	if in.Spec.ExistingResourcePolicy == v1alpha1.ExistingResourcePolicyUpdate {
		policyType = velerov1.PolicyTypeUpdate
	}

	hooks, err := json.Marshal(in.Hooks)
	if err != nil {
		return nil, err
	}

	annotations := map[string]string{
		meta.ScopeAnnotation: meta.Scope(targets),
		meta.HooksAnnotation: string(hooks),
	}

	if in.ExcludeSecrets {
		annotations[meta.ExcludeSecretsAnnotation] = "true"
	}

	for key, m := range map[string]map[string]string{
		meta.StorageClassMappingAnnotation: in.Spec.StorageClassMapping,
		meta.RegistryMappingAnnotation:     in.Spec.RegistryMapping,
	} {
		if len(m) == 0 {
			continue
		}

		raw, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}

		annotations[key] = string(raw)
	}

	r := &velerov1.Restore{
		ObjectMeta: metav1.ObjectMeta{
			Name:        name,
			Namespace:   in.InstanceNS,
			Labels:      meta.OriginLabels(in.Tenant, meta.OriginKindRestore, in.Origin),
			Annotations: annotations,
		},
		Spec: velerov1.RestoreSpec{
			BackupName:              in.VeleroBackup,
			IncludedNamespaces:      sources,
			NamespaceMapping:        mapping,
			IncludedResources:       slices.Clone(in.Spec.IncludedResources),
			ExcludedResources:       dedup(excluded),
			LabelSelector:           in.Spec.LabelSelector.DeepCopy(),
			IncludeClusterResources: new(false),
			RestorePVs:              new(in.Spec.RestoreVolumes == nil || *in.Spec.RestoreVolumes),
			ExistingResourcePolicy:  policyType,
			ItemOperationTimeout:    in.Timeout,
		},
	}

	if len(mapping) == 0 {
		r.Spec.NamespaceMapping = nil
	}

	if err := meta.SetRequester(r, in.Requester); err != nil {
		return nil, err
	}

	return r, nil
}

// TemplateData is available to the class templates.
type TemplateData struct {
	Tenant   string
	Instance string
}

// Render renders a class template.
func Render(tpl string, data TemplateData) (string, error) {
	t, err := template.New("").Option("missingkey=error").Parse(tpl)
	if err != nil {
		return "", fmt.Errorf("invalid template %q: %w", tpl, err)
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("cannot render template %q: %w", tpl, err)
	}

	out := strings.TrimSpace(buf.String())
	if out == "" {
		return "", fmt.Errorf("template %q renders to an empty value", tpl)
	}

	return out, nil
}

// StorageLocation builds the BackupStorageLocation of a Tenant.
func StorageLocation(
	class *v1alpha1.TenantBackupClass,
	p *v1alpha1.TenantBackupPolicy,
	mode v1alpha1.StorageMode,
	instance *v1alpha1.VeleroInstance,
) (*velerov1.BackupStorageLocation, error) {
	tenant := p.TenantName()
	data := TemplateData{Tenant: tenant, Instance: instance.Name}

	bsl := &velerov1.BackupStorageLocation{
		ObjectMeta: metav1.ObjectMeta{
			Name:      meta.StorageLocationName(tenant),
			Namespace: instance.Spec.Namespace,
			Labels: map[string]string{
				meta.TenantLabel:    tenant,
				meta.ManagedByLabel: meta.ManagedByValue,
			},
		},
		Spec: velerov1.BackupStorageLocationSpec{
			Credential: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: meta.StorageSecretName(tenant)},
				Key:                  CredentialsKey,
			},
			AccessMode: velerov1.BackupStorageLocationAccessModeReadWrite,
		},
	}

	var tpl *v1alpha1.ObjectStorageTemplate

	switch mode {
	case v1alpha1.StorageModeS3:
		tpl = class.Spec.Storage.S3
	case v1alpha1.StorageModeOpenStack:
		tpl = class.Spec.Storage.OpenStack
	case v1alpha1.StorageModeBringYourOwn:
		byo := p.Spec.Storage.BringYourOwn
		if byo == nil || class.Spec.Storage.BringYourOwn == nil {
			return nil, fmt.Errorf("bringYourOwn storage is not configured")
		}

		bsl.Spec.Provider = class.Spec.Storage.BringYourOwn.Provider
		bsl.Spec.Config = map[string]string{
			"s3Url":            byo.Endpoint,
			"s3ForcePathStyle": "true",
		}

		if byo.Region != "" {
			bsl.Spec.Config["region"] = byo.Region
		} else {
			bsl.Spec.Config["region"] = "default"
		}

		bsl.Spec.ObjectStorage = &velerov1.ObjectStorageLocation{Bucket: byo.Bucket, Prefix: byo.Prefix, CACert: byo.CACert}

		return bsl, nil
	default:
		return nil, fmt.Errorf("unknown storage mode %q", mode)
	}

	if tpl == nil {
		return nil, fmt.Errorf("class %q does not configure %s storage", class.Name, mode)
	}

	bucket, err := Render(tpl.BucketTemplate, data)
	if err != nil {
		return nil, err
	}

	prefix := tpl.Prefix
	if prefix != "" {
		if prefix, err = Render(prefix, data); err != nil {
			return nil, err
		}
	}

	bsl.Spec.Provider = tpl.Provider
	bsl.Spec.Config = maps.Clone(tpl.Config)
	bsl.Spec.ObjectStorage = &velerov1.ObjectStorageLocation{Bucket: bucket, Prefix: prefix, CACert: tpl.CACert}

	return bsl, nil
}

const keyName = "name"

// ExternalSecretGVK is the kind of the ESO objects managed by the addon.
var ExternalSecretGVK = struct{ Group, Version, Kind string }{"external-secrets.io", "v1", "ExternalSecret"}

// ExternalSecret builds an ESO ExternalSecret materialising a single key.
func ExternalSecret(name, namespace, secretKey, remoteKey string, src *v1alpha1.ExternalSecretSource, labels map[string]string) *unstructured.Unstructured {
	kind := src.SecretStoreRef.Kind
	if kind == "" {
		kind = "ClusterSecretStore"
	}

	refresh := src.RefreshInterval.Duration.String()
	if src.RefreshInterval.Duration == 0 {
		refresh = "1h"
	}

	remoteRef := map[string]any{"key": remoteKey}
	if src.Property != "" {
		remoteRef["property"] = src.Property
	}

	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": ExternalSecretGVK.Group + "/" + ExternalSecretGVK.Version,
		"kind":       ExternalSecretGVK.Kind,
		"metadata": map[string]any{
			keyName:     name,
			"namespace": namespace,
		},
		"spec": map[string]any{
			"refreshInterval": refresh,
			"secretStoreRef": map[string]any{
				"kind":  kind,
				keyName: src.SecretStoreRef.Name,
			},
			"target": map[string]any{
				keyName:          name,
				"creationPolicy": "Owner",
				"deletionPolicy": "Delete",
			},
			"data": []any{
				map[string]any{
					"secretKey": secretKey,
					"remoteRef": remoteRef,
				},
			},
		},
	}}

	u.SetLabels(labels)

	return u
}

func dedup(in []string) []string {
	if len(in) == 0 {
		return nil
	}

	out := slices.Clone(in)
	slices.Sort(out)

	return slices.Compact(out)
}
