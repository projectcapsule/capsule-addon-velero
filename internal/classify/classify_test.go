// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package classify_test

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/projectcapsule/capsule-addon-velero/internal/classify"
)

func obj(apiVersion, kind string, mutate func(*unstructured.Unstructured)) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": apiVersion,
		"kind":       kind,
		"metadata":   map[string]any{"name": "x", "namespace": "acme-prod"},
	}}

	if mutate != nil {
		mutate(u)
	}

	return u
}

func TestRegenerated(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		obj  *unstructured.Unstructured
		want classify.Reason
	}{
		"plain secret": {obj: obj("v1", "Secret", nil), want: classify.None},
		"configmap":    {obj: obj("v1", "ConfigMap", nil), want: classify.None},
		"sa token": {obj: obj("v1", "Secret", func(u *unstructured.Unstructured) {
			u.Object["type"] = "kubernetes.io/service-account-token"
		}), want: classify.ServiceAccountToken},
		"eso owner reference": {obj: obj("v1", "Secret", func(u *unstructured.Unstructured) {
			u.SetOwnerReferences(ownerRefs{{APIVersion: "external-secrets.io/v1", Kind: "ExternalSecret", Name: "db", UID: "1"}}.refs())
		}), want: classify.ExternalSecrets},
		"eso label": {obj: obj("v1", "Secret", func(u *unstructured.Unstructured) {
			u.SetLabels(map[string]string{"reconcile.external-secrets.io/created-by": "abc"})
		}), want: classify.ExternalSecrets},
		"cert-manager annotation": {obj: obj("v1", "Secret", func(u *unstructured.Unstructured) {
			u.SetAnnotations(map[string]string{"cert-manager.io/certificate-name": "web"})
		}), want: classify.CertManager},
		"eso label on a configmap is a source": {obj: obj("v1", "ConfigMap", func(u *unstructured.Unstructured) {
			u.SetLabels(map[string]string{"reconcile.external-secrets.io/created-by": "abc"})
		}), want: classify.None},
		"capsule rolebinding": {obj: obj("rbac.authorization.k8s.io/v1", "RoleBinding", func(u *unstructured.Unstructured) {
			u.SetLabels(map[string]string{"capsule.clastix.io/role-binding": "abc"})
		}), want: classify.Capsule},
		"configmap labelled by the Capsule webhook": {obj: obj("v1", "ConfigMap", func(u *unstructured.Unstructured) {
			u.SetLabels(map[string]string{"capsule.clastix.io/managed-by": "acme", "projectcapsule.dev/tenant": "acme"})
		}), want: classify.None},
		"capsule controller object": {obj: obj("v1", "ResourceQuota", func(u *unstructured.Unstructured) {
			u.SetLabels(map[string]string{"projectcapsule.dev/managed-by": "controller"})
		}), want: classify.Capsule},
		"capsule owned quota": {obj: obj("v1", "ResourceQuota", func(u *unstructured.Unstructured) {
			u.SetOwnerReferences(ownerRefs{{APIVersion: "capsule.clastix.io/v1beta2", Kind: "Tenant", Name: "acme", UID: "1"}}.refs())
		}), want: classify.Capsule},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := classify.Regenerated(tc.obj); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAlwaysPresent(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		group, kind, name string
		want              bool
	}{
		{"", "ConfigMap", "kube-root-ca.crt", true},
		{"", "ServiceAccount", "default", true},
		{"", "ConfigMap", "app", false},
		{"", "ServiceAccount", "builder", false},
		{"example.com", "ConfigMap", "kube-root-ca.crt", false},
	} {
		if got := classify.AlwaysPresent(tc.group, tc.kind, tc.name); got != tc.want {
			t.Fatalf("AlwaysPresent(%q, %q, %q) = %v, want %v", tc.group, tc.kind, tc.name, got, tc.want)
		}
	}
}
