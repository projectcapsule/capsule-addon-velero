// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	admissionv1 "k8s.io/api/admission/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/addrcheck"
	"github.com/projectcapsule/capsule-addon-velero/internal/authz"
	"github.com/projectcapsule/capsule-addon-velero/internal/cronutil"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
)

// TenantBackupValidator checks backups against the rights of the requester and the effective policy.
type TenantBackupValidator struct {
	Env
}

// Handle implements admission.Handler.
func (h *TenantBackupValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	if h.isController(req) || req.Operation != admissionv1.Create {
		return admission.Allowed("")
	}

	tb := &v1alpha1.TenantBackup{}
	if err := h.Decoder.Decode(req, tb); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	if resp := h.checkBackupSpec(ctx, req, &tb.Spec, "tenantbackups"); resp != nil {
		return *resp
	}

	return admission.Allowed("")
}

// checkBackupSpec validates a backup request, shared by backups and schedule templates.
func (e *Env) checkBackupSpec(ctx context.Context, req admission.Request, spec *v1alpha1.TenantBackupSpec, resource string) *admission.Response {
	r := requesterOf(req.UserInfo)

	tnt, resp := e.tenantOf(ctx, req.Namespace)
	if resp != nil {
		return resp
	}

	f, resp := e.frameOf(ctx, tnt.Name)
	if resp != nil {
		return resp
	}

	namespaces := spec.NamespacesOrDefault(req.Namespace)
	if resp = checkNamespaces(tnt, namespaces); resp != nil {
		return resp
	}

	// The API server authorised the creation in the request namespace; every other namespace
	// in scope requires the same right there: rights are fine-grained per namespace.
	if resp = e.requireAll(ctx, r, authz.OnNamespaces("create", authz.Group, resource, "", otherThan(namespaces, req.Namespace)), "back up"); resp != nil {
		return resp
	}

	effective, violations := policy.ResolveBackup(f.class, f.policy, spec, namespaces)
	if len(violations) > 0 {
		denied := admission.Denied(strings.Join(violations, "; "))

		return &denied
	}

	// Including more Secrets than the owners decided requires a dedicated role.
	return e.requireAll(ctx, r, authz.OnNamespaces(authz.VerbWiden, authz.Group, "tenantbackups", authz.SubresourceSecrets, effective.Widened), "widen the secrets mode")
}

// TenantScheduleValidator checks schedules: their template like a backup, their frequency and their number.
type TenantScheduleValidator struct {
	Env
}

// Handle implements admission.Handler.
func (h *TenantScheduleValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	if h.isController(req) || !isOperation(req, admissionv1.Create, admissionv1.Update) {
		return admission.Allowed("")
	}

	ts := &v1alpha1.TenantSchedule{}
	if err := h.Decoder.Decode(req, ts); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	if resp := h.checkBackupSpec(ctx, req, &ts.Spec.Template, "tenantschedules"); resp != nil {
		return *resp
	}

	tnt, resp := h.tenantOf(ctx, req.Namespace)
	if resp != nil {
		return *resp
	}

	f, resp := h.frameOf(ctx, tnt.Name)
	if resp != nil {
		return *resp
	}

	interval, err := cronutil.MinInterval(ts.Spec.Schedule, time.Now())
	if err != nil {
		return admission.Denied(err.Error())
	}

	if minimum := f.class.Spec.Scheduling.MinInterval.Duration; interval < minimum {
		return admission.Denied(fmt.Sprintf("the schedule runs every %s, the class %q allows at most every %s", interval, f.class.Name, minimum))
	}

	if req.Operation == admissionv1.Create {
		count, err := h.countSchedules(ctx, tnt)
		if err != nil {
			return admission.Errored(http.StatusInternalServerError, err)
		}

		if limit := f.class.Spec.Scheduling.MaxSchedulesPerTenant; int32(count) >= limit { //nolint:gosec
			return admission.Denied(fmt.Sprintf("Tenant %q already has %d schedules, the class %q allows %d", tnt.Name, count, f.class.Name, limit))
		}
	}

	return admission.Allowed("")
}

func (e *Env) countSchedules(ctx context.Context, tnt *capsulev1beta2.Tenant) (int, error) {
	count := 0

	for _, ns := range tenancy.Namespaces(tnt) {
		list := &v1alpha1.TenantScheduleList{}
		if err := e.Client.List(ctx, list, client.InNamespace(ns)); err != nil {
			return 0, err
		}

		count += len(list.Items)
	}

	return count, nil
}

// TenantRestoreValidator checks restores: the source, the target namespaces and the rights of the requester.
type TenantRestoreValidator struct {
	Env
}

// Handle implements admission.Handler.
func (h *TenantRestoreValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	if req.Operation != admissionv1.Create {
		return admission.Allowed("")
	}

	tr := &v1alpha1.TenantRestore{}
	if err := h.Decoder.Decode(req, tr); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	r := requesterOf(req.UserInfo)

	tnt, resp := h.tenantOf(ctx, req.Namespace)
	if resp != nil {
		return *resp
	}

	if _, resp = h.frameOf(ctx, tnt.Name); resp != nil {
		return *resp
	}

	var backup *v1alpha1.TenantBackup

	switch src := tr.Spec.Source; {
	case src.Backup != nil:
		ns := src.Backup.Namespace
		if ns == "" {
			ns = req.Namespace
		}

		if resp = checkNamespaces(tnt, []string{ns}); resp != nil {
			return *resp
		}

		if ns != req.Namespace {
			if resp = h.requireAll(ctx, r, authz.OnNamespaces("get", authz.Group, "tenantbackups", "", []string{ns}), "read backups"); resp != nil {
				return *resp
			}
		}

		backup = &v1alpha1.TenantBackup{}
		if err := h.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: src.Backup.Name}, backup); err != nil {
			if apierrors.IsNotFound(err) {
				return admission.Denied(fmt.Sprintf("TenantBackup %s/%s does not exist", ns, src.Backup.Name))
			}

			return admission.Errored(http.StatusInternalServerError, err)
		}
	case src.Transfer != nil:
		if !tenancy.IsOwner(tnt, r.Username, r.Groups) {
			return admission.Denied(fmt.Sprintf("only an owner of Tenant %q can accept a transfer", tnt.Name))
		}

		if resp = h.requireAll(ctx, r, authz.OnNamespaces(authz.VerbAccept, authz.Group, "tenantbackuptransfers", "", []string{req.Namespace}), "accept transfers"); resp != nil {
			return *resp
		}

		transfer := &v1alpha1.TenantBackupTransfer{}
		if err := h.Client.Get(ctx, client.ObjectKey{Namespace: src.Transfer.Namespace, Name: src.Transfer.Name}, transfer); err != nil {
			if apierrors.IsNotFound(err) {
				return admission.Denied(fmt.Sprintf("TenantBackupTransfer %s/%s does not exist", src.Transfer.Namespace, src.Transfer.Name))
			}

			return admission.Errored(http.StatusInternalServerError, err)
		}

		if transfer.Spec.TargetTenant != tnt.Name || transfer.Status.Phase != v1alpha1.TransferPhaseOffered {
			return admission.Denied("the transfer is not offered to this Tenant")
		}

		if exp := transfer.Status.ExpiresAt; exp != nil && time.Now().After(exp.Time) {
			return admission.Denied("the transfer offer expired")
		}

		backup = &v1alpha1.TenantBackup{}
		if err := h.Client.Get(ctx, client.ObjectKey{Namespace: transfer.Namespace, Name: transfer.Spec.BackupName}, backup); err != nil {
			return admission.Denied("the transferred backup is not available")
		}
	default:
		return admission.Denied("the restore has no source")
	}

	if !backup.Status.Phase.IsRestorable() {
		return admission.Denied(fmt.Sprintf("the backup is %s and cannot be restored", backup.Status.Phase))
	}

	targets, missing, resp := h.restoreTargets(ctx, tnt, tr, backup)
	if resp != nil {
		return *resp
	}

	// Missing namespaces are created by the addon with the Tenant owner reference: as in Capsule,
	// only owners create namespaces.
	if len(missing) > 0 && !tenancy.IsOwner(tnt, r.Username, r.Groups) {
		return admission.Denied(fmt.Sprintf("only an owner of Tenant %q can restore into new namespaces: %s", tnt.Name, strings.Join(missing, ", ")))
	}

	if resp = h.requireAll(ctx, r, authz.OnNamespaces("create", authz.Group, "tenantrestores", "", targets), "restore"); resp != nil {
		return *resp
	}

	if tr.Spec.ExistingResourcePolicy == v1alpha1.ExistingResourcePolicyUpdate {
		if resp = h.requireAll(ctx, r, authz.OnNamespaces(authz.VerbOverwrite, authz.Group, "tenantrestores", "", targets), "overwrite objects"); resp != nil {
			return *resp
		}
	}

	return admission.Allowed("")
}

// restoreTargets returns the existing target namespaces of a restore, after checking that every
// one of them belongs to the Tenant, and the missing ones, which the addon creates for the Tenant.
func (h *TenantRestoreValidator) restoreTargets(
	ctx context.Context,
	tnt *capsulev1beta2.Tenant,
	tr *v1alpha1.TenantRestore,
	backup *v1alpha1.TenantBackup,
) (existing, missing []string, _ *admission.Response) {
	sources := tr.Spec.IncludedNamespaces
	if len(sources) == 0 {
		sources = backup.Status.Namespaces
	}

	for k := range tr.Spec.NamespaceMapping {
		if !slices.Contains(sources, k) {
			resp := admission.Denied(fmt.Sprintf("mapped namespace %q is not restored", k))

			return nil, nil, &resp
		}
	}

	for _, src := range sources {
		if len(backup.Status.Namespaces) > 0 && !slices.Contains(backup.Status.Namespaces, src) {
			resp := admission.Denied(fmt.Sprintf("namespace %q is not part of the backup", src))

			return nil, nil, &resp
		}

		dst := src
		if m, ok := tr.Spec.NamespaceMapping[src]; ok {
			dst = m
		}

		ns := tenancy.NamespaceMetadata()

		err := h.Client.Get(ctx, client.ObjectKey{Name: dst}, ns)
		switch {
		case apierrors.IsNotFound(err):
			missing = append(missing, dst)

			continue
		case err != nil:
			resp := admission.Errored(http.StatusInternalServerError, err)

			return nil, nil, &resp
		}

		if !tenancy.Contains(tnt, dst) {
			resp := admission.Denied(fmt.Sprintf("namespace %q is not part of Tenant %q", dst, tnt.Name))

			return nil, nil, &resp
		}

		existing = append(existing, dst)
	}

	return existing, missing, nil
}

// TransferValidator checks transfer offers: only owners of the source Tenant offer its backups.
type TransferValidator struct {
	Env
}

// Handle implements admission.Handler.
func (h *TransferValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	if req.Operation != admissionv1.Create {
		return admission.Allowed("")
	}

	t := &v1alpha1.TenantBackupTransfer{}
	if err := h.Decoder.Decode(req, t); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	r := requesterOf(req.UserInfo)

	tnt, resp := h.tenantOf(ctx, req.Namespace)
	if resp != nil {
		return *resp
	}

	if !tenancy.IsOwner(tnt, r.Username, r.Groups) {
		return admission.Denied(fmt.Sprintf("only an owner of Tenant %q can offer its backups", tnt.Name))
	}

	if t.Spec.TargetTenant == tnt.Name {
		return admission.Denied("a Tenant cannot transfer a backup to itself")
	}

	if err := h.Client.Get(ctx, client.ObjectKey{Name: t.Spec.TargetTenant}, &capsulev1beta2.Tenant{}); err != nil {
		if apierrors.IsNotFound(err) {
			return admission.Denied(fmt.Sprintf("Tenant %q does not exist", t.Spec.TargetTenant))
		}

		return admission.Errored(http.StatusInternalServerError, err)
	}

	if err := h.Client.Get(ctx, client.ObjectKey{Namespace: req.Namespace, Name: t.Spec.BackupName}, &v1alpha1.TenantBackup{}); err != nil {
		if apierrors.IsNotFound(err) {
			return admission.Denied(fmt.Sprintf("TenantBackup %q does not exist", t.Spec.BackupName))
		}

		return admission.Errored(http.StatusInternalServerError, err)
	}

	return admission.Allowed("")
}

// TenantPolicyValidator checks Tenant policies: only the owners of the Tenant, or a platform
// administrator, manage it, and it must fit the frame of its class.
type TenantPolicyValidator struct {
	Env

	// Checker validates endpoints of storage provided by Tenants; tests replace its resolver.
	NewChecker func(allowed, denied []string) (*addrcheck.Checker, error)
}

// Handle implements admission.Handler.
func (h *TenantPolicyValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	if h.isController(req) {
		return admission.Allowed("")
	}

	r := requesterOf(req.UserInfo)

	admin, err := authz.IsPlatformAdmin(ctx, h.Authorizer, r)
	if err != nil {
		return admission.Errored(http.StatusInternalServerError, err)
	}

	tnt := &capsulev1beta2.Tenant{}
	if err = h.Client.Get(ctx, client.ObjectKey{Name: req.Name}, tnt); err != nil {
		if !apierrors.IsNotFound(err) {
			return admission.Errored(http.StatusInternalServerError, err)
		}

		if req.Operation == admissionv1.Delete && admin {
			return admission.Allowed("")
		}

		return admission.Denied(fmt.Sprintf("Tenant %q does not exist: a TenantBackupPolicy is named after its Tenant", req.Name))
	}

	if !admin && !tenancy.IsOwner(tnt, r.Username, r.Groups) {
		return admission.Denied(fmt.Sprintf("only an owner of Tenant %q can manage its backup policy", tnt.Name))
	}

	if req.Operation == admissionv1.Delete {
		return admission.Allowed("")
	}

	p := &v1alpha1.TenantBackupPolicy{}
	if err = h.Decoder.Decode(req, p); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	f := &frame{policy: p}

	class := &v1alpha1.TenantBackupClass{}
	if err = h.Client.Get(ctx, client.ObjectKey{Name: p.Spec.ClassName}, class); err != nil {
		if apierrors.IsNotFound(err) {
			return admission.Denied(fmt.Sprintf("TenantBackupClass %q does not exist", p.Spec.ClassName))
		}

		return admission.Errored(http.StatusInternalServerError, err)
	}

	f.class = policy.ClassWithDefaults(class)

	if violations := policy.ValidatePolicy(f.class, p); len(violations) > 0 {
		return admission.Denied(strings.Join(violations, "; "))
	}

	if policy.StorageMode(f.class, p) == v1alpha1.StorageModeBringYourOwn {
		if resp := h.checkBringYourOwn(ctx, r, tnt, f); resp != nil {
			return *resp
		}
	}

	return admission.Allowed("")
}

func (h *TenantPolicyValidator) checkBringYourOwn(ctx context.Context, r v1alpha1.Requester, tnt *capsulev1beta2.Tenant, f *frame) *admission.Response {
	byo := f.policy.Spec.Storage.BringYourOwn
	frame := f.class.Spec.Storage.BringYourOwn

	newChecker := h.NewChecker
	if newChecker == nil {
		newChecker = addrcheck.New
	}

	checker, err := newChecker(frame.AllowedCIDRs, frame.DeniedCIDRs)
	if err != nil {
		resp := admission.Errored(http.StatusInternalServerError, err)

		return &resp
	}

	if err = checker.CheckEndpoint(ctx, byo.Endpoint); err != nil {
		resp := admission.Denied(fmt.Sprintf("storage endpoint refused: %v", err))

		return &resp
	}

	ref := byo.CredentialsSecretRef
	if resp := checkNamespaces(tnt, []string{ref.Namespace}); resp != nil {
		return resp
	}

	// The requester must be able to read the Secret it hands over to the addon.
	return h.requireAll(ctx, r, []authorizationv1.ResourceAttributes{{
		Namespace: ref.Namespace,
		Verb:      "get",
		Resource:  "secrets",
		Name:      ref.Name,
	}}, "read the credentials Secret")
}
