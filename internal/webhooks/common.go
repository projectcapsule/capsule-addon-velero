// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package webhooks is the first barrier of the addon: fine-grained rights per namespace
// and the effective policy are checked before any request is accepted.
package webhooks

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	admissionv1 "k8s.io/api/admission/v1"
	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/authz"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
)

// Paths of the admission webhooks.
const (
	PathRequester      = "/mutate-requester"
	PathMetadata       = "/validate-metadata"
	PathTenantBackup   = "/validate-tenantbackup"
	PathTenantSchedule = "/validate-tenantschedule"
	PathTenantRestore  = "/validate-tenantrestore"
	PathTransfer       = "/validate-tenantbackuptransfer"
	PathTenantPolicy   = "/validate-tenantbackuppolicy"
	PathHooks          = "/validate-hooks"
)

// Env holds what every handler needs. Client must be the cached client of the manager:
// admission is latency sensitive and never lists the API server directly.
type Env struct {
	Client     client.Client
	Decoder    admission.Decoder
	Authorizer authz.Authorizer
	// ControllerUsername is the identity of the addon controller, allowed to create mirrored backups.
	ControllerUsername string
}

// requesterOf converts the admission user to a Requester.
func requesterOf(u authenticationv1.UserInfo) v1alpha1.Requester {
	return v1alpha1.Requester{Username: u.Username, UID: u.UID, Groups: u.Groups}
}

func (e *Env) isController(req admission.Request) bool {
	return e.ControllerUsername != "" && req.UserInfo.Username == e.ControllerUsername
}

// tenantOf returns the Tenant of a namespace, or a denial.
func (e *Env) tenantOf(ctx context.Context, namespace string) (*capsulev1beta2.Tenant, *admission.Response) {
	tnt, err := tenancy.TenantOf(ctx, e.Client, namespace)
	if err != nil {
		if errors.Is(err, tenancy.ErrNotInTenant) || apierrors.IsNotFound(err) {
			resp := admission.Denied(fmt.Sprintf("namespace %q is not part of a Tenant", namespace))

			return nil, &resp
		}

		resp := admission.Errored(http.StatusInternalServerError, err)

		return nil, &resp
	}

	return tnt, nil
}

// frame is the policy frame of a Tenant.
type frame struct {
	policy *v1alpha1.TenantBackupPolicy
	class  *v1alpha1.TenantBackupClass
}

// frameOf returns the backup policy and class of a Tenant, or a denial.
func (e *Env) frameOf(ctx context.Context, tenant string) (*frame, *admission.Response) {
	p := &v1alpha1.TenantBackupPolicy{}
	if err := e.Client.Get(ctx, client.ObjectKey{Name: tenant}, p); err != nil {
		if apierrors.IsNotFound(err) {
			resp := admission.Denied(fmt.Sprintf("Tenant %q has no TenantBackupPolicy: an owner must create one first", tenant))

			return nil, &resp
		}

		resp := admission.Errored(http.StatusInternalServerError, err)

		return nil, &resp
	}

	class := &v1alpha1.TenantBackupClass{}
	if err := e.Client.Get(ctx, client.ObjectKey{Name: p.Spec.ClassName}, class); err != nil {
		if apierrors.IsNotFound(err) {
			resp := admission.Denied(fmt.Sprintf("TenantBackupClass %q does not exist", p.Spec.ClassName))

			return nil, &resp
		}

		resp := admission.Errored(http.StatusInternalServerError, err)

		return nil, &resp
	}

	return &frame{policy: p, class: policy.ClassWithDefaults(class)}, nil
}

// requireAll denies the request unless the requester holds every right.
func (e *Env) requireAll(ctx context.Context, r v1alpha1.Requester, attrs []authorizationv1.ResourceAttributes, what string) *admission.Response {
	if len(attrs) == 0 {
		return nil
	}

	denied, err := authz.Denied(ctx, e.Authorizer, r, attrs)
	if err != nil {
		resp := admission.Errored(http.StatusInternalServerError, err)

		return &resp
	}

	if len(denied) == 0 {
		return nil
	}

	namespaces := make([]string, 0, len(denied))
	for _, d := range denied {
		namespaces = append(namespaces, d.Namespace)
	}

	resp := admission.Denied(fmt.Sprintf("%s is not allowed to %s in namespaces %s", r.Username, what, strings.Join(namespaces, ", ")))

	return &resp
}

// checkNamespaces verifies that every namespace belongs to the Tenant.
func checkNamespaces(tnt *capsulev1beta2.Tenant, namespaces []string) *admission.Response {
	for _, ns := range namespaces {
		if !tenancy.Contains(tnt, ns) {
			resp := admission.Denied(fmt.Sprintf("namespace %q is not part of Tenant %q", ns, tnt.Name))

			return &resp
		}
	}

	return nil
}

// otherThan returns the namespaces different from the given one.
func otherThan(namespaces []string, ns string) []string {
	out := make([]string, 0, len(namespaces))

	for _, n := range namespaces {
		if n != ns {
			out = append(out, n)
		}
	}

	return out
}

func isOperation(req admission.Request, ops ...admissionv1.Operation) bool {
	return slices.Contains(ops, req.Operation)
}
