// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/translate"
)

const (
	// repositoryCredentialsSecret is the Secret Velero reads the Kopia repository password from.
	repositoryCredentialsSecret = "velero-repo-credentials"
	// repositoryPasswordKey is the key of the password in repositoryCredentialsSecret.
	repositoryPasswordKey = "repository-password"
	// instanceResync refreshes the load reported by instances.
	instanceResync = time.Minute
)

// VeleroInstanceReconciler reports the load of Velero instances and manages their repository key.
type VeleroInstanceReconciler struct {
	Env
}

// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=veleroinstances,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=veleroinstances/status,verbs=get;update;patch

// SetupWithManager registers the controller.
func (r *VeleroInstanceReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.VeleroInstance{}).
		Watches(&v1alpha1.TenantBackupPolicy{}, handler.EnqueueRequestsFromMapFunc(func(_ context.Context, o client.Object) []reconcile.Request {
			p, ok := o.(*v1alpha1.TenantBackupPolicy)
			if !ok || p.Status.Instance == "" {
				return nil
			}

			return []reconcile.Request{{NamespacedName: client.ObjectKey{Name: p.Status.Instance}}}
		})).
		Named("veleroinstance").
		Complete(r)
}

// Reconcile implements reconcile.Reconciler.
func (r *VeleroInstanceReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	vi := &v1alpha1.VeleroInstance{}
	if err = r.Client.Get(ctx, req.NamespacedName, vi); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !vi.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	original := vi.DeepCopy()

	defer func() {
		vi.Status.ObservedGeneration = vi.Generation
		if patchErr := r.Client.Status().Patch(ctx, vi, client.MergeFrom(original)); patchErr != nil && !apierrors.IsNotFound(patchErr) {
			err = errors.Join(err, patchErr)
		}
	}()

	placed := &v1alpha1.TenantBackupPolicyList{}
	if err = r.Client.List(ctx, placed, client.MatchingFields{IndexPolicyInstance: vi.Name}); err != nil {
		return ctrl.Result{}, err
	}

	tenants := make([]string, 0, len(placed.Items))
	for i := range placed.Items {
		tenants = append(tenants, placed.Items[i].Name)
	}

	slices.Sort(tenants)

	vi.Status.Tenants = tenants
	vi.Status.Size = int32(len(tenants)) //nolint:gosec

	inFlight, _, err := InFlight(ctx, r.Client, vi.Spec.Namespace, "")
	if err != nil {
		return ctrl.Result{}, err
	}

	vi.Status.InFlightOperations = inFlight

	ns := &corev1.Namespace{}
	if err = r.Client.Get(ctx, client.ObjectKey{Name: vi.Spec.Namespace}, ns); err != nil {
		if apierrors.IsNotFound(err) {
			setCondition(&vi.Status.Conditions, vi.Generation, metav1.ConditionFalse, "NamespaceNotFound", fmt.Sprintf("namespace %q does not exist", vi.Spec.Namespace))

			return ctrl.Result{RequeueAfter: instanceResync}, nil
		}

		return ctrl.Result{}, err
	}

	if vi.Spec.RepositoryKey != nil {
		desired := translate.ExternalSecret(repositoryCredentialsSecret, vi.Spec.Namespace, repositoryPasswordKey, vi.Spec.RepositoryKey.RemoteKey, vi.Spec.RepositoryKey,
			map[string]string{meta.ManagedByLabel: meta.ManagedByValue})

		if err = applyOwned(ctx, r.Client, vi, desired); err != nil {
			if isNoMatch(err) {
				setCondition(&vi.Status.Conditions, vi.Generation, metav1.ConditionFalse, "ExternalSecretsMissing", "the External Secrets Operator CRDs are not installed")

				return ctrl.Result{RequeueAfter: instanceResync}, nil
			}

			return ctrl.Result{}, err
		}
	}

	setCondition(&vi.Status.Conditions, vi.Generation, metav1.ConditionTrue, "Ready", fmt.Sprintf("%d Tenants placed", len(tenants)))

	return ctrl.Result{RequeueAfter: instanceResync}, nil
}
