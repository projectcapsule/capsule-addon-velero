// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// TemplateFlags are the flags describing what a backup, or every run of a schedule, covers.
type TemplateFlags struct {
	IncludeNamespaces []string
	TTL               string
	SecretsMode       string
	VolumeMethod      string
	Selector          string
	IncludeResources  []string
	ExcludeResources  []string
}

// RestoreFlags are the flags of `create restore`.
type RestoreFlags struct {
	FromBackup             string
	BackupNamespace        string
	FromTransfer           string
	IncludeNamespaces      []string
	NamespaceMapping       []string
	StorageClassMapping    []string
	RegistryMapping        []string
	ExistingResourcePolicy string
	OnConflict             string
	DryRun                 bool
	NoVolumes              bool
	Selector               string
	IncludeResources       []string
	ExcludeResources       []string
}

// TransferFlags are the flags of `create transfer`.
type TransferFlags struct {
	Backup         string
	ToTenant       string
	IncludeSecrets bool
	ValidFor       string
}

var (
	secretsModes = []string{
		string(v1alpha1.SecretsModeInclude),
		string(v1alpha1.SecretsModeESOOnly),
		string(v1alpha1.SecretsModeExclude),
	}
	volumeMethods = []string{
		string(v1alpha1.VolumeMethodCSIDataMover),
		string(v1alpha1.VolumeMethodFileSystem),
		string(v1alpha1.VolumeMethodNone),
	}
	existingResourcePolicies = []string{
		string(v1alpha1.ExistingResourcePolicyNone),
		string(v1alpha1.ExistingResourcePolicyUpdate),
	}
	conflictPolicies = []string{
		string(v1alpha1.ConflictPolicyProceed),
		string(v1alpha1.ConflictPolicyAbort),
	}
)

func oneOf(flag, value string, allowed []string) error {
	if value == "" || slices.Contains(allowed, value) {
		return nil
	}

	return fmt.Errorf("invalid --%s %q: must be one of %s", flag, value, strings.Join(allowed, ", "))
}

// ParseDuration parses a positive duration flag; an empty value returns nil.
func ParseDuration(flag, value string) (*metav1.Duration, error) {
	if value == "" {
		return nil, nil //nolint:nilnil // an unset flag is not an error
	}

	d, err := time.ParseDuration(value)
	if err != nil {
		return nil, fmt.Errorf("invalid --%s %q: %w", flag, value, err)
	}

	if d <= 0 {
		return nil, fmt.Errorf("invalid --%s %q: must be positive", flag, value)
	}

	return &metav1.Duration{Duration: d}, nil
}

// ParseMapping parses "key:value" entries into a map.
// Every side must be non-empty and a key cannot be mapped twice to different values.
func ParseMapping(flag string, entries []string) (map[string]string, error) {
	return parseMapping(flag, entries, func(entry string) (string, string, bool) {
		if strings.Count(entry, ":") != 1 {
			return "", "", false
		}

		return strings.Cut(entry, ":")
	})
}

// ParseRegistryMapping parses registry mappings. Registries may carry a port, so
// "old=new" is accepted besides "old:new"; with "=" the sides may contain colons.
func ParseRegistryMapping(flag string, entries []string) (map[string]string, error) {
	return parseMapping(flag, entries, func(entry string) (string, string, bool) {
		if strings.Contains(entry, "=") {
			if strings.Count(entry, "=") != 1 {
				return "", "", false
			}

			return strings.Cut(entry, "=")
		}

		if strings.Count(entry, ":") != 1 {
			return "", "", false
		}

		return strings.Cut(entry, ":")
	})
}

func parseMapping(flag string, entries []string, split func(string) (string, string, bool)) (map[string]string, error) {
	if len(entries) == 0 {
		return nil, nil //nolint:nilnil // no entry means no mapping
	}

	out := make(map[string]string, len(entries))

	for _, entry := range entries {
		entry = strings.TrimSpace(entry)

		k, v, ok := split(entry)
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)

		if !ok || k == "" || v == "" {
			return nil, fmt.Errorf("invalid --%s entry %q: expected old:new", flag, entry)
		}

		if prev, dup := out[k]; dup && prev != v {
			return nil, fmt.Errorf("invalid --%s: %q is mapped to both %q and %q", flag, k, prev, v)
		}

		out[k] = v
	}

	return out, nil
}

func parseSelector(value string) (*metav1.LabelSelector, error) {
	if value == "" {
		return nil, nil //nolint:nilnil // an unset flag is not an error
	}

	sel, err := metav1.ParseToLabelSelector(value)
	if err != nil {
		return nil, fmt.Errorf("invalid --selector %q: %w", value, err)
	}

	return sel, nil
}

func cleanList(in []string) []string {
	out := make([]string, 0, len(in))

	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}

	if len(out) == 0 {
		return nil
	}

	return out
}

// BackupSpec turns the template flags into a TenantBackupSpec.
func (f *TemplateFlags) BackupSpec() (v1alpha1.TenantBackupSpec, error) {
	var spec v1alpha1.TenantBackupSpec

	ttl, err := ParseDuration("ttl", f.TTL)
	if err != nil {
		return spec, err
	}

	if err := oneOf("secrets-mode", f.SecretsMode, secretsModes); err != nil {
		return spec, err
	}

	if err := oneOf("volume-method", f.VolumeMethod, volumeMethods); err != nil {
		return spec, err
	}

	sel, err := parseSelector(f.Selector)
	if err != nil {
		return spec, err
	}

	spec.IncludedNamespaces = cleanList(f.IncludeNamespaces)
	spec.IncludedResources = cleanList(f.IncludeResources)
	spec.ExcludedResources = cleanList(f.ExcludeResources)
	spec.LabelSelector = sel
	spec.TTL = ttl
	spec.SecretsMode = v1alpha1.SecretsMode(f.SecretsMode)
	spec.VolumeMethod = v1alpha1.VolumeMethod(f.VolumeMethod)

	return spec, nil
}

func objectMeta(name, namespace string) (metav1.ObjectMeta, error) {
	if name == "" {
		return metav1.ObjectMeta{}, errors.New("a name is required")
	}

	if len(name) > 63 {
		return metav1.ObjectMeta{}, fmt.Errorf("name %q must be no more than 63 characters", name)
	}

	return metav1.ObjectMeta{Name: name, Namespace: namespace}, nil
}

// BuildBackup builds a TenantBackup from the command line.
func BuildBackup(name, namespace string, f TemplateFlags) (*v1alpha1.TenantBackup, error) {
	om, err := objectMeta(name, namespace)
	if err != nil {
		return nil, err
	}

	spec, err := f.BackupSpec()
	if err != nil {
		return nil, err
	}

	return &v1alpha1.TenantBackup{ObjectMeta: om, Spec: spec}, nil
}

// BuildSchedule builds a TenantSchedule from the command line.
func BuildSchedule(name, namespace, schedule string, paused bool, f TemplateFlags) (*v1alpha1.TenantSchedule, error) {
	om, err := objectMeta(name, namespace)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(schedule) == "" {
		return nil, errors.New("--schedule is required")
	}

	spec, err := f.BackupSpec()
	if err != nil {
		return nil, err
	}

	return &v1alpha1.TenantSchedule{
		ObjectMeta: om,
		Spec: v1alpha1.TenantScheduleSpec{
			Schedule: strings.TrimSpace(schedule),
			Paused:   paused,
			Template: spec,
		},
	}, nil
}

// ParseTransferRef parses a NAMESPACE/NAME reference.
func ParseTransferRef(value string) (*v1alpha1.TransferReference, error) {
	ns, name, ok := strings.Cut(value, "/")
	if !ok || ns == "" || name == "" || strings.Contains(name, "/") {
		return nil, fmt.Errorf("invalid --from-transfer %q: expected NAMESPACE/NAME", value)
	}

	return &v1alpha1.TransferReference{Namespace: ns, Name: name}, nil
}

// BuildRestore builds a TenantRestore from the command line.
func BuildRestore(name, namespace string, f RestoreFlags) (*v1alpha1.TenantRestore, error) {
	om, err := objectMeta(name, namespace)
	if err != nil {
		return nil, err
	}

	var source v1alpha1.RestoreSource

	switch {
	case f.FromBackup != "" && f.FromTransfer != "":
		return nil, errors.New("--from-backup and --from-transfer are mutually exclusive")
	case f.FromBackup != "":
		source.Backup = &v1alpha1.BackupReference{Name: f.FromBackup, Namespace: f.BackupNamespace}
	case f.FromTransfer != "":
		if f.BackupNamespace != "" {
			return nil, errors.New("--backup-namespace applies to --from-backup only")
		}

		if source.Transfer, err = ParseTransferRef(f.FromTransfer); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("one of --from-backup or --from-transfer is required")
	}

	if err := oneOf("existing-resource-policy", f.ExistingResourcePolicy, existingResourcePolicies); err != nil {
		return nil, err
	}

	if err := oneOf("on-conflict", f.OnConflict, conflictPolicies); err != nil {
		return nil, err
	}

	nsMapping, err := ParseMapping("namespace-mapping", f.NamespaceMapping)
	if err != nil {
		return nil, err
	}

	scMapping, err := ParseMapping("storage-class-mapping", f.StorageClassMapping)
	if err != nil {
		return nil, err
	}

	regMapping, err := ParseRegistryMapping("registry-mapping", f.RegistryMapping)
	if err != nil {
		return nil, err
	}

	sel, err := parseSelector(f.Selector)
	if err != nil {
		return nil, err
	}

	r := &v1alpha1.TenantRestore{
		ObjectMeta: om,
		Spec: v1alpha1.TenantRestoreSpec{
			Source:                 source,
			IncludedNamespaces:     cleanList(f.IncludeNamespaces),
			NamespaceMapping:       nsMapping,
			IncludedResources:      cleanList(f.IncludeResources),
			ExcludedResources:      cleanList(f.ExcludeResources),
			LabelSelector:          sel,
			ExistingResourcePolicy: v1alpha1.ExistingResourcePolicy(f.ExistingResourcePolicy),
			OnConflict:             v1alpha1.ConflictPolicy(f.OnConflict),
			DryRun:                 f.DryRun,
			StorageClassMapping:    scMapping,
			RegistryMapping:        regMapping,
		},
	}

	if f.NoVolumes {
		restoreVolumes := false
		r.Spec.RestoreVolumes = &restoreVolumes
	}

	return r, nil
}

// BuildTransfer builds a TenantBackupTransfer from the command line.
func BuildTransfer(name, namespace string, f TransferFlags) (*v1alpha1.TenantBackupTransfer, error) {
	om, err := objectMeta(name, namespace)
	if err != nil {
		return nil, err
	}

	if f.Backup == "" {
		return nil, errors.New("--backup is required")
	}

	if f.ToTenant == "" {
		return nil, errors.New("--to-tenant is required")
	}

	validFor, err := ParseDuration("valid-for", f.ValidFor)
	if err != nil {
		return nil, err
	}

	t := &v1alpha1.TenantBackupTransfer{
		ObjectMeta: om,
		Spec: v1alpha1.TenantBackupTransferSpec{
			BackupName:     f.Backup,
			TargetTenant:   f.ToTenant,
			IncludeSecrets: f.IncludeSecrets,
		},
	}

	if validFor != nil {
		t.Spec.ValidFor = *validFor
	}

	return t, nil
}
