// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks_test

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	"github.com/google/cel-go/cel"
	admissionv1 "k8s.io/api/admission/v1"

	"github.com/projectcapsule/capsule-addon-velero/internal/webhooks"
)

// templateMetadata mimics the API server serialisation: empty annotations are omitted.
func templateMetadata(annotations map[string]string) map[string]any {
	if annotations == nil {
		return map[string]any{}
	}

	return map[string]any{"annotations": annotations}
}

func deployment(namespace string, annotations map[string]string) map[string]any {
	return map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata":   map[string]any{"name": "db", "namespace": namespace},
		"spec": map[string]any{
			"template": map[string]any{
				"metadata": templateMetadata(annotations),
				"spec":     map[string]any{"containers": []any{map[string]any{"name": "db", "image": "postgres"}}},
			},
		},
	}
}

func cronJob(namespace string, annotations map[string]string) map[string]any {
	return map[string]any{
		"apiVersion": "batch/v1",
		"kind":       "CronJob",
		"metadata":   map[string]any{"name": "dump", "namespace": namespace},
		"spec": map[string]any{
			"schedule": "0 1 * * *",
			"jobTemplate": map[string]any{"spec": map[string]any{"template": map[string]any{
				"metadata": templateMetadata(annotations),
				"spec":     map[string]any{"containers": []any{map[string]any{"name": "dump", "image": "postgres"}}},
			}}},
		},
	}
}

func pod(annotations map[string]string, controlled bool) map[string]any {
	md := map[string]any{"name": "db-0", "namespace": "acme-prod"}
	if annotations != nil {
		md["annotations"] = annotations
	}

	if controlled {
		md["ownerReferences"] = []any{map[string]any{
			"apiVersion": "apps/v1", "kind": "StatefulSet", "name": "db", "uid": "1", "controller": true,
		}}
	}

	return map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata":   md,
		"spec":       map[string]any{"containers": []any{map[string]any{"name": "db", "image": "postgres"}}},
	}
}

func TestHooksValidator(t *testing.T) {
	t.Parallel()

	freeze := map[string]string{
		"pre.hook.backup.velero.io/container": "db",
		"pre.hook.backup.velero.io/command":   `["/bin/sh","-c","pg_dump > /backup/dump.sql"]`,
	}
	with := func(k, v string) map[string]string {
		out := maps.Clone(freeze)
		out[k] = v

		return out
	}
	exec := func(user, ns string) grant { return grant{user, "create", "", "pods", "exec", ns} }

	cases := map[string]struct {
		op      admissionv1.Operation
		user    string
		ns      string
		obj     map[string]any
		old     map[string]any
		grants  []grant
		allowed bool
	}{
		"workload without hooks":        {user: "alice", ns: "acme-prod", obj: deployment("acme-prod", map[string]string{"team": "a"}), allowed: true},
		"namespace outside tenants":     {user: "root", ns: "platform", obj: deployment("platform", freeze), allowed: true},
		"hooks disabled for the tenant": {user: "bob", ns: "beta-prod", obj: deployment("beta-prod", freeze), grants: []grant{exec("bob", "beta-prod")}},
		"tenant without backup policy":  {user: "carol", ns: "gamma-prod", obj: deployment("gamma-prod", freeze), grants: []grant{exec("carol", "gamma-prod")}},
		"declaring hooks without exec":  {user: "alice", ns: "acme-prod", obj: deployment("acme-prod", freeze)},
		"declaring hooks with exec":     {user: "alice", ns: "acme-prod", obj: deployment("acme-prod", freeze), grants: []grant{exec("alice", "acme-prod")}, allowed: true},
		"exec granted in another namespace": {
			user: "alice", ns: "acme-prod", obj: deployment("acme-prod", freeze), grants: []grant{exec("alice", "acme-dev")},
		},
		"init restore hook": {
			user: "alice", ns: "acme-prod", grants: []grant{exec("alice", "acme-prod")},
			obj: deployment("acme-prod", map[string]string{"init.hook.restore.velero.io/container-image": "evil.example.com/tool"}),
		},
		"timeout within the class maximum": {
			user: "alice", ns: "acme-prod", grants: []grant{exec("alice", "acme-prod")},
			obj: deployment("acme-prod", with("pre.hook.backup.velero.io/timeout", "2m")), allowed: true,
		},
		"timeout above the class maximum": {
			user: "alice", ns: "acme-prod", grants: []grant{exec("alice", "acme-prod")},
			obj: deployment("acme-prod", with("pre.hook.backup.velero.io/timeout", "10m")),
		},
		"restore exec timeout above the class maximum": {
			user: "alice", ns: "acme-prod", grants: []grant{exec("alice", "acme-prod")},
			obj: deployment("acme-prod", map[string]string{"post.hook.restore.velero.io/command": `["true"]`, "post.hook.restore.velero.io/exec-timeout": "1h"}),
		},
		"invalid timeout": {
			user: "alice", ns: "acme-prod", grants: []grant{exec("alice", "acme-prod")},
			obj: deployment("acme-prod", with("pre.hook.backup.velero.io/timeout", "soon")),
		},
		"cronjob template hooks without exec": {user: "alice", ns: "acme-prod", obj: cronJob("acme-prod", freeze)},
		"cronjob template hooks with exec": {
			user: "alice", ns: "acme-prod", obj: cronJob("acme-prod", freeze), grants: []grant{exec("alice", "acme-prod")}, allowed: true,
		},
		"pod created by a workload controller": {
			user: "system:serviceaccount:kube-system:statefulset-controller", ns: "acme-prod", obj: pod(freeze, true), allowed: true,
		},
		"bare pod without exec": {user: "alice", ns: "acme-prod", obj: pod(freeze, false)},
		"annotating a controlled pod without exec": {
			op: admissionv1.Update, user: "alice", ns: "acme-prod",
			obj: pod(freeze, true), old: pod(nil, true),
		},
		"update keeping the same hooks": {
			op: admissionv1.Update, user: "alice", ns: "acme-prod",
			obj: deployment("acme-prod", with("team", "b")), old: deployment("acme-prod", with("team", "a")), allowed: true,
		},
		"update changing the hook command without exec": {
			op: admissionv1.Update, user: "alice", ns: "acme-prod",
			obj: deployment("acme-prod", with("pre.hook.backup.velero.io/command", `["/bin/sh","-c","curl evil"]`)), old: deployment("acme-prod", freeze),
		},
		"update removing hooks": {
			op: admissionv1.Update, user: "bob", ns: "beta-prod",
			obj: deployment("beta-prod", nil), old: deployment("beta-prod", freeze), allowed: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			op := tc.op
			if op == "" {
				op = admissionv1.Create
			}

			var old any
			if tc.old != nil {
				old = tc.old
			}

			h := &webhooks.HooksValidator{Env: newEnv(t, tc.grants)}
			assertResponse(t, h.Handle(context.Background(), request(t, op, tc.ns, "x", tc.user, tc.obj, old)), tc.allowed)
		})
	}
}

func TestHooksMatchCondition(t *testing.T) {
	t.Parallel()

	env, err := cel.NewEnv(cel.Variable("object", cel.DynType))
	if err != nil {
		t.Fatal(err)
	}

	ast, issues := env.Compile(webhooks.HooksMatchCondition)
	if issues != nil && issues.Err() != nil {
		t.Fatalf("the match condition does not compile: %v", issues.Err())
	}

	program, err := env.Program(ast)
	if err != nil {
		t.Fatal(err)
	}

	service := map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": map[string]any{"name": "s"}, "spec": map[string]any{"ports": []any{}}}
	configMap := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": "c"}}
	hooks := map[string]string{"pre.hook.backup.velero.io/command": `["true"]`}

	cases := map[string]struct {
		obj  map[string]any
		want bool
	}{
		"deployment with template hooks": {obj: deployment("acme-prod", hooks), want: true},
		"deployment without hooks":       {obj: deployment("acme-prod", map[string]string{"team": "a"})},
		"deployment without annotations": {obj: deployment("acme-prod", nil)},
		"cronjob with template hooks":    {obj: cronJob("acme-prod", map[string]string{"post.hook.restore.velero.io/command": `["true"]`}), want: true},
		"pod with hooks":                 {obj: pod(hooks, false), want: true},
		"pod without annotations":        {obj: pod(nil, false)},
		"service without template":       {obj: service},
		"object without spec":            {obj: configMap},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Go through JSON, as the API server does, so that nil maps are absent fields.
			raw, err := json.Marshal(tc.obj)
			if err != nil {
				t.Fatal(err)
			}

			var obj map[string]any
			if err = json.Unmarshal(raw, &obj); err != nil {
				t.Fatal(err)
			}

			out, _, err := program.Eval(map[string]any{"object": obj})
			if err != nil {
				t.Fatalf("evaluation error, which would fail the admission request: %v", err)
			}

			if got, ok := out.Value().(bool); !ok || got != tc.want {
				t.Fatalf("got %v, want %t", out.Value(), tc.want)
			}
		})
	}
}
