// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	capsulev1beta2 "github.com/projectcapsule/capsule/api/v1beta2"
	velerov1 "github.com/vmware-tanzu/velero/pkg/apis/velero/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/controllers"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
)

type fakeFetcher map[string][]string

func (f fakeFetcher) Fetch(context.Context, string, []byte) (map[string][]string, error) {
	return f, nil
}

// contents is the resource list of the backup of acme-prod.
var contents = fakeFetcher{
	"v1/Namespace":       {"acme-prod"},
	"v1/ConfigMap":       {"acme-prod/cfg", "acme-prod/other"},
	"apps/v1/Deployment": {"acme-prod/web"},
}

// restoreWorld adds a completed backup of acme-prod, owned by acme and stored in its location.
func restoreWorld(location string) []client.Object {
	tb := backup("acme-prod", "nightly")
	tb.Status = v1alpha1.TenantBackupStatus{
		Phase: v1alpha1.BackupPhaseCompleted, VeleroBackup: "acme-nightly-x", Instance: "a", Tenant: "acme",
		Namespaces: []string{"acme-prod"},
	}

	return append(world(),
		tb,
		&velerov1.Backup{
			ObjectMeta: metav1.ObjectMeta{Namespace: "velero-a", Name: "acme-nightly-x", Labels: map[string]string{meta.TenantLabel: "acme"}},
			Spec:       velerov1.BackupSpec{StorageLocation: location, IncludedNamespaces: []string{"acme-prod"}},
			Status:     velerov1.BackupStatus{Phase: velerov1.BackupPhaseCompleted},
		},
		&velerov1.BackupStorageLocation{
			ObjectMeta: metav1.ObjectMeta{Namespace: "velero-a", Name: "capsule-acme"},
			Spec: velerov1.BackupStorageLocationSpec{StorageType: velerov1.StorageType{
				ObjectStorage: &velerov1.ObjectStorageLocation{Bucket: "capsule-acme"},
			}},
		},
	)
}

func restore(ns, name, user string, mutate func(*v1alpha1.TenantRestore)) *v1alpha1.TenantRestore {
	tr := &v1alpha1.TenantRestore{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: v1alpha1.TenantRestoreSpec{
			Source:     v1alpha1.RestoreSource{Backup: &v1alpha1.BackupReference{Name: "nightly", Namespace: "acme-prod"}},
			OnConflict: v1alpha1.ConflictPolicyProceed,
		},
	}
	requested(tr, user)

	if mutate != nil {
		mutate(tr)
	}

	return tr
}

// completeDownload simulates Velero serving the resource list.
func completeDownload(t *testing.T, c client.Client) {
	t.Helper()

	list := &velerov1.DownloadRequestList{}
	if err := c.List(context.Background(), list, client.InNamespace("velero-a")); err != nil || len(list.Items) != 1 {
		t.Fatalf("expected one download request: %v", err)
	}

	dr := &list.Items[0]
	if dr.Spec.Target.Kind != velerov1.DownloadTargetKindBackupResourceList || dr.Spec.Target.Name != "acme-nightly-x" {
		t.Fatalf("unexpected download request: %+v", dr.Spec)
	}

	dr.Status = velerov1.DownloadRequestStatus{Phase: velerov1.DownloadRequestPhaseProcessed, DownloadURL: "https://swift.example.com/signed"}
	if err := c.Update(context.Background(), dr); err != nil {
		t.Fatal(err)
	}
}

func newRestoreReconciler(t *testing.T, c client.Client, a fakeAuthorizer) *controllers.TenantRestoreReconciler {
	t.Helper()

	// acme-dev already holds the ConfigMap "cfg": a conflict.
	md := newMetadata(t, partial("v1", "ConfigMap", "acme-dev", "cfg"), partial("v1", "ConfigMap", "acme-dev", "unrelated"))

	return &controllers.TenantRestoreReconciler{Env: env(c, a, md), Mapper: testMapper(), Fetcher: contents}
}

func TestTenantRestoreIntoAnotherNamespace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tr := restore("acme-dev", "back", "alice", func(tr *v1alpha1.TenantRestore) {
		tr.Spec.NamespaceMapping = map[string]string{"acme-prod": "acme-dev"}
	})

	c := newClient(t, append(restoreWorld("capsule-acme"), tr)...)
	// alice may restore and create ConfigMaps in acme-dev, but not Deployments.
	r := newRestoreReconciler(t, c, fakeAuthorizer{
		"alice create tenantrestores.backup.capsule.clastix.io acme-dev": true,
		"alice create configmaps acme-dev":                               true,
	})
	key := client.ObjectKeyFromObject(tr)

	run(t, r, key) // Pending -> DryRunInProgress
	run(t, r, key) // download request
	completeDownload(t, c)
	run(t, r, key) // dry run report

	got := get(t, c, key, &v1alpha1.TenantRestore{})
	if got.Status.Phase != v1alpha1.RestorePhaseInProgress || got.Status.DryRun == nil {
		t.Fatalf("unexpected status: %+v", got.Status)
	}

	report := got.Status.DryRun
	if report.Items != 3 || report.ConflictCount != 1 || report.Conflicts[0].Name != "cfg" || report.Conflicts[0].Namespace != "acme-dev" {
		t.Fatalf("unexpected report: %+v", report)
	}

	if !slices.Equal(report.Resources, []string{"configmaps", "deployments.apps"}) || len(report.NamespacesToCreate) != 0 {
		t.Fatalf("unexpected report: %+v", report)
	}

	run(t, r, key) // execute

	got = get(t, c, key, &v1alpha1.TenantRestore{})
	if got.Status.VeleroRestore == "" {
		t.Fatalf("the Velero restore must start: %+v", got.Status)
	}

	vr := get(t, c, client.ObjectKey{Namespace: "velero-a", Name: got.Status.VeleroRestore}, &velerov1.Restore{})
	if vr.Spec.BackupName != "acme-nightly-x" || vr.Spec.NamespaceMapping["acme-prod"] != "acme-dev" || vr.Annotations[meta.ScopeAnnotation] != "acme-dev" {
		t.Fatalf("unexpected velero restore: %+v", vr)
	}

	if !slices.Contains(vr.Spec.ExcludedResources, "deployments.apps") || slices.Contains(vr.Spec.ExcludedResources, "configmaps") {
		t.Fatalf("resources alice cannot create must be excluded: %v", vr.Spec.ExcludedResources)
	}

	if requester, err := meta.GetRequester(vr); err != nil || requester.Username != "alice" {
		t.Fatalf("the requester must be handed over to the plugin: %v", err)
	}

	if len(get(t, c, key, &v1alpha1.TenantRestore{}).Status.DryRun.DeniedResources) != 1 {
		t.Fatal("denied resources must be reported")
	}

	vr.Status = velerov1.RestoreStatus{Phase: velerov1.RestorePhaseCompleted, Warnings: 2}
	if err := c.Update(ctx, vr); err != nil {
		t.Fatal(err)
	}

	run(t, r, key)

	if got = get(t, c, key, &v1alpha1.TenantRestore{}); got.Status.Phase != v1alpha1.RestorePhaseCompleted || got.Status.Warnings != 2 {
		t.Fatalf("unexpected final status: %+v", got.Status)
	}
}

func TestTenantRestoreDryRunAndAbort(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		mutate func(*v1alpha1.TenantRestore)
		phase  v1alpha1.RestorePhase
	}{
		"dry run only": {
			mutate: func(tr *v1alpha1.TenantRestore) {
				tr.Spec.DryRun = true
				tr.Spec.NamespaceMapping = map[string]string{"acme-prod": "acme-dev"}
			},
			phase: v1alpha1.RestorePhaseDryRunCompleted,
		},
		"abort on conflicts": {
			mutate: func(tr *v1alpha1.TenantRestore) {
				tr.Spec.OnConflict = v1alpha1.ConflictPolicyAbort
				tr.Spec.NamespaceMapping = map[string]string{"acme-prod": "acme-dev"}
			},
			phase: v1alpha1.RestorePhaseFailed,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tr := restore("acme-dev", "check", "alice", tc.mutate)
			c := newClient(t, append(restoreWorld("capsule-acme"), tr)...)
			r := newRestoreReconciler(t, c, fakeAuthorizer{"alice * * acme-dev": true})
			key := client.ObjectKeyFromObject(tr)

			run(t, r, key)
			run(t, r, key)
			completeDownload(t, c)
			run(t, r, key)
			run(t, r, key) // terminal phases do nothing more

			got := get(t, c, key, &v1alpha1.TenantRestore{})
			if got.Status.Phase != tc.phase || got.Status.DryRun == nil || got.Status.DryRun.ConflictCount != 1 {
				t.Fatalf("unexpected status: %+v", got.Status)
			}

			restores := &velerov1.RestoreList{}
			if err := c.List(context.Background(), restores); err != nil || len(restores.Items) != 0 {
				t.Fatal("nothing must be restored")
			}
		})
	}
}

func TestTenantRestoreRejections(t *testing.T) {
	t.Parallel()

	offer := &v1alpha1.TenantBackupTransfer{
		ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: "to-beta"},
		Spec:       v1alpha1.TenantBackupTransferSpec{BackupName: "nightly", TargetTenant: "beta"},
		Status:     v1alpha1.TenantBackupTransferStatus{Phase: v1alpha1.TransferPhaseOffered},
	}

	cases := map[string]struct {
		location string
		restore  *v1alpha1.TenantRestore
		reason   string
	}{
		"backup of another tenant": {
			location: "capsule-acme",
			restore:  restore("beta-prod", "steal", "bob", nil),
			reason:   "OutOfScope",
		},
		"forged velero backup": {
			location: "capsule-beta",
			restore:  restore("acme-dev", "forged", "alice", nil),
			reason:   "TenantMismatch",
		},
		"target namespace of another tenant": {
			location: "capsule-acme",
			restore: restore("acme-dev", "push", "alice", func(tr *v1alpha1.TenantRestore) {
				tr.Spec.NamespaceMapping = map[string]string{"acme-prod": "beta-prod"}
			}),
			reason: "OutOfScope",
		},
		"transfer accepted by a non-owner": {
			location: "capsule-acme",
			restore: restore("beta-prod", "accept", "mallory", func(tr *v1alpha1.TenantRestore) {
				tr.Spec.Source = v1alpha1.RestoreSource{Transfer: &v1alpha1.TransferReference{Namespace: "acme-prod", Name: "to-beta"}}
			}),
			reason: "NotAnOwner",
		},
		"transfer offered to another tenant": {
			location: "capsule-acme",
			restore: restore("acme-dev", "self", "alice", func(tr *v1alpha1.TenantRestore) {
				tr.Spec.Source = v1alpha1.RestoreSource{Transfer: &v1alpha1.TransferReference{Namespace: "acme-prod", Name: "to-beta"}}
			}),
			reason: "TransferNotOffered",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := newClient(t, append(restoreWorld(tc.location), offer.DeepCopy(), tc.restore)...)
			r := newRestoreReconciler(t, c, fakeAuthorizer{})
			key := client.ObjectKeyFromObject(tc.restore)

			run(t, r, key)

			got := get(t, c, key, &v1alpha1.TenantRestore{})
			if got.Status.Phase != v1alpha1.RestorePhaseFailed || got.Status.Conditions[0].Reason != tc.reason {
				t.Fatalf("expected failure %s, got %+v", tc.reason, got.Status)
			}
		})
	}
}

func TestTenantRestoreTransfer(t *testing.T) {
	t.Parallel()

	offer := &v1alpha1.TenantBackupTransfer{
		ObjectMeta: metav1.ObjectMeta{Namespace: "acme-prod", Name: "to-beta"},
		Spec:       v1alpha1.TenantBackupTransferSpec{BackupName: "nightly", TargetTenant: "beta"},
		Status:     v1alpha1.TenantBackupTransferStatus{Phase: v1alpha1.TransferPhaseOffered},
	}
	tr := restore("beta-prod", "accept", "bob", func(tr *v1alpha1.TenantRestore) {
		tr.Spec.Source = v1alpha1.RestoreSource{Transfer: &v1alpha1.TransferReference{Namespace: "acme-prod", Name: "to-beta"}}
		tr.Spec.NamespaceMapping = map[string]string{"acme-prod": "beta-prod"}
	})

	c := newClient(t, append(restoreWorld("capsule-acme"), offer, tr)...)
	r := newRestoreReconciler(t, c, fakeAuthorizer{"bob * * beta-prod": true})
	key := client.ObjectKeyFromObject(tr)

	run(t, r, key)
	run(t, r, key)
	completeDownload(t, c)
	run(t, r, key)
	run(t, r, key)

	got := get(t, c, key, &v1alpha1.TenantRestore{})
	if got.Status.SourceTenant != "acme" || got.Status.Tenant != "beta" || got.Status.VeleroRestore == "" {
		t.Fatalf("unexpected status: %+v", got.Status)
	}

	if !slices.Contains(got.Status.DryRun.PolicyExcludedResources, "secrets") {
		t.Fatalf("secrets are excluded from transfers by default: %v", got.Status.DryRun.PolicyExcludedResources)
	}

	vr := get(t, c, client.ObjectKey{Namespace: "velero-a", Name: got.Status.VeleroRestore}, &velerov1.Restore{})
	if vr.Labels[meta.TenantLabel] != "beta" || vr.Annotations[meta.ExcludeSecretsAnnotation] != "true" || vr.Annotations[meta.ScopeAnnotation] != "beta-prod" {
		t.Fatalf("the restore must be scoped to the receiving Tenant: %v %v", vr.Labels, vr.Annotations)
	}

	if !slices.Contains(vr.Spec.ExcludedResources, "rolebindings.rbac.authorization.k8s.io") {
		t.Fatal("RoleBindings are never transferred")
	}

	accepted := get(t, c, client.ObjectKeyFromObject(offer), &v1alpha1.TenantBackupTransfer{})
	if len(accepted.Status.Acceptances) != 1 || accepted.Status.Acceptances[0].Name != "accept" {
		t.Fatalf("the acceptance must be recorded: %+v", accepted.Status)
	}
}

// capsuleClient simulates Capsule 0.14 admitting a namespace created by a Tenant owner, the
// identity the addon impersonates: the Tenant label and owner reference must agree, the namespace
// quota applies, and the Tenant adopts the namespace as soon as it exists.
type capsuleClient struct {
	client.Client
}

func (c *capsuleClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	ns, ok := obj.(*corev1.Namespace)
	if !ok {
		return c.Client.Create(ctx, obj, opts...)
	}

	name := ns.Labels["capsule.clastix.io/tenant"]
	if len(ns.OwnerReferences) != 1 || ns.OwnerReferences[0].Kind != "Tenant" || ns.OwnerReferences[0].Name != name {
		return apierrors.NewBadRequest("namespace has an inconsistent Tenant label and owner reference")
	}

	tnt := &capsulev1beta2.Tenant{}
	if err := c.Get(ctx, client.ObjectKey{Name: name}, tnt); err != nil {
		return err
	}

	if ns.OwnerReferences[0].UID != tnt.UID {
		return apierrors.NewBadRequest("tenant ownerReference UID mismatch")
	}

	if tnt.IsFull() {
		return apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, ns.Name, errors.New("namespace quota exceeded"))
	}

	if slices.Contains(opts, client.CreateOption(client.DryRunAll)) {
		return nil
	}

	if err := c.Client.Create(ctx, ns, opts...); err != nil {
		return err
	}

	tnt.Status.Namespaces = append(tnt.Status.Namespaces, ns.Name)

	return c.Client.Update(ctx, tnt)
}

// withTenant changes a Tenant of a world.
func withTenant(objs []client.Object, name string, mutate func(*capsulev1beta2.Tenant)) []client.Object {
	for _, o := range objs {
		if tnt, ok := o.(*capsulev1beta2.Tenant); ok && tnt.Name == name {
			mutate(tnt)
		}
	}

	return objs
}

func rebuild(user string) *v1alpha1.TenantRestore {
	return restore("acme-dev", "rebuild", user, func(tr *v1alpha1.TenantRestore) {
		tr.Spec.NamespaceMapping = map[string]string{"acme-prod": "acme-rebuilt"}
	})
}

func TestTenantRestoreCreatesNamespacesForTheTenant(t *testing.T) {
	t.Parallel()

	tr := rebuild("alice")
	base := newClient(t, append(restoreWorld("capsule-acme"), tr)...)
	r := newRestoreReconciler(t, base, fakeAuthorizer{"alice * * acme-rebuilt": true})
	// Only the requester's client goes through Capsule: a namespace created by the addon's own
	// identity would never be adopted.
	r.Impersonator = &fakeImpersonator{client: &capsuleClient{Client: base}, metadata: newMetadata(t)}
	key := client.ObjectKeyFromObject(tr)

	run(t, r, key)
	run(t, r, key)
	completeDownload(t, base)
	run(t, r, key)

	got := get(t, base, key, &v1alpha1.TenantRestore{})
	if !slices.Equal(got.Status.DryRun.NamespacesToCreate, []string{"acme-rebuilt"}) || got.Status.DryRun.ConflictCount != 0 {
		t.Fatalf("unexpected report: %+v", got.Status.DryRun)
	}

	if err := base.Get(context.Background(), client.ObjectKey{Name: "acme-rebuilt"}, &corev1.Namespace{}); !apierrors.IsNotFound(err) {
		t.Fatalf("the dry run must not create the namespace: %v", err)
	}

	run(t, r, key)

	ns := get(t, base, client.ObjectKey{Name: "acme-rebuilt"}, &corev1.Namespace{})
	want := metav1.OwnerReference{APIVersion: "capsule.clastix.io/v1beta2", Kind: "Tenant", Name: "acme", UID: "acme-uid"}

	if ns.Labels["capsule.clastix.io/tenant"] != "acme" || len(ns.OwnerReferences) != 1 || ns.OwnerReferences[0] != want {
		t.Fatalf("the namespace must carry the label and the owner reference of the Tenant: %+v", ns.ObjectMeta)
	}

	if tnt := get(t, base, client.ObjectKey{Name: "acme"}, &capsulev1beta2.Tenant{}); !slices.Contains(tnt.Status.Namespaces, "acme-rebuilt") {
		t.Fatalf("Capsule must adopt the namespace: %v", tnt.Status.Namespaces)
	}

	if got = get(t, base, key, &v1alpha1.TenantRestore{}); got.Status.VeleroRestore == "" {
		t.Fatalf("the restore must start once the namespace is adopted: %+v", got.Status)
	}
}

func TestTenantRestoreNamespaceCreationRejections(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		user   string
		tenant func(*capsulev1beta2.Tenant)
		reason string
	}{
		"requester not an owner": {
			user:   "carol",
			reason: "NamespaceCreationDenied",
		},
		"cordoned tenant": {
			user:   "alice",
			tenant: func(tnt *capsulev1beta2.Tenant) { tnt.Spec.Cordoned = true },
			reason: "NamespaceCreationDenied",
		},
		"namespace quota reached": {
			user: "alice",
			tenant: func(tnt *capsulev1beta2.Tenant) {
				tnt.Spec.NamespaceOptions = &capsulev1beta2.NamespaceOptions{Quota: new(int32(2))}
			},
			reason: "NamespaceQuotaExceeded",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tr := rebuild(tc.user)
			objs := append(restoreWorld("capsule-acme"), tr)

			if tc.tenant != nil {
				objs = withTenant(objs, "acme", tc.tenant)
			}

			base := newClient(t, objs...)
			r := newRestoreReconciler(t, base, fakeAuthorizer{tc.user + " * * acme-rebuilt": true})
			r.Impersonator = &fakeImpersonator{client: &capsuleClient{Client: base}, metadata: newMetadata(t)}
			key := client.ObjectKeyFromObject(tr)

			run(t, r, key)
			run(t, r, key)
			completeDownload(t, base)
			run(t, r, key)

			got := get(t, base, key, &v1alpha1.TenantRestore{})
			if got.Status.Phase != v1alpha1.RestorePhaseFailed || got.Status.Conditions[0].Reason != tc.reason {
				t.Fatalf("expected failure %s, got %+v", tc.reason, got.Status)
			}

			if err := base.Get(context.Background(), client.ObjectKey{Name: "acme-rebuilt"}, &corev1.Namespace{}); !apierrors.IsNotFound(err) {
				t.Fatalf("no namespace must be created: %v", err)
			}
		})
	}
}
