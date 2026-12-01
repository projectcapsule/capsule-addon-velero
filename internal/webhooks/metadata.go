// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
)

// protectedPrefix is the prefix of the labels and annotations only the addon may set.
const protectedPrefix = "backup.capsule.clastix.io/"

// RequesterMutator records, on creation, the identity of the requester on every addon object.
// Whatever the request carries is overwritten: the identity comes from the API server only.
type RequesterMutator struct {
	Env
}

// Handle implements admission.Handler.
func (h *RequesterMutator) Handle(_ context.Context, req admission.Request) admission.Response {
	if req.Operation != admissionv1.Create {
		return admission.Allowed("")
	}

	obj := &unstructured.Unstructured{}
	if err := json.Unmarshal(req.Object.Raw, &obj.Object); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	if err := meta.SetRequester(obj, requesterOf(req.UserInfo)); err != nil {
		return admission.Errored(http.StatusInternalServerError, err)
	}

	raw, err := json.Marshal(obj.Object)
	if err != nil {
		return admission.Errored(http.StatusInternalServerError, err)
	}

	return admission.PatchResponseFromRaw(req.Object.Raw, raw)
}

// MetadataValidator protects the metadata the addon relies on: the requester identity is
// immutable, and only the addon controller sets the labels and annotations of its domain.
type MetadataValidator struct {
	Env
}

// Handle implements admission.Handler.
func (h *MetadataValidator) Handle(_ context.Context, req admission.Request) admission.Response {
	if h.isController(req) || !isOperation(req, admissionv1.Create, admissionv1.Update) {
		return admission.Allowed("")
	}

	obj := &unstructured.Unstructured{}
	if err := json.Unmarshal(req.Object.Raw, &obj.Object); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	if req.Operation == admissionv1.Create {
		r, err := meta.GetRequester(obj)
		if err != nil || r.Username != req.UserInfo.Username {
			return admission.Denied("the requester annotation is managed by the addon")
		}

		for k := range obj.GetLabels() {
			if strings.HasPrefix(k, protectedPrefix) {
				return admission.Denied(fmt.Sprintf("label %q is managed by the addon", k))
			}
		}

		for k := range obj.GetAnnotations() {
			if strings.HasPrefix(k, protectedPrefix) && k != meta.RequesterAnnotation {
				return admission.Denied(fmt.Sprintf("annotation %q is managed by the addon", k))
			}
		}

		return admission.Allowed("")
	}

	old := &unstructured.Unstructured{}
	if err := json.Unmarshal(req.OldObject.Raw, &old.Object); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}

	if msg := protectedChanged("label", old.GetLabels(), obj.GetLabels()); msg != "" {
		return admission.Denied(msg)
	}

	if msg := protectedChanged("annotation", old.GetAnnotations(), obj.GetAnnotations()); msg != "" {
		return admission.Denied(msg)
	}

	return admission.Allowed("")
}

func protectedChanged(what string, before, after map[string]string) string {
	for k, v := range before {
		if strings.HasPrefix(k, protectedPrefix) && after[k] != v {
			return fmt.Sprintf("%s %q is managed by the addon", what, k)
		}
	}

	for k := range after {
		if _, ok := before[k]; !ok && strings.HasPrefix(k, protectedPrefix) {
			return fmt.Sprintf("%s %q is managed by the addon", what, k)
		}
	}

	return ""
}
