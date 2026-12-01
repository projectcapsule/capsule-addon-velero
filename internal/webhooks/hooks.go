// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	admissionv1 "k8s.io/api/admission/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/tenancy"
)

// Velero reads hooks from Pod annotations of these domains, and runs them with its own rights.
const (
	backupHookDomain  = "hook.backup.velero.io/"
	restoreHookDomain = "hook.restore.velero.io/"
	// initRestoreHookPrefix injects an init container of any image in restored Pods.
	initRestoreHookPrefix = "init.hook.restore.velero.io/"
)

// HooksMatchCondition is the CEL expression sending to the webhook only objects declaring hooks,
// so that the Pods and workloads of the cluster do not pay for an admission call.
// Every field access is guarded: an evaluation error would fail the request.
const HooksMatchCondition = `[
  has(object.metadata.annotations) ? object.metadata.annotations : {},
  has(object.spec) && has(object.spec.template) && has(object.spec.template.metadata) && has(object.spec.template.metadata.annotations) ? object.spec.template.metadata.annotations : {},
  has(object.spec) && has(object.spec.jobTemplate) && has(object.spec.jobTemplate.spec) && has(object.spec.jobTemplate.spec.template) && has(object.spec.jobTemplate.spec.template.metadata) && has(object.spec.jobTemplate.spec.template.metadata.annotations) ? object.spec.jobTemplate.spec.template.metadata.annotations : {}
].exists(a, a.exists(k, k.contains('hook.backup.velero.io/') || k.contains('hook.restore.velero.io/')))`

const fieldSpec = "spec"

// HooksValidator guards the Velero hooks declared on Pods: Velero runs them with its own rights,
// so declaring one must require the right to exec into the Pod, within the frame of the class.
type HooksValidator struct {
	Env
}

// podAnnotations returns the annotations of the Pods an object declares.
func podAnnotations(u *unstructured.Unstructured) map[string]string {
	var path []string

	switch u.GetKind() {
	case "Pod":
		return u.GetAnnotations()
	case "CronJob":
		path = []string{fieldSpec, "jobTemplate", fieldSpec, "template", "metadata", "annotations"}
	default:
		path = []string{fieldSpec, "template", "metadata", "annotations"}
	}

	out, _, _ := unstructured.NestedStringMap(u.Object, path...)

	return out
}

func hookAnnotations(all map[string]string) map[string]string {
	out := map[string]string{}

	for k, v := range all {
		if strings.Contains(k, backupHookDomain) || strings.Contains(k, restoreHookDomain) {
			out[k] = v
		}
	}

	return out
}

// Handle implements admission.Handler.
func (h *HooksValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	if !isOperation(req, admissionv1.Create, admissionv1.Update) {
		return admission.Allowed("")
	}

	obj := &unstructured.Unstructured{}
	if err := json.Unmarshal(req.Object.Raw, &obj.Object); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	hooks := hookAnnotations(podAnnotations(obj))
	if len(hooks) == 0 {
		return admission.Allowed("")
	}

	if req.Operation == admissionv1.Update {
		old := &unstructured.Unstructured{}
		if err := json.Unmarshal(req.OldObject.Raw, &old.Object); err != nil {
			return admission.Errored(http.StatusBadRequest, err)
		}

		if maps.Equal(hooks, hookAnnotations(podAnnotations(old))) {
			return admission.Allowed("")
		}
	}

	tnt, err := tenancy.TenantOf(ctx, h.Client, req.Namespace)
	if err != nil {
		// Namespaces outside Tenants are the platform's business.
		if errors.Is(err, tenancy.ErrNotInTenant) || apierrors.IsNotFound(err) {
			return admission.Allowed("")
		}

		return admission.Errored(http.StatusInternalServerError, err)
	}

	f, resp := h.frameOf(ctx, tnt.Name)
	if resp != nil {
		return admission.Denied(fmt.Sprintf("Velero hooks require a TenantBackupPolicy enabling them: %s", resp.Result.Message))
	}

	if !policy.HooksEnabled(f.class, f.policy) {
		return admission.Denied(fmt.Sprintf("Velero hooks are not enabled for Tenant %q", tnt.Name))
	}

	for k, v := range hooks {
		if strings.HasPrefix(k, initRestoreHookPrefix) {
			return admission.Denied("init restore hooks are not allowed: they inject containers bypassing the Tenant rules")
		}

		if strings.HasSuffix(k, "timeout") {
			d, err := time.ParseDuration(v)
			if err != nil {
				return admission.Denied(fmt.Sprintf("invalid hook timeout %q: %v", v, err))
			}

			if limit := f.class.Spec.Hooks.MaxTimeout.Duration; d > limit {
				return admission.Denied(fmt.Sprintf("hook timeout %s exceeds the class maximum %s", d, limit))
			}
		}
	}

	// Pods created by a workload controller were checked through their template.
	if obj.GetKind() == "Pod" && metav1.GetControllerOf(obj) != nil && req.Operation == admissionv1.Create {
		return admission.Allowed("")
	}

	if resp := h.requireAll(ctx, requesterOf(req.UserInfo), []authorizationv1.ResourceAttributes{{
		Namespace:   req.Namespace,
		Verb:        "create",
		Resource:    "pods",
		Subresource: "exec",
	}}, "declare Velero hooks, which requires exec rights on Pods,"); resp != nil {
		return *resp
	}

	return admission.Allowed("")
}
