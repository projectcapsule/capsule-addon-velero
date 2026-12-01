// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"context"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
)

// maxReportedHooks bounds the hook violations reported in a status.
const maxReportedHooks = 5

// +kubebuilder:rbac:groups="",resources=pods,verbs=list

// hookViolations describes the Velero backup hooks the Tenant may not use, declared by the Pods
// a backup would run them on; it is empty when there are none. Velero runs these hooks before any
// plugin sees the Pod, so they are checked before the backup starts.
//
// It is the second barrier of the hooks admission webhook: it catches Pods annotated before the
// webhook was installed, before the owners disabled hooks, or while the webhook was disabled.
// Pods are read from the API server, metadata only: they are not cached.
func hookViolations(ctx context.Context, c client.Reader, tc *TenantContext, namespaces []string, selector *metav1.LabelSelector) (string, error) {
	frame := policy.Hooks(tc.Class, tc.Policy)

	var opts []client.ListOption

	// An invalid selector fails the Velero backup anyway: every Pod is checked then.
	if s, err := metav1.LabelSelectorAsSelector(selector); err == nil && selector != nil {
		opts = append(opts, client.MatchingLabelsSelector{Selector: s})
	}

	var out []string

	for _, ns := range namespaces {
		pods := &metav1.PartialObjectMetadataList{}
		pods.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("PodList"))

		if err := c.List(ctx, pods, append(slices.Clone(opts), client.InNamespace(ns))...); err != nil {
			return "", err
		}

		for i := range pods.Items {
			for _, v := range frame.Violations(pods.Items[i].GetAnnotations(), policy.BackupHookDomain) {
				out = append(out, fmt.Sprintf("Pod %s/%s: %s", ns, pods.Items[i].GetName(), v))
			}
		}
	}

	if len(out) > maxReportedHooks {
		return fmt.Sprintf("%s; and %d more", strings.Join(out[:maxReportedHooks], "; "), len(out)-maxReportedHooks), nil
	}

	return strings.Join(out, "; "), nil
}
