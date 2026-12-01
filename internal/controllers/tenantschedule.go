// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/cronutil"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
	"github.com/projectcapsule/capsule-addon-velero/internal/translate"
)

// TenantScheduleReconciler turns TenantSchedules into Velero schedules.
type TenantScheduleReconciler struct {
	Env
}

// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantschedules,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantschedules/status;tenantschedules/finalizers,verbs=get;update;patch
// +kubebuilder:rbac:groups=velero.io,resources=schedules,verbs=get;list;watch;create;update;patch;delete

// hookRecheck is how often an enabled schedule checks again the Velero hooks declared in its scope.
// Velero starts scheduled backups on its own: a schedule whose scope declares hooks the Tenant may
// not use is paused, so a Pod annotated between two checks is caught at the next one.
const hookRecheck = 5 * time.Minute

// SetupWithManager registers the controller.
func (r *TenantScheduleReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.TenantSchedule{}).
		Watches(&velerov1.Schedule{}, handler.EnqueueRequestsFromMapFunc(func(_ context.Context, o client.Object) []reconcile.Request {
			l := o.GetLabels()
			if l[meta.OriginKindLabel] != meta.OriginKindSchedule {
				return nil
			}

			return []reconcile.Request{{NamespacedName: client.ObjectKey{Namespace: l[meta.OriginNamespaceLabel], Name: l[meta.OriginNameLabel]}}}
		})).
		WithOptions(r.options()).
		Named("tenantschedule").
		Complete(r)
}

// Reconcile implements reconcile.Reconciler.
func (r *TenantScheduleReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	ts := &v1alpha1.TenantSchedule{}
	if err = r.Client.Get(ctx, req.NamespacedName, ts); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !ts.DeletionTimestamp.IsZero() {
		return r.finalize(ctx, ts)
	}

	if controllerutil.AddFinalizer(ts, meta.Finalizer) {
		if err = r.Client.Update(ctx, ts); err != nil {
			return ctrl.Result{}, err
		}
	}

	original := ts.DeepCopy()

	defer func() {
		ts.Status.ObservedGeneration = ts.Generation
		if patchErr := r.Client.Status().Patch(ctx, ts, client.MergeFrom(original)); patchErr != nil && !apierrors.IsNotFound(patchErr) {
			err = errors.Join(err, patchErr)
		}
	}()

	fail := func(reason, message string) (ctrl.Result, error) {
		ts.Status.Phase = v1alpha1.SchedulePhaseFailed
		ts.Status.FailureReason = message
		setCondition(&ts.Status.Conditions, ts.Generation, metav1.ConditionFalse, reason, message)

		// A failing schedule must stop: pause its Velero schedule, if any.
		return ctrl.Result{}, r.pause(ctx, ts)
	}

	tc, err := ResolveNamespace(ctx, r.Client, ts.Namespace)
	if err != nil {
		switch {
		case isWaiting(err):
			ts.Status.Phase = v1alpha1.SchedulePhasePending
			setCondition(&ts.Status.Conditions, ts.Generation, metav1.ConditionFalse, "TenantNotReady", err.Error())

			return ctrl.Result{RequeueAfter: requeueWaiting}, nil
		case errors.Is(err, tenancy.ErrNotInTenant):
			return fail("NotInTenant", err.Error())
		default:
			return ctrl.Result{}, err
		}
	}

	interval, err := cronutil.MinInterval(ts.Spec.Schedule, time.Now())
	if err != nil {
		return fail("InvalidSchedule", err.Error())
	}

	if minimum := tc.Class.Spec.Scheduling.MinInterval.Duration; interval < minimum {
		return fail("TooFrequent", fmt.Sprintf("runs every %s, the class minimum is %s", interval, minimum))
	}

	namespaces := ts.Spec.Template.NamespacesOrDefault(ts.Namespace)
	for _, ns := range namespaces {
		if !tenancy.Contains(tc.Tenant, ns) {
			return fail("OutOfScope", fmt.Sprintf("namespace %q is not part of Tenant %q", ns, tc.Name()))
		}
	}

	effective, violations := policy.ResolveBackup(tc.Class, tc.Policy, &ts.Spec.Template, namespaces)
	if len(violations) > 0 {
		return fail("PolicyViolation", strings.Join(violations, "; "))
	}

	hooks, err := hookViolations(ctx, r.Client, tc, effective.SortedNamespaces(), ts.Spec.Template.LabelSelector)
	if err != nil {
		return ctrl.Result{}, err
	}

	if hooks != "" {
		// The schedule resumes once the Pods are fixed: see hookRecheck.
		if _, err = fail("HooksNotAllowed", hooks); err != nil {
			return ctrl.Result{}, err
		}

		return ctrl.Result{RequeueAfter: hookRecheck}, nil
	}

	name := meta.ScheduleVeleroName(tc.Name(), ts.Namespace, ts.Name)

	desired, err := translate.Schedule(&translate.BackupInput{
		Tenant:          tc.Name(),
		InstanceNS:      tc.InstanceNamespace(),
		StorageLocation: tc.StorageLocation(),
		Class:           tc.Class,
		Spec:            &ts.Spec.Template,
		Effective:       effective,
		Origin:          ts,
		OriginKind:      meta.OriginKindSchedule,
	}, name, ts.Spec.Schedule, ts.Spec.Paused)
	if err != nil {
		return ctrl.Result{}, err
	}

	vs := &velerov1.Schedule{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: tc.InstanceNamespace()}}

	if _, err = controllerutil.CreateOrUpdate(ctx, r.Client, vs, func() error {
		vs.Labels = desired.Labels
		if vs.Annotations == nil {
			vs.Annotations = map[string]string{}
		}

		maps.Copy(vs.Annotations, desired.Annotations)
		vs.Spec = desired.Spec

		return nil
	}); err != nil {
		return ctrl.Result{}, err
	}

	ts.Status.Tenant = tc.Name()
	ts.Status.Instance = tc.Instance.Name
	ts.Status.VeleroSchedule = name
	ts.Status.LastBackup = vs.Status.LastBackup
	ts.Status.FailureReason = ""

	switch {
	case vs.Status.Phase == velerov1.SchedulePhaseFailedValidation:
		ts.Status.Phase = v1alpha1.SchedulePhaseFailed
		ts.Status.FailureReason = strings.Join(vs.Status.ValidationErrors, "; ")
		setCondition(&ts.Status.Conditions, ts.Generation, metav1.ConditionFalse, "FailedValidation", ts.Status.FailureReason)
	case ts.Spec.Paused:
		ts.Status.Phase = v1alpha1.SchedulePhasePaused
		setCondition(&ts.Status.Conditions, ts.Generation, metav1.ConditionTrue, "Paused", "the schedule is paused")
	default:
		ts.Status.Phase = v1alpha1.SchedulePhaseEnabled
		setCondition(&ts.Status.Conditions, ts.Generation, metav1.ConditionTrue, "Enabled", fmt.Sprintf("runs on VeleroInstance %s", tc.Instance.Name))

		return ctrl.Result{RequeueAfter: hookRecheck}, nil
	}

	return ctrl.Result{}, nil
}

func (r *TenantScheduleReconciler) pause(ctx context.Context, ts *v1alpha1.TenantSchedule) error {
	if ts.Status.VeleroSchedule == "" || ts.Status.Instance == "" {
		return nil
	}

	vi := &v1alpha1.VeleroInstance{}
	if err := r.Client.Get(ctx, client.ObjectKey{Name: ts.Status.Instance}, vi); err != nil {
		return client.IgnoreNotFound(err)
	}

	vs := &velerov1.Schedule{}
	if err := r.Client.Get(ctx, client.ObjectKey{Namespace: vi.Spec.Namespace, Name: ts.Status.VeleroSchedule}, vs); err != nil {
		return client.IgnoreNotFound(err)
	}

	if vs.Spec.Paused {
		return nil
	}

	patch := client.MergeFrom(vs.DeepCopy())
	vs.Spec.Paused = true
	r.Recorder.Eventf(ts, nil, corev1.EventTypeWarning, "Paused", "Schedule", "the Velero schedule is paused until the TenantSchedule is valid again")

	return r.Client.Patch(ctx, vs, patch)
}

// finalize deletes the Velero schedule; the backups it made follow their own retention.
func (r *TenantScheduleReconciler) finalize(ctx context.Context, ts *v1alpha1.TenantSchedule) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(ts, meta.Finalizer) {
		return ctrl.Result{}, nil
	}

	if ts.Status.VeleroSchedule != "" && ts.Status.Instance != "" {
		vi := &v1alpha1.VeleroInstance{}

		err := r.Client.Get(ctx, client.ObjectKey{Name: ts.Status.Instance}, vi)
		switch {
		case err == nil:
			vs := &velerov1.Schedule{ObjectMeta: metav1.ObjectMeta{Namespace: vi.Spec.Namespace, Name: ts.Status.VeleroSchedule}}
			if err = r.Client.Delete(ctx, vs); err != nil && !apierrors.IsNotFound(err) {
				return ctrl.Result{}, err
			}
		case !apierrors.IsNotFound(err):
			return ctrl.Result{}, err
		}
	}

	controllerutil.RemoveFinalizer(ts, meta.Finalizer)

	return ctrl.Result{}, client.IgnoreNotFound(r.Client.Update(ctx, ts))
}
