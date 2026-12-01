// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/addrcheck"
	"github.com/projectcapsule/capsule-addon-velero/internal/controllers"
)

const partnerEndpoint = "https://s3.partner.example"

// resolver answers every lookup with its current address; an empty address fails the lookup.
type resolver struct{ addr string }

func (r *resolver) checker(allowed, denied []string) (*addrcheck.Checker, error) {
	c, err := addrcheck.New(allowed, denied)
	if err != nil {
		return nil, err
	}

	c.Lookup = func(context.Context, string) ([]netip.Addr, error) {
		if r.addr == "" {
			return nil, errors.New("i/o timeout")
		}

		return []netip.Addr{netip.MustParseAddr(r.addr)}, nil
	}

	return c, nil
}

// bringYourOwnWorld is world() with acme storing its backups on its own S3-compatible storage.
func bringYourOwnWorld() []client.Object {
	return bringYourOwn(world())
}

// bringYourOwn moves acme, in the given objects, to its own S3-compatible storage.
func bringYourOwn(objs []client.Object) []client.Object {
	for _, o := range objs {
		switch v := o.(type) {
		case *velerov1.BackupStorageLocation:
			if v.Name == "capsule-acme" {
				v.Spec.Config = map[string]string{"s3Url": partnerEndpoint}
			}
		case *v1alpha1.TenantBackupClass:
			v.Spec.Storage.AllowedModes = []v1alpha1.StorageMode{v1alpha1.StorageModeS3, v1alpha1.StorageModeBringYourOwn}
			v.Spec.Storage.BringYourOwn = &v1alpha1.BringYourOwnBounds{Provider: "velero.io/aws"}
		case *v1alpha1.TenantBackupPolicy:
			if v.Name != "acme" {
				continue
			}

			v.Spec.Storage = v1alpha1.TenantStorage{
				Mode: v1alpha1.StorageModeBringYourOwn,
				BringYourOwn: &v1alpha1.BringYourOwnStorage{
					Endpoint:             partnerEndpoint,
					Bucket:               "acme-backups",
					CredentialsSecretRef: v1alpha1.TenantSecretKeyReference{Namespace: "acme-prod", Name: "s3", Key: "cloud"},
				},
			}
			v.Status.StorageMode = v1alpha1.StorageModeBringYourOwn
		}
	}

	return append(objs, &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: "s3"},
		Data:       map[string][]byte{"cloud": []byte("[default]\naws_access_key_id=x\n")},
	})
}

func readyReason(t *testing.T, c client.Client) string {
	t.Helper()

	p := get(t, c, client.ObjectKey{Name: "acme"}, &v1alpha1.TenantBackupPolicy{})
	if cond := apimeta.FindStatusCondition(p.Status.Conditions, v1alpha1.ConditionReady); cond != nil {
		return cond.Reason
	}

	return ""
}

func TestTenantPolicyEndpointRecheck(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dns := &resolver{addr: "8.8.4.4"}
	c := newClient(t, bringYourOwnWorld()...)
	e := env(c, nil, nil)
	e.NewChecker = dns.checker
	r := &controllers.TenantPolicyReconciler{Env: e}
	key := client.ObjectKey{Name: "acme"}
	bslKey := client.ObjectKey{Namespace: "velero-a", Name: "capsule-acme"}

	run(t, r, key)

	bsl := get(t, c, bslKey, &velerov1.BackupStorageLocation{})
	if bsl.Spec.Config["s3Url"] != partnerEndpoint {
		t.Fatalf("unexpected storage location: %+v", bsl.Spec)
	}

	// The name now resolves to an internal address: Velero must stop connecting to it.
	dns.addr = "10.0.0.5"
	run(t, r, key)

	if err := c.Get(ctx, bslKey, &velerov1.BackupStorageLocation{}); !apierrors.IsNotFound(err) {
		t.Fatalf("the storage location must be removed: %v", err)
	}

	if reason := readyReason(t, c); reason != "EndpointRefused" {
		t.Fatalf("unexpected reason %q", reason)
	}

	// A failing lookup is not a refusal, nor an acceptance: nothing is provisioned until it resolves.
	dns.addr = ""
	run(t, r, key)

	if err := c.Get(ctx, bslKey, &velerov1.BackupStorageLocation{}); !apierrors.IsNotFound(err) {
		t.Fatalf("the storage location must not come back unchecked: %v", err)
	}

	if reason := readyReason(t, c); reason != "InvalidStorage" {
		t.Fatalf("unexpected reason %q", reason)
	}

	// Public again: the storage location comes back.
	dns.addr = "8.8.4.4"
	run(t, r, key)

	get(t, c, bslKey, &velerov1.BackupStorageLocation{})
}

func TestTenantPolicyUnresolvedEndpointKeepsStorage(t *testing.T) {
	t.Parallel()

	dns := &resolver{addr: "8.8.4.4"}
	c := newClient(t, bringYourOwnWorld()...)
	e := env(c, nil, nil)
	e.NewChecker = dns.checker
	r := &controllers.TenantPolicyReconciler{Env: e}

	run(t, r, client.ObjectKey{Name: "acme"})

	dns.addr = ""
	run(t, r, client.ObjectKey{Name: "acme"})

	get(t, c, client.ObjectKey{Namespace: "velero-a", Name: "capsule-acme"}, &velerov1.BackupStorageLocation{})
}

func TestTenantBackupEndpointRecheck(t *testing.T) {
	t.Parallel()

	location := &velerov1.BackupStorageLocation{
		ObjectMeta: metav1.ObjectMeta{Namespace: "velero-a", Name: "capsule-acme"},
		Spec:       velerov1.BackupStorageLocationSpec{Provider: "velero.io/aws", Config: map[string]string{"s3Url": partnerEndpoint}},
	}

	cases := map[string]struct {
		addr     string
		location bool
		phase    v1alpha1.BackupPhase
		reason   string
	}{
		"public endpoint":          {addr: "8.8.4.4", location: true, phase: v1alpha1.BackupPhaseInProgress, reason: "InProgress"},
		"endpoint now internal":    {addr: "169.254.169.254", location: true, phase: v1alpha1.BackupPhaseFailed, reason: "InvalidStorage"},
		"endpoint not resolved":    {location: true, phase: v1alpha1.BackupPhasePending, reason: "StorageUnavailable"},
		"storage location removed": {addr: "8.8.4.4", phase: v1alpha1.BackupPhasePending, reason: "StorageUnavailable"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			objs := append(bringYourOwnWorld(), backup("acme-prod", "nightly"))
			if tc.location {
				objs = append(objs, location.DeepCopy())
			}

			c := newClient(t, objs...)
			e := env(c, nil, nil)
			e.NewChecker = (&resolver{addr: tc.addr}).checker
			r := &controllers.TenantBackupReconciler{Env: e}
			key := client.ObjectKey{Namespace: "acme-prod", Name: "nightly"}

			run(t, r, key)

			got := get(t, c, key, &v1alpha1.TenantBackup{})
			cond := apimeta.FindStatusCondition(got.Status.Conditions, v1alpha1.ConditionReady)

			if got.Status.Phase != tc.phase || cond == nil || cond.Reason != tc.reason {
				t.Fatalf("phase %s (%+v), want %s %s", got.Status.Phase, cond, tc.phase, tc.reason)
			}

			if tc.phase != v1alpha1.BackupPhaseInProgress && got.Status.VeleroBackup != "" {
				t.Fatal("no Velero backup must be created")
			}
		})
	}
}

func TestTenantRestoreEndpointRecheck(t *testing.T) {
	t.Parallel()

	tr := restore("acme-dev", "back", "alice", func(tr *v1alpha1.TenantRestore) {
		tr.Spec.NamespaceMapping = map[string]string{"acme-prod": "acme-dev"}
	})

	dns := &resolver{addr: "8.8.4.4"}
	c := newClient(t, append(bringYourOwn(restoreWorld("capsule-acme")), tr)...)
	r := newRestoreReconciler(t, c, fakeAuthorizer{"alice * * acme-dev": true})
	r.NewChecker = dns.checker
	key := client.ObjectKeyFromObject(tr)

	run(t, r, key) // Pending -> DryRunInProgress
	run(t, r, key) // download request
	completeDownload(t, c)
	run(t, r, key) // dry run report, the endpoint is checked before the addon downloads

	if got := get(t, c, key, &v1alpha1.TenantRestore{}); got.Status.Phase != v1alpha1.RestorePhaseInProgress {
		t.Fatalf("unexpected status: %+v", got.Status)
	}

	// The name resolves to an internal address before Velero restores: the restore is refused.
	dns.addr = "10.0.0.5"
	run(t, r, key)

	got := get(t, c, key, &v1alpha1.TenantRestore{})
	cond := apimeta.FindStatusCondition(got.Status.Conditions, v1alpha1.ConditionReady)

	if got.Status.Phase != v1alpha1.RestorePhaseFailed || cond == nil || cond.Reason != "InvalidStorage" || got.Status.VeleroRestore != "" {
		t.Fatalf("the restore must be refused before Velero connects: %+v", got.Status)
	}
}
