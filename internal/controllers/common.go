// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package controllers turns the declarative requests of Tenants into Velero orders,
// places Tenants on the shared Velero instances and reports progress back.
package controllers

import (
	"context"
	"errors"
	"fmt"
	"time"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/tools/events"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/addrcheck"
	"github.com/projectcapsule/capsule-addon-velero/internal/authz"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
)

// Field indexes registered on the manager cache.
const (
	// IndexPolicyInstance indexes TenantBackupPolicies by the VeleroInstance they are placed on.
	IndexPolicyInstance = ".status.instance"
	// IndexPolicyClass indexes TenantBackupPolicies by their class.
	IndexPolicyClass = ".spec.className"
)

// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch

// Requeue intervals.
const (
	requeueWaiting = 15 * time.Second
	requeueQueued  = 10 * time.Second
	requeueShort   = 3 * time.Second
)

var (
	// errNoPolicy means the Tenant has no TenantBackupPolicy.
	errNoPolicy = errors.New("the Tenant has no TenantBackupPolicy")
	// errNotPlaced means the Tenant is not placed on a VeleroInstance yet.
	errNotPlaced = errors.New("the Tenant is not placed on a VeleroInstance yet")
)

// Env holds what every controller needs.
type Env struct {
	Client     client.Client
	Recorder   events.EventRecorder
	Authorizer authz.Authorizer
	// Impersonator builds clients acting with the rights of a requester.
	Impersonator Impersonator
	// NewChecker builds the address check of storage provided by Tenants; nil means addrcheck.New.
	NewChecker func(allowed, denied []string) (*addrcheck.Checker, error)
	// MaxConcurrentReconciles of the controllers handling Tenant requests.
	MaxConcurrentReconciles int
}

func (e *Env) options() controller.Options {
	return controller.Options{MaxConcurrentReconciles: max(e.MaxConcurrentReconciles, 1)}
}

// TenantContext is everything the addon knows about a Tenant.
type TenantContext struct {
	Tenant   *capsulev1beta2.Tenant
	Policy   *v1alpha1.TenantBackupPolicy
	Class    *v1alpha1.TenantBackupClass
	Instance *v1alpha1.VeleroInstance
}

// Name returns the Tenant name.
func (t *TenantContext) Name() string { return t.Tenant.Name }

// InstanceNamespace returns the namespace of the Velero instance of the Tenant.
func (t *TenantContext) InstanceNamespace() string { return t.Instance.Spec.Namespace }

// StorageLocation returns the BackupStorageLocation of the Tenant.
func (t *TenantContext) StorageLocation() string { return meta.StorageLocationName(t.Tenant.Name) }

// ResolveNamespace returns the context of the Tenant owning a namespace.
func ResolveNamespace(ctx context.Context, c client.Client, namespace string) (*TenantContext, error) {
	tnt, err := tenancy.TenantOf(ctx, c, namespace)
	if err != nil {
		return nil, err
	}

	return resolveTenant(ctx, c, tnt)
}

// ResolveTenant returns the context of a Tenant by name.
func ResolveTenant(ctx context.Context, c client.Client, name string) (*TenantContext, error) {
	tnt := &capsulev1beta2.Tenant{}
	if err := c.Get(ctx, client.ObjectKey{Name: name}, tnt); err != nil {
		return nil, err
	}

	return resolveTenant(ctx, c, tnt)
}

func resolveTenant(ctx context.Context, c client.Client, tnt *capsulev1beta2.Tenant) (*TenantContext, error) {
	out := &TenantContext{Tenant: tnt}

	p := &v1alpha1.TenantBackupPolicy{}
	if err := c.Get(ctx, client.ObjectKey{Name: tnt.Name}, p); err != nil {
		if apierrors.IsNotFound(err) {
			return out, errNoPolicy
		}

		return out, err
	}

	out.Policy = p

	class := &v1alpha1.TenantBackupClass{}
	if err := c.Get(ctx, client.ObjectKey{Name: p.Spec.ClassName}, class); err != nil {
		return out, fmt.Errorf("cannot get TenantBackupClass %q: %w", p.Spec.ClassName, err)
	}

	out.Class = policy.ClassWithDefaults(class)

	if p.Status.Instance == "" {
		return out, errNotPlaced
	}

	vi := &v1alpha1.VeleroInstance{}
	if err := c.Get(ctx, client.ObjectKey{Name: p.Status.Instance}, vi); err != nil {
		return out, fmt.Errorf("cannot get VeleroInstance %q: %w", p.Status.Instance, err)
	}

	out.Instance = vi

	return out, nil
}

// inProgressBackupPhases are the Velero backup phases holding resources of an instance.
var inProgressBackupPhases = map[velerov1.BackupPhase]struct{}{
	velerov1.BackupPhaseNew:                                       {},
	velerov1.BackupPhaseQueued:                                    {},
	velerov1.BackupPhaseReadyToStart:                              {},
	velerov1.BackupPhaseInProgress:                                {},
	velerov1.BackupPhaseWaitingForPluginOperations:                {},
	velerov1.BackupPhaseWaitingForPluginOperationsPartiallyFailed: {},
	velerov1.BackupPhaseFinalizing:                                {},
	velerov1.BackupPhaseFinalizingPartiallyFailed:                 {},
}

// inProgressRestorePhases are the Velero restore phases holding resources of an instance.
var inProgressRestorePhases = map[velerov1.RestorePhase]struct{}{
	velerov1.RestorePhaseNew:                                       {},
	velerov1.RestorePhaseInProgress:                                {},
	velerov1.RestorePhaseWaitingForPluginOperations:                {},
	velerov1.RestorePhaseWaitingForPluginOperationsPartiallyFailed: {},
	velerov1.RestorePhaseFinalizing:                                {},
	velerov1.RestorePhaseFinalizingPartiallyFailed:                 {},
}

// InFlight counts the Velero backups and restores in progress, started by the addon,
// in an instance namespace and, among them, for a Tenant.
func InFlight(ctx context.Context, c client.Reader, instanceNS, tenant string) (instance, ofTenant int32, err error) {
	managed := client.MatchingLabels{meta.ManagedByLabel: meta.ManagedByValue}

	backups := &velerov1.BackupList{}
	if err = c.List(ctx, backups, client.InNamespace(instanceNS), managed); err != nil {
		return 0, 0, err
	}

	for i := range backups.Items {
		if _, ok := inProgressBackupPhases[backups.Items[i].Status.Phase]; ok {
			instance++

			if backups.Items[i].Labels[meta.TenantLabel] == tenant {
				ofTenant++
			}
		}
	}

	restores := &velerov1.RestoreList{}
	if err = c.List(ctx, restores, client.InNamespace(instanceNS), managed); err != nil {
		return 0, 0, err
	}

	for i := range restores.Items {
		if _, ok := inProgressRestorePhases[restores.Items[i].Status.Phase]; ok {
			instance++

			if restores.Items[i].Labels[meta.TenantLabel] == tenant {
				ofTenant++
			}
		}
	}

	return instance, ofTenant, nil
}

// HasCapacity reports whether a new operation of the Tenant can start now.
func HasCapacity(ctx context.Context, c client.Reader, tc *TenantContext) (bool, string, error) {
	instance, ofTenant, err := InFlight(ctx, c, tc.InstanceNamespace(), tc.Name())
	if err != nil {
		return false, "", err
	}

	if limit := tc.Class.Spec.Concurrency.MaxOperationsPerTenant; ofTenant >= limit {
		return false, fmt.Sprintf("the Tenant already runs %d operations (limit %d)", ofTenant, limit), nil
	}

	limit := tc.Instance.Spec.MaxConcurrentOperations
	if limit <= 0 {
		limit = 4
	}

	if instance >= limit {
		return false, fmt.Sprintf("the Velero instance already runs %d operations (limit %d)", instance, limit), nil
	}

	return true, "", nil
}

// setCondition sets the Ready condition.
func setCondition(conds *[]metav1.Condition, generation int64, status metav1.ConditionStatus, reason, message string) {
	apimeta.SetStatusCondition(conds, metav1.Condition{
		Type:               v1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: generation,
	})
}

// namespaceLeaving reports whether a namespace is gone or being deleted.
func namespaceLeaving(ctx context.Context, c client.Reader, name string) (bool, error) {
	ns := tenancy.NamespaceMetadata()
	if err := c.Get(ctx, client.ObjectKey{Name: name}, ns); err != nil {
		if apierrors.IsNotFound(err) {
			return true, nil
		}

		return false, err
	}

	return !ns.DeletionTimestamp.IsZero(), nil
}

// isWaiting reports whether an error only means the Tenant is not ready for backups yet.
func isWaiting(err error) bool {
	return errors.Is(err, errNoPolicy) || errors.Is(err, errNotPlaced)
}

// applyOwned creates or updates an unstructured object owned by owner, such as an ESO ExternalSecret.
func applyOwned(ctx context.Context, c client.Client, owner client.Object, desired *unstructured.Unstructured) error {
	if err := controllerutil.SetOwnerReference(owner, desired, c.Scheme()); err != nil {
		return err
	}

	current := &unstructured.Unstructured{}
	current.SetGroupVersionKind(desired.GroupVersionKind())

	err := c.Get(ctx, client.ObjectKeyFromObject(desired), current)

	switch {
	case apierrors.IsNotFound(err):
		return c.Create(ctx, desired)
	case err != nil:
		return err
	}

	current.Object["spec"] = desired.Object["spec"]
	current.SetLabels(desired.GetLabels())
	current.SetOwnerReferences(desired.GetOwnerReferences())

	return c.Update(ctx, current)
}
