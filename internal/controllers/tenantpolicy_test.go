// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers_test

import (
	"context"
	"testing"
	"time"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/controllers"
)

func TestTenantPolicyPlacement(t *testing.T) {
	t.Parallel()

	objs := world()
	// gamma is a new Tenant: shard "a" already hosts two Tenants, "b" none.
	objs = append(objs, tenant("gamma", "carol", "gamma-prod"), tenantNamespace("gamma-prod", "gamma"), placedPolicy("gamma", ""))

	c := newClient(t, objs...)
	r := &controllers.TenantPolicyReconciler{Env: env(c, nil, nil)}

	run(t, r, client.ObjectKey{Name: "gamma"})

	p := get(t, c, client.ObjectKey{Name: "gamma"}, &v1alpha1.TenantBackupPolicy{})
	if p.Status.Instance != "b" || p.Status.StorageLocation != "capsule-gamma" {
		t.Fatalf("expected placement on the empty shard b, got %+v", p.Status)
	}

	bsl := get(t, c, client.ObjectKey{Namespace: "velero-b", Name: "capsule-gamma"}, &velerov1.BackupStorageLocation{})
	if bsl.Spec.ObjectStorage.Bucket != "capsule-gamma" || bsl.Spec.Credential.Name != "capsule-gamma-storage" {
		t.Fatalf("unexpected storage location: %+v", bsl.Spec)
	}

	if len(bsl.OwnerReferences) != 1 || bsl.OwnerReferences[0].Name != "gamma" {
		t.Fatal("the storage location must be owned by the policy")
	}

	es := &unstructured.Unstructured{}
	es.SetAPIVersion("external-secrets.io/v1")
	es.SetKind("ExternalSecret")
	get(t, c, client.ObjectKey{Namespace: "velero-b", Name: "capsule-gamma-storage"}, es)

	data, _, _ := unstructured.NestedSlice(es.Object, "spec", "data")
	remote, _, _ := unstructured.NestedString(data[0].(map[string]any), "remoteRef", "key")
	if remote != "capsule-velero/gamma/storage" {
		t.Fatalf("credentials must be limited to the Tenant: %s", remote)
	}

	// Placement is sticky: a second reconciliation keeps the instance.
	run(t, r, client.ObjectKey{Name: "gamma"})

	if p = get(t, c, client.ObjectKey{Name: "gamma"}, &v1alpha1.TenantBackupPolicy{}); p.Status.Instance != "b" {
		t.Fatal("placement must not change")
	}

	cond := apimeta.FindStatusCondition(p.Status.Conditions, v1alpha1.ConditionReady)
	if cond == nil || cond.Reason != "StorageValidating" {
		t.Fatalf("readiness must wait for Velero to validate the storage: %+v", cond)
	}
}

func TestTenantPolicyNotReady(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		mutate func([]client.Object) []client.Object
		reason string
	}{
		"no capacity left": {
			mutate: func(objs []client.Object) []client.Object {
				full := instance("a", 2)
				cordoned := instance("b", 25)
				cordoned.Spec.Cordoned = true

				return append(replace(objs, "a", full, "b", cordoned), placedPolicy("gamma", ""))
			},
			reason: "NoCapacity",
		},
		"class violation": {
			mutate: func(objs []client.Object) []client.Object {
				return append(objs, placedPolicy("gamma", "", func(p *v1alpha1.TenantBackupPolicy) {
					p.Spec.Retention = &metav1.Duration{Duration: 100000 * time.Hour}
				}))
			},
			reason: "InvalidPolicy",
		},
		"unknown class": {
			mutate: func(objs []client.Object) []client.Object {
				return append(objs, placedPolicy("gamma", "", func(p *v1alpha1.TenantBackupPolicy) { p.Spec.ClassName = "platinum" }))
			},
			reason: "ClassNotFound",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			objs := append(world(), tenant("gamma", "carol", "gamma-prod"), tenantNamespace("gamma-prod", "gamma"))
			c := newClient(t, tc.mutate(objs)...)
			r := &controllers.TenantPolicyReconciler{Env: env(c, nil, nil)}

			run(t, r, client.ObjectKey{Name: "gamma"})

			p := get(t, c, client.ObjectKey{Name: "gamma"}, &v1alpha1.TenantBackupPolicy{})

			cond := apimeta.FindStatusCondition(p.Status.Conditions, v1alpha1.ConditionReady)
			if cond == nil || cond.Reason != tc.reason || cond.Status != "False" {
				t.Fatalf("expected reason %s, got %+v", tc.reason, cond)
			}

			list := &velerov1.BackupStorageLocationList{}
			if err := c.List(context.Background(), list); err != nil || len(list.Items) != 0 {
				t.Fatalf("no storage must be provisioned: %v %d", err, len(list.Items))
			}
		})
	}
}

// replace swaps the VeleroInstances of the given names.
func replace(objs []client.Object, pairs ...any) []client.Object {
	out := make([]client.Object, 0, len(objs))

	for _, o := range objs {
		swapped := false

		for i := 0; i < len(pairs); i += 2 {
			if vi, ok := o.(*v1alpha1.VeleroInstance); ok && vi.Name == pairs[i].(string) {
				out = append(out, pairs[i+1].(client.Object))
				swapped = true
			}
		}

		if !swapped {
			out = append(out, o)
		}
	}

	return out
}
