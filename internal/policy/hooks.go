// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// Velero reads hooks from the annotations of Pods, and runs them with its own rights.
const (
	// BackupHookDomain is the domain of the hooks Velero runs while backing up a Pod.
	BackupHookDomain = "hook.backup.velero.io/"
	// RestoreHookDomain is the domain of the hooks Velero runs while restoring a Pod.
	RestoreHookDomain = "hook.restore.velero.io/"
	// initRestoreHookPrefix injects an init container of any image in restored Pods.
	initRestoreHookPrefix = "init.hook.restore.velero.io/"
)

// HookFrame is what a Tenant may declare as Velero hooks: the class allows them, the owners
// enable them, within the maximum timeout of the class.
type HookFrame struct {
	Enabled    bool            `json:"enabled"`
	MaxTimeout metav1.Duration `json:"maxTimeout"`
}

// Hooks returns the hook frame of a Tenant.
func Hooks(class *v1alpha1.TenantBackupClass, p *v1alpha1.TenantBackupPolicy) HookFrame {
	return HookFrame{Enabled: HooksEnabled(class, p), MaxTimeout: class.Spec.Hooks.MaxTimeout}
}

// Violations returns why the Velero hooks of a domain, declared by the annotations of a Pod,
// are outside the frame. Init restore hooks are never allowed: they inject containers bypassing
// the Tenant rules.
func (f HookFrame) Violations(annotations map[string]string, domain string) []string {
	var out []string

	for _, key := range slices.Sorted(maps.Keys(annotations)) {
		if !strings.Contains(key, domain) {
			continue
		}

		value := annotations[key]

		switch {
		case strings.HasPrefix(key, initRestoreHookPrefix):
			out = append(out, key+": init restore hooks are not allowed")
		case !f.Enabled:
			out = append(out, key+": Velero hooks are not enabled for the Tenant")
		case strings.HasSuffix(key, "timeout"):
			d, err := time.ParseDuration(value)
			if err != nil {
				out = append(out, fmt.Sprintf("%s: invalid timeout %q", key, value))
			} else if d > f.MaxTimeout.Duration {
				out = append(out, fmt.Sprintf("%s: timeout %s exceeds the class maximum %s", key, d, f.MaxTimeout.Duration))
			}
		}
	}

	return out
}
