// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"errors"
	"fmt"
	"time"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
)

// TransferReconciler validates backup transfers and expires them.
type TransferReconciler struct {
	Env
}

// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantbackuptransfers,verbs=get;list;watch

// SetupWithManager registers the controller.
func (r *TransferReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.TenantBackupTransfer{}).
		Watches(&v1alpha1.TenantBackup{}, handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, o client.Object) []reconcile.Request {
			list := &v1alpha1.TenantBackupTransferList{}
			if err := mgr.GetClient().List(ctx, list, client.InNamespace(o.GetNamespace())); err != nil {
				return nil
			}

			var out []reconcile.Request

			for i := range list.Items {
				if list.Items[i].Spec.BackupName == o.GetName() {
					out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&list.Items[i])})
				}
			}

			return out
		})).
		WithOptions(r.options()).
		Named("tenantbackuptransfer").
		Complete(r)
}

// Reconcile implements reconcile.Reconciler.
func (r *TransferReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	t := &v1alpha1.TenantBackupTransfer{}
	if err = r.Client.Get(ctx, req.NamespacedName, t); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !t.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	original := t.DeepCopy()

	defer func() {
		t.Status.ObservedGeneration = t.Generation
		if patchErr := r.Client.Status().Patch(ctx, t, client.MergeFrom(original)); patchErr != nil && !apierrors.IsNotFound(patchErr) {
			err = errors.Join(err, patchErr)
		}
	}()

	invalid := func(reason, message string) (ctrl.Result, error) {
		t.Status.Phase = v1alpha1.TransferPhaseInvalid
		t.Status.FailureReason = message
		setCondition(&t.Status.Conditions, t.Generation, metav1.ConditionFalse, reason, message)

		return ctrl.Result{RequeueAfter: requeueWaiting}, nil
	}

	validFor := t.Spec.ValidFor.Duration
	if validFor <= 0 {
		validFor = 7 * 24 * time.Hour
	}

	expiresAt := metav1.NewTime(t.CreationTimestamp.Add(validFor))
	t.Status.ExpiresAt = &expiresAt

	if time.Now().After(expiresAt.Time) {
		t.Status.Phase = v1alpha1.TransferPhaseExpired
		setCondition(&t.Status.Conditions, t.Generation, metav1.ConditionFalse, "Expired", "the offer expired")

		return ctrl.Result{}, nil
	}

	src, err := tenancy.TenantOf(ctx, r.Client, t.Namespace)
	if err != nil {
		return invalid("NotInTenant", err.Error())
	}

	t.Status.SourceTenant = src.Name

	if t.Spec.TargetTenant == src.Name {
		return invalid("InvalidTarget", "a Tenant cannot transfer a backup to itself")
	}

	if err = r.Client.Get(ctx, client.ObjectKey{Name: t.Spec.TargetTenant}, &capsulev1beta2.Tenant{}); err != nil {
		if apierrors.IsNotFound(err) {
			return invalid("TargetNotFound", fmt.Sprintf("Tenant %q does not exist", t.Spec.TargetTenant))
		}

		return ctrl.Result{}, err
	}

	backup := &v1alpha1.TenantBackup{}
	if err = r.Client.Get(ctx, client.ObjectKey{Namespace: t.Namespace, Name: t.Spec.BackupName}, backup); err != nil {
		if apierrors.IsNotFound(err) {
			return invalid("BackupNotFound", fmt.Sprintf("TenantBackup %q does not exist", t.Spec.BackupName))
		}

		return ctrl.Result{}, err
	}

	if !backup.Status.Phase.IsRestorable() {
		t.Status.Phase = v1alpha1.TransferPhasePending
		setCondition(&t.Status.Conditions, t.Generation, metav1.ConditionFalse, "BackupNotReady", fmt.Sprintf("the backup is %s", backup.Status.Phase))

		return ctrl.Result{RequeueAfter: requeueWaiting}, nil
	}

	t.Status.Phase = v1alpha1.TransferPhaseOffered
	t.Status.FailureReason = ""
	setCondition(&t.Status.Conditions, t.Generation, metav1.ConditionTrue, "Offered", fmt.Sprintf("offered to Tenant %s", t.Spec.TargetTenant))

	return ctrl.Result{RequeueAfter: time.Until(expiresAt.Time) + time.Second}, nil
}
