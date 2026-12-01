// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers_test

import (
	"context"
	"testing"
	"time"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/controllers"
)

// hooksWorld is world() with a class allowing hooks up to 10 minutes, enabled for acme when enable is set.
func hooksWorld(enable bool, extra ...client.Object) []client.Object {
	objs := world()

	for _, o := range objs {
		switch v := o.(type) {
		case *v1alpha1.TenantBackupClass:
			v.Spec.Hooks = v1alpha1.HookBounds{Allowed: true, MaxTimeout: metav1.Duration{Duration: 10 * time.Minute}}
		case *v1alpha1.TenantBackupPolicy:
			if v.Name == "acme" {
				v.Spec.EnableHooks = enable
			}
		}
	}

	return append(objs, extra...)
}

func pod(namespace, name string, labels, annotations map[string]string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Labels: labels, Annotations: annotations}}
}

var freeze = map[string]string{"pre.hook.backup.velero.io/command": `["/sbin/fsfreeze","--freeze","/data"]`}

func TestTenantBackupHooks(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		enable bool
		pod    *corev1.Pod
		mutate func(*v1alpha1.TenantBackup)
		phase  v1alpha1.BackupPhase
	}{
		"backup hook, hooks not enabled": {
			pod: pod("acme-prod", "db", nil, freeze), phase: v1alpha1.BackupPhaseFailed,
		},
		"backup hook, hooks enabled": {
			enable: true, pod: pod("acme-prod", "db", nil, freeze), phase: v1alpha1.BackupPhaseInProgress,
		},
		"timeout above the class maximum": {
			enable: true,
			pod:    pod("acme-prod", "db", nil, map[string]string{"pre.hook.backup.velero.io/command": "sync", "pre.hook.backup.velero.io/timeout": "1h"}),
			phase:  v1alpha1.BackupPhaseFailed,
		},
		"pod in another namespace of the scope": {
			pod:    pod("acme-dev", "db", nil, freeze),
			mutate: func(tb *v1alpha1.TenantBackup) { tb.Spec.IncludedNamespaces = []string{"acme-prod", "acme-dev"} },
			phase:  v1alpha1.BackupPhaseFailed,
		},
		"pod outside the scope": {
			pod: pod("acme-dev", "db", nil, freeze), phase: v1alpha1.BackupPhaseInProgress,
		},
		"pod not selected by the backup": {
			pod: pod("acme-prod", "db", map[string]string{"app": "db"}, freeze),
			mutate: func(tb *v1alpha1.TenantBackup) {
				tb.Spec.LabelSelector = &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}}
			},
			phase: v1alpha1.BackupPhaseInProgress,
		},
		"restore hooks are checked at restore": {
			pod:   pod("acme-prod", "db", nil, map[string]string{"post.hook.restore.velero.io/command": `["migrate"]`}),
			phase: v1alpha1.BackupPhaseInProgress,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var mutate []func(*v1alpha1.TenantBackup)
			if tc.mutate != nil {
				mutate = append(mutate, tc.mutate)
			}

			tb := backup("acme-prod", "nightly", mutate...)
			c := newClient(t, hooksWorld(tc.enable, tc.pod, tb)...)
			r := &controllers.TenantBackupReconciler{Env: env(c, nil, nil)}

			run(t, r, client.ObjectKeyFromObject(tb))

			got := get(t, c, client.ObjectKeyFromObject(tb), &v1alpha1.TenantBackup{})
			if got.Status.Phase != tc.phase {
				t.Fatalf("phase %s, want %s (%s)", got.Status.Phase, tc.phase, got.Status.FailureReason)
			}

			if tc.phase == v1alpha1.BackupPhaseFailed {
				if cond := apimeta.FindStatusCondition(got.Status.Conditions, v1alpha1.ConditionReady); cond == nil || cond.Reason != "HooksNotAllowed" {
					t.Fatalf("unexpected condition: %+v", cond)
				}

				if got.Status.VeleroBackup != "" {
					t.Fatal("no Velero backup must be created")
				}
			}
		})
	}
}

func TestTenantScheduleHooks(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ts := &v1alpha1.TenantSchedule{
		ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: "daily"},
		Spec:       v1alpha1.TenantScheduleSpec{Schedule: "0 2 * * *"},
	}
	requested(ts, "alice")

	c := newClient(t, hooksWorld(false, ts)...)
	r := &controllers.TenantScheduleReconciler{Env: env(c, nil, nil)}
	key := client.ObjectKeyFromObject(ts)

	status := func() (v1alpha1.SchedulePhase, bool) {
		t.Helper()

		got := get(t, c, key, &v1alpha1.TenantSchedule{})
		vs := get(t, c, client.ObjectKey{Namespace: "velero-a", Name: got.Status.VeleroSchedule}, &velerov1.Schedule{})

		return got.Status.Phase, vs.Spec.Paused
	}

	if res := run(t, r, key); res.RequeueAfter == 0 {
		t.Fatal("an enabled schedule must check its scope again")
	}

	if phase, paused := status(); phase != v1alpha1.SchedulePhaseEnabled || paused {
		t.Fatalf("unexpected state: %s, paused %t", phase, paused)
	}

	// A Pod of the scope declares a hook the Tenant may not use: Velero must not run it.
	db := pod("acme-prod", "db", nil, freeze)
	if err := c.Create(ctx, db); err != nil {
		t.Fatal(err)
	}

	if res := run(t, r, key); res.RequeueAfter == 0 {
		t.Fatal("a schedule paused for its hooks must check its scope again")
	}

	if phase, paused := status(); phase != v1alpha1.SchedulePhaseFailed || !paused {
		t.Fatalf("the schedule must be paused: %s, paused %t", phase, paused)
	}

	// The Pod is fixed: the schedule resumes.
	if err := c.Delete(ctx, db); err != nil {
		t.Fatal(err)
	}

	run(t, r, key)

	if phase, paused := status(); phase != v1alpha1.SchedulePhaseEnabled || paused {
		t.Fatalf("the schedule must resume: %s, paused %t", phase, paused)
	}
}
