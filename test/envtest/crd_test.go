// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package envtest validates the API against a real API server: CRD schemas, defaults,
// CEL rules and the CEL match condition of the hooks webhook.
// It runs when KUBEBUILDER_ASSETS points to the envtest binaries, and is skipped otherwise.
package envtest_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/webhooks"
)

const chart = "../../charts/capsule-addon-velero"

var k8s client.Client

func TestMain(m *testing.M) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		os.Exit(0)
	}

	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join(chart, "crds")},
		ErrorIfCRDPathMissing: true,
	}

	cfg, err := env.Start()
	if err != nil {
		panic(err)
	}

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)

	if k8s, err = client.New(cfg, client.Options{Scheme: scheme}); err != nil {
		panic(err)
	}

	code := m.Run()

	_ = env.Stop()

	os.Exit(code)
}

func TestClassDefaults(t *testing.T) {
	ctx := context.Background()

	class := &v1alpha1.TenantBackupClass{ObjectMeta: metav1.ObjectMeta{Name: "defaults"}}
	if err := k8s.Create(ctx, class); err != nil {
		t.Fatal(err)
	}

	got := &v1alpha1.TenantBackupClass{}
	if err := k8s.Get(ctx, client.ObjectKeyFromObject(class), got); err != nil {
		t.Fatal(err)
	}

	s := got.Spec
	if s.Retention.Default.Duration != 720*time.Hour || s.Retention.Max.Duration != 2160*time.Hour {
		t.Fatalf("retention defaults not applied: %+v", s.Retention)
	}

	if s.Secrets.DefaultMode != v1alpha1.SecretsModeInclude || len(s.Secrets.AllowedModes) != 3 {
		t.Fatalf("secrets defaults not applied: %+v", s.Secrets)
	}

	if s.Volumes.DefaultMethod != v1alpha1.VolumeMethodCSIDataMover || s.Concurrency.MaxOperationsPerTenant != 2 || s.Scheduling.MinInterval.Duration != time.Hour {
		t.Fatalf("defaults not applied: %+v", s)
	}
}

func TestValidationRules(t *testing.T) {
	ctx := context.Background()

	if err := k8s.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "acme-prod"}}); err != nil {
		t.Fatal(err)
	}

	invalid := map[string]client.Object{
		"default retention above maximum": &v1alpha1.TenantBackupClass{
			ObjectMeta: metav1.ObjectMeta{Name: "broken"},
			Spec: v1alpha1.TenantBackupClassSpec{Retention: v1alpha1.RetentionBounds{
				Default: metav1.Duration{Duration: 100 * time.Hour}, Max: metav1.Duration{Duration: 10 * time.Hour},
			}},
		},
		"name longer than 63 characters": &v1alpha1.TenantBackup{
			ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: strings.Repeat("a", 64)},
		},
		"restore with two sources": &v1alpha1.TenantRestore{
			ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: "two"},
			Spec: v1alpha1.TenantRestoreSpec{Source: v1alpha1.RestoreSource{
				Backup:   &v1alpha1.BackupReference{Name: "b"},
				Transfer: &v1alpha1.TransferReference{Name: "t", Namespace: "x"},
			}},
		},
		"restore without source": &v1alpha1.TenantRestore{
			ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: "none"},
		},
		"bring your own storage without configuration": &v1alpha1.TenantBackupPolicy{
			ObjectMeta: metav1.ObjectMeta{Name: "acme"},
			Spec: v1alpha1.TenantBackupPolicySpec{
				ClassName: "gold",
				Storage:   v1alpha1.TenantStorage{Mode: v1alpha1.StorageModeBringYourOwn},
			},
		},
		"plain http endpoint": &v1alpha1.TenantBackupPolicy{
			ObjectMeta: metav1.ObjectMeta{Name: "beta"},
			Spec: v1alpha1.TenantBackupPolicySpec{
				ClassName: "gold",
				Storage: v1alpha1.TenantStorage{Mode: v1alpha1.StorageModeBringYourOwn, BringYourOwn: &v1alpha1.BringYourOwnStorage{
					Endpoint: "http://s3.example.com", Bucket: "bucket",
					CredentialsSecretRef: v1alpha1.TenantSecretKeyReference{Namespace: "beta-prod", Name: "s3"},
				}},
			},
		},
	}

	for name, obj := range invalid {
		if err := k8s.Create(ctx, obj); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}

	// Specs of backups and restores are immutable.
	tb := &v1alpha1.TenantBackup{ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: "nightly"}}
	if err := k8s.Create(ctx, tb); err != nil {
		t.Fatal(err)
	}

	tb.Spec.IncludedNamespaces = []string{"acme-dev"}
	if err := k8s.Update(ctx, tb); err == nil {
		t.Error("a spec cannot be added to a TenantBackup created without one")
	}

	withSpec := &v1alpha1.TenantBackup{
		ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: "weekly"},
		Spec:       v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-prod"}},
	}
	if err := k8s.Create(ctx, withSpec); err != nil {
		t.Fatal(err)
	}

	withSpec.Spec.IncludedNamespaces = []string{"acme-prod", "acme-dev"}
	if err := k8s.Update(ctx, withSpec); err == nil {
		t.Error("the spec of a TenantBackup must be immutable")
	}

	withSpec.Spec = v1alpha1.TenantBackupSpec{}
	if err := k8s.Update(ctx, withSpec); err == nil {
		t.Error("the spec of a TenantBackup cannot be removed")
	}

	withSpec.Spec = v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-prod"}}
	withSpec.Labels = map[string]string{"team": "a"}
	if err := k8s.Update(ctx, withSpec); err != nil {
		t.Errorf("metadata changes must be allowed: %v", err)
	}

	vi := &v1alpha1.VeleroInstance{ObjectMeta: metav1.ObjectMeta{Name: "a"}, Spec: v1alpha1.VeleroInstanceSpec{Namespace: "velero-a"}}
	if err := k8s.Create(ctx, vi); err != nil {
		t.Fatal(err)
	}

	if vi.Spec.Capacity != 25 || vi.Spec.MaxConcurrentOperations != 4 {
		t.Errorf("instance defaults not applied: %+v", vi.Spec)
	}

	vi.Spec.Namespace = "velero-b"
	if err := k8s.Update(ctx, vi); err == nil {
		t.Error("the namespace of a VeleroInstance must be immutable")
	}
}

func TestHooksMatchCondition(t *testing.T) {
	ctx := context.Background()

	// The API server compiles the expression: an invalid one is refused.
	cfg := &admissionregistrationv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: "hooks"},
		Webhooks: []admissionregistrationv1.ValidatingWebhook{{
			Name:                    "hooks.backup.capsule.clastix.io",
			AdmissionReviewVersions: []string{"v1"},
			SideEffects:             ptr.To(admissionregistrationv1.SideEffectClassNone),
			ClientConfig: admissionregistrationv1.WebhookClientConfig{
				Service: &admissionregistrationv1.ServiceReference{Namespace: "default", Name: "webhook", Path: ptr.To(webhooks.PathHooks)},
			},
			MatchConditions: []admissionregistrationv1.MatchCondition{{Name: "declares-velero-hooks", Expression: webhooks.HooksMatchCondition}},
			Rules: []admissionregistrationv1.RuleWithOperations{{
				Operations: []admissionregistrationv1.OperationType{admissionregistrationv1.Create, admissionregistrationv1.Update},
				Rule: admissionregistrationv1.Rule{
					APIGroups: []string{"apps"}, APIVersions: []string{"v1"}, Resources: []string{"deployments"},
				},
			}},
		}},
	}

	if err := k8s.Create(ctx, cfg); err != nil {
		t.Fatalf("the hooks match condition does not compile: %v", err)
	}

	// The chart must carry the same expression.
	raw, err := os.ReadFile(filepath.Join(chart, "templates", "webhooks.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	block := regexp.MustCompile(`(?s)expression: \|-\n(.*?)\n\s+rules:`).FindSubmatch(raw)
	if block == nil {
		t.Fatal("the chart has no hooks match condition")
	}

	normalize := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if normalize(string(block[1])) != normalize(webhooks.HooksMatchCondition) {
		t.Fatal("the chart and webhooks.HooksMatchCondition differ")
	}
}
