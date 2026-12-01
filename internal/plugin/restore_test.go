// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin_test

import (
	"testing"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	"github.com/vmware-tanzu/velero/pkg/plugin/velero"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/plugin"
)

func deployment(namespace string, images ...string) *unstructured.Unstructured {
	containers := make([]any, 0, len(images))
	for _, image := range images {
		containers = append(containers, map[string]any{"name": "c", "image": image})
	}

	return object("apps/v1", "Deployment", namespace, "web", map[string]any{
		"spec": map[string]any{"template": map[string]any{"spec": map[string]any{"containers": containers}}},
	})
}

func cronJob(namespace, image, initImage string) *unstructured.Unstructured {
	return object("batch/v1", "CronJob", namespace, "nightly", map[string]any{
		"spec": map[string]any{"jobTemplate": map[string]any{"spec": map[string]any{"template": map[string]any{"spec": map[string]any{
			"containers":     []any{map[string]any{"name": "c", "image": image}},
			"initContainers": []any{map[string]any{"name": "i", "image": initImage}},
		}}}}},
	})
}

func pvc(namespace, class string) *unstructured.Unstructured {
	return object("v1", "PersistentVolumeClaim", namespace, "data", map[string]any{
		"spec": map[string]any{"storageClassName": class},
	})
}

func images(u *unstructured.Unstructured, path ...string) []string {
	var out []string

	for _, key := range []string{"containers", "initContainers"} {
		containers, _, _ := unstructured.NestedSlice(u.Object, append(path, key)...)
		for _, c := range containers {
			container, _ := c.(map[string]any)
			image, _ := container["image"].(string)
			out = append(out, image)
		}
	}

	return out
}

func TestRestoreAction(t *testing.T) {
	t.Parallel()

	mappings := map[string]string{
		meta.StorageClassMappingAnnotation: `{"cinder-old":"cinder"}`,
		meta.RegistryMappingAnnotation:     `{"registry.old.example.com":"registry.example.com","docker.io":"mirror.example.com/hub"}`,
	}

	transfer := tenantRestore("beta", map[string]string{"acme-prod": "beta-prod"}, map[string]string{meta.ExcludeSecretsAnnotation: "true"})
	sameTenant := tenantRestore("acme", map[string]string{"acme-prod": "acme-dev", "acme-dev": "acme-dev"}, mappings)
	admin := &velerov1.Restore{ObjectMeta: metav1.ObjectMeta{Name: "admin", Namespace: "velero-a"}}

	eso := secret("acme-prod")
	eso.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: "external-secrets.io/v1", Kind: "ExternalSecret", Name: "db", UID: "1"}})
	esoStripped := eso.DeepCopy()
	esoStripped.SetOwnerReferences(nil)

	cases := map[string]struct {
		restore  *velerov1.Restore
		admitter plugin.Admitter
		item     *unstructured.Unstructured
		pristine *unstructured.Unstructured
		wantErr  bool
		skip     bool
		check    func(t *testing.T, out *unstructured.Unstructured)
	}{
		"mapped into another tenant namespace": {restore: transfer, item: object("v1", "ConfigMap", "acme-prod", "cfg", nil)},
		"unmapped source namespace is out of scope": {
			restore: transfer, item: object("v1", "ConfigMap", "acme-dev", "cfg", nil), wantErr: true,
		},
		"target namespace failing the independent check": {
			restore: tenantRestore("acme", map[string]string{"acme-prod": "acme-stale"}, nil),
			item:    object("v1", "ConfigMap", "acme-prod", "cfg", nil), wantErr: true,
		},
		"mapped into a namespace of another tenant": {
			restore: tenantRestore("acme", map[string]string{"acme-prod": "beta-prod"}, nil),
			item:    object("v1", "ConfigMap", "acme-prod", "cfg", nil), wantErr: true,
		},
		"admin restores pass through": {restore: admin, item: object("v1", "ConfigMap", "beta-prod", "cfg", nil)},
		"secrets excluded from transfers": {
			restore: transfer, item: secret("acme-prod"), skip: true,
		},
		"secrets restored in the same tenant": {restore: sameTenant, item: secret("acme-prod")},
		"regenerated secret classified from the pristine item": {
			restore: sameTenant, item: esoStripped, pristine: eso, skip: true,
		},
		"cluster role is skipped": {
			restore: sameTenant, item: object("rbac.authorization.k8s.io/v1", "ClusterRole", "", "admin", nil), skip: true,
		},
		"persistent volume claimed into scope": {
			restore: sameTenant, item: object("v1", "PersistentVolume", "", "pv", map[string]any{
				"spec": map[string]any{"claimRef": map[string]any{"namespace": "acme-prod"}, "storageClassName": "cinder-old"},
			}),
			check: func(t *testing.T, out *unstructured.Unstructured) {
				t.Helper()

				if sc, _, _ := unstructured.NestedString(out.Object, "spec", "storageClassName"); sc != "cinder" {
					t.Fatalf("storage class not mapped: %s", sc)
				}
			},
		},
		"persistent volume claimed out of scope": {
			restore: transfer, item: object("v1", "PersistentVolume", "", "pv", map[string]any{
				"spec": map[string]any{"claimRef": map[string]any{"namespace": "acme-dev"}},
			}), wantErr: true,
		},
		"pvc storage class mapping": {
			restore: sameTenant, item: pvc("acme-prod", "cinder-old"),
			check: func(t *testing.T, out *unstructured.Unstructured) {
				t.Helper()

				if sc, _, _ := unstructured.NestedString(out.Object, "spec", "storageClassName"); sc != "cinder" {
					t.Fatalf("storage class not mapped: %s", sc)
				}
			},
		},
		"pvc with an unmapped storage class": {
			restore: sameTenant, item: pvc("acme-prod", "ceph"),
			check: func(t *testing.T, out *unstructured.Unstructured) {
				t.Helper()

				if sc, _, _ := unstructured.NestedString(out.Object, "spec", "storageClassName"); sc != "ceph" {
					t.Fatalf("storage class must be kept: %s", sc)
				}
			},
		},
		"deployment registry mapping": {
			restore: sameTenant,
			item:    deployment("acme-prod", "registry.old.example.com/team/api:1.0", "nginx:1.27", "bitnami/redis:7", "quay.io/org/tool:2"),
			check: func(t *testing.T, out *unstructured.Unstructured) {
				t.Helper()

				got := images(out, "spec", "template", "spec")
				want := []string{
					"registry.example.com/team/api:1.0",
					"mirror.example.com/hub/library/nginx:1.27",
					"mirror.example.com/hub/bitnami/redis:7",
					"quay.io/org/tool:2",
				}

				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("image %d: got %s, want %s", i, got[i], want[i])
					}
				}
			},
		},
		"cronjob registry mapping": {
			restore: sameTenant,
			item:    cronJob("acme-dev", "registry.old.example.com/batch:1", "docker.io/library/busybox:1"),
			check: func(t *testing.T, out *unstructured.Unstructured) {
				t.Helper()

				got := images(out, "spec", "jobTemplate", "spec", "template", "spec")
				if got[0] != "registry.example.com/batch:1" || got[1] != "mirror.example.com/hub/library/busybox:1" {
					t.Fatalf("unexpected images: %v", got)
				}
			},
		},
		"denied by the admission of the requester": {
			restore:  sameTenant,
			admitter: fakeAdmitter{deny: map[string]bool{"Deployment": true}},
			item:     deployment("acme-prod", "nginx"), wantErr: true,
		},
		"already existing objects follow the restore policy": {
			restore:  sameTenant,
			admitter: fakeAdmitter{exist: map[string]bool{"web": true}},
			item:     deployment("acme-prod", "nginx"),
		},
		"missing requester": {
			restore: func() *velerov1.Restore {
				r := tenantRestore("acme", map[string]string{"acme-prod": "acme-prod"}, nil)
				delete(r.Annotations, meta.RequesterAnnotation)

				return r
			}(),
			item: deployment("acme-prod", "nginx"), wantErr: true,
		},
		"invalid mapping annotation": {
			restore: tenantRestore("acme", map[string]string{"acme-prod": "acme-prod"}, map[string]string{meta.RegistryMappingAnnotation: "{"}),
			item:    deployment("acme-prod", "nginx"), wantErr: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			admitter := tc.admitter
			if admitter == nil {
				admitter = fakeAdmitter{}
			}

			action := plugin.NewRestoreAction(discard(), cluster(), admitter)
			input := &velero.RestoreItemActionExecuteInput{Item: tc.item, ItemFromBackup: tc.item, Restore: tc.restore}

			if tc.pristine != nil {
				input.ItemFromBackup = tc.pristine
			}

			original := tc.item.DeepCopy()

			out, err := action.Execute(input)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if out.SkipRestore != tc.skip {
				t.Fatalf("SkipRestore = %t, want %t", out.SkipRestore, tc.skip)
			}

			if tc.check != nil {
				tc.check(t, &unstructured.Unstructured{Object: out.UpdatedItem.UnstructuredContent()})
			}

			if tc.restore != admin && !equalObjects(original, tc.item) {
				t.Fatal("the input item must not be mutated")
			}
		})
	}
}

func equalObjects(a, b *unstructured.Unstructured) bool {
	ra, _ := a.MarshalJSON()
	rb, _ := b.MarshalJSON()

	return string(ra) == string(rb)
}

func TestMapStatefulSetClaimTemplates(t *testing.T) {
	t.Parallel()

	sts := object("apps/v1", "StatefulSet", "acme-prod", "db", map[string]any{
		"spec": map[string]any{"volumeClaimTemplates": []any{
			map[string]any{"metadata": map[string]any{"name": "data"}, "spec": map[string]any{"storageClassName": "cinder-old"}},
			map[string]any{"metadata": map[string]any{"name": "wal"}, "spec": map[string]any{}},
		}},
	})

	if err := plugin.MapStorageClass(sts, map[string]string{"cinder-old": "cinder"}); err != nil {
		t.Fatal(err)
	}

	templates, _, _ := unstructured.NestedSlice(sts.Object, "spec", "volumeClaimTemplates")
	first, _ := templates[0].(map[string]any)
	if sc, _, _ := unstructured.NestedString(first, "spec", "storageClassName"); sc != "cinder" {
		t.Fatalf("claim template not mapped: %s", sc)
	}
}

func TestMapImage(t *testing.T) {
	t.Parallel()

	mapping := map[string]string{
		"registry.example.com":      "mirror.local:5000",
		"registry.example.com/team": "team-mirror.local",
	}

	cases := map[string]string{
		"registry.example.com/team/api:1":  "team-mirror.local/api:1",
		"registry.example.com/other/api:1": "mirror.local:5000/other/api:1",
		"registry.example.community/x:1":   "registry.example.community/x:1",
		"nginx":                            "nginx",
		"localhost/app:dev":                "localhost/app:dev",
	}

	for image, want := range cases {
		if got := plugin.MapImage(image, mapping); got != want {
			t.Errorf("MapImage(%s) = %s, want %s", image, got, want)
		}
	}
}

func TestRestoreActionHooks(t *testing.T) {
	t.Parallel()

	same := map[string]string{"acme-prod": "acme-prod"}
	notEnabled := tenantRestore("acme", same, nil)
	allowed := tenantRestore("acme", same, map[string]string{meta.HooksAnnotation: `{"enabled":true,"maxTimeout":"10m"}`})
	migrate := map[string]string{"post.hook.restore.velero.io/command": `["migrate"]`}

	cases := map[string]struct {
		restore     *velerov1.Restore
		annotations map[string]string
		wantErr     bool
	}{
		"restore hooks, hooks not enabled": {restore: notEnabled, annotations: migrate, wantErr: true},
		"restore hooks within the frame": {
			restore: allowed, annotations: map[string]string{"post.hook.restore.velero.io/command": `["migrate"]`, "post.hook.restore.velero.io/exec-timeout": "5m"},
		},
		"restore hook timeout above the frame": {
			restore: allowed, annotations: map[string]string{"post.hook.restore.velero.io/exec-timeout": "2h"}, wantErr: true,
		},
		"init restore hook": {
			restore: allowed, annotations: map[string]string{"init.hook.restore.velero.io/container-image": "busybox"}, wantErr: true,
		},
		"backup hooks only": {restore: notEnabled, annotations: map[string]string{"pre.hook.backup.velero.io/command": `["sync"]`}},
		"invalid hooks annotation": {
			restore: tenantRestore("acme", same, map[string]string{meta.HooksAnnotation: "{"}), annotations: migrate, wantErr: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			pod := object("v1", "Pod", "acme-prod", "db", nil)
			pod.SetAnnotations(tc.annotations)

			action := plugin.NewRestoreAction(discard(), cluster(), fakeAdmitter{})

			_, err := action.Execute(&velero.RestoreItemActionExecuteInput{Item: pod, ItemFromBackup: pod, Restore: tc.restore})
			if got := err != nil; got != tc.wantErr {
				t.Fatalf("error = %v, want error %t", err, tc.wantErr)
			}
		})
	}
}
