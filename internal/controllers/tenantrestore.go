// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	capsulemeta "github.com/projectcapsule/capsule/pkg/api/meta"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/authz"
	"github.com/projectcapsule/capsule-addon-velero/internal/classify"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
	"github.com/projectcapsule/capsule-addon-velero/internal/translate"
)

const (
	// maxReportedConflicts bounds the conflicts listed in a dry run report.
	maxReportedConflicts = 100
	// namespaceReadyTimeout bounds the wait for Capsule to adopt the namespaces created for a restore.
	namespaceReadyTimeout = 2 * time.Minute
)

// TenantRestoreReconciler runs restores: a dry run listing conflicts, then the Velero restore.
type TenantRestoreReconciler struct {
	Env

	Mapper  apimeta.RESTMapper
	Fetcher ResourceListFetcher
}

// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantrestores,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantrestores/status;tenantrestores/finalizers,verbs=get;update;patch
// +kubebuilder:rbac:groups=backup.capsule.clastix.io,resources=tenantbackuptransfers/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=velero.io,resources=restores;downloadrequests,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=authorization.k8s.io,resources=subjectaccessreviews,verbs=create
// +kubebuilder:rbac:groups="",resources=users;groups;serviceaccounts,verbs=impersonate
// +kubebuilder:rbac:groups=authentication.k8s.io,resources=uids,verbs=impersonate

// SetupWithManager registers the controller.
func (r *TenantRestoreReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.TenantRestore{}).
		Watches(&velerov1.Restore{}, handler.EnqueueRequestsFromMapFunc(func(_ context.Context, o client.Object) []reconcile.Request {
			l := o.GetLabels()
			if l[meta.OriginKindLabel] != meta.OriginKindRestore {
				return nil
			}

			return []reconcile.Request{{NamespacedName: client.ObjectKey{Namespace: l[meta.OriginNamespaceLabel], Name: l[meta.OriginNameLabel]}}}
		})).
		Watches(&velerov1.DownloadRequest{}, handler.EnqueueRequestsFromMapFunc(func(_ context.Context, o client.Object) []reconcile.Request {
			l := o.GetLabels()
			if l[meta.OriginKindLabel] != meta.OriginKindRestore {
				return nil
			}

			return []reconcile.Request{{NamespacedName: client.ObjectKey{Namespace: l[meta.OriginNamespaceLabel], Name: l[meta.OriginNameLabel]}}}
		})).
		WithOptions(r.options()).
		Named("tenantrestore").
		Complete(r)
}

// restoreSource is the verified source of a restore.
type restoreSource struct {
	tenant         *TenantContext
	backup         *v1alpha1.TenantBackup
	velero         *velerov1.Backup
	transfer       *v1alpha1.TenantBackupTransfer
	excludeSecrets bool
	policyExcluded []string
}

// rejection is a reason to fail a restore, as opposed to a transient error.
type rejection struct{ reason, message string }

func (e *rejection) Error() string { return e.message }

func reject(reason, format string, args ...any) error {
	return &rejection{reason: reason, message: fmt.Sprintf(format, args...)}
}

// Reconcile implements reconcile.Reconciler.
func (r *TenantRestoreReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	tr := &v1alpha1.TenantRestore{}
	if err = r.Client.Get(ctx, req.NamespacedName, tr); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !tr.DeletionTimestamp.IsZero() {
		return r.finalize(ctx, tr)
	}

	if tr.Status.Phase.IsTerminal() {
		return ctrl.Result{}, nil
	}

	if controllerutil.AddFinalizer(tr, meta.Finalizer) {
		if err = r.Client.Update(ctx, tr); err != nil {
			return ctrl.Result{}, err
		}
	}

	original := tr.DeepCopy()

	defer func() {
		tr.Status.ObservedGeneration = tr.Generation
		if patchErr := r.Client.Status().Patch(ctx, tr, client.MergeFrom(original)); patchErr != nil && !apierrors.IsNotFound(patchErr) {
			err = errors.Join(err, patchErr)
		}
	}()

	res, err = r.reconcile(ctx, tr)

	if rej, ok := errors.AsType[*rejection](err); ok {
		tr.Status.Phase = v1alpha1.RestorePhaseFailed
		tr.Status.FailureReason = rej.message
		now := metav1.Now()
		tr.Status.CompletionTimestamp = &now
		setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionFalse, rej.reason, rej.message)
		r.Recorder.Eventf(tr, nil, corev1.EventTypeWarning, rej.reason, "Restore", rej.message)

		return ctrl.Result{}, nil
	}

	return res, err
}

func (r *TenantRestoreReconciler) reconcile(ctx context.Context, tr *v1alpha1.TenantRestore) (ctrl.Result, error) {
	requester, err := meta.GetRequester(tr)
	if err != nil {
		return ctrl.Result{}, reject("MissingRequester", "%s", err.Error())
	}

	target, err := ResolveNamespace(ctx, r.Client, tr.Namespace)
	if err != nil {
		switch {
		case isWaiting(err):
			tr.Status.Phase = v1alpha1.RestorePhasePending
			setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionFalse, "TenantNotReady", err.Error())

			return ctrl.Result{RequeueAfter: requeueWaiting}, nil
		case errors.Is(err, tenancy.ErrNotInTenant):
			return ctrl.Result{}, reject("NotInTenant", "%s", err.Error())
		default:
			return ctrl.Result{}, err
		}
	}

	src, err := r.resolveSource(ctx, tr, target, requester)
	if err != nil {
		return ctrl.Result{}, err
	}

	if tr.Status.VeleroRestore != "" {
		return r.sync(ctx, tr, src)
	}

	switch tr.Status.Phase {
	case "", v1alpha1.RestorePhasePending, v1alpha1.RestorePhaseQueued:
		mapping, err := restoreMapping(tr, src)
		if err != nil {
			return ctrl.Result{}, err
		}

		for _, dst := range mapping {
			if err := r.checkTarget(ctx, target, dst); err != nil {
				return ctrl.Result{}, err
			}
		}

		ok, why, err := HasCapacity(ctx, r.Client, &TenantContext{Tenant: target.Tenant, Class: target.Class, Instance: src.tenant.Instance})
		if err != nil {
			return ctrl.Result{}, err
		}

		if !ok {
			tr.Status.Phase = v1alpha1.RestorePhaseQueued
			setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionFalse, "Queued", why)

			return ctrl.Result{RequeueAfter: requeueQueued}, nil
		}

		tr.Status.Tenant = target.Name()
		tr.Status.SourceTenant = src.tenant.Name()
		tr.Status.Instance = src.tenant.Instance.Name
		tr.Status.VeleroBackup = src.velero.Name
		tr.Status.NamespaceMapping = mapping
		tr.Status.Phase = v1alpha1.RestorePhaseDryRunInProgress
		setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionFalse, "DryRun", "listing the backup contents")

		return ctrl.Result{RequeueAfter: requeueShort}, nil
	case v1alpha1.RestorePhaseDryRunInProgress:
		return r.dryRun(ctx, tr, target, src, requester)
	case v1alpha1.RestorePhaseInProgress:
		return r.execute(ctx, tr, target, src, requester)
	default:
		return ctrl.Result{}, nil
	}
}

// resolveSource finds and verifies the backup to restore. Every check runs again at each
// reconciliation: a transfer withdrawn or a backup deleted stops the restore before it starts.
func (r *TenantRestoreReconciler) resolveSource(ctx context.Context, tr *v1alpha1.TenantRestore, target *TenantContext, requester v1alpha1.Requester) (*restoreSource, error) {
	src := &restoreSource{}

	var backupKey client.ObjectKey

	switch {
	case tr.Spec.Source.Backup != nil:
		ns := tr.Spec.Source.Backup.Namespace
		if ns == "" {
			ns = tr.Namespace
		}

		backupKey = client.ObjectKey{Namespace: ns, Name: tr.Spec.Source.Backup.Name}

		owner, err := tenancy.TenantOf(ctx, r.Client, ns)
		if err != nil || owner.Name != target.Name() {
			return nil, reject("OutOfScope", "namespace %q is not part of Tenant %q", ns, target.Name())
		}

		src.tenant = target
	case tr.Spec.Source.Transfer != nil:
		ref := tr.Spec.Source.Transfer
		transfer := &v1alpha1.TenantBackupTransfer{}

		if err := r.Client.Get(ctx, client.ObjectKey{Namespace: ref.Namespace, Name: ref.Name}, transfer); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, reject("TransferNotFound", "TenantBackupTransfer %s/%s does not exist", ref.Namespace, ref.Name)
			}

			return nil, err
		}

		if transfer.Spec.TargetTenant != target.Name() {
			return nil, reject("TransferNotOffered", "the transfer is not offered to Tenant %q", target.Name())
		}

		// Acceptance is an owner decision, verified again here and not only at admission.
		if !tenancy.IsOwner(target.Tenant, requester.Username, requester.Groups) {
			return nil, reject("NotAnOwner", "only an owner of Tenant %q can accept a transfer", target.Name())
		}

		if tr.Status.VeleroRestore == "" && (transfer.Status.Phase != v1alpha1.TransferPhaseOffered || isExpired(transfer)) {
			return nil, reject("TransferNotOffered", "the transfer is %s", strings.ToLower(string(transfer.Status.Phase)))
		}

		srcTenant, err := ResolveNamespace(ctx, r.Client, transfer.Namespace)
		if err != nil {
			if isWaiting(err) || errors.Is(err, tenancy.ErrNotInTenant) {
				return nil, reject("SourceTenantNotReady", "the source Tenant cannot serve the transfer: %v", err)
			}

			return nil, err
		}

		if srcTenant.Name() == target.Name() {
			return nil, reject("InvalidTransfer", "a Tenant cannot transfer a backup to itself")
		}

		src.tenant = srcTenant
		src.transfer = transfer
		src.excludeSecrets = !transfer.Spec.IncludeSecrets
		src.policyExcluded = slices.Clone(translate.TransferExcluded)
		backupKey = client.ObjectKey{Namespace: transfer.Namespace, Name: transfer.Spec.BackupName}
	default:
		return nil, reject("InvalidSource", "the restore has no source")
	}

	backup := &v1alpha1.TenantBackup{}
	if err := r.Client.Get(ctx, backupKey, backup); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, reject("BackupNotFound", "TenantBackup %s does not exist", backupKey)
		}

		return nil, err
	}

	if !backup.Status.Phase.IsRestorable() || backup.Status.VeleroBackup == "" {
		return nil, reject("BackupNotRestorable", "TenantBackup %s is %s", backupKey, backup.Status.Phase)
	}

	vb := &velerov1.Backup{}
	if err := r.Client.Get(ctx, client.ObjectKey{Namespace: src.tenant.InstanceNamespace(), Name: backup.Status.VeleroBackup}, vb); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, reject("BackupNotFound", "the Velero backup of %s does not exist", backupKey)
		}

		return nil, err
	}

	// Anti-forgery: the Velero backup must come from the storage of the Tenant owning it.
	if vb.Labels[meta.TenantLabel] != src.tenant.Name() || vb.Spec.StorageLocation != src.tenant.StorageLocation() {
		return nil, reject("TenantMismatch", "the Velero backup does not belong to Tenant %q", src.tenant.Name())
	}

	src.backup = backup
	src.velero = vb

	return src, nil
}

func isExpired(t *v1alpha1.TenantBackupTransfer) bool {
	return t.Status.ExpiresAt != nil && time.Now().After(t.Status.ExpiresAt.Time)
}

// restoreMapping returns, for every restored namespace of the backup, its target namespace.
func restoreMapping(tr *v1alpha1.TenantRestore, src *restoreSource) (map[string]string, error) {
	inBackup := src.backup.Status.Namespaces
	if len(inBackup) == 0 {
		inBackup = src.velero.Spec.IncludedNamespaces
	}

	sources := tr.Spec.IncludedNamespaces
	if len(sources) == 0 {
		sources = inBackup
	}

	mapping := make(map[string]string, len(sources))
	targets := map[string]string{}

	for _, ns := range sources {
		if !slices.Contains(inBackup, ns) {
			return nil, reject("InvalidNamespaces", "namespace %q is not part of the backup", ns)
		}

		dst := ns
		if m, ok := tr.Spec.NamespaceMapping[ns]; ok {
			dst = m
		}

		if other, ok := targets[dst]; ok {
			return nil, reject("InvalidNamespaces", "namespaces %q and %q are both restored into %q", other, ns, dst)
		}

		targets[dst] = ns
		mapping[ns] = dst
	}

	for k := range tr.Spec.NamespaceMapping {
		if !slices.Contains(sources, k) {
			return nil, reject("InvalidNamespaces", "mapped namespace %q is not restored", k)
		}
	}

	return mapping, nil
}

// checkTarget verifies that an existing target namespace belongs to the Tenant receiving the restore.
func (r *TenantRestoreReconciler) checkTarget(ctx context.Context, target *TenantContext, namespace string) error {
	ns := tenancy.NamespaceMetadata()
	if err := r.Client.Get(ctx, client.ObjectKey{Name: namespace}, ns); err != nil {
		return client.IgnoreNotFound(err)
	}

	owner, err := tenancy.TenantOfNamespace(ctx, r.Client, ns)
	if err != nil || owner.Name != target.Name() {
		return reject("OutOfScope", "namespace %q is not part of Tenant %q", namespace, target.Name())
	}

	return nil
}

func (r *TenantRestoreReconciler) veleroName(tr *v1alpha1.TenantRestore) string {
	return meta.VeleroName(tr.Status.Tenant, tr.Namespace, tr.Name, tr.UID)
}

// dryRun lists the backup contents and compares them with the target namespaces.
func (r *TenantRestoreReconciler) dryRun(ctx context.Context, tr *v1alpha1.TenantRestore, target *TenantContext, src *restoreSource, requester v1alpha1.Requester) (ctrl.Result, error) {
	instanceNS := src.tenant.InstanceNamespace()

	dr := &velerov1.DownloadRequest{}
	drKey := client.ObjectKey{Namespace: instanceNS, Name: r.veleroName(tr) + "-list"}

	if err := r.Client.Get(ctx, drKey, dr); err != nil {
		if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}

		dr = &velerov1.DownloadRequest{
			ObjectMeta: metav1.ObjectMeta{
				Name:      drKey.Name,
				Namespace: drKey.Namespace,
				Labels:    meta.OriginLabels(target.Name(), meta.OriginKindRestore, tr),
			},
			Spec: velerov1.DownloadRequestSpec{Target: velerov1.DownloadTarget{
				Kind: velerov1.DownloadTargetKindBackupResourceList,
				Name: src.velero.Name,
			}},
		}

		if err = r.Client.Create(ctx, dr); err != nil && !apierrors.IsAlreadyExists(err) {
			return ctrl.Result{}, err
		}

		return ctrl.Result{RequeueAfter: requeueShort}, nil
	}

	if dr.Status.Phase != velerov1.DownloadRequestPhaseProcessed || dr.Status.DownloadURL == "" {
		return ctrl.Result{RequeueAfter: requeueShort}, nil
	}

	caCert, err := r.storageCA(ctx, src)
	if err != nil {
		return ctrl.Result{}, err
	}

	list, err := r.Fetcher.Fetch(ctx, dr.Status.DownloadURL, caCert)
	// The signed URL is single use for the addon: drop the request whatever the outcome.
	_ = r.Client.Delete(ctx, dr)

	if err != nil {
		return ctrl.Result{}, fmt.Errorf("cannot download the backup resource list: %w", err)
	}

	report, err := r.buildReport(ctx, tr, target, src, requester, list)
	if err != nil {
		return ctrl.Result{}, err
	}

	tr.Status.DryRun = report

	switch {
	case tr.Spec.DryRun:
		tr.Status.Phase = v1alpha1.RestorePhaseDryRunCompleted
		tr.Status.CompletionTimestamp = &report.CompletionTimestamp
		setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionTrue, "DryRunCompleted",
			fmt.Sprintf("%d objects, %d conflicts", report.Items, report.ConflictCount))

		return ctrl.Result{}, nil
	case report.ConflictCount > 0 && tr.Spec.OnConflict == v1alpha1.ConflictPolicyAbort:
		return ctrl.Result{}, reject("Conflicts", "%d objects already exist in the target namespaces", report.ConflictCount)
	}

	tr.Status.Phase = v1alpha1.RestorePhaseInProgress
	setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionFalse, "Preparing", "preparing the target namespaces")

	return ctrl.Result{RequeueAfter: requeueShort}, nil
}

// sourceStorage returns the storage location of the source Tenant, after checking the endpoint of a
// storage provided by a Tenant again, since the addon or Velero is about to connect to it.
func (r *TenantRestoreReconciler) sourceStorage(ctx context.Context, src *restoreSource) (*velerov1.BackupStorageLocation, error) {
	bsl, err := r.tenantStorage(ctx, src.tenant)
	if err != nil {
		if refused, ok := errors.AsType[*endpointRefusedError](err); ok {
			return nil, reject("InvalidStorage", "%s", refused.Error())
		}

		return nil, err
	}

	return bsl, nil
}

// storageCA returns the CA bundle of the source storage: see sourceStorage.
func (r *TenantRestoreReconciler) storageCA(ctx context.Context, src *restoreSource) ([]byte, error) {
	bsl, err := r.sourceStorage(ctx, src)
	if err != nil || bsl.Spec.ObjectStorage == nil {
		return nil, err
	}

	return bsl.Spec.ObjectStorage.CACert, nil
}

// selected tells whether a resource is selected by the include and exclude lists of a restore.
func selected(gr schema.GroupResource, kind string, included, excluded []string) bool {
	matches := func(list []string) bool {
		for _, s := range list {
			s = strings.ToLower(s)
			if s == "*" || s == gr.Resource || s == gr.String() || s == strings.ToLower(kind) {
				return true
			}
		}

		return false
	}

	if len(included) > 0 && !matches(included) {
		return false
	}

	return !matches(excluded)
}

func (r *TenantRestoreReconciler) buildReport(
	ctx context.Context,
	tr *v1alpha1.TenantRestore,
	target *TenantContext,
	src *restoreSource,
	requester v1alpha1.Requester,
	list map[string][]string,
) (*v1alpha1.DryRunReport, error) {
	report := &v1alpha1.DryRunReport{}

	if src.excludeSecrets {
		report.PolicyExcludedResources = append(report.PolicyExcludedResources, "secrets")
	}

	report.PolicyExcludedResources = append(report.PolicyExcludedResources, src.policyExcluded...)

	excluded := slices.Concat(tr.Spec.ExcludedResources, translate.AlwaysExcluded, report.PolicyExcludedResources)
	mapping := tr.Status.NamespaceMapping

	md, err := r.Impersonator.Metadata(requester)
	if err != nil {
		return nil, err
	}

	existing := map[string]bool{}

	for _, dst := range mapping {
		ns := tenancy.NamespaceMetadata()

		err := r.Client.Get(ctx, client.ObjectKey{Name: dst}, ns)
		switch {
		case err == nil:
			existing[dst] = true
		case apierrors.IsNotFound(err):
			report.NamespacesToCreate = append(report.NamespacesToCreate, dst)
		default:
			return nil, err
		}
	}

	slices.Sort(report.NamespacesToCreate)

	if err = r.createNamespaces(ctx, tr, target, requester, report.NamespacesToCreate, true); err != nil {
		return nil, err
	}

	denied := map[string]struct{}{}
	resources := map[string]struct{}{}

	for _, key := range slices.Sorted(maps.Keys(list)) {
		gvk, ok := ParseGVK(key)
		if !ok {
			continue
		}

		// Group the items of this kind by target namespace; cluster-scoped items carry no namespace.
		byTarget := map[string][]string{}

		for _, entry := range list[key] {
			ns, name, namespaced := strings.Cut(entry, "/")
			if !namespaced {
				continue
			}

			if dst, ok := mapping[ns]; ok {
				byTarget[dst] = append(byTarget[dst], name)
			}
		}

		if len(byTarget) == 0 {
			continue
		}

		rm, err := r.Mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		if err != nil {
			// The kind is not served by this cluster: it cannot be restored.
			denied[strings.ToLower(gvk.Kind)+"."+gvk.Group] = struct{}{}

			continue
		}

		gr := rm.Resource.GroupResource()
		if !selected(gr, gvk.Kind, tr.Spec.IncludedResources, excluded) {
			continue
		}

		resources[gr.String()] = struct{}{}

		for _, dst := range slices.Sorted(maps.Keys(byTarget)) {
			names := byTarget[dst]
			report.Items += len(names)

			if !existing[dst] {
				continue
			}

			// Conflicts are read with the rights of the requester: the dry run never reveals
			// objects the requester cannot see. A resource it cannot list is not restored.
			current, err := md.Resource(rm.Resource).Namespace(dst).List(ctx, metav1.ListOptions{})
			if err != nil {
				if apierrors.IsForbidden(err) {
					denied[gr.String()] = struct{}{}

					continue
				}

				return nil, err
			}

			present := make(map[string]struct{}, len(current.Items))
			for i := range current.Items {
				present[current.Items[i].Name] = struct{}{}
			}

			for _, name := range names {
				if _, ok := present[name]; !ok || classify.AlwaysPresent(gvk.Group, gvk.Kind, name) {
					continue
				}

				report.ConflictCount++

				if len(report.Conflicts) < maxReportedConflicts {
					report.Conflicts = append(report.Conflicts, v1alpha1.ObjectReference{
						APIVersion: gvk.GroupVersion().String(),
						Kind:       gvk.Kind,
						Namespace:  dst,
						Name:       name,
					})
				}
			}
		}
	}

	report.DeniedResources = slices.Sorted(maps.Keys(denied))
	report.Resources = slices.Sorted(maps.Keys(resources))
	report.CompletionTimestamp = metav1.Now()

	return report, nil
}

// createNamespaces creates the missing target namespaces with the label and the owner reference
// of the Tenant, so that Capsule adopts them as soon as they exist. Velero cannot do it: it creates
// namespaces without calling plugins, and from the metadata of the backup, which names the source
// Tenant.
//
// The namespaces are created by impersonating the requester, so the addon needs no Capsule
// privilege: Capsule applies every rule of a namespace created by a Tenant owner (ownership,
// cordoning, quota, name prefix, protected names, metadata). Ownership and cordoning are also
// checked here, independently of how Capsule is configured. With dryRun nothing is persisted,
// and the quota is checked for all the namespaces at once.
func (r *TenantRestoreReconciler) createNamespaces(
	ctx context.Context,
	tr *v1alpha1.TenantRestore,
	target *TenantContext,
	requester v1alpha1.Requester,
	namespaces []string,
	dryRun bool,
) error {
	if len(namespaces) == 0 {
		return nil
	}

	tnt := target.Tenant

	switch {
	case !tenancy.IsOwner(tnt, requester.Username, requester.Groups):
		return reject("NamespaceCreationDenied", "%s is not an owner of Tenant %q: only owners can create namespaces", requester.Username, tnt.Name)
	case tnt.Spec.Cordoned:
		return reject("NamespaceCreationDenied", "Tenant %q is cordoned: no namespace can be created", tnt.Name)
	}

	c, err := r.Impersonator.Client(requester)
	if err != nil {
		return err
	}

	var opts []client.CreateOption

	if dryRun {
		opts = append(opts, client.DryRunAll)

		if no := tnt.Spec.NamespaceOptions; no != nil && no.Quota != nil && len(tnt.Status.Namespaces)+len(namespaces) > int(*no.Quota) {
			return reject("NamespaceQuotaExceeded", "Tenant %q holds %d of its %d namespaces: the %d to create do not fit",
				tnt.Name, len(tnt.Status.Namespaces), *no.Quota, len(namespaces))
		}
	}

	for _, name := range namespaces {
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: map[string]string{capsulemeta.TenantLabel: tnt.Name},
		}}

		if err = controllerutil.SetOwnerReference(tnt, ns, r.Client.Scheme()); err != nil {
			return err
		}

		err = c.Create(ctx, ns, opts...)

		switch {
		case err == nil:
			if !dryRun {
				r.Recorder.Eventf(tr, nil, corev1.EventTypeNormal, "NamespaceCreated", "Restore", "namespace %s created for Tenant %s on behalf of %s", name, tnt.Name, requester.Username)
			}
		case apierrors.IsAlreadyExists(err):
			// Whoever created it, the namespace must belong to the Tenant: see targetsReady.
		case apierrors.IsForbidden(err) || apierrors.IsInvalid(err) || apierrors.IsBadRequest(err):
			return reject("NamespaceCreationDenied", "namespace %q cannot be created in Tenant %q by %s: %v", name, tnt.Name, requester.Username, err)
		default:
			return err
		}
	}

	return nil
}

// execute creates the missing namespaces, checks the requester rights on every restored resource,
// then starts the Velero restore.
func (r *TenantRestoreReconciler) execute(ctx context.Context, tr *v1alpha1.TenantRestore, target *TenantContext, src *restoreSource, requester v1alpha1.Requester) (ctrl.Result, error) {
	if tr.Status.DryRun == nil {
		tr.Status.Phase = v1alpha1.RestorePhaseDryRunInProgress

		return ctrl.Result{RequeueAfter: requeueShort}, nil
	}

	targets := slices.Sorted(maps.Values(tr.Status.NamespaceMapping))

	missing := make([]string, 0, len(tr.Status.DryRun.NamespacesToCreate))

	for _, name := range tr.Status.DryRun.NamespacesToCreate {
		err := r.Client.Get(ctx, client.ObjectKey{Name: name}, tenancy.NamespaceMetadata())

		switch {
		case apierrors.IsNotFound(err):
			missing = append(missing, name)
		case err != nil:
			return ctrl.Result{}, err
		}
	}

	if err := r.createNamespaces(ctx, tr, target, requester, missing, false); err != nil {
		return ctrl.Result{}, err
	}

	// Wait for Capsule to adopt the namespaces and grant the owners their rights.
	ready, err := r.targetsReady(ctx, target, requester, targets)
	if err != nil {
		return ctrl.Result{}, err
	}

	if !ready {
		if time.Since(tr.Status.DryRun.CompletionTimestamp.Time) > namespaceReadyTimeout {
			return ctrl.Result{}, reject("NamespacesNotReady", "the target namespaces are not ready for %s", requester.Username)
		}

		return ctrl.Result{RequeueAfter: requeueShort}, nil
	}

	denied, err := r.deniedResources(ctx, tr, requester, targets)
	if err != nil {
		return ctrl.Result{}, err
	}

	tr.Status.DryRun.DeniedResources = denied

	if _, err = r.sourceStorage(ctx, src); err != nil {
		return ctrl.Result{}, err
	}

	vr, err := translate.Restore(&translate.RestoreInput{
		Tenant:         target.Name(),
		InstanceNS:     src.tenant.InstanceNamespace(),
		VeleroBackup:   src.velero.Name,
		Spec:           &tr.Spec,
		Mapping:        tr.Status.NamespaceMapping,
		Excluded:       slices.Concat(denied, src.policyExcluded),
		ExcludeSecrets: src.excludeSecrets,
		Origin:         tr,
		Timeout:        target.Class.Spec.Volumes.ItemOperationTimeout,
		Requester:      requester,
		Hooks:          policy.Hooks(target.Class, target.Policy),
	}, r.veleroName(tr))
	if err != nil {
		return ctrl.Result{}, err
	}

	if err = r.Client.Create(ctx, vr); err != nil && !apierrors.IsAlreadyExists(err) {
		return ctrl.Result{}, err
	}

	now := metav1.Now()
	tr.Status.VeleroRestore = vr.Name
	tr.Status.StartTimestamp = &now
	setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionFalse, "InProgress", "handed over to Velero")
	r.Recorder.Eventf(tr, nil, corev1.EventTypeNormal, "Started", "Restore", "restore started on VeleroInstance %s", src.tenant.Instance.Name)

	if src.transfer != nil {
		if err = r.recordAcceptance(ctx, src.transfer, tr); err != nil {
			return ctrl.Result{}, err
		}
	}

	return ctrl.Result{RequeueAfter: requeueShort}, nil
}

// targetsReady reports whether every target namespace is adopted by the Tenant and grants
// the requester the right to restore into it.
func (r *TenantRestoreReconciler) targetsReady(ctx context.Context, target *TenantContext, requester v1alpha1.Requester, targets []string) (bool, error) {
	for _, name := range targets {
		owner, err := tenancy.TenantOf(ctx, r.Client, name)
		if err != nil {
			if apierrors.IsNotFound(err) || errors.Is(err, tenancy.ErrNotInTenant) {
				return false, nil
			}

			return false, err
		}

		if owner.Name != target.Name() {
			return false, reject("OutOfScope", "namespace %q is not part of Tenant %q", name, target.Name())
		}
	}

	denied, err := authz.Denied(ctx, r.Authorizer, requester, authz.OnNamespaces("create", authz.Group, "tenantrestores", "", targets))
	if err != nil {
		return false, err
	}

	return len(denied) == 0, nil
}

// deniedResources returns the resources of the backup the requester cannot create, or overwrite
// when asked to, in some target namespace: a restore never grants more than the requester holds.
func (r *TenantRestoreReconciler) deniedResources(ctx context.Context, tr *v1alpha1.TenantRestore, requester v1alpha1.Requester, targets []string) ([]string, error) {
	denied := map[string]struct{}{}
	for _, d := range tr.Status.DryRun.DeniedResources {
		denied[d] = struct{}{}
	}

	verbs := []string{"create"}
	if tr.Spec.ExistingResourcePolicy == v1alpha1.ExistingResourcePolicyUpdate {
		verbs = append(verbs, "update")

		overwrite, err := authz.Denied(ctx, r.Authorizer, requester, authz.OnNamespaces(authz.VerbOverwrite, authz.Group, "tenantrestores", "", targets))
		if err != nil {
			return nil, err
		}

		if len(overwrite) > 0 {
			return nil, reject("OverwriteDenied", "%s cannot overwrite objects in namespace %q", requester.Username, overwrite[0].Namespace)
		}
	}

	var attrs []authorizationv1.ResourceAttributes

	for _, gr := range r.restoredResources(tr) {
		if _, ok := denied[gr.String()]; ok {
			continue
		}

		for _, verb := range verbs {
			attrs = append(attrs, authz.OnNamespaces(verb, gr.Group, gr.Resource, "", targets)...)
		}
	}

	refused, err := authz.Denied(ctx, r.Authorizer, requester, attrs)
	if err != nil {
		return nil, err
	}

	for _, a := range refused {
		denied[schema.GroupResource{Group: a.Group, Resource: a.Resource}.String()] = struct{}{}
	}

	return slices.Sorted(maps.Keys(denied)), nil
}

// restoredResources returns the resources of the backup selected by the dry run.
func (r *TenantRestoreReconciler) restoredResources(tr *v1alpha1.TenantRestore) []schema.GroupResource {
	out := make([]schema.GroupResource, 0, len(tr.Status.DryRun.Resources))
	for _, gr := range tr.Status.DryRun.Resources {
		out = append(out, schema.ParseGroupResource(gr))
	}

	return out
}

func (r *TenantRestoreReconciler) recordAcceptance(ctx context.Context, transfer *v1alpha1.TenantBackupTransfer, tr *v1alpha1.TenantRestore) error {
	for _, a := range transfer.Status.Acceptances {
		if a.Namespace == tr.Namespace && a.Name == tr.Name {
			return nil
		}
	}

	patch := client.MergeFrom(transfer.DeepCopy())
	transfer.Status.Acceptances = append(transfer.Status.Acceptances, v1alpha1.TransferAcceptance{Namespace: tr.Namespace, Name: tr.Name, Time: metav1.Now()})

	return r.Client.Status().Patch(ctx, transfer, patch)
}

// sync reports the progress of the Velero restore.
func (r *TenantRestoreReconciler) sync(ctx context.Context, tr *v1alpha1.TenantRestore, src *restoreSource) (ctrl.Result, error) {
	vr := &velerov1.Restore{}
	if err := r.Client.Get(ctx, client.ObjectKey{Namespace: src.tenant.InstanceNamespace(), Name: tr.Status.VeleroRestore}, vr); err != nil {
		if apierrors.IsNotFound(err) {
			if tr.Status.StartTimestamp != nil && time.Since(tr.Status.StartTimestamp.Time) < veleroGracePeriod {
				return ctrl.Result{RequeueAfter: requeueShort}, nil
			}

			return ctrl.Result{}, reject("VeleroRestoreNotFound", "the Velero restore does not exist")
		}

		return ctrl.Result{}, err
	}

	tr.Status.Warnings = vr.Status.Warnings
	tr.Status.Errors = vr.Status.Errors
	tr.Status.FailureReason = vr.Status.FailureReason

	if len(vr.Status.ValidationErrors) > 0 {
		tr.Status.FailureReason = strings.Join(vr.Status.ValidationErrors, "; ")
	}

	switch vr.Status.Phase {
	case velerov1.RestorePhaseCompleted:
		tr.Status.Phase = v1alpha1.RestorePhaseCompleted
		setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionTrue, "Completed", "restore completed")
	case velerov1.RestorePhasePartiallyFailed:
		tr.Status.Phase = v1alpha1.RestorePhasePartiallyFailed
		setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionTrue, "PartiallyFailed", fmt.Sprintf("restore completed with %d errors", vr.Status.Errors))
	case velerov1.RestorePhaseFailed, velerov1.RestorePhaseFailedValidation:
		tr.Status.Phase = v1alpha1.RestorePhaseFailed
		setCondition(&tr.Status.Conditions, tr.Generation, metav1.ConditionFalse, "Failed", tr.Status.FailureReason)
	default:
		tr.Status.Phase = v1alpha1.RestorePhaseInProgress

		return ctrl.Result{}, nil
	}

	tr.Status.CompletionTimestamp = vr.Status.CompletionTimestamp
	r.Recorder.Eventf(tr, nil, corev1.EventTypeNormal, string(tr.Status.Phase), "Restore", "restore finished with %d warnings and %d errors", vr.Status.Warnings, vr.Status.Errors)

	return ctrl.Result{}, nil
}

// finalize removes the Velero objects of the restore. The restored objects stay.
func (r *TenantRestoreReconciler) finalize(ctx context.Context, tr *v1alpha1.TenantRestore) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(tr, meta.Finalizer) {
		return ctrl.Result{}, nil
	}

	if tr.Status.Instance != "" && tr.Status.Tenant != "" {
		vi := &v1alpha1.VeleroInstance{}

		err := r.Client.Get(ctx, client.ObjectKey{Name: tr.Status.Instance}, vi)
		switch {
		case err == nil:
			for _, obj := range []client.Object{
				&velerov1.Restore{ObjectMeta: metav1.ObjectMeta{Namespace: vi.Spec.Namespace, Name: r.veleroName(tr)}},
				&velerov1.DownloadRequest{ObjectMeta: metav1.ObjectMeta{Namespace: vi.Spec.Namespace, Name: r.veleroName(tr) + "-list"}},
			} {
				if err = r.Client.Delete(ctx, obj); err != nil && !apierrors.IsNotFound(err) {
					return ctrl.Result{}, err
				}
			}
		case !apierrors.IsNotFound(err):
			return ctrl.Result{}, err
		}
	}

	controllerutil.RemoveFinalizer(tr, meta.Finalizer)

	return ctrl.Result{}, client.IgnoreNotFound(r.Client.Update(ctx, tr))
}
