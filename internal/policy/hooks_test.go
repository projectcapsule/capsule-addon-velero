// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package policy_test

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
)

func TestHooks(t *testing.T) {
	t.Parallel()

	class := &v1alpha1.TenantBackupClass{Spec: v1alpha1.TenantBackupClassSpec{
		Hooks: v1alpha1.HookBounds{Allowed: true, MaxTimeout: metav1.Duration{Duration: 10 * time.Minute}},
	}}
	enabled := &v1alpha1.TenantBackupPolicy{Spec: v1alpha1.TenantBackupPolicySpec{EnableHooks: true}}

	if f := policy.Hooks(class, enabled); !f.Enabled || f.MaxTimeout.Duration != 10*time.Minute {
		t.Fatalf("unexpected frame: %+v", f)
	}

	if policy.Hooks(class, &v1alpha1.TenantBackupPolicy{}).Enabled {
		t.Fatal("hooks must be enabled by the owners")
	}

	closed := &v1alpha1.TenantBackupClass{}
	if policy.Hooks(closed, enabled).Enabled {
		t.Fatal("owners cannot enable hooks the class does not allow")
	}
}

func TestHookViolations(t *testing.T) {
	t.Parallel()

	open := policy.HookFrame{Enabled: true, MaxTimeout: metav1.Duration{Duration: 10 * time.Minute}}

	cases := map[string]struct {
		frame       policy.HookFrame
		annotations map[string]string
		domain      string
		violations  int
	}{
		"no hook": {
			annotations: map[string]string{"app": "db"}, domain: policy.BackupHookDomain,
		},
		"backup hook, hooks not enabled": {
			annotations: map[string]string{"pre.hook.backup.velero.io/command": `["fsfreeze"]`}, domain: policy.BackupHookDomain, violations: 1,
		},
		"backup hook within the frame": {
			frame:       open,
			annotations: map[string]string{"pre.hook.backup.velero.io/command": `["fsfreeze"]`, "pre.hook.backup.velero.io/timeout": "5m"},
			domain:      policy.BackupHookDomain,
		},
		"timeout above the class maximum": {
			frame: open, annotations: map[string]string{"post.hook.backup.velero.io/timeout": "1h"}, domain: policy.BackupHookDomain, violations: 1,
		},
		"invalid timeout": {
			frame: open, annotations: map[string]string{"post.hook.restore.velero.io/exec-timeout": "soon"}, domain: policy.RestoreHookDomain, violations: 1,
		},
		"init restore hook, even when hooks are enabled": {
			frame: open, annotations: map[string]string{"init.hook.restore.velero.io/container-image": "busybox"}, domain: policy.RestoreHookDomain, violations: 1,
		},
		"restore hooks are not backup hooks": {
			annotations: map[string]string{"post.hook.restore.velero.io/command": `["migrate"]`}, domain: policy.BackupHookDomain,
		},
		"backup hooks are not restore hooks": {
			annotations: map[string]string{"pre.hook.backup.velero.io/command": `["fsfreeze"]`}, domain: policy.RestoreHookDomain,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := tc.frame.Violations(tc.annotations, tc.domain); len(got) != tc.violations {
				t.Fatalf("got %d violations, want %d: %v", len(got), tc.violations, got)
			}
		})
	}
}
