// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin_test

import (
	"testing"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/plugin"
)

func TestBackupAction(t *testing.T) {
	t.Parallel()

	modes := map[string]v1alpha1.SecretsMode{
		"acme-prod": v1alpha1.SecretsModeInclude,
		"acme-dev":  v1alpha1.SecretsModeESOOnly,
		"acme-test": v1alpha1.SecretsModeExclude,
	}
	scope := []string{"acme-prod", "acme-dev", "acme-test", "acme-relabel", "acme-stale", "acme-orphaned"}

	warn := acmeBackup(scope, modes, v1alpha1.UnrebuildableSecretsWarn)
	deny := acmeBackup(scope, modes, v1alpha1.UnrebuildableSecretsDeny)
	noModes := acmeBackup(scope, nil, v1alpha1.UnrebuildableSecretsWarn)
	noModes.Annotations = map[string]string{"backup.capsule.clastix.io/scope": "acme-prod"}
	admin := &velerov1.Backup{ObjectMeta: metav1.ObjectMeta{Name: "admin", Namespace: "velero-a"}}

	lookup := cluster()
	lookup["acme-test"] = namespace("acme-test", "acme", "acme")

	cases := map[string]struct {
		backup  *velerov1.Backup
		item    *unstructured.Unstructured
		wantErr bool
		skipped bool
	}{
		"configmap in scope": {backup: warn, item: object("v1", "ConfigMap", "acme-prod", "cfg", nil)},
		"configmap out of scope": {
			backup: warn, item: object("v1", "ConfigMap", "beta-prod", "cfg", nil), wantErr: true,
		},
		"label says another tenant": {
			backup: warn, item: object("v1", "ConfigMap", "acme-relabel", "cfg", nil), wantErr: true,
		},
		"owner reference to another tenant": {
			backup: warn, item: object("v1", "ConfigMap", "acme-stale", "cfg", nil), wantErr: true,
		},
		"namespace without owner reference": {
			backup: warn, item: object("v1", "ConfigMap", "acme-orphaned", "cfg", nil), wantErr: true,
		},
		"unknown namespace": {
			backup: acmeBackup([]string{"acme-gone"}, nil, ""), item: object("v1", "ConfigMap", "acme-gone", "cfg", nil), wantErr: true,
		},
		"admin backups pass through": {backup: admin, item: object("v1", "ConfigMap", "beta-prod", "cfg", nil)},
		"namespace object in scope":  {backup: warn, item: object("v1", "Namespace", "", "acme-prod", nil)},
		"namespace object out of scope": {
			backup: warn, item: object("v1", "Namespace", "", "beta-prod", nil), skipped: true,
		},
		"persistent volume claimed in scope": {
			backup: warn, item: object("v1", "PersistentVolume", "", "pv-1", map[string]any{
				"spec": map[string]any{"claimRef": map[string]any{"namespace": "acme-prod", "name": "data"}},
			}),
		},
		"persistent volume claimed elsewhere": {
			backup: warn, item: object("v1", "PersistentVolume", "", "pv-2", map[string]any{
				"spec": map[string]any{"claimRef": map[string]any{"namespace": "beta-prod", "name": "data"}},
			}), skipped: true,
		},
		"persistent volume in scope but failing the independent check": {
			backup: warn, item: object("v1", "PersistentVolume", "", "pv-3", map[string]any{
				"spec": map[string]any{"claimRef": map[string]any{"namespace": "acme-stale", "name": "data"}},
			}), wantErr: true,
		},
		"volume snapshot content in scope": {
			backup: warn, item: object("snapshot.storage.k8s.io/v1", "VolumeSnapshotContent", "", "vsc", map[string]any{
				"spec": map[string]any{"volumeSnapshotRef": map[string]any{"namespace": "acme-dev"}},
			}),
		},
		"volume snapshot class": {backup: warn, item: object("snapshot.storage.k8s.io/v1", "VolumeSnapshotClass", "", "csi", nil)},
		"cluster role is skipped": {
			backup: warn, item: object("rbac.authorization.k8s.io/v1", "ClusterRole", "", "admin", nil), skipped: true,
		},
		"secret include":           {backup: warn, item: secret("acme-prod")},
		"secret exclude":           {backup: warn, item: secret("acme-test"), skipped: true},
		"secret esoOnly warn":      {backup: warn, item: secret("acme-dev"), skipped: true},
		"secret esoOnly deny":      {backup: deny, item: secret("acme-dev"), wantErr: true},
		"secret without any modes": {backup: noModes, item: secret("acme-prod"), skipped: true},
		"eso secret in esoOnly deny is skipped, not refused": {
			backup: deny, item: func() *unstructured.Unstructured {
				s := secret("acme-dev")
				s.SetLabels(map[string]string{"reconcile.external-secrets.io/created-by": "x"})

				return s
			}(), skipped: true,
		},
		"service account token in include mode": {
			backup: warn, item: object("v1", "Secret", "acme-prod", "tok", map[string]any{"type": "kubernetes.io/service-account-token"}), skipped: true,
		},
		"capsule managed rolebinding": {
			backup: warn, item: func() *unstructured.Unstructured {
				rb := object("rbac.authorization.k8s.io/v1", "RoleBinding", "acme-prod", "owner", nil)
				rb.SetLabels(map[string]string{"capsule.clastix.io/role-binding": "x"})

				return rb
			}(), skipped: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			action := plugin.NewBackupAction(discard(), lookup)

			out, _, _, _, err := action.Execute(tc.item, tc.backup)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got := skipped(out.UnstructuredContent()); got != tc.skipped {
				t.Fatalf("skipped = %t, want %t", got, tc.skipped)
			}

			if skipped(tc.item.Object) {
				t.Fatal("the input item must not be mutated")
			}
		})
	}
}

func TestBackupActionMetadata(t *testing.T) {
	t.Parallel()

	action := plugin.NewBackupAction(discard(), cluster())

	if action.Name() != plugin.BackupActionName {
		t.Fatalf("unexpected name %s", action.Name())
	}

	selector, err := action.AppliesTo()
	if err != nil || len(selector.IncludedResources) != 0 || len(selector.IncludedNamespaces) != 0 {
		t.Fatalf("the action must apply to every resource: %+v %v", selector, err)
	}

	progress, err := action.Progress("", nil)
	if err != nil || !progress.Completed {
		t.Fatal("no asynchronous operation is ever started")
	}
}
