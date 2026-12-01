// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package webhooks_test

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	jsonpatch "github.com/evanphx/json-patch/v5"
	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
	"github.com/projectcapsule/capsule-addon-velero/internal/webhooks"
)

func addonObject(labels, annotations map[string]string) map[string]any {
	md := map[string]any{"name": "nightly", "namespace": "acme-prod"}

	if labels != nil {
		md["labels"] = labels
	}

	if annotations != nil {
		md["annotations"] = annotations
	}

	return map[string]any{
		"apiVersion": "backup.capsule.clastix.io/v1alpha1",
		"kind":       "TenantBackup",
		"metadata":   md,
	}
}

func requesterJSON(user string) string {
	return `{"username":"` + user + `"}`
}

func TestRequesterMutator(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		op          admissionv1.Operation
		annotations map[string]string
		patched     bool
	}{
		"create without annotations":  {op: admissionv1.Create, patched: true},
		"create overwrites a forgery": {op: admissionv1.Create, annotations: map[string]string{meta.RequesterAnnotation: requesterJSON("root"), "keep": "me"}, patched: true},
		"update is untouched":         {op: admissionv1.Update, annotations: map[string]string{meta.RequesterAnnotation: requesterJSON("root")}},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := &webhooks.RequesterMutator{Env: newEnv(t, nil)}
			req := request(t, tc.op, "acme-prod", "nightly", "alice", addonObject(nil, tc.annotations), nil)

			resp := h.Handle(context.Background(), req)
			assertResponse(t, resp, true)

			if !tc.patched {
				if len(resp.Patches) > 0 {
					t.Fatalf("unexpected patches: %v", resp.Patches)
				}

				return
			}

			ops, err := json.Marshal(resp.Patches)
			if err != nil {
				t.Fatal(err)
			}

			patch, err := jsonpatch.DecodePatch(ops)
			if err != nil {
				t.Fatal(err)
			}

			out, err := patch.Apply(req.Object.Raw)
			if err != nil {
				t.Fatal(err)
			}

			u := &unstructured.Unstructured{}
			if err = u.UnmarshalJSON(out); err != nil {
				t.Fatal(err)
			}

			r, err := meta.GetRequester(u)
			if err != nil {
				t.Fatal(err)
			}

			if r.Username != "alice" || r.UID != "alice-uid" || len(r.Groups) != 2 {
				t.Fatalf("unexpected requester: %+v", r)
			}

			for k, v := range tc.annotations {
				if k != meta.RequesterAnnotation && u.GetAnnotations()[k] != v {
					t.Fatalf("annotation %s lost", k)
				}
			}
		})
	}
}

func TestMetadataValidator(t *testing.T) {
	t.Parallel()

	owned := map[string]string{meta.RequesterAnnotation: requesterJSON("alice")}
	with := func(base map[string]string, k, v string) map[string]string {
		out := maps.Clone(base)
		if out == nil {
			out = map[string]string{}
		}

		out[k] = v

		return out
	}

	cases := map[string]struct {
		op      admissionv1.Operation
		user    string
		obj     map[string]any
		old     map[string]any
		allowed bool
	}{
		"create with the requester annotation": {
			op: admissionv1.Create, user: "alice", obj: addonObject(nil, owned), allowed: true,
		},
		"create with a forged requester": {
			op: admissionv1.Create, user: "alice", obj: addonObject(nil, map[string]string{meta.RequesterAnnotation: requesterJSON("root")}),
		},
		"create without requester": {
			op: admissionv1.Create, user: "alice", obj: addonObject(nil, nil),
		},
		"create with a protected label": {
			op: admissionv1.Create, user: "alice", obj: addonObject(map[string]string{meta.TenantLabel: "beta"}, owned),
		},
		"create with a protected annotation": {
			op: admissionv1.Create, user: "alice", obj: addonObject(nil, with(owned, meta.VeleroBackupAnnotation, "beta-backup")),
		},
		"create with unrelated metadata": {
			op: admissionv1.Create, user: "alice", obj: addonObject(map[string]string{"team": "a"}, with(owned, "note", "x")), allowed: true,
		},
		"update changing the requester": {
			op: admissionv1.Update, user: "alice", obj: addonObject(nil, map[string]string{meta.RequesterAnnotation: requesterJSON("bob")}), old: addonObject(nil, owned),
		},
		"update removing the requester": {
			op: admissionv1.Update, user: "alice", obj: addonObject(nil, map[string]string{}), old: addonObject(nil, owned),
		},
		"update adding a protected label": {
			op: admissionv1.Update, user: "alice", obj: addonObject(map[string]string{meta.OriginKindLabel: "TenantSchedule"}, owned), old: addonObject(nil, owned),
		},
		"update changing a protected label": {
			op:   admissionv1.Update,
			user: "alice",
			obj:  addonObject(map[string]string{meta.TenantLabel: "beta"}, owned),
			old:  addonObject(map[string]string{meta.TenantLabel: "acme"}, owned),
		},
		"update changing an unrelated label": {
			op:      admissionv1.Update,
			user:    "alice",
			obj:     addonObject(map[string]string{"team": "b", meta.TenantLabel: "acme"}, owned),
			old:     addonObject(map[string]string{"team": "a", meta.TenantLabel: "acme"}, owned),
			allowed: true,
		},
		"controller creates mirrors": {
			op: admissionv1.Create, user: controllerUser,
			obj:     addonObject(map[string]string{meta.TenantLabel: "acme"}, map[string]string{meta.VeleroBackupAnnotation: "x"}),
			allowed: true,
		},
		"delete is not checked": {op: admissionv1.Delete, user: "alice", old: addonObject(nil, owned), allowed: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := &webhooks.MetadataValidator{Env: newEnv(t, nil)}

			var obj, old any
			if tc.obj != nil {
				obj = tc.obj
			}

			if tc.old != nil {
				old = tc.old
			}

			assertResponse(t, h.Handle(context.Background(), request(t, tc.op, "acme-prod", "nightly", tc.user, obj, old)), tc.allowed)
		})
	}
}
