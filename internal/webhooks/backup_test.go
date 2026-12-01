// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks_test

import (
	"context"
	"testing"
	"time"

	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/webhooks"
)

func tenantBackup(namespace string, spec v1alpha1.TenantBackupSpec) *v1alpha1.TenantBackup {
	return &v1alpha1.TenantBackup{
		TypeMeta:   metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: "TenantBackup"},
		ObjectMeta: metav1.ObjectMeta{Name: "manual", Namespace: namespace},
		Spec:       spec,
	}
}

func TestTenantBackupValidator(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		op        admissionv1.Operation
		user      string
		namespace string
		spec      v1alpha1.TenantBackupSpec
		grants    []grant
		allowed   bool
	}{
		"own namespace with defaults": {user: "alice", namespace: "acme-prod", allowed: true},
		"namespace outside tenants":   {user: "alice", namespace: "platform"},
		"tenant without policy":       {user: "carol", namespace: "gamma-prod"},
		"namespace of another tenant": {
			user: "alice", namespace: "acme-prod",
			spec:   v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-prod", "beta-prod"}},
			grants: []grant{{"alice", "create", group, "tenantbackups", "", "beta-prod"}},
		},
		"other tenant reaching into acme": {
			user: "bob", namespace: "beta-prod",
			spec:   v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-prod"}},
			grants: []grant{{"bob", "create", group, "tenantbackups", "", "acme-prod"}},
		},
		"other namespace of the tenant without rights": {
			user: "alice", namespace: "acme-prod",
			spec: v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-prod", "acme-dev"}},
		},
		"other namespace of the tenant with rights": {
			user: "alice", namespace: "acme-prod",
			spec:    v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-prod", "acme-dev"}},
			grants:  []grant{{"alice", "create", group, "tenantbackups", "", "acme-dev"}},
			allowed: true,
		},
		"retention above the class maximum": {
			user: "alice", namespace: "acme-prod",
			spec: v1alpha1.TenantBackupSpec{TTL: &metav1.Duration{Duration: 10000 * time.Hour}},
		},
		"widening secrets without the role": {
			user: "alice", namespace: "acme-prod",
			spec: v1alpha1.TenantBackupSpec{SecretsMode: v1alpha1.SecretsModeInclude},
		},
		"widening secrets with the role": {
			user: "alice", namespace: "acme-prod",
			spec:    v1alpha1.TenantBackupSpec{SecretsMode: v1alpha1.SecretsModeInclude},
			grants:  []grant{{"alice", "widen", group, "tenantbackups", "secrets", "acme-prod"}},
			allowed: true,
		},
		"widening secrets granted in another namespace only": {
			user: "alice", namespace: "acme-prod",
			spec:   v1alpha1.TenantBackupSpec{SecretsMode: v1alpha1.SecretsModeInclude},
			grants: []grant{{"alice", "widen", group, "tenantbackups", "secrets", "acme-dev"}},
		},
		"narrowing secrets needs nothing": {
			user: "alice", namespace: "acme-prod",
			spec:    v1alpha1.TenantBackupSpec{SecretsMode: v1alpha1.SecretsModeExclude},
			allowed: true,
		},
		"updates are not checked": {
			op: admissionv1.Update, user: "alice", namespace: "acme-prod",
			spec:    v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"beta-prod"}},
			allowed: true,
		},
		"controller mirrors are not checked": {
			user: controllerUser, namespace: "acme-prod",
			spec:    v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-prod"}, TTL: &metav1.Duration{Duration: 10000 * time.Hour}},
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

			h := &webhooks.TenantBackupValidator{Env: newEnv(t, tc.grants)}
			obj := tenantBackup(tc.namespace, tc.spec)

			var old any
			if op == admissionv1.Update {
				old = obj
			}

			assertResponse(t, h.Handle(context.Background(), request(t, op, tc.namespace, obj.Name, tc.user, obj, old)), tc.allowed)
		})
	}
}

func tenantSchedule(namespace, cron string, template v1alpha1.TenantBackupSpec) *v1alpha1.TenantSchedule {
	return &v1alpha1.TenantSchedule{
		TypeMeta:   metav1.TypeMeta{APIVersion: v1alpha1.GroupVersion.String(), Kind: "TenantSchedule"},
		ObjectMeta: metav1.ObjectMeta{Name: "daily", Namespace: namespace},
		Spec:       v1alpha1.TenantScheduleSpec{Schedule: cron, Template: template},
	}
}

func TestTenantScheduleValidator(t *testing.T) {
	t.Parallel()

	// acme already uses its two schedules, in two different namespaces.
	full := []client.Object{
		tenantSchedule("acme-prod", "0 2 * * *", v1alpha1.TenantBackupSpec{}),
		tenantSchedule("acme-dev", "0 3 * * *", v1alpha1.TenantBackupSpec{}),
	}

	cases := map[string]struct {
		op        admissionv1.Operation
		user      string
		namespace string
		cron      string
		template  v1alpha1.TenantBackupSpec
		existing  []client.Object
		grants    []grant
		allowed   bool
	}{
		"daily":           {user: "alice", namespace: "acme-prod", cron: "0 2 * * *", allowed: true},
		"invalid cron":    {user: "alice", namespace: "acme-prod", cron: "not a cron"},
		"too frequent":    {user: "alice", namespace: "acme-prod", cron: "*/5 * * * *"},
		"hourly is fine":  {user: "alice", namespace: "acme-prod", cron: "@every 1h", allowed: true},
		"no policy":       {user: "carol", namespace: "gamma-prod", cron: "0 2 * * *"},
		"outside tenants": {user: "alice", namespace: "platform", cron: "0 2 * * *"},
		"third schedule of the tenant": {
			user: "alice", namespace: "acme-prod", cron: "0 4 * * *", existing: full,
		},
		"update of an existing schedule is not counted": {
			op: admissionv1.Update, user: "alice", namespace: "acme-prod", cron: "0 5 * * *", existing: full, allowed: true,
		},
		"update to a too frequent schedule": {
			op: admissionv1.Update, user: "alice", namespace: "acme-prod", cron: "*/10 * * * *", existing: full,
		},
		"other tenants do not count": {
			user: "bob", namespace: "beta-prod", cron: "0 4 * * *", existing: full, allowed: true,
		},
		"template reaching another namespace without rights": {
			user: "alice", namespace: "acme-prod", cron: "0 2 * * *",
			template: v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-dev"}},
		},
		"template reaching another namespace with rights": {
			user: "alice", namespace: "acme-prod", cron: "0 2 * * *",
			template: v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"acme-dev"}},
			grants:   []grant{{"alice", "create", group, "tenantschedules", "", "acme-dev"}},
			allowed:  true,
		},
		"template reaching another tenant": {
			user: "alice", namespace: "acme-prod", cron: "0 2 * * *",
			template: v1alpha1.TenantBackupSpec{IncludedNamespaces: []string{"beta-prod"}},
			grants:   []grant{{"alice", "create", group, "tenantschedules", "", "beta-prod"}},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			op := tc.op
			if op == "" {
				op = admissionv1.Create
			}

			h := &webhooks.TenantScheduleValidator{Env: newEnv(t, tc.grants, tc.existing...)}
			obj := tenantSchedule(tc.namespace, tc.cron, tc.template)

			var old any
			if op == admissionv1.Update {
				old = tenantSchedule(tc.namespace, "0 2 * * *", v1alpha1.TenantBackupSpec{})
			}

			assertResponse(t, h.Handle(context.Background(), request(t, op, tc.namespace, obj.Name, tc.user, obj, old)), tc.allowed)
		})
	}
}
