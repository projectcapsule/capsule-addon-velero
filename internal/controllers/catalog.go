// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
)

// CatalogReconciler exposes to Tenants the backups they did not request directly:
// backups started by their schedules, and backups found in their storage, e.g. made on
// another cluster. Each one is mirrored as a TenantBackup in its origin namespace.
type CatalogReconciler struct {
	Env
}

// SetupWithManager registers the controller.
func (r *CatalogReconciler) SetupWithManager(mgr ctrl.Manager) error {
	tenantOwned := predicate.NewPredicateFuncs(func(o client.Object) bool {
		return o.GetLabels()[meta.TenantLabel] != ""
	})

	// A backup whose origin namespace is missing, or being deleted, is mirrored once the namespace
	// is back in its Tenant: when it is created, or when Capsule adopts it.
	namespaceBack := predicate.Funcs{
		CreateFunc: func(event.CreateEvent) bool { return true },
		UpdateFunc: func(e event.UpdateEvent) bool {
			oldName, oldUID, _ := tenancy.TenantRef(e.ObjectOld)
			newName, newUID, _ := tenancy.TenantRef(e.ObjectNew)

			return oldName != newName || oldUID != newUID
		},
		DeleteFunc:  func(event.DeleteEvent) bool { return false },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&velerov1.Backup{}, builder.WithPredicates(tenantOwned)).
		WatchesMetadata(&corev1.Namespace{}, handler.EnqueueRequestsFromMapFunc(r.backupsOfNamespace), builder.WithPredicates(namespaceBack)).
		WithOptions(r.options()).
		Named("catalog").
		Complete(r)
}

// Reconcile implements reconcile.Reconciler.
func (r *CatalogReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	vb := &velerov1.Backup{}
	if err := r.Client.Get(ctx, req.NamespacedName, vb); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !vb.DeletionTimestamp.IsZero() || vb.Status.Phase == velerov1.BackupPhaseDeleting {
		return ctrl.Result{}, nil
	}

	name, ok := mirrorName(vb)
	if !ok {
		return ctrl.Result{}, nil
	}

	tenant := vb.Labels[meta.TenantLabel]
	originNS := vb.Labels[meta.OriginNamespaceLabel]

	existing := &v1alpha1.TenantBackup{}

	err := r.Client.Get(ctx, client.ObjectKey{Namespace: originNS, Name: name}, existing)
	if err == nil || !apierrors.IsNotFound(err) {
		// Already represented, or a name collision with an unrelated TenantBackup: never overwrite.
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	// Anti-forgery: labels of a synced backup come from the storage. They are trusted only if the
	// backup was read from the storage location of the Tenant it claims, on the instance it is placed on,
	// so that a Tenant writing crafted metadata in its own storage cannot reach another Tenant.
	tc, err := ResolveTenant(ctx, r.Client, tenant)
	if err != nil {
		if apierrors.IsNotFound(err) || isWaiting(err) {
			return ctrl.Result{}, nil
		}

		return ctrl.Result{}, err
	}

	if vb.Namespace != tc.InstanceNamespace() || vb.Spec.StorageLocation != tc.StorageLocation() {
		logger.Info("ignoring a backup not read from the Tenant storage", "tenant", tenant, "storageLocation", vb.Spec.StorageLocation)

		return ctrl.Result{}, nil
	}

	// The origin namespace must exist, not be leaving, and belong to the same Tenant.
	ns := tenancy.NamespaceMetadata()
	if err = r.Client.Get(ctx, client.ObjectKey{Name: originNS}, ns); err != nil || !ns.DeletionTimestamp.IsZero() {
		// Nothing to mirror until the namespace is back: see backupsOfNamespace.
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	owner, err := tenancy.TenantOfNamespace(ctx, r.Client, ns)
	if err != nil || owner.Name != tenant {
		return ctrl.Result{}, nil //nolint:nilerr // nothing to mirror until the namespace is back in the Tenant
	}

	mirror := &v1alpha1.TenantBackup{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: originNS,
			Labels: map[string]string{
				meta.TenantLabel:     tenant,
				meta.OriginKindLabel: vb.Labels[meta.OriginKindLabel],
			},
			Annotations: map[string]string{
				meta.VeleroBackupAnnotation: vb.Name,
				meta.InstanceAnnotation:     tc.Instance.Name,
			},
		},
		Spec: v1alpha1.TenantBackupSpec{
			IncludedNamespaces: vb.Spec.IncludedNamespaces,
			IncludedResources:  vb.Spec.IncludedResources,
			LabelSelector:      vb.Spec.LabelSelector,
		},
	}

	if vb.Spec.TTL.Duration > 0 {
		mirror.Spec.TTL = &metav1.Duration{Duration: vb.Spec.TTL.Duration}
	}

	if err = r.Client.Create(ctx, mirror); err != nil && !apierrors.IsAlreadyExists(err) {
		return ctrl.Result{}, err
	}

	logger.V(1).Info("backup mirrored", "namespace", originNS, "name", name)

	return ctrl.Result{}, nil
}

// backupsOfNamespace returns the Velero backups made from a namespace, on every instance.
func (r *CatalogReconciler) backupsOfNamespace(ctx context.Context, o client.Object) []reconcile.Request {
	list := &velerov1.BackupList{}
	if err := r.Client.List(ctx, list, client.MatchingLabels{meta.OriginNamespaceLabel: o.GetName()}); err != nil {
		log.FromContext(ctx).Error(err, "cannot list the backups made from a namespace", "namespace", o.GetName())

		return nil
	}

	out := make([]reconcile.Request, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&list.Items[i])})
	}

	return out
}
