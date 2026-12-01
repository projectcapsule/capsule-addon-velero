// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks_test

import (
	"context"
	"testing"

	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/webhooks"
)

func tenantRestore(namespace string, spec v1alpha1.TenantRestoreSpec) *v1alpha1.TenantRestore {
	return &v1alpha1.TenantRestore{
		TypeMeta:   metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: "TenantRestore"},
		ObjectMeta: metav1.ObjectMeta{Name: "restore", Namespace: namespace},
		Spec:       spec,
	}
}

func fromBackup(name, namespace string) v1alpha1.RestoreSource {
	return v1alpha1.RestoreSource{Backup: &v1alpha1.BackupReference{Name: name, Namespace: namespace}}
}

func fromTransfer(name string) v1alpha1.RestoreSource {
	return v1alpha1.RestoreSource{Transfer: &v1alpha1.TransferReference{Name: name, Namespace: "acme-prod"}}
}

func TestTenantRestoreValidator(t *testing.T) {
	t.Parallel()

	restoreIn := func(user, ns string) grant { return grant{user, "create", group, "tenantrestores", "", ns} }
	overwriteIn := func(user, ns string) grant { return grant{user, "overwrite", group, "tenantrestores", "", ns} }
	acceptIn := func(user, ns string) grant { return grant{user, "accept", group, "tenantbackuptransfers", "", ns} }
	intoBeta := map[string]string{"acme-prod": "beta-prod"}

	cases := map[string]struct {
		op        admissionv1.Operation
		user      string
		namespace string
		spec      v1alpha1.TenantRestoreSpec
		grants    []grant
		allowed   bool
	}{
		"same namespace": {
			user: "alice", namespace: "acme-prod",
			spec:    v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", "")},
			grants:  []grant{restoreIn("alice", "acme-prod")},
			allowed: true,
		},
		"same namespace without restore rights on the target": {
			user: "alice", namespace: "acme-prod",
			spec: v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", "")},
		},
		"namespace outside tenants": {
			user: "alice", namespace: "platform",
			spec: v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", "acme-prod")},
		},
		"tenant without policy": {
			user: "carol", namespace: "gamma-prod",
			spec: v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", "acme-prod")},
		},
		"backup of another tenant": {
			user: "bob", namespace: "beta-prod",
			spec: v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", "acme-prod"), NamespaceMapping: intoBeta},
			grants: []grant{
				{"bob", "get", group, "tenantbackups", "", "acme-prod"},
				restoreIn("bob", "beta-prod"),
			},
		},
		"backup in another namespace of the tenant without read rights": {
			user: "alice", namespace: "acme-dev",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", "acme-prod"), NamespaceMapping: map[string]string{"acme-prod": "acme-dev"}},
			grants: []grant{restoreIn("alice", "acme-dev")},
		},
		"backup in another namespace of the tenant with read rights": {
			user: "alice", namespace: "acme-dev",
			spec: v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", "acme-prod"), NamespaceMapping: map[string]string{"acme-prod": "acme-dev"}},
			grants: []grant{
				{"alice", "get", group, "tenantbackups", "", "acme-prod"},
				restoreIn("alice", "acme-dev"),
			},
			allowed: true,
		},
		"missing backup": {
			user: "alice", namespace: "acme-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromBackup("ghost", "")},
			grants: []grant{restoreIn("alice", "acme-prod")},
		},
		"backup in progress": {
			user: "alice", namespace: "acme-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromBackup("running", "")},
			grants: []grant{restoreIn("alice", "acme-prod")},
		},
		"mapping into another tenant": {
			user: "alice", namespace: "acme-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", ""), NamespaceMapping: intoBeta},
			grants: []grant{restoreIn("alice", "acme-prod"), restoreIn("alice", "beta-prod")},
		},
		"mapping into a namespace created later": {
			user: "alice", namespace: "acme-prod",
			spec:    v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", ""), NamespaceMapping: map[string]string{"acme-prod": "acme-restored"}},
			allowed: true,
		},
		"mapping into a new namespace by a non-owner": {
			user: "dave", namespace: "acme-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", ""), NamespaceMapping: map[string]string{"acme-prod": "acme-restored"}},
			grants: []grant{restoreIn("dave", "acme-prod")},
		},
		"mapping a namespace outside the backup": {
			user: "alice", namespace: "acme-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", ""), NamespaceMapping: map[string]string{"acme-dev": "acme-restored"}},
			grants: []grant{restoreIn("alice", "acme-prod")},
		},
		"included namespace outside the backup": {
			user: "alice", namespace: "acme-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", ""), IncludedNamespaces: []string{"acme-dev"}},
			grants: []grant{restoreIn("alice", "acme-prod"), restoreIn("alice", "acme-dev")},
		},
		"overwrite without the role": {
			user: "alice", namespace: "acme-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", ""), ExistingResourcePolicy: v1alpha1.ExistingResourcePolicyUpdate},
			grants: []grant{restoreIn("alice", "acme-prod")},
		},
		"overwrite with the role": {
			user: "alice", namespace: "acme-prod",
			spec:    v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", ""), ExistingResourcePolicy: v1alpha1.ExistingResourcePolicyUpdate},
			grants:  []grant{restoreIn("alice", "acme-prod"), overwriteIn("alice", "acme-prod")},
			allowed: true,
		},
		"transfer accepted by the receiving owner": {
			user: "bob", namespace: "beta-prod",
			spec:    v1alpha1.TenantRestoreSpec{Source: fromTransfer("offer-beta"), NamespaceMapping: intoBeta},
			grants:  []grant{acceptIn("bob", "beta-prod"), restoreIn("bob", "beta-prod")},
			allowed: true,
		},
		"transfer accepted by a non-owner": {
			user: "dave", namespace: "beta-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromTransfer("offer-beta"), NamespaceMapping: intoBeta},
			grants: []grant{acceptIn("dave", "beta-prod"), restoreIn("dave", "beta-prod")},
		},
		"transfer accepted by an owner without the accept role": {
			user: "bob", namespace: "beta-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromTransfer("offer-beta"), NamespaceMapping: intoBeta},
			grants: []grant{restoreIn("bob", "beta-prod")},
		},
		"transfer not offered yet": {
			user: "bob", namespace: "beta-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromTransfer("pending-beta"), NamespaceMapping: intoBeta},
			grants: []grant{acceptIn("bob", "beta-prod"), restoreIn("bob", "beta-prod")},
		},
		"transfer offered to another tenant": {
			user: "bob", namespace: "beta-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromTransfer("offer-gamma"), NamespaceMapping: intoBeta},
			grants: []grant{acceptIn("bob", "beta-prod"), restoreIn("bob", "beta-prod")},
		},
		"transfer restored into the source tenant namespaces": {
			user: "bob", namespace: "beta-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromTransfer("offer-beta")},
			grants: []grant{acceptIn("bob", "beta-prod"), restoreIn("bob", "beta-prod"), restoreIn("bob", "acme-prod")},
		},
		"missing transfer": {
			user: "bob", namespace: "beta-prod",
			spec:   v1alpha1.TenantRestoreSpec{Source: fromTransfer("ghost"), NamespaceMapping: intoBeta},
			grants: []grant{acceptIn("bob", "beta-prod"), restoreIn("bob", "beta-prod")},
		},
		"no source": {
			user: "alice", namespace: "acme-prod",
			grants: []grant{restoreIn("alice", "acme-prod")},
		},
		"updates are not checked": {
			op: admissionv1.Update, user: "alice", namespace: "acme-prod",
			spec:    v1alpha1.TenantRestoreSpec{Source: fromBackup("nightly", "beta-prod")},
			allowed: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			op := tc.op
			if op == "" {
				op = admissionv1.Create
			}

			h := &webhooks.TenantRestoreValidator{Env: newEnv(t, tc.grants)}
			obj := tenantRestore(tc.namespace, tc.spec)

			var old any
			if op == admissionv1.Update {
				old = obj
			}

			assertResponse(t, h.Handle(context.Background(), request(t, op, tc.namespace, obj.Name, tc.user, obj, old)), tc.allowed)
		})
	}
}

func TestTransferValidator(t *testing.T) {
	t.Parallel()

	offer := func(backupName, target string) *v1alpha1.TenantBackupTransfer {
		return &v1alpha1.TenantBackupTransfer{
			TypeMeta:   metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: "TenantBackupTransfer"},
			ObjectMeta: metav1.ObjectMeta{Name: "offer", Namespace: "acme-prod"},
			Spec:       v1alpha1.TenantBackupTransferSpec{BackupName: backupName, TargetTenant: target},
		}
	}

	cases := map[string]struct {
		op        admissionv1.Operation
		user      string
		namespace string
		obj       *v1alpha1.TenantBackupTransfer
		allowed   bool
	}{
		"owner offers to another tenant": {user: "alice", namespace: "acme-prod", obj: offer("nightly", "beta"), allowed: true},
		"non-owner of the source":        {user: "bob", namespace: "acme-prod", obj: offer("nightly", "beta")},
		"transfer to itself":             {user: "alice", namespace: "acme-prod", obj: offer("nightly", "acme")},
		"unknown target tenant":          {user: "alice", namespace: "acme-prod", obj: offer("nightly", "ghost")},
		"missing backup":                 {user: "alice", namespace: "acme-prod", obj: offer("ghost", "beta")},
		"backup of another namespace":    {user: "bob", namespace: "beta-prod", obj: offer("nightly", "acme")},
		"namespace outside tenants":      {user: "alice", namespace: "platform", obj: offer("nightly", "beta")},
		"updates are not checked":        {op: admissionv1.Update, user: "bob", namespace: "acme-prod", obj: offer("nightly", "acme"), allowed: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			op := tc.op
			if op == "" {
				op = admissionv1.Create
			}

			tc.obj.Namespace = tc.namespace

			var old any
			if op == admissionv1.Update {
				old = tc.obj
			}

			h := &webhooks.TransferValidator{Env: newEnv(t, nil)}
			assertResponse(t, h.Handle(context.Background(), request(t, op, tc.namespace, tc.obj.Name, tc.user, tc.obj, old)), tc.allowed)
		})
	}
}
