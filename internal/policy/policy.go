// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package policy computes the effective backup policy of a request: the class
// sets the frame, the Tenant owners narrow it, the request can only narrow it further.
package policy

import (
	"fmt"
	"maps"
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// Defaults of a TenantBackupClass, mirroring the CRD defaults so that the
// controller behaves the same on objects created without API server defaulting.
const (
	DefaultRetention            = 720 * time.Hour
	DefaultMaxRetention         = 2160 * time.Hour
	DefaultMinScheduleInterval  = time.Hour
	DefaultMaxSchedules         = 10
	DefaultMaxOperations        = 2
	DefaultHookTimeout          = 10 * time.Minute
	DefaultItemOperationTimeout = 4 * time.Hour
)

// ClassWithDefaults returns a copy of the class with every unset field defaulted.
func ClassWithDefaults(in *v1alpha1.TenantBackupClass) *v1alpha1.TenantBackupClass {
	c := in.DeepCopy()
	s := &c.Spec

	if s.Retention.Default.Duration == 0 {
		s.Retention.Default = metav1.Duration{Duration: DefaultRetention}
	}

	if s.Retention.Max.Duration == 0 {
		s.Retention.Max = metav1.Duration{Duration: max(DefaultMaxRetention, s.Retention.Default.Duration)}
	}

	if s.Scheduling.MinInterval.Duration == 0 {
		s.Scheduling.MinInterval = metav1.Duration{Duration: DefaultMinScheduleInterval}
	}

	if s.Scheduling.MaxSchedulesPerTenant == 0 {
		s.Scheduling.MaxSchedulesPerTenant = DefaultMaxSchedules
	}

	if s.Concurrency.MaxOperationsPerTenant == 0 {
		s.Concurrency.MaxOperationsPerTenant = DefaultMaxOperations
	}

	if len(s.Storage.AllowedModes) == 0 {
		s.Storage.AllowedModes = []v1alpha1.StorageMode{v1alpha1.StorageModeS3}
	}

	if s.Storage.DefaultMode == "" {
		s.Storage.DefaultMode = s.Storage.AllowedModes[0]
	}

	if len(s.Secrets.AllowedModes) == 0 {
		s.Secrets.AllowedModes = []v1alpha1.SecretsMode{v1alpha1.SecretsModeInclude, v1alpha1.SecretsModeESOOnly, v1alpha1.SecretsModeExclude}
	}

	if s.Secrets.DefaultMode == "" {
		s.Secrets.DefaultMode = s.Secrets.AllowedModes[0]
	}

	if len(s.Volumes.AllowedMethods) == 0 {
		s.Volumes.AllowedMethods = []v1alpha1.VolumeMethod{v1alpha1.VolumeMethodCSIDataMover, v1alpha1.VolumeMethodFileSystem, v1alpha1.VolumeMethodNone}
	}

	if s.Volumes.DefaultMethod == "" {
		s.Volumes.DefaultMethod = s.Volumes.AllowedMethods[0]
	}

	if s.Volumes.ItemOperationTimeout.Duration == 0 {
		s.Volumes.ItemOperationTimeout = metav1.Duration{Duration: DefaultItemOperationTimeout}
	}

	if s.Hooks.MaxTimeout.Duration == 0 {
		s.Hooks.MaxTimeout = metav1.Duration{Duration: DefaultHookTimeout}
	}

	if s.Storage.BringYourOwn != nil && s.Storage.BringYourOwn.Provider == "" {
		s.Storage.BringYourOwn.Provider = "velero.io/aws"
	}

	for _, t := range []*v1alpha1.ObjectStorageTemplate{s.Storage.S3, s.Storage.OpenStack} {
		if t != nil && t.BucketTemplate == "" {
			t.BucketTemplate = "{{ .Tenant }}"
		}
	}

	return c
}

// StorageMode returns the storage mode of a Tenant.
func StorageMode(class *v1alpha1.TenantBackupClass, p *v1alpha1.TenantBackupPolicy) v1alpha1.StorageMode {
	if p.Spec.Storage.Mode != "" {
		return p.Spec.Storage.Mode
	}

	return class.Spec.Storage.DefaultMode
}

// NamespaceSecretsMode returns the Secrets mode the owners set for a namespace.
func NamespaceSecretsMode(class *v1alpha1.TenantBackupClass, p *v1alpha1.TenantBackupPolicy, namespace string) v1alpha1.SecretsMode {
	if m := p.NamespaceSecretsMode(namespace); m != "" {
		return m
	}

	return class.Spec.Secrets.DefaultMode
}

// HooksEnabled reports whether the Tenant can use Velero hooks.
func HooksEnabled(class *v1alpha1.TenantBackupClass, p *v1alpha1.TenantBackupPolicy) bool {
	return class.Spec.Hooks.Allowed && p != nil && p.Spec.EnableHooks
}

// ValidatePolicy checks a TenantBackupPolicy against its class.
func ValidatePolicy(class *v1alpha1.TenantBackupClass, p *v1alpha1.TenantBackupPolicy) []string {
	var errs []string

	switch mode := StorageMode(class, p); {
	case !class.AllowsStorageMode(mode):
		errs = append(errs, fmt.Sprintf("storage mode %q is not allowed by class %q", mode, class.Name))
	case mode == v1alpha1.StorageModeS3 && class.Spec.Storage.S3 == nil:
		errs = append(errs, fmt.Sprintf("class %q does not configure s3 storage", class.Name))
	case mode == v1alpha1.StorageModeOpenStack && class.Spec.Storage.OpenStack == nil:
		errs = append(errs, fmt.Sprintf("class %q does not configure openstack storage", class.Name))
	case mode == v1alpha1.StorageModeBringYourOwn && class.Spec.Storage.BringYourOwn == nil:
		errs = append(errs, fmt.Sprintf("class %q does not allow storage provided by Tenants", class.Name))
	case mode == v1alpha1.StorageModeBringYourOwn && p.Spec.Storage.BringYourOwn == nil:
		errs = append(errs, "bringYourOwn storage requires its configuration")
	case (mode == v1alpha1.StorageModeS3 || mode == v1alpha1.StorageModeOpenStack) && class.Spec.Storage.Credentials == nil:
		errs = append(errs, fmt.Sprintf("class %q does not configure storage credentials", class.Name))
	}

	if m := p.Spec.Secrets.Mode; m != "" && !class.AllowsSecretsMode(m) {
		errs = append(errs, fmt.Sprintf("secrets mode %q is not allowed by class %q", m, class.Name))
	}

	for _, o := range p.Spec.Secrets.NamespaceOverrides {
		if !class.AllowsSecretsMode(o.Mode) {
			errs = append(errs, fmt.Sprintf("secrets mode %q of namespace %q is not allowed by class %q", o.Mode, o.Namespace, class.Name))
		}
	}

	if r := p.Spec.Retention; r != nil && r.Duration > class.Spec.Retention.Max.Duration {
		errs = append(errs, fmt.Sprintf("retention %s exceeds the class maximum %s", r.Duration, class.Spec.Retention.Max.Duration))
	}

	if m := p.Spec.VolumeMethod; m != "" && !class.AllowsVolumeMethod(m) {
		errs = append(errs, fmt.Sprintf("volume method %q is not allowed by class %q", m, class.Name))
	}

	if p.Spec.EnableHooks && !class.Spec.Hooks.Allowed {
		errs = append(errs, fmt.Sprintf("class %q does not allow hooks", class.Name))
	}

	return errs
}

// Backup is the effective policy of a backup.
type Backup struct {
	TTL          time.Duration
	VolumeMethod v1alpha1.VolumeMethod
	// SecretsModes is the effective mode of every namespace in scope.
	SecretsModes map[string]v1alpha1.SecretsMode
	// Widened lists the namespaces where the request is more inclusive than the owners' mode.
	Widened       []string
	Unrebuildable v1alpha1.UnrebuildableSecretsPolicy
}

// AnySecretsInspected reports whether the plugin must see the Secrets of at least one namespace:
// the ones that back up their values, and the ones that must tell ESO-managed Secrets from the
// Secrets ESO cannot rebuild.
func (b *Backup) AnySecretsInspected() bool {
	for _, m := range b.SecretsModes {
		if m == v1alpha1.SecretsModeInclude || m == v1alpha1.SecretsModeESOOnly {
			return true
		}
	}

	return false
}

// ResolveBackup computes the effective policy of a backup and reports every violation of the frame.
func ResolveBackup(
	class *v1alpha1.TenantBackupClass,
	p *v1alpha1.TenantBackupPolicy,
	spec *v1alpha1.TenantBackupSpec,
	namespaces []string,
) (*Backup, []string) {
	var errs []string

	out := &Backup{
		SecretsModes:  make(map[string]v1alpha1.SecretsMode, len(namespaces)),
		Unrebuildable: p.Spec.Secrets.Unrebuildable,
	}

	if out.Unrebuildable == "" {
		out.Unrebuildable = v1alpha1.UnrebuildableSecretsWarn
	}

	switch {
	case spec.TTL != nil:
		out.TTL = spec.TTL.Duration
	case p.Spec.Retention != nil:
		out.TTL = p.Spec.Retention.Duration
	default:
		out.TTL = class.Spec.Retention.Default.Duration
	}

	if out.TTL <= 0 {
		errs = append(errs, "retention must be positive")
	}

	if out.TTL > class.Spec.Retention.Max.Duration {
		errs = append(errs, fmt.Sprintf("retention %s exceeds the class maximum %s", out.TTL, class.Spec.Retention.Max.Duration))
	}

	switch {
	case spec.VolumeMethod != "":
		out.VolumeMethod = spec.VolumeMethod
	case p.Spec.VolumeMethod != "":
		out.VolumeMethod = p.Spec.VolumeMethod
	default:
		out.VolumeMethod = class.Spec.Volumes.DefaultMethod
	}

	if !class.AllowsVolumeMethod(out.VolumeMethod) {
		errs = append(errs, fmt.Sprintf("volume method %q is not allowed by class %q", out.VolumeMethod, class.Name))
	}

	for _, ns := range namespaces {
		base := NamespaceSecretsMode(class, p, ns)
		mode := base

		if spec.SecretsMode != "" {
			mode = spec.SecretsMode
			if mode.Inclusiveness() > base.Inclusiveness() {
				out.Widened = append(out.Widened, ns)
			}
		}

		if !class.AllowsSecretsMode(mode) {
			errs = append(errs, fmt.Sprintf("secrets mode %q of namespace %q is not allowed by class %q", mode, ns, class.Name))
		}

		out.SecretsModes[ns] = mode
	}

	slices.Sort(out.Widened)

	return out, errs
}

// SortedNamespaces returns the namespaces of the effective policy, sorted.
func (b *Backup) SortedNamespaces() []string {
	return slices.Sorted(maps.Keys(b.SecretsModes))
}
