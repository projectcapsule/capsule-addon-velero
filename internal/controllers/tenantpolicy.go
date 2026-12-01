// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/placement"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
	"github.com/projectcapsule/capsule-addon-velero/internal/translate"
)

// byoRecheck is how often the endpoint of a storage provided by a Tenant is checked again,
// so that a DNS change cannot turn it into a pivot towards internal networks.
const byoRecheck = 10 * time.Minute

// TenantPolicyReconciler places Tenants on Velero instances and provisions their storage:
// a BackupStorageLocation in the instance namespace, with credentials limited to the Tenant bucket.
type TenantPolicyReconciler struct {
	Env
}

// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantbackuppolicies,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantbackuppolicies/status;tenantbackuppolicies/finalizers;veleroinstances/finalizers,verbs=get;update;patch
// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantbackupclasses;veleroinstances,verbs=get;list;watch
// +kubebuilder:rbac:groups=capsule.clastix.io,resources=tenants,verbs=get;list;watch
// +kubebuilder:rbac:groups=velero.io,resources=backupstoragelocations,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=external-secrets.io,resources=externalsecrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;watch

// SetupWithManager registers the controller.
func (r *TenantPolicyReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.TenantBackupPolicy{}).
		Owns(&velerov1.BackupStorageLocation{}).
		Watches(&v1alpha1.TenantBackupClass{}, handler.EnqueueRequestsFromMapFunc(r.policiesOfClass)).
		Watches(&v1alpha1.VeleroInstance{}, handler.EnqueueRequestsFromMapFunc(r.unplacedPolicies)).
		Watches(&capsulev1beta2.Tenant{}, handler.EnqueueRequestsFromMapFunc(func(_ context.Context, o client.Object) []reconcile.Request {
			return []reconcile.Request{{NamespacedName: client.ObjectKey{Name: o.GetName()}}}
		}), builder.WithPredicates()).
		// Placement reads the load of every instance: a single worker keeps it consistent.
		WithOptions(controller.Options{MaxConcurrentReconciles: 1}).
		Named("tenantbackuppolicy").
		Complete(r)
}

// Reconcile implements reconcile.Reconciler.
func (r *TenantPolicyReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	logger := log.FromContext(ctx)

	p := &v1alpha1.TenantBackupPolicy{}
	if err = r.Client.Get(ctx, req.NamespacedName, p); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !p.DeletionTimestamp.IsZero() {
		// Storage objects are owned by the policy and garbage collected with it.
		// The data stays in the bucket until the backups expire: deleting a policy never destroys data.
		return ctrl.Result{}, nil
	}

	original := p.DeepCopy()

	defer func() {
		p.Status.ObservedGeneration = p.Generation
		if patchErr := r.Client.Status().Patch(ctx, p, client.MergeFrom(original)); patchErr != nil && !apierrors.IsNotFound(patchErr) {
			err = errors.Join(err, patchErr)
		}
	}()

	notReady := func(reason, message string) (ctrl.Result, error) {
		setCondition(&p.Status.Conditions, p.Generation, metav1.ConditionFalse, reason, message)

		return ctrl.Result{RequeueAfter: requeueWaiting}, nil
	}

	tnt := &capsulev1beta2.Tenant{}
	if err = r.Client.Get(ctx, client.ObjectKey{Name: p.Name}, tnt); err != nil {
		if apierrors.IsNotFound(err) {
			return notReady("TenantNotFound", fmt.Sprintf("Tenant %q does not exist", p.Name))
		}

		return ctrl.Result{}, err
	}

	rawClass := &v1alpha1.TenantBackupClass{}
	if err = r.Client.Get(ctx, client.ObjectKey{Name: p.Spec.ClassName}, rawClass); err != nil {
		if apierrors.IsNotFound(err) {
			return notReady("ClassNotFound", fmt.Sprintf("TenantBackupClass %q does not exist", p.Spec.ClassName))
		}

		return ctrl.Result{}, err
	}

	class := policy.ClassWithDefaults(rawClass)

	if errs := policy.ValidatePolicy(class, p); len(errs) > 0 {
		return notReady("InvalidPolicy", strings.Join(errs, "; "))
	}

	instance, err := r.place(ctx, p, class)
	if err != nil {
		if errors.Is(err, placement.ErrNoCapacity) {
			return notReady("NoCapacity", err.Error())
		}

		return ctrl.Result{}, err
	}

	mode := policy.StorageMode(class, p)

	if err = r.ensureCredentials(ctx, p, class, instance, mode); err != nil {
		if refused, ok := errors.AsType[*endpointRefusedError](err); ok {
			// Second barrier of the admission check: Velero must stop connecting to an endpoint
			// which now resolves to a refused address. The storage location comes back once it passes.
			if err = r.removeStorageLocation(ctx, p, instance, refused); err != nil {
				return ctrl.Result{}, err
			}

			return notReady("EndpointRefused", refused.Error())
		}

		if invalid, ok := errors.AsType[*invalidStorageError](err); ok {
			return notReady("InvalidStorage", invalid.Error())
		}

		return ctrl.Result{}, err
	}

	bsl, err := translate.StorageLocation(class, p, mode, instance)
	if err != nil {
		return notReady("InvalidStorage", err.Error())
	}

	if err = r.ensureStorageLocation(ctx, p, bsl); err != nil {
		return ctrl.Result{}, err
	}

	p.Status.StorageLocation = bsl.Name
	p.Status.StorageMode = mode

	switch bsl.Status.Phase {
	case velerov1.BackupStorageLocationPhaseAvailable:
		setCondition(&p.Status.Conditions, p.Generation, metav1.ConditionTrue, "Available", fmt.Sprintf("placed on VeleroInstance %s", instance.Name))
	case velerov1.BackupStorageLocationPhaseUnavailable:
		setCondition(&p.Status.Conditions, p.Generation, metav1.ConditionFalse, "StorageUnavailable", bsl.Status.Message)
	default:
		setCondition(&p.Status.Conditions, p.Generation, metav1.ConditionUnknown, "StorageValidating", "Velero is validating the storage location")
	}

	logger.V(1).Info("tenant storage reconciled", "instance", instance.Name, "mode", mode)

	if mode == v1alpha1.StorageModeBringYourOwn {
		return ctrl.Result{RequeueAfter: byoRecheck}, nil
	}

	return ctrl.Result{}, nil
}

// place returns the instance of the Tenant, placing it when needed.
func (r *TenantPolicyReconciler) place(ctx context.Context, p *v1alpha1.TenantBackupPolicy, class *v1alpha1.TenantBackupClass) (*v1alpha1.VeleroInstance, error) {
	if p.Status.Instance != "" {
		vi := &v1alpha1.VeleroInstance{}
		if err := r.Client.Get(ctx, client.ObjectKey{Name: p.Status.Instance}, vi); err == nil {
			return vi, nil
		} else if !apierrors.IsNotFound(err) {
			return nil, err
		}
		// The instance is gone: place the Tenant again.
	}

	instances := &v1alpha1.VeleroInstanceList{}
	if err := r.Client.List(ctx, instances); err != nil {
		return nil, err
	}

	load := make(map[string]int32, len(instances.Items))

	for i := range instances.Items {
		placed := &v1alpha1.TenantBackupPolicyList{}
		if err := r.Client.List(ctx, placed, client.MatchingFields{IndexPolicyInstance: instances.Items[i].Name}); err != nil {
			return nil, err
		}

		load[instances.Items[i].Name] = int32(len(placed.Items)) //nolint:gosec
	}

	selector, err := metav1.LabelSelectorAsSelector(class.Spec.InstanceSelector)
	if err != nil {
		return nil, fmt.Errorf("invalid instance selector of class %q: %w", class.Name, err)
	}

	vi, err := placement.Pick(instances.Items, selector, load)
	if err != nil {
		return nil, err
	}

	p.Status.Instance = vi.Name
	p.Status.InstanceNamespace = vi.Spec.Namespace

	r.Recorder.Eventf(p, nil, corev1.EventTypeNormal, "Placed", "Place", "Tenant placed on VeleroInstance %s", vi.Name)

	return vi, nil
}

type invalidStorageError struct{ msg string }

func (e *invalidStorageError) Error() string { return e.msg }

// ensureCredentials provisions the credentials of the Tenant storage in the instance namespace:
// an ExternalSecret reading OpenBao for platform storage, a copy of the Tenant Secret otherwise.
func (r *TenantPolicyReconciler) ensureCredentials(
	ctx context.Context,
	p *v1alpha1.TenantBackupPolicy,
	class *v1alpha1.TenantBackupClass,
	instance *v1alpha1.VeleroInstance,
	mode v1alpha1.StorageMode,
) error {
	name := meta.StorageSecretName(p.Name)
	ns := instance.Spec.Namespace
	labels := map[string]string{meta.TenantLabel: p.Name, meta.ManagedByLabel: meta.ManagedByValue}

	if mode != v1alpha1.StorageModeBringYourOwn {
		remoteKey, err := translate.Render(class.Spec.Storage.Credentials.RemoteKey, translate.TemplateData{Tenant: p.Name, Instance: instance.Name})
		if err != nil {
			return &invalidStorageError{msg: err.Error()}
		}

		// Switching from storage provided by the Tenant: drop the copied Secret, so that
		// ESO can create its own.
		copied := &corev1.Secret{}
		if err = r.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, copied); err == nil {
			if metav1.IsControlledBy(copied, p) || isOwnedBy(copied, p) {
				if err = r.Client.Delete(ctx, copied); err != nil && !apierrors.IsNotFound(err) {
					return err
				}
			}
		} else if !apierrors.IsNotFound(err) {
			return err
		}

		desired := translate.ExternalSecret(name, ns, translate.CredentialsKey, remoteKey, class.Spec.Storage.Credentials, labels)

		return applyOwned(ctx, r.Client, p, desired)
	}

	byo := p.Spec.Storage.BringYourOwn

	// A refusal is returned as is: see Reconcile. An endpoint which cannot be resolved right now
	// is not a refusal, the storage location is kept and the check is run again.
	if err := r.checkEndpoint(ctx, class, byo.Endpoint); err != nil {
		if _, ok := errors.AsType[*endpointRefusedError](err); ok {
			return err
		}

		return &invalidStorageError{msg: err.Error()}
	}

	// The source Secret must live in a namespace of the Tenant.
	tnt, err := tenancy.TenantOf(ctx, r.Client, byo.CredentialsSecretRef.Namespace)
	if err != nil || tnt.Name != p.Name {
		return &invalidStorageError{msg: fmt.Sprintf("namespace %q is not part of Tenant %q", byo.CredentialsSecretRef.Namespace, p.Name)}
	}

	src := &corev1.Secret{}
	if err = r.Client.Get(ctx, client.ObjectKey{Namespace: byo.CredentialsSecretRef.Namespace, Name: byo.CredentialsSecretRef.Name}, src); err != nil {
		if apierrors.IsNotFound(err) {
			return &invalidStorageError{msg: fmt.Sprintf("credentials Secret %s/%s does not exist", byo.CredentialsSecretRef.Namespace, byo.CredentialsSecretRef.Name)}
		}

		return err
	}

	key := byo.CredentialsSecretRef.Key
	if key == "" {
		key = translate.CredentialsKey
	}

	value, ok := src.Data[key]
	if !ok {
		return &invalidStorageError{msg: fmt.Sprintf("credentials Secret has no key %q", key)}
	}

	// Switching from platform storage: drop the ExternalSecret first, it owns the target Secret.
	es := &unstructured.Unstructured{}
	es.SetGroupVersionKind(externalSecretGVK())
	es.SetNamespace(ns)
	es.SetName(name)

	if err = r.Client.Delete(ctx, es); err != nil && !apierrors.IsNotFound(err) && !isNoMatch(err) {
		return err
	}

	dst := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}

	_, err = controllerutil.CreateOrUpdate(ctx, r.Client, dst, func() error {
		dst.Labels = labels
		dst.Type = corev1.SecretTypeOpaque
		dst.Data = map[string][]byte{translate.CredentialsKey: value}

		return controllerutil.SetOwnerReference(p, dst, r.Client.Scheme())
	})

	return err
}

func isOwnedBy(obj, owner metav1.Object) bool {
	for _, ref := range obj.GetOwnerReferences() {
		if ref.UID == owner.GetUID() {
			return true
		}
	}

	return false
}

func externalSecretGVK() schema.GroupVersionKind {
	return schema.GroupVersionKind{Group: translate.ExternalSecretGVK.Group, Version: translate.ExternalSecretGVK.Version, Kind: translate.ExternalSecretGVK.Kind}
}

func isNoMatch(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no matches for kind")
}

// removeStorageLocation removes the storage location of the Tenant from an instance.
func (r *TenantPolicyReconciler) removeStorageLocation(
	ctx context.Context,
	p *v1alpha1.TenantBackupPolicy,
	instance *v1alpha1.VeleroInstance,
	reason error,
) error {
	bsl := &velerov1.BackupStorageLocation{}

	err := r.Client.Get(ctx, client.ObjectKey{Namespace: instance.Spec.Namespace, Name: meta.StorageLocationName(p.Name)}, bsl)

	switch {
	case apierrors.IsNotFound(err):
		return nil
	case err != nil:
		return err
	case !metav1.IsControlledBy(bsl, p):
		return nil
	}

	if err = r.Client.Delete(ctx, bsl); err != nil && !apierrors.IsNotFound(err) {
		return err
	}

	p.Status.StorageLocation = ""
	r.Recorder.Eventf(p, nil, corev1.EventTypeWarning, "StorageLocationRemoved", "Check",
		"storage location removed from VeleroInstance %s until its endpoint passes the address check: %v", instance.Name, reason)

	return nil
}

func (r *TenantPolicyReconciler) ensureStorageLocation(ctx context.Context, p *v1alpha1.TenantBackupPolicy, desired *velerov1.BackupStorageLocation) error {
	bsl := &velerov1.BackupStorageLocation{ObjectMeta: metav1.ObjectMeta{Name: desired.Name, Namespace: desired.Namespace}}

	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, bsl, func() error {
		bsl.Labels = desired.Labels
		bsl.Spec = desired.Spec

		return controllerutil.SetControllerReference(p, bsl, r.Client.Scheme())
	})
	if err != nil {
		return err
	}

	desired.Status = bsl.Status

	return nil
}

func (r *TenantPolicyReconciler) policiesOfClass(ctx context.Context, o client.Object) []reconcile.Request {
	list := &v1alpha1.TenantBackupPolicyList{}
	if err := r.Client.List(ctx, list, client.MatchingFields{IndexPolicyClass: o.GetName()}); err != nil {
		return nil
	}

	return requestsOf(list.Items)
}

func (r *TenantPolicyReconciler) unplacedPolicies(ctx context.Context, o client.Object) []reconcile.Request {
	list := &v1alpha1.TenantBackupPolicyList{}
	if err := r.Client.List(ctx, list); err != nil {
		return nil
	}

	var out []reconcile.Request

	for i := range list.Items {
		if p := &list.Items[i]; p.Status.Instance == "" || p.Status.Instance == o.GetName() {
			out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(p)})
		}
	}

	return out
}

func requestsOf(items []v1alpha1.TenantBackupPolicy) []reconcile.Request {
	out := make([]reconcile.Request, 0, len(items))
	for i := range items {
		out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&items[i])})
	}

	return out
}
