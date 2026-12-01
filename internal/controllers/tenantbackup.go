// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
	"github.com/projectcapsule/capsule-addon-velero/internal/translate"
)

// veleroGracePeriod is how long a missing Velero object is attributed to cache lag.
const veleroGracePeriod = 2 * time.Minute

// deleteRetry is the minimum delay between two deletion requests for the same backup.
const deleteRetry = 5 * time.Minute

// TenantBackupReconciler turns TenantBackups into Velero backups and reports their progress.
type TenantBackupReconciler struct {
	Env
}

// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantbackups,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantbackups/status;tenantbackups/finalizers,verbs=get;update;patch
// +kubebuilder:rbac:groups=velero.io,resources=backups;deletebackuprequests,verbs=get;list;watch;create;update;patch;delete

// SetupWithManager registers the controller.
func (r *TenantBackupReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.TenantBackup{}).
		Watches(&velerov1.Backup{}, handler.EnqueueRequestsFromMapFunc(mapVeleroBackup)).
		WithOptions(r.options()).
		Named("tenantbackup").
		Complete(r)
}

// mapVeleroBackup returns the TenantBackup a Velero backup is mirrored to.
func mapVeleroBackup(_ context.Context, o client.Object) []reconcile.Request {
	name, ok := mirrorName(o)
	if !ok {
		return nil
	}

	return []reconcile.Request{{NamespacedName: client.ObjectKey{Namespace: o.GetLabels()[meta.OriginNamespaceLabel], Name: name}}}
}

// mirrorName returns the name of the TenantBackup representing a Velero backup.
func mirrorName(o client.Object) (string, bool) {
	l := o.GetLabels()
	if l[meta.TenantLabel] == "" || l[meta.OriginNamespaceLabel] == "" {
		return "", false
	}

	switch l[meta.OriginKindLabel] {
	case meta.OriginKindBackup:
		return l[meta.OriginNameLabel], l[meta.OriginNameLabel] != ""
	case meta.OriginKindSchedule:
		return o.GetName(), true
	default:
		return "", false
	}
}

// Reconcile implements reconcile.Reconciler.
func (r *TenantBackupReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	tb := &v1alpha1.TenantBackup{}
	if err = r.Client.Get(ctx, req.NamespacedName, tb); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !tb.DeletionTimestamp.IsZero() {
		return r.finalize(ctx, tb)
	}

	if controllerutil.AddFinalizer(tb, meta.Finalizer) {
		if err = r.Client.Update(ctx, tb); err != nil {
			return ctrl.Result{}, err
		}
	}

	original := tb.DeepCopy()

	defer func() {
		tb.Status.ObservedGeneration = tb.Generation
		if patchErr := r.Client.Status().Patch(ctx, tb, client.MergeFrom(original)); patchErr != nil && !apierrors.IsNotFound(patchErr) {
			err = errors.Join(err, patchErr)
		}
	}()

	if tb.Status.VeleroBackup == "" {
		if name, ok := tb.Annotations[meta.VeleroBackupAnnotation]; ok {
			r.bindMirror(tb, name)
		} else if tb.Status.Phase != v1alpha1.BackupPhaseFailed {
			return r.start(ctx, tb)
		} else {
			return ctrl.Result{}, nil
		}
	}

	return r.sync(ctx, tb)
}

// bindMirror binds a TenantBackup created by the catalog to its Velero backup.
func (r *TenantBackupReconciler) bindMirror(tb *v1alpha1.TenantBackup, name string) {
	tb.Status.VeleroBackup = name
	tb.Status.Instance = tb.Annotations[meta.InstanceAnnotation]
	tb.Status.Tenant = tb.Labels[meta.TenantLabel]
	tb.Status.Namespaces = tb.Spec.IncludedNamespaces

	if tb.Labels[meta.OriginKindLabel] == meta.OriginKindSchedule {
		tb.Status.Origin = v1alpha1.BackupOriginSchedule
	} else {
		tb.Status.Origin = v1alpha1.BackupOriginSynced
	}
}

func (r *TenantBackupReconciler) fail(tb *v1alpha1.TenantBackup, reason, message string) (ctrl.Result, error) {
	tb.Status.Phase = v1alpha1.BackupPhaseFailed
	tb.Status.FailureReason = message
	setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionFalse, reason, message)
	r.Recorder.Eventf(tb, nil, corev1.EventTypeWarning, reason, "Backup", message)

	return ctrl.Result{}, nil
}

// start enforces the scope of a new backup and hands it over to Velero.
func (r *TenantBackupReconciler) start(ctx context.Context, tb *v1alpha1.TenantBackup) (ctrl.Result, error) {
	tc, err := ResolveNamespace(ctx, r.Client, tb.Namespace)
	if err != nil {
		switch {
		case isWaiting(err):
			tb.Status.Phase = v1alpha1.BackupPhasePending
			setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionFalse, "TenantNotReady", err.Error())

			return ctrl.Result{RequeueAfter: requeueWaiting}, nil
		case errors.Is(err, tenancy.ErrNotInTenant):
			return r.fail(tb, "NotInTenant", err.Error())
		default:
			return ctrl.Result{}, err
		}
	}

	// Second barrier: the scope comes from the Tenant status, never from the request alone.
	namespaces := tb.Namespaces()
	for _, ns := range namespaces {
		if !tenancy.Contains(tc.Tenant, ns) {
			return r.fail(tb, "OutOfScope", fmt.Sprintf("namespace %q is not part of Tenant %q", ns, tc.Name()))
		}
	}

	effective, violations := policy.ResolveBackup(tc.Class, tc.Policy, &tb.Spec, namespaces)
	if len(violations) > 0 {
		return r.fail(tb, "PolicyViolation", strings.Join(violations, "; "))
	}

	hooks, err := hookViolations(ctx, r.Client, tc, effective.SortedNamespaces(), tb.Spec.LabelSelector)
	if err != nil {
		return ctrl.Result{}, err
	}

	if hooks != "" {
		return r.fail(tb, "HooksNotAllowed", hooks)
	}

	ok, why, err := HasCapacity(ctx, r.Client, tc)
	if err != nil {
		return ctrl.Result{}, err
	}

	if !ok {
		tb.Status.Phase = v1alpha1.BackupPhaseQueued
		setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionFalse, "Queued", why)

		return ctrl.Result{RequeueAfter: requeueQueued}, nil
	}

	// Second barrier of the admission check of a storage provided by the Tenant: its endpoint is
	// checked again right before Velero connects to it.
	if tc.Policy.Status.StorageMode == v1alpha1.StorageModeBringYourOwn {
		if _, err = r.tenantStorage(ctx, tc); err != nil {
			if refused, ok := errors.AsType[*endpointRefusedError](err); ok {
				return r.fail(tb, "InvalidStorage", refused.Error())
			}

			if storageWaiting(err) {
				tb.Status.Phase = v1alpha1.BackupPhasePending
				setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionFalse, "StorageUnavailable", err.Error())

				return ctrl.Result{RequeueAfter: requeueWaiting}, nil
			}

			return ctrl.Result{}, err
		}
	}

	name := meta.VeleroName(tc.Name(), tb.Namespace, tb.Name, tb.UID)

	vb, err := translate.Backup(&translate.BackupInput{
		Tenant:          tc.Name(),
		InstanceNS:      tc.InstanceNamespace(),
		StorageLocation: tc.StorageLocation(),
		Class:           tc.Class,
		Spec:            &tb.Spec,
		Effective:       effective,
		Origin:          tb,
		OriginKind:      meta.OriginKindBackup,
	}, name)
	if err != nil {
		return ctrl.Result{}, err
	}

	if err = r.Client.Create(ctx, vb); err != nil && !apierrors.IsAlreadyExists(err) {
		return ctrl.Result{}, err
	}

	now := metav1.Now()
	tb.Status.VeleroBackup = name
	tb.Status.Instance = tc.Instance.Name
	tb.Status.Tenant = tc.Name()
	tb.Status.Origin = v1alpha1.BackupOriginManual
	tb.Status.Namespaces = effective.SortedNamespaces()
	tb.Status.SecretsModes = effective.SecretsModes
	tb.Status.Phase = v1alpha1.BackupPhaseInProgress
	tb.Status.StartTimestamp = &now
	setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionFalse, "InProgress", "handed over to Velero")
	r.Recorder.Eventf(tb, nil, corev1.EventTypeNormal, "Started", "Backup", "backup started on VeleroInstance %s", tc.Instance.Name)

	return ctrl.Result{RequeueAfter: requeueShort}, nil
}

func (r *TenantBackupReconciler) veleroNamespace(ctx context.Context, tb *v1alpha1.TenantBackup) (string, error) {
	vi := &v1alpha1.VeleroInstance{}
	if err := r.Client.Get(ctx, client.ObjectKey{Name: tb.Status.Instance}, vi); err != nil {
		return "", err
	}

	return vi.Spec.Namespace, nil
}

// sync reports the progress of the Velero backup.
func (r *TenantBackupReconciler) sync(ctx context.Context, tb *v1alpha1.TenantBackup) (ctrl.Result, error) {
	ns, err := r.veleroNamespace(ctx, tb)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return r.fail(tb, "InstanceNotFound", fmt.Sprintf("VeleroInstance %q does not exist", tb.Status.Instance))
		}

		return ctrl.Result{}, err
	}

	vb := &velerov1.Backup{}
	if err = r.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: tb.Status.VeleroBackup}, vb); err != nil {
		if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}

		switch {
		case tb.Status.Phase.IsRestorable():
			// Expired or deleted from the storage: the TenantBackup follows its data.
			r.Recorder.Eventf(tb, nil, corev1.EventTypeNormal, "Expired", "Backup", "the Velero backup no longer exists")

			return ctrl.Result{}, r.Client.Delete(ctx, tb)
		case time.Since(tb.CreationTimestamp.Time) < veleroGracePeriod:
			return ctrl.Result{RequeueAfter: requeueShort}, nil
		default:
			return r.fail(tb, "VeleroBackupNotFound", "the Velero backup does not exist")
		}
	}

	// Defence in depth: the Velero backup must carry the Tenant of the TenantBackup.
	if tb.Status.Tenant != "" && vb.Labels[meta.TenantLabel] != tb.Status.Tenant {
		return r.fail(tb, "TenantMismatch", "the Velero backup belongs to another Tenant")
	}

	tb.Status.Phase = backupPhase(vb.Status.Phase)
	tb.Status.StartTimestamp = vb.Status.StartTimestamp
	tb.Status.CompletionTimestamp = vb.Status.CompletionTimestamp
	tb.Status.Expiration = vb.Status.Expiration
	tb.Status.Warnings = vb.Status.Warnings
	tb.Status.Errors = vb.Status.Errors
	tb.Status.FailureReason = vb.Status.FailureReason

	if len(vb.Status.ValidationErrors) > 0 {
		tb.Status.FailureReason = strings.Join(vb.Status.ValidationErrors, "; ")
	}

	if p := vb.Status.Progress; p != nil {
		tb.Status.ItemsBackedUp = p.ItemsBackedUp
		tb.Status.TotalItems = p.TotalItems
	}

	if len(tb.Status.Namespaces) == 0 {
		tb.Status.Namespaces = vb.Spec.IncludedNamespaces
	}

	switch tb.Status.Phase {
	case v1alpha1.BackupPhaseCompleted:
		setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionTrue, "Completed", "backup completed")
	case v1alpha1.BackupPhasePartiallyFailed:
		setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionTrue, "PartiallyFailed", fmt.Sprintf("backup completed with %d errors", vb.Status.Errors))
	case v1alpha1.BackupPhaseFailed:
		setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionFalse, "Failed", tb.Status.FailureReason)
	default:
		setCondition(&tb.Status.Conditions, tb.Generation, metav1.ConditionFalse, "InProgress", string(vb.Status.Phase))
	}

	return ctrl.Result{}, nil
}

func backupPhase(p velerov1.BackupPhase) v1alpha1.BackupPhase {
	switch p {
	case velerov1.BackupPhaseCompleted:
		return v1alpha1.BackupPhaseCompleted
	case velerov1.BackupPhasePartiallyFailed:
		return v1alpha1.BackupPhasePartiallyFailed
	case velerov1.BackupPhaseFailed, velerov1.BackupPhaseFailedValidation:
		return v1alpha1.BackupPhaseFailed
	case velerov1.BackupPhaseDeleting:
		return v1alpha1.BackupPhaseDeleting
	case velerov1.BackupPhaseNew, velerov1.BackupPhaseQueued, velerov1.BackupPhaseReadyToStart, "":
		return v1alpha1.BackupPhaseQueued
	default:
		return v1alpha1.BackupPhaseInProgress
	}
}

// finalize deletes the data of the backup, then releases the TenantBackup once Velero is done:
// releasing it earlier would let the catalog mirror the Velero backup again.
//
// A TenantBackup deleted along with its namespace, e.g. when its Tenant is deleted, is released
// at once and its data is kept until its retention expires: deleting a namespace is not a decision
// to destroy its backups, which are needed to bring the namespace or the Tenant back. The catalog
// mirrors the backup again if the namespace comes back in the same Tenant.
func (r *TenantBackupReconciler) finalize(ctx context.Context, tb *v1alpha1.TenantBackup) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(tb, meta.Finalizer) {
		return ctrl.Result{}, nil
	}

	release := func() (ctrl.Result, error) {
		controllerutil.RemoveFinalizer(tb, meta.Finalizer)

		return ctrl.Result{}, client.IgnoreNotFound(r.Client.Update(ctx, tb))
	}

	if tb.Status.VeleroBackup == "" || tb.Status.Instance == "" {
		return release()
	}

	leaving, err := namespaceLeaving(ctx, r.Client, tb.Namespace)
	if err != nil {
		return ctrl.Result{}, err
	}

	if leaving {
		log.FromContext(ctx).Info("namespace deleted: the backup data is kept until it expires", "veleroBackup", tb.Status.VeleroBackup)

		return release()
	}

	ns, err := r.veleroNamespace(ctx, tb)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return release()
		}

		return ctrl.Result{}, err
	}

	vb := &velerov1.Backup{}
	if err = r.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: tb.Status.VeleroBackup}, vb); err != nil {
		if apierrors.IsNotFound(err) {
			return release()
		}

		return ctrl.Result{}, err
	}

	// A single pending deletion request at a time; a processed one that left the backup
	// in place (e.g. a storage error) is retried with a new request.
	requests := &velerov1.DeleteBackupRequestList{}
	if err = r.Client.List(ctx, requests, client.InNamespace(ns), client.MatchingLabels{velerov1.BackupNameLabel: vb.Name}); err != nil {
		return ctrl.Result{}, err
	}

	pending := false

	for i := range requests.Items {
		item := &requests.Items[i]
		// Retry a failed request at most every deleteRetry, so that a storage outage does not flood Velero.
		if item.Status.Phase != velerov1.DeleteBackupRequestPhaseProcessed || time.Since(item.CreationTimestamp.Time) < deleteRetry {
			pending = true
		}
	}

	if !pending {
		dbr := &velerov1.DeleteBackupRequest{
			ObjectMeta: metav1.ObjectMeta{
				GenerateName: vb.Name + "-",
				Namespace:    ns,
				Labels: map[string]string{
					velerov1.BackupNameLabel: vb.Name,
					meta.TenantLabel:         vb.Labels[meta.TenantLabel],
					meta.ManagedByLabel:      meta.ManagedByValue,
				},
			},
			Spec: velerov1.DeleteBackupRequestSpec{BackupName: vb.Name},
		}

		if err = r.Client.Create(ctx, dbr); err != nil {
			return ctrl.Result{}, err
		}

		r.Recorder.Eventf(tb, nil, corev1.EventTypeNormal, "Deleting", "Delete", "deletion of the backup data requested")
	}

	if tb.Status.Phase != v1alpha1.BackupPhaseDeleting {
		patch := client.MergeFrom(tb.DeepCopy())
		tb.Status.Phase = v1alpha1.BackupPhaseDeleting

		if err = r.Client.Status().Patch(ctx, tb, patch); err != nil {
			return ctrl.Result{}, client.IgnoreNotFound(err)
		}
	}

	return ctrl.Result{RequeueAfter: requeueWaiting}, nil
}
