// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package translate_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
	"github.com/projectcapsule/capsule-addon-velero/internal/translate"
)

func backupInput(method v1alpha1.VolumeMethod, modes map[string]v1alpha1.SecretsMode) *translate.BackupInput {
	class := policy.ClassWithDefaults(&v1alpha1.TenantBackupClass{ObjectMeta: metav1.ObjectMeta{Name: "gold"}})
	class.Spec.Volumes.ResourcePolicy = "fs-fallback"

	return &translate.BackupInput{
		Tenant:          "acme",
		InstanceNS:      "velero-a",
		StorageLocation: "capsule-acme",
		Class:           class,
		Spec:            &v1alpha1.TenantBackupSpec{ExcludedResources: []string{"configmaps"}},
		Effective: &policy.Backup{
			TTL:           24 * time.Hour,
			VolumeMethod:  method,
			SecretsModes:  modes,
			Unrebuildable: v1alpha1.UnrebuildableSecretsDeny,
		},
		Origin:     &v1alpha1.TenantBackup{ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "acme-prod"}},
		OriginKind: meta.OriginKindBackup,
	}
}

func TestBackup(t *testing.T) {
	t.Parallel()

	t.Run("csi data mover with per-namespace secrets", func(t *testing.T) {
		t.Parallel()

		in := backupInput(v1alpha1.VolumeMethodCSIDataMover, map[string]v1alpha1.SecretsMode{
			"acme-prod": v1alpha1.SecretsModeESOOnly,
			"acme-dev":  v1alpha1.SecretsModeInclude,
		})

		b, err := translate.Backup(in, "acme-nightly-x")
		if err != nil {
			t.Fatal(err)
		}

		if b.Namespace != "velero-a" || b.Spec.StorageLocation != "capsule-acme" || b.Spec.TTL.Duration != 24*time.Hour {
			t.Fatalf("unexpected placement: %+v", b.ObjectMeta)
		}

		if !slices.Equal(b.Spec.IncludedNamespaces, []string{"acme-dev", "acme-prod"}) {
			t.Fatalf("unexpected namespaces: %v", b.Spec.IncludedNamespaces)
		}

		if ptr.Deref(b.Spec.IncludeClusterResources, true) {
			t.Fatal("cluster resources must never be included")
		}

		if !ptr.Deref(b.Spec.SnapshotMoveData, false) || ptr.Deref(b.Spec.DefaultVolumesToFsBackup, true) {
			t.Fatal("csiDataMover must snapshot and move data")
		}

		if slices.Contains(b.Spec.ExcludedResources, "secrets") {
			t.Fatal("secrets must reach the plugin when a namespace includes them")
		}

		if !slices.Contains(b.Spec.ExcludedResources, "configmaps") || !slices.Contains(b.Spec.ExcludedResources, "tenantrestores.backup.capsule.clastix.io") {
			t.Fatalf("unexpected exclusions: %v", b.Spec.ExcludedResources)
		}

		if b.Spec.ResourcePolicy == nil || b.Spec.ResourcePolicy.Name != "fs-fallback" {
			t.Fatal("the class resource policy must be applied")
		}

		if b.Annotations[meta.ScopeAnnotation] != "acme-dev,acme-prod" || b.Labels[meta.TenantLabel] != "acme" {
			t.Fatalf("unexpected metadata: %v %v", b.Labels, b.Annotations)
		}

		var modes map[string]v1alpha1.SecretsMode
		if err := json.Unmarshal([]byte(b.Annotations[meta.SecretsModesAnnotation]), &modes); err != nil || modes["acme-prod"] != v1alpha1.SecretsModeESOOnly {
			t.Fatalf("unexpected secrets modes annotation: %v", b.Annotations[meta.SecretsModesAnnotation])
		}
	})

	t.Run("file system without secrets", func(t *testing.T) {
		t.Parallel()

		b, err := translate.Backup(backupInput(v1alpha1.VolumeMethodFileSystem, map[string]v1alpha1.SecretsMode{"acme-prod": v1alpha1.SecretsModeExclude}), "x")
		if err != nil {
			t.Fatal(err)
		}

		if !ptr.Deref(b.Spec.DefaultVolumesToFsBackup, false) || ptr.Deref(b.Spec.SnapshotVolumes, true) {
			t.Fatal("fileSystem must use file-system backup only")
		}

		if !slices.Contains(b.Spec.ExcludedResources, "secrets") {
			t.Fatal("secrets must be excluded by Velero when no namespace includes them")
		}
	})

	t.Run("esoOnly secrets reach the plugin", func(t *testing.T) {
		t.Parallel()

		b, err := translate.Backup(backupInput(v1alpha1.VolumeMethodNone, map[string]v1alpha1.SecretsMode{"acme-prod": v1alpha1.SecretsModeESOOnly}), "x")
		if err != nil {
			t.Fatal(err)
		}

		if slices.Contains(b.Spec.ExcludedResources, "secrets") {
			t.Fatal("secrets must reach the plugin to flag the ones ESO cannot rebuild")
		}
	})

	t.Run("schedule propagates scope to the backups it starts", func(t *testing.T) {
		t.Parallel()

		s, err := translate.Schedule(backupInput(v1alpha1.VolumeMethodNone, map[string]v1alpha1.SecretsMode{"acme-prod": v1alpha1.SecretsModeInclude}), "x", "0 2 * * *", true)
		if err != nil {
			t.Fatal(err)
		}

		if s.Annotations[meta.ScopeAnnotation] != "acme-prod" || s.Spec.Template.Metadata.Labels[meta.TenantLabel] != "acme" || !s.Spec.Paused {
			t.Fatalf("unexpected schedule: %+v", s)
		}
	})
}

func TestRestore(t *testing.T) {
	t.Parallel()

	in := &translate.RestoreInput{
		Tenant:       "beta",
		InstanceNS:   "velero-a",
		VeleroBackup: "acme-nightly-x",
		Spec: &v1alpha1.TenantRestoreSpec{
			ExistingResourcePolicy: v1alpha1.ExistingResourcePolicyUpdate,
			StorageClassMapping:    map[string]string{"cinder-old": "cinder"},
			RestoreVolumes:         new(false),
		},
		Mapping:        map[string]string{"acme-prod": "beta-prod", "acme-dev": "acme-dev"},
		Excluded:       []string{"rolebindings.rbac.authorization.k8s.io"},
		ExcludeSecrets: true,
		Origin:         &v1alpha1.TenantRestore{ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "beta-prod"}},
		Requester:      v1alpha1.Requester{Username: "bob"},
		Hooks:          policy.HookFrame{Enabled: true, MaxTimeout: metav1.Duration{Duration: 10 * time.Minute}},
	}

	r, err := translate.Restore(in, "beta-r-x")
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(r.Spec.IncludedNamespaces, []string{"acme-dev", "acme-prod"}) {
		t.Fatalf("unexpected sources: %v", r.Spec.IncludedNamespaces)
	}

	if len(r.Spec.NamespaceMapping) != 1 || r.Spec.NamespaceMapping["acme-prod"] != "beta-prod" {
		t.Fatalf("identity mappings must be dropped: %v", r.Spec.NamespaceMapping)
	}

	if r.Annotations[meta.ScopeAnnotation] != "acme-dev,beta-prod" {
		t.Fatalf("scope must list the targets: %s", r.Annotations[meta.ScopeAnnotation])
	}

	if r.Spec.ExistingResourcePolicy != velerov1.PolicyTypeUpdate || ptr.Deref(r.Spec.RestorePVs, true) {
		t.Fatal("unexpected restore options")
	}

	if !slices.Contains(r.Spec.ExcludedResources, "secrets") || !slices.Contains(r.Spec.ExcludedResources, "rolebindings.rbac.authorization.k8s.io") {
		t.Fatalf("unexpected exclusions: %v", r.Spec.ExcludedResources)
	}

	if requester, err := meta.GetRequester(r); err != nil || requester.Username != "bob" {
		t.Fatalf("the requester must be replayed by the plugin: %v", err)
	}

	if r.Annotations[meta.StorageClassMappingAnnotation] != `{"cinder-old":"cinder"}` || r.Annotations[meta.ExcludeSecretsAnnotation] != "true" {
		t.Fatalf("unexpected annotations: %v", r.Annotations)
	}

	if r.Annotations[meta.HooksAnnotation] != `{"enabled":true,"maxTimeout":"10m0s"}` {
		t.Fatalf("the hook frame of the receiving Tenant must be handed over to the plugin: %s", r.Annotations[meta.HooksAnnotation])
	}
}

func TestStorageLocation(t *testing.T) {
	t.Parallel()

	class := policy.ClassWithDefaults(&v1alpha1.TenantBackupClass{ObjectMeta: metav1.ObjectMeta{Name: "gold"}})
	class.Spec.Storage.S3 = &v1alpha1.ObjectStorageTemplate{
		Provider:       "velero.io/aws",
		BucketTemplate: "capsule-{{ .Tenant }}",
		Prefix:         "{{ .Instance }}",
		Config:         map[string]string{"region": "regionOne", "s3Url": "https://swift.example.com"},
	}
	class.Spec.Storage.BringYourOwn = &v1alpha1.BringYourOwnBounds{Provider: "velero.io/aws"}

	instance := &v1alpha1.VeleroInstance{ObjectMeta: metav1.ObjectMeta{Name: "shard-1"}, Spec: v1alpha1.VeleroInstanceSpec{Namespace: "velero-1"}}
	p := &v1alpha1.TenantBackupPolicy{ObjectMeta: metav1.ObjectMeta{Name: "acme"}}

	bsl, err := translate.StorageLocation(class, p, v1alpha1.StorageModeS3, instance)
	if err != nil {
		t.Fatal(err)
	}

	if bsl.Name != "capsule-acme" || bsl.Namespace != "velero-1" || bsl.Spec.ObjectStorage.Bucket != "capsule-acme" || bsl.Spec.ObjectStorage.Prefix != "shard-1" {
		t.Fatalf("unexpected location: %+v", bsl)
	}

	if bsl.Spec.Credential.Name != "capsule-acme-storage" || bsl.Spec.Config["region"] != "regionOne" {
		t.Fatalf("unexpected credentials or config: %+v", bsl.Spec)
	}

	if _, err := translate.StorageLocation(class, p, v1alpha1.StorageModeOpenStack, instance); err == nil {
		t.Fatal("openstack is not configured by the class")
	}

	p.Spec.Storage.BringYourOwn = &v1alpha1.BringYourOwnStorage{Endpoint: "https://s3.example.com", Bucket: "mine"}

	bsl, err = translate.StorageLocation(class, p, v1alpha1.StorageModeBringYourOwn, instance)
	if err != nil {
		t.Fatal(err)
	}

	if bsl.Spec.Config["s3Url"] != "https://s3.example.com" || bsl.Spec.ObjectStorage.Bucket != "mine" {
		t.Fatalf("unexpected bring-your-own location: %+v", bsl.Spec)
	}
}

func TestRender(t *testing.T) {
	t.Parallel()

	if _, err := translate.Render("{{ .Missing }}", translate.TemplateData{Tenant: "a"}); err == nil {
		t.Fatal("unknown fields must fail")
	}

	if _, err := translate.Render("  ", translate.TemplateData{Tenant: "a"}); err == nil {
		t.Fatal("empty renders must fail")
	}
}
