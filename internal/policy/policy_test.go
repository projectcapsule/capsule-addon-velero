// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package policy_test

import (
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/policy"
)

func class(mutate ...func(*v1alpha1.TenantBackupClass)) *v1alpha1.TenantBackupClass {
	c := &v1alpha1.TenantBackupClass{ObjectMeta: metav1.ObjectMeta{Name: "gold"}}
	c.Spec.Storage.S3 = &v1alpha1.ObjectStorageTemplate{Provider: "velero.io/aws"}
	c.Spec.Storage.Credentials = &v1alpha1.ExternalSecretSource{RemoteKey: "k"}

	for _, m := range mutate {
		m(c)
	}

	return policy.ClassWithDefaults(c)
}

func tenantPolicy(mutate ...func(*v1alpha1.TenantBackupPolicy)) *v1alpha1.TenantBackupPolicy {
	p := &v1alpha1.TenantBackupPolicy{ObjectMeta: metav1.ObjectMeta{Name: "acme"}}
	p.Spec.ClassName = "gold"

	for _, m := range mutate {
		m(p)
	}

	return p
}

func dur(d time.Duration) *metav1.Duration { return &metav1.Duration{Duration: d} }

func TestClassWithDefaults(t *testing.T) {
	t.Parallel()

	c := policy.ClassWithDefaults(&v1alpha1.TenantBackupClass{})

	if c.Spec.Retention.Default.Duration != policy.DefaultRetention || c.Spec.Retention.Max.Duration != policy.DefaultMaxRetention {
		t.Fatalf("unexpected retention defaults: %+v", c.Spec.Retention)
	}

	if c.Spec.Secrets.DefaultMode != v1alpha1.SecretsModeInclude || len(c.Spec.Secrets.AllowedModes) != 3 {
		t.Fatalf("unexpected secrets defaults: %+v", c.Spec.Secrets)
	}

	if c.Spec.Volumes.DefaultMethod != v1alpha1.VolumeMethodCSIDataMover {
		t.Fatalf("unexpected volume default: %s", c.Spec.Volumes.DefaultMethod)
	}

	// A default retention above the default maximum raises the maximum.
	c = policy.ClassWithDefaults(&v1alpha1.TenantBackupClass{Spec: v1alpha1.TenantBackupClassSpec{
		Retention: v1alpha1.RetentionBounds{Default: metav1.Duration{Duration: 5000 * time.Hour}},
	}})
	if c.Spec.Retention.Max.Duration != 5000*time.Hour {
		t.Fatalf("maximum should follow the default, got %s", c.Spec.Retention.Max.Duration)
	}
}

func TestValidatePolicy(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		class  *v1alpha1.TenantBackupClass
		policy *v1alpha1.TenantBackupPolicy
		errors int
	}{
		"defaults are valid": {class: class(), policy: tenantPolicy()},
		"storage mode not allowed": {
			class:  class(),
			policy: tenantPolicy(func(p *v1alpha1.TenantBackupPolicy) { p.Spec.Storage.Mode = v1alpha1.StorageModeOpenStack }),
			errors: 1,
		},
		"bring your own without class frame": {
			class: class(func(c *v1alpha1.TenantBackupClass) {
				c.Spec.Storage.AllowedModes = []v1alpha1.StorageMode{v1alpha1.StorageModeS3, v1alpha1.StorageModeBringYourOwn}
			}),
			policy: tenantPolicy(func(p *v1alpha1.TenantBackupPolicy) {
				p.Spec.Storage.Mode = v1alpha1.StorageModeBringYourOwn
				p.Spec.Storage.BringYourOwn = &v1alpha1.BringYourOwnStorage{}
			}),
			errors: 1,
		},
		"secrets override not allowed": {
			class: class(func(c *v1alpha1.TenantBackupClass) {
				c.Spec.Secrets.AllowedModes = []v1alpha1.SecretsMode{v1alpha1.SecretsModeESOOnly, v1alpha1.SecretsModeExclude}
			}),
			policy: tenantPolicy(func(p *v1alpha1.TenantBackupPolicy) {
				p.Spec.Secrets.NamespaceOverrides = []v1alpha1.NamespaceSecretsMode{{Namespace: "a", Mode: v1alpha1.SecretsModeInclude}}
			}),
			errors: 1,
		},
		"retention above maximum and hooks not allowed": {
			class: class(),
			policy: tenantPolicy(func(p *v1alpha1.TenantBackupPolicy) {
				p.Spec.Retention = dur(10000 * time.Hour)
				p.Spec.EnableHooks = true
			}),
			errors: 2,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if errs := policy.ValidatePolicy(tc.class, tc.policy); len(errs) != tc.errors {
				t.Fatalf("got %d errors (%v), want %d", len(errs), errs, tc.errors)
			}
		})
	}
}

func TestResolveBackup(t *testing.T) {
	t.Parallel()

	c := class()
	p := tenantPolicy(func(p *v1alpha1.TenantBackupPolicy) {
		p.Spec.Secrets.Mode = v1alpha1.SecretsModeESOOnly
		p.Spec.Secrets.NamespaceOverrides = []v1alpha1.NamespaceSecretsMode{{Namespace: "acme-dev", Mode: v1alpha1.SecretsModeInclude}}
		p.Spec.Retention = dur(48 * time.Hour)
	})

	t.Run("inherits the owners' choices", func(t *testing.T) {
		t.Parallel()

		got, errs := policy.ResolveBackup(c, p, &v1alpha1.TenantBackupSpec{}, []string{"acme-prod", "acme-dev"})
		if len(errs) > 0 {
			t.Fatal(errs)
		}

		if got.TTL != 48*time.Hour || got.VolumeMethod != v1alpha1.VolumeMethodCSIDataMover {
			t.Fatalf("unexpected effective policy: %+v", got)
		}

		if got.SecretsModes["acme-prod"] != v1alpha1.SecretsModeESOOnly || got.SecretsModes["acme-dev"] != v1alpha1.SecretsModeInclude {
			t.Fatalf("unexpected secrets modes: %v", got.SecretsModes)
		}

		if len(got.Widened) != 0 || !got.AnySecretsInspected() {
			t.Fatalf("unexpected widening: %v", got.Widened)
		}
	})

	t.Run("narrowing needs no right, widening is reported", func(t *testing.T) {
		t.Parallel()

		got, errs := policy.ResolveBackup(c, p, &v1alpha1.TenantBackupSpec{SecretsMode: v1alpha1.SecretsModeInclude}, []string{"acme-prod", "acme-dev"})
		if len(errs) > 0 {
			t.Fatal(errs)
		}

		if !slices.Equal(got.Widened, []string{"acme-prod"}) {
			t.Fatalf("expected acme-prod to be widened, got %v", got.Widened)
		}

		got, _ = policy.ResolveBackup(c, p, &v1alpha1.TenantBackupSpec{SecretsMode: v1alpha1.SecretsModeExclude}, []string{"acme-prod", "acme-dev"})
		if len(got.Widened) != 0 || got.AnySecretsInspected() {
			t.Fatalf("exclude must narrow every namespace: %+v", got)
		}
	})

	t.Run("violations of the frame", func(t *testing.T) {
		t.Parallel()

		narrow := class(func(c *v1alpha1.TenantBackupClass) {
			c.Spec.Volumes.AllowedMethods = []v1alpha1.VolumeMethod{v1alpha1.VolumeMethodCSIDataMover}
			c.Spec.Secrets.AllowedModes = []v1alpha1.SecretsMode{v1alpha1.SecretsModeESOOnly, v1alpha1.SecretsModeExclude}
			c.Spec.Secrets.DefaultMode = v1alpha1.SecretsModeESOOnly
		})

		_, errs := policy.ResolveBackup(narrow, tenantPolicy(), &v1alpha1.TenantBackupSpec{
			TTL:          dur(10000 * time.Hour),
			VolumeMethod: v1alpha1.VolumeMethodFileSystem,
			SecretsMode:  v1alpha1.SecretsModeInclude,
		}, []string{"acme-prod"})

		if len(errs) != 3 {
			t.Fatalf("expected 3 violations, got %v", errs)
		}
	})
}
