// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/kubectl"
)

func TestParseMapping(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		entries []string
		want    map[string]string
		err     string
	}{
		"empty":           {entries: nil, want: nil},
		"single":          {entries: []string{"acme-prod:acme-dev"}, want: map[string]string{"acme-prod": "acme-dev"}},
		"several, spaces": {entries: []string{" a:b ", "c : d"}, want: map[string]string{"a": "b", "c": "d"}},
		"same twice":      {entries: []string{"a:b", "a:b"}, want: map[string]string{"a": "b"}},
		"too many colons": {entries: []string{"a:b:c"}, err: "expected old:new"},
		"no colon":        {entries: []string{"ab"}, err: "expected old:new"},
		"empty source":    {entries: []string{":b"}, err: "expected old:new"},
		"empty target":    {entries: []string{"a:"}, err: "expected old:new"},
		"conflicting":     {entries: []string{"a:b", "a:c"}, err: "mapped to both"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := kubectl.ParseMapping("namespace-mapping", tc.entries)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("expected error containing %q, got %v", tc.err, err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !maps.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseRegistryMapping(t *testing.T) {
	t.Parallel()

	got, err := kubectl.ParseRegistryMapping("registry-mapping", []string{"old.io:new.io", "old.io:5000=new.io:5443"})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{"old.io": "new.io", "old.io:5000": "new.io:5443"}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	for _, bad := range []string{"a:5000:b:5000", "a=b=c", "=b", "a="} {
		if _, err := kubectl.ParseRegistryMapping("registry-mapping", []string{bad}); err == nil {
			t.Fatalf("expected %q to be refused", bad)
		}
	}
}

func TestBuildBackup(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		name  string
		flags kubectl.TemplateFlags
		check func(*testing.T, *v1alpha1.TenantBackup)
		err   string
	}{
		"defaults": {
			name: "b1",
			check: func(t *testing.T, b *v1alpha1.TenantBackup) {
				t.Helper()

				if b.Spec.TTL != nil || b.Spec.SecretsMode != "" || b.Spec.VolumeMethod != "" || b.Spec.LabelSelector != nil {
					t.Fatalf("unset flags must leave the policy defaults: %+v", b.Spec)
				}

				if !slices.Equal(b.Namespaces(), []string{"acme-prod"}) {
					t.Fatalf("namespaces must default to the current one: %v", b.Namespaces())
				}
			},
		},
		"every flag": {
			name: "b2",
			flags: kubectl.TemplateFlags{
				IncludeNamespaces: []string{"acme-prod", " acme-dev ", "acme-prod", ""},
				TTL:               "72h",
				SecretsMode:       "esoOnly",
				VolumeMethod:      "fileSystem",
				Selector:          "app=web,tier notin (cache)",
				IncludeResources:  []string{"deployments"},
				ExcludeResources:  []string{"configmaps"},
			},
			check: func(t *testing.T, b *v1alpha1.TenantBackup) {
				t.Helper()

				if !slices.Equal(b.Spec.IncludedNamespaces, []string{"acme-prod", "acme-dev"}) {
					t.Fatalf("namespaces must be trimmed and deduplicated: %v", b.Spec.IncludedNamespaces)
				}

				if b.Spec.TTL == nil || b.Spec.TTL.Duration != 72*time.Hour {
					t.Fatalf("unexpected ttl: %v", b.Spec.TTL)
				}

				if b.Spec.SecretsMode != v1alpha1.SecretsModeESOOnly || b.Spec.VolumeMethod != v1alpha1.VolumeMethodFileSystem {
					t.Fatalf("unexpected modes: %+v", b.Spec)
				}

				if b.Spec.LabelSelector == nil || b.Spec.LabelSelector.MatchLabels["app"] != "web" || len(b.Spec.LabelSelector.MatchExpressions) != 1 {
					t.Fatalf("unexpected selector: %+v", b.Spec.LabelSelector)
				}
			},
		},
		"invalid ttl":        {name: "b", flags: kubectl.TemplateFlags{TTL: "three days"}, err: "invalid --ttl"},
		"negative ttl":       {name: "b", flags: kubectl.TemplateFlags{TTL: "-1h"}, err: "must be positive"},
		"invalid secrets":    {name: "b", flags: kubectl.TemplateFlags{SecretsMode: "all"}, err: "invalid --secrets-mode"},
		"invalid volumes":    {name: "b", flags: kubectl.TemplateFlags{VolumeMethod: "restic"}, err: "invalid --volume-method"},
		"invalid selector":   {name: "b", flags: kubectl.TemplateFlags{Selector: "a==b==c"}, err: "invalid --selector"},
		"missing name":       {err: "name is required"},
		"name over 63 chars": {name: strings.Repeat("a", 64), err: "63 characters"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			b, err := kubectl.BuildBackup(tc.name, "acme-prod", tc.flags)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("expected error containing %q, got %v", tc.err, err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if b.Name != tc.name || b.Namespace != "acme-prod" {
				t.Fatalf("unexpected metadata: %+v", b.ObjectMeta)
			}

			tc.check(t, b)
		})
	}
}

func TestBuildSchedule(t *testing.T) {
	t.Parallel()

	s, err := kubectl.BuildSchedule("nightly", "acme-prod", " 0 2 * * * ", true, kubectl.TemplateFlags{TTL: "168h"})
	if err != nil {
		t.Fatal(err)
	}

	if s.Spec.Schedule != "0 2 * * *" || !s.Spec.Paused || s.Spec.Template.TTL.Duration != 168*time.Hour {
		t.Fatalf("unexpected schedule: %+v", s.Spec)
	}

	if _, err := kubectl.BuildSchedule("nightly", "acme-prod", "", false, kubectl.TemplateFlags{}); err == nil {
		t.Fatal("a schedule requires --schedule")
	}

	if _, err := kubectl.BuildSchedule("nightly", "acme-prod", "@daily", false, kubectl.TemplateFlags{TTL: "x"}); err == nil {
		t.Fatal("template flags must be validated")
	}
}

func TestBuildRestore(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		flags kubectl.RestoreFlags
		check func(*testing.T, *v1alpha1.TenantRestore)
		err   string
	}{
		"from a backup of another namespace": {
			flags: kubectl.RestoreFlags{
				FromBackup:             "nightly",
				BackupNamespace:        "acme-prod",
				NamespaceMapping:       []string{"acme-prod:acme-dev"},
				StorageClassMapping:    []string{"cinder-old:cinder"},
				RegistryMapping:        []string{"old.io:5000=new.io"},
				ExistingResourcePolicy: "update",
				OnConflict:             "Abort",
				DryRun:                 true,
				NoVolumes:              true,
			},
			check: func(t *testing.T, r *v1alpha1.TenantRestore) {
				t.Helper()

				if r.Spec.Source.Backup == nil || r.Spec.Source.Backup.Name != "nightly" || r.Spec.Source.Backup.Namespace != "acme-prod" || r.Spec.Source.Transfer != nil {
					t.Fatalf("unexpected source: %+v", r.Spec.Source)
				}

				if r.Spec.NamespaceMapping["acme-prod"] != "acme-dev" || r.Spec.StorageClassMapping["cinder-old"] != "cinder" || r.Spec.RegistryMapping["old.io:5000"] != "new.io" {
					t.Fatalf("unexpected mappings: %+v", r.Spec)
				}

				if r.Spec.ExistingResourcePolicy != v1alpha1.ExistingResourcePolicyUpdate || r.Spec.OnConflict != v1alpha1.ConflictPolicyAbort || !r.Spec.DryRun {
					t.Fatalf("unexpected policies: %+v", r.Spec)
				}

				if r.Spec.RestoreVolumes == nil || *r.Spec.RestoreVolumes {
					t.Fatal("--no-volumes must disable volume restore")
				}
			},
		},
		"from a transfer": {
			flags: kubectl.RestoreFlags{FromTransfer: "acme-prod/to-beta"},
			check: func(t *testing.T, r *v1alpha1.TenantRestore) {
				t.Helper()

				if r.Spec.Source.Transfer == nil || r.Spec.Source.Transfer.Namespace != "acme-prod" || r.Spec.Source.Transfer.Name != "to-beta" || r.Spec.Source.Backup != nil {
					t.Fatalf("unexpected source: %+v", r.Spec.Source)
				}

				if r.Spec.RestoreVolumes != nil || r.Spec.ExistingResourcePolicy != "" || r.Spec.OnConflict != "" {
					t.Fatalf("unset flags must leave the API defaults: %+v", r.Spec)
				}
			},
		},
		"both sources":                  {flags: kubectl.RestoreFlags{FromBackup: "b", FromTransfer: "ns/t"}, err: "mutually exclusive"},
		"no source":                     {flags: kubectl.RestoreFlags{}, err: "is required"},
		"transfer without namespace":    {flags: kubectl.RestoreFlags{FromTransfer: "to-beta"}, err: "NAMESPACE/NAME"},
		"transfer with empty name":      {flags: kubectl.RestoreFlags{FromTransfer: "acme-prod/"}, err: "NAMESPACE/NAME"},
		"transfer with backup ns":       {flags: kubectl.RestoreFlags{FromTransfer: "a/b", BackupNamespace: "x"}, err: "--backup-namespace"},
		"bad namespace mapping":         {flags: kubectl.RestoreFlags{FromBackup: "b", NamespaceMapping: []string{"a:b:c"}}, err: "--namespace-mapping"},
		"bad storage class mapping":     {flags: kubectl.RestoreFlags{FromBackup: "b", StorageClassMapping: []string{"a:"}}, err: "--storage-class-mapping"},
		"bad existing resource policy":  {flags: kubectl.RestoreFlags{FromBackup: "b", ExistingResourcePolicy: "replace"}, err: "--existing-resource-policy"},
		"bad conflict policy":           {flags: kubectl.RestoreFlags{FromBackup: "b", OnConflict: "abort"}, err: "--on-conflict"},
		"bad selector":                  {flags: kubectl.RestoreFlags{FromBackup: "b", Selector: "a==b==c"}, err: "--selector"},
		"conflicting namespace mapping": {flags: kubectl.RestoreFlags{FromBackup: "b", NamespaceMapping: []string{"a:b", "a:c"}}, err: "mapped to both"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r, err := kubectl.BuildRestore("r1", "acme-dev", tc.flags)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("expected error containing %q, got %v", tc.err, err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			tc.check(t, r)
		})
	}
}

func TestBuildTransfer(t *testing.T) {
	t.Parallel()

	tr, err := kubectl.BuildTransfer("to-beta", "acme-prod", kubectl.TransferFlags{Backup: "nightly", ToTenant: "beta", IncludeSecrets: true, ValidFor: "24h"})
	if err != nil {
		t.Fatal(err)
	}

	if tr.Spec.BackupName != "nightly" || tr.Spec.TargetTenant != "beta" || !tr.Spec.IncludeSecrets || tr.Spec.ValidFor.Duration != 24*time.Hour {
		t.Fatalf("unexpected transfer: %+v", tr.Spec)
	}

	tr, err = kubectl.BuildTransfer("to-beta", "acme-prod", kubectl.TransferFlags{Backup: "nightly", ToTenant: "beta"})
	if err != nil || tr.Spec.IncludeSecrets || tr.Spec.ValidFor.Duration != 0 {
		t.Fatalf("secrets must be excluded and validity defaulted by the API: %+v %v", tr.Spec, err)
	}

	for name, f := range map[string]kubectl.TransferFlags{
		"no backup":      {ToTenant: "beta"},
		"no tenant":      {Backup: "nightly"},
		"bad validity":   {Backup: "nightly", ToTenant: "beta", ValidFor: "a week"},
		"zero validity":  {Backup: "nightly", ToTenant: "beta", ValidFor: "0s"},
		"empty validity": {Backup: "nightly", ToTenant: "beta", ValidFor: "-5m"},
	} {
		if _, err := kubectl.BuildTransfer("to-beta", "acme-prod", f); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}
