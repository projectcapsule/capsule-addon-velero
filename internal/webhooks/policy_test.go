// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks_test

import (
	"context"
	"testing"
	"time"

	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/webhooks"
)

func policyRequest(name string, mutate func(*v1alpha1.TenantBackupPolicy)) *v1alpha1.TenantBackupPolicy {
	p := tenantPolicy(name, mutate)
	p.TypeMeta = metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: "TenantBackupPolicy"}

	return p
}

func bringYourOwn(endpoint, secretNamespace string) func(*v1alpha1.TenantBackupPolicy) {
	return func(p *v1alpha1.TenantBackupPolicy) {
		p.Spec.Storage.Mode = v1alpha1.StorageModeBringYourOwn
		p.Spec.Storage.BringYourOwn = &v1alpha1.BringYourOwnStorage{
			Endpoint:             endpoint,
			Bucket:               "acme-backups",
			CredentialsSecretRef: v1alpha1.TenantSecretKeyReference{Namespace: secretNamespace, Name: "s3-credentials"},
		}
	}
}

func TestTenantPolicyValidator(t *testing.T) {
	t.Parallel()

	admin := grant{"root", "create", group, "tenantbackupclasses", "", ""}
	readSecret := func(user, ns string) grant { return grant{user, "get", "", "secrets", "", ns} }

	cases := map[string]struct {
		op      admissionv1.Operation
		user    string
		name    string
		mutate  func(*v1alpha1.TenantBackupPolicy)
		grants  []grant
		allowed bool
	}{
		"owner creates the policy":  {user: "alice", name: "acme", allowed: true},
		"owner updates the policy":  {op: admissionv1.Update, user: "alice", name: "acme", allowed: true},
		"owner of another tenant":   {user: "bob", name: "acme"},
		"tenant user, not an owner": {user: "dave", name: "acme"},
		"platform admin, any tenant": {
			user: "root", name: "beta", grants: []grant{admin}, allowed: true,
		},
		"policy for a missing tenant": {user: "root", name: "ghost", grants: []grant{admin}},
		"admin deletes the policy of a missing tenant": {
			op: admissionv1.Delete, user: "root", name: "ghost", grants: []grant{admin}, allowed: true,
		},
		"owner deletes the policy of a missing tenant": {op: admissionv1.Delete, user: "alice", name: "ghost"},
		"owner deletes the policy":                     {op: admissionv1.Delete, user: "alice", name: "acme", allowed: true},
		"other owner deletes the policy":               {op: admissionv1.Delete, user: "bob", name: "acme"},
		"missing class": {
			user: "alice", name: "acme",
			mutate: func(p *v1alpha1.TenantBackupPolicy) { p.Spec.ClassName = "platinum" },
		},
		"retention above the class maximum": {
			user: "alice", name: "acme",
			mutate: func(p *v1alpha1.TenantBackupPolicy) { p.Spec.Retention = &metav1.Duration{Duration: 10000 * time.Hour} },
		},
		"storage mode not allowed": {
			user: "alice", name: "acme",
			mutate: func(p *v1alpha1.TenantBackupPolicy) { p.Spec.Storage.Mode = v1alpha1.StorageModeOpenStack },
		},
		"bring your own on a private network": {
			user: "alice", name: "acme",
			mutate: bringYourOwn("https://s3.internal.example", "acme-prod"),
			grants: []grant{readSecret("alice", "acme-prod")},
		},
		"bring your own over plain http": {
			user: "alice", name: "acme",
			mutate: bringYourOwn("http://s3.public.example", "acme-prod"),
			grants: []grant{readSecret("alice", "acme-prod")},
		},
		"bring your own without reading the credentials": {
			user: "alice", name: "acme",
			mutate: bringYourOwn("https://s3.public.example", "acme-prod"),
		},
		"bring your own with readable credentials": {
			user: "alice", name: "acme",
			mutate:  bringYourOwn("https://s3.public.example", "acme-prod"),
			grants:  []grant{readSecret("alice", "acme-prod")},
			allowed: true,
		},
		"bring your own with credentials of another tenant": {
			user: "alice", name: "acme",
			mutate: bringYourOwn("https://s3.public.example", "beta-prod"),
			grants: []grant{readSecret("alice", "beta-prod")},
		},
		"controller is not checked": {user: controllerUser, name: "ghost", allowed: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			op := tc.op
			if op == "" {
				op = admissionv1.Create
			}

			h := &webhooks.TenantPolicyValidator{Env: newEnv(t, tc.grants), NewChecker: staticChecker}
			p := policyRequest(tc.name, tc.mutate)

			var obj, old any

			switch op {
			case admissionv1.Delete:
				old = p
			case admissionv1.Update:
				obj, old = p, policyRequest(tc.name, nil)
			default:
				obj = p
			}

			assertResponse(t, h.Handle(context.Background(), request(t, op, "", tc.name, tc.user, obj, old)), tc.allowed)
		})
	}
}
