// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers_test

import (
	"context"
	"testing"
	"time"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/controllers"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
)

func backup(ns, name string, mutate ...func(*v1alpha1.TenantBackup)) *v1alpha1.TenantBackup {
	tb := &v1alpha1.TenantBackup{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, CreationTimestamp: metav1.Now()}}
	requested(tb, "alice")

	for _, m := range mutate {
		m(tb)
	}

	return tb
}

func TestTenantBackupLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tb := backup("acme-prod", "nightly", func(tb *v1alpha1.TenantBackup) {
		tb.Spec.IncludedNamespaces = []string{"acme-prod", "acme-dev"}
		tb.Spec.TTL = &metav1.Duration{Duration: 48 * time.Hour}
	})

	c := newClient(t, append(world(), tb)...)
	r := &controllers.TenantBackupReconciler{Env: env(c, nil, nil)}
	key := client.ObjectKeyFromObject(tb)

	run(t, r, key)

	got := get(t, c, key, &v1alpha1.TenantBackup{})
	if got.Status.Phase != v1alpha1.BackupPhaseInProgress || got.Status.Tenant != "acme" || got.Status.Instance != "a" {
		t.Fatalf("unexpected status: %+v", got.Status)
	}

	vb := get(t, c, client.ObjectKey{Namespace: "velero-a", Name: got.Status.VeleroBackup}, &velerov1.Backup{})
	if vb.Annotations[meta.ScopeAnnotation] != "acme-dev,acme-prod" || vb.Labels[meta.TenantLabel] != "acme" {
		t.Fatalf("unexpected velero backup metadata: %v %v", vb.Labels, vb.Annotations)
	}

	if vb.Spec.StorageLocation != "capsule-acme" || vb.Spec.TTL.Duration != 48*time.Hour || ptr.Deref(vb.Spec.IncludeClusterResources, true) {
		t.Fatalf("unexpected velero backup spec: %+v", vb.Spec)
	}

	// Velero completes the backup.
	vb.Status = velerov1.BackupStatus{
		Phase:               velerov1.BackupPhaseCompleted,
		Expiration:          &metav1.Time{Time: time.Now().Add(48 * time.Hour)},
		Progress:            &velerov1.BackupProgress{TotalItems: 12, ItemsBackedUp: 12},
		CompletionTimestamp: &metav1.Time{Time: time.Now()},
	}
	if err := c.Update(ctx, vb); err != nil {
		t.Fatal(err)
	}

	run(t, r, key)

	got = get(t, c, key, &v1alpha1.TenantBackup{})
	if got.Status.Phase != v1alpha1.BackupPhaseCompleted || got.Status.ItemsBackedUp != 12 || got.Status.Expiration == nil {
		t.Fatalf("status not synced: %+v", got.Status)
	}

	// Deleting the TenantBackup deletes the data, then releases the object once Velero is done.
	if err := c.Delete(ctx, got); err != nil {
		t.Fatal(err)
	}

	run(t, r, key)

	requests := &velerov1.DeleteBackupRequestList{}
	if err := c.List(ctx, requests, client.InNamespace("velero-a")); err != nil || len(requests.Items) != 1 {
		t.Fatalf("expected one deletion request: %v %d", err, len(requests.Items))
	}

	if requests.Items[0].Spec.BackupName != vb.Name {
		t.Fatalf("deletion request targets %s", requests.Items[0].Spec.BackupName)
	}

	// A second pass does not flood Velero with requests.
	run(t, r, key)

	if err := c.List(ctx, requests, client.InNamespace("velero-a")); err != nil || len(requests.Items) != 1 {
		t.Fatalf("deletion requests must not pile up: %d", len(requests.Items))
	}

	get(t, c, key, &v1alpha1.TenantBackup{}) // still guarded by the finalizer

	if err := c.Delete(ctx, vb); err != nil {
		t.Fatal(err)
	}

	run(t, r, key)

	if err := c.Get(ctx, key, &v1alpha1.TenantBackup{}); !apierrors.IsNotFound(err) {
		t.Fatalf("the TenantBackup must be released once its data is gone: %v", err)
	}
}

func TestTenantBackupRejections(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		backup *v1alpha1.TenantBackup
		extra  []client.Object
		phase  v1alpha1.BackupPhase
		reason string
	}{
		"namespace of another tenant": {
			backup: backup("acme-prod", "steal", func(tb *v1alpha1.TenantBackup) { tb.Spec.IncludedNamespaces = []string{"acme-prod", "beta-prod"} }),
			phase:  v1alpha1.BackupPhaseFailed, reason: "OutOfScope",
		},
		"retention above the class maximum": {
			backup: backup("acme-prod", "forever", func(tb *v1alpha1.TenantBackup) { tb.Spec.TTL = &metav1.Duration{Duration: 100000 * time.Hour} }),
			phase:  v1alpha1.BackupPhaseFailed, reason: "PolicyViolation",
		},
		"tenant concurrency reached": {
			backup: backup("acme-prod", "second"),
			extra: []client.Object{&velerov1.Backup{
				ObjectMeta: metav1.ObjectMeta{Namespace: "velero-a", Name: "running", Labels: map[string]string{
					meta.TenantLabel: "acme", meta.ManagedByLabel: meta.ManagedByValue,
				}},
				Status: velerov1.BackupStatus{Phase: velerov1.BackupPhaseInProgress},
			}},
			phase: v1alpha1.BackupPhaseQueued, reason: "Queued",
		},
		"another tenant's operation does not count": {
			backup: backup("acme-prod", "third"),
			extra: []client.Object{&velerov1.Backup{
				ObjectMeta: metav1.ObjectMeta{Namespace: "velero-a", Name: "running", Labels: map[string]string{
					meta.TenantLabel: "beta", meta.ManagedByLabel: meta.ManagedByValue,
				}},
				Status: velerov1.BackupStatus{Phase: velerov1.BackupPhaseInProgress},
			}},
			phase: v1alpha1.BackupPhaseInProgress,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := newClient(t, append(append(world(), tc.backup), tc.extra...)...)
			r := &controllers.TenantBackupReconciler{Env: env(c, nil, nil)}
			key := client.ObjectKeyFromObject(tc.backup)

			run(t, r, key)

			got := get(t, c, key, &v1alpha1.TenantBackup{})
			if got.Status.Phase != tc.phase {
				t.Fatalf("phase %s, want %s (%s)", got.Status.Phase, tc.phase, got.Status.FailureReason)
			}

			if tc.reason != "" && (len(got.Status.Conditions) == 0 || got.Status.Conditions[0].Reason != tc.reason) {
				t.Fatalf("unexpected conditions: %+v", got.Status.Conditions)
			}

			if tc.phase != v1alpha1.BackupPhaseInProgress && got.Status.VeleroBackup != "" {
				t.Fatal("no Velero backup must be created")
			}
		})
	}
}

// leaving marks a namespace of the given objects as being deleted.
func leaving(objs []client.Object, name string) []client.Object {
	for _, o := range objs {
		if ns, ok := o.(*corev1.Namespace); ok && ns.Name == name {
			now := metav1.Now()
			ns.DeletionTimestamp = &now
			ns.Finalizers = []string{"kubernetes"}
		}
	}

	return objs
}

func TestTenantBackupDataKeptWithItsNamespace(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		namespace string
		objs      []client.Object
	}{
		"namespace being deleted, e.g. with its Tenant": {namespace: "acme-prod", objs: leaving(world(), "acme-prod")},
		"namespace already gone":                        {namespace: "acme-old", objs: world()},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			vb := &velerov1.Backup{
				ObjectMeta: metav1.ObjectMeta{Namespace: "velero-a", Name: "acme-nightly"},
				Status:     velerov1.BackupStatus{Phase: velerov1.BackupPhaseCompleted},
			}
			tb := backup(tc.namespace, "nightly", func(tb *v1alpha1.TenantBackup) {
				tb.Finalizers = []string{meta.Finalizer}
				tb.Status = v1alpha1.TenantBackupStatus{Phase: v1alpha1.BackupPhaseCompleted, VeleroBackup: vb.Name, Instance: "a", Tenant: "acme"}
			})

			c := newClient(t, append(tc.objs, vb, tb)...)
			r := &controllers.TenantBackupReconciler{Env: env(c, nil, nil)}
			key := client.ObjectKeyFromObject(tb)

			if err := c.Delete(ctx, tb); err != nil {
				t.Fatal(err)
			}

			run(t, r, key)

			if err := c.Get(ctx, key, &v1alpha1.TenantBackup{}); !apierrors.IsNotFound(err) {
				t.Fatalf("the TenantBackup must be released with its namespace: %v", err)
			}

			requests := &velerov1.DeleteBackupRequestList{}
			if err := c.List(ctx, requests); err != nil || len(requests.Items) != 0 {
				t.Fatalf("the backup data must be kept until it expires: %v, %d deletion requests", err, len(requests.Items))
			}

			get(t, c, client.ObjectKeyFromObject(vb), &velerov1.Backup{})
		})
	}
}

func scheduledBackup(name, tnt, originNS, location string) *velerov1.Backup {
	return &velerov1.Backup{
		ObjectMeta: metav1.ObjectMeta{Namespace: "velero-a", Name: name, Labels: map[string]string{
			meta.TenantLabel:          tnt,
			meta.OriginKindLabel:      meta.OriginKindSchedule,
			meta.OriginNamespaceLabel: originNS,
			meta.OriginNameLabel:      "daily",
		}},
		Spec:   velerov1.BackupSpec{StorageLocation: location, IncludedNamespaces: []string{originNS}, TTL: metav1.Duration{Duration: time.Hour}},
		Status: velerov1.BackupStatus{Phase: velerov1.BackupPhaseCompleted},
	}
}

func TestCatalog(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		backup  *velerov1.Backup
		leaving bool
		mirror  bool
	}{
		"scheduled backup is mirrored":                  {backup: scheduledBackup("acme-daily-x-20261103020000", "acme", "acme-prod", "capsule-acme"), mirror: true},
		"forged tenant label from another storage":      {backup: scheduledBackup("forged-20261103020000", "acme", "acme-prod", "capsule-beta")},
		"origin namespace of another tenant":            {backup: scheduledBackup("cross-20261103020000", "acme", "beta-prod", "capsule-acme")},
		"origin namespace not existing on this cluster": {backup: scheduledBackup("gone-20261103020000", "acme", "acme-old", "capsule-acme")},
		"origin namespace being deleted":                {backup: scheduledBackup("leaving-20261103020000", "acme", "acme-prod", "capsule-acme"), leaving: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			objs := world()
			if tc.leaving {
				objs = leaving(objs, "acme-prod")
			}

			c := newClient(t, append(objs, tc.backup)...)
			r := &controllers.CatalogReconciler{Env: env(c, nil, nil)}

			run(t, r, client.ObjectKeyFromObject(tc.backup))

			list := &v1alpha1.TenantBackupList{}
			if err := c.List(context.Background(), list); err != nil {
				t.Fatal(err)
			}

			if got := len(list.Items) == 1; got != tc.mirror {
				t.Fatalf("mirrored = %t, want %t (%d items)", got, tc.mirror, len(list.Items))
			}

			if !tc.mirror {
				return
			}

			m := &list.Items[0]
			if m.Namespace != "acme-prod" || m.Name != tc.backup.Name || m.Annotations[meta.VeleroBackupAnnotation] != tc.backup.Name {
				t.Fatalf("unexpected mirror: %+v", m.ObjectMeta)
			}

			// The backup controller binds the mirror without starting a new backup.
			br := &controllers.TenantBackupReconciler{Env: env(c, nil, nil)}
			run(t, br, client.ObjectKeyFromObject(m))

			bound := get(t, c, client.ObjectKeyFromObject(m), &v1alpha1.TenantBackup{})
			if bound.Status.Origin != v1alpha1.BackupOriginSchedule || bound.Status.Phase != v1alpha1.BackupPhaseCompleted {
				t.Fatalf("unexpected mirror status: %+v", bound.Status)
			}

			backups := &velerov1.BackupList{}
			if err := c.List(context.Background(), backups); err != nil || len(backups.Items) != 1 {
				t.Fatalf("binding a mirror must not create a backup: %d", len(backups.Items))
			}
		})
	}
}

func TestTenantSchedule(t *testing.T) {
	t.Parallel()

	schedule := func(name, cron string) *v1alpha1.TenantSchedule {
		ts := &v1alpha1.TenantSchedule{
			ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: name},
			Spec:       v1alpha1.TenantScheduleSpec{Schedule: cron},
		}
		requested(ts, "alice")

		return ts
	}

	t.Run("valid schedule", func(t *testing.T) {
		t.Parallel()

		ts := schedule("daily", "0 2 * * *")
		c := newClient(t, append(world(), ts)...)
		r := &controllers.TenantScheduleReconciler{Env: env(c, nil, nil)}

		run(t, r, client.ObjectKeyFromObject(ts))

		got := get(t, c, client.ObjectKeyFromObject(ts), &v1alpha1.TenantSchedule{})
		if got.Status.Phase != v1alpha1.SchedulePhaseEnabled {
			t.Fatalf("unexpected status: %+v", got.Status)
		}

		vs := get(t, c, client.ObjectKey{Namespace: "velero-a", Name: got.Status.VeleroSchedule}, &velerov1.Schedule{})
		if vs.Spec.Schedule != "0 2 * * *" || vs.Annotations[meta.ScopeAnnotation] != "acme-prod" || vs.Spec.Template.Metadata.Labels[meta.TenantLabel] != "acme" {
			t.Fatalf("unexpected velero schedule: %+v", vs)
		}

		if len(got.Status.VeleroSchedule)+len("-20261103020000") > 63 {
			t.Fatal("scheduled backups must keep names of at most 63 characters")
		}
	})

	t.Run("too frequent", func(t *testing.T) {
		t.Parallel()

		ts := schedule("busy", "*/5 * * * *")
		c := newClient(t, append(world(), ts)...)
		r := &controllers.TenantScheduleReconciler{Env: env(c, nil, nil)}

		run(t, r, client.ObjectKeyFromObject(ts))

		got := get(t, c, client.ObjectKeyFromObject(ts), &v1alpha1.TenantSchedule{})
		if got.Status.Phase != v1alpha1.SchedulePhaseFailed || got.Status.Conditions[0].Reason != "TooFrequent" {
			t.Fatalf("unexpected status: %+v", got.Status)
		}

		list := &velerov1.ScheduleList{}
		if err := c.List(context.Background(), list); err != nil || len(list.Items) != 0 {
			t.Fatal("no Velero schedule must be created")
		}
	})
}
