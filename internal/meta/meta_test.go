// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package meta_test

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/meta"
)

func TestNames(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", 63)

	if n := meta.VeleroName(long, "ns", long, "uid"); len(n) > 63 {
		t.Fatalf("velero name too long: %d", len(n))
	}

	// Velero appends "-YYYYMMDDhhmmss" to scheduled backups.
	if n := meta.ScheduleVeleroName(long, "ns", long); len(n)+15 > 63 {
		t.Fatalf("schedule name leaves no room for the timestamp: %d", len(n))
	}

	if meta.VeleroName("t", "a", "b", "1") == meta.VeleroName("t", "c", "b", "1") {
		t.Fatal("names must depend on the namespace")
	}

	if meta.VeleroName("t", "a", "b", "1") == meta.VeleroName("t", "a", "b", "2") {
		t.Fatal("names must depend on the incarnation of the object")
	}
}

func TestScope(t *testing.T) {
	t.Parallel()

	s := meta.Scope([]string{"b", "a", "b"})
	if s != "a,b" {
		t.Fatalf("got %q", s)
	}

	parsed := meta.ParseScope(s + ", ,c")
	if len(parsed) != 3 {
		t.Fatalf("got %v", parsed)
	}
}

func TestRequester(t *testing.T) {
	t.Parallel()

	obj := &v1alpha1.TenantBackup{ObjectMeta: metav1.ObjectMeta{Name: "x"}}

	if _, err := meta.GetRequester(obj); err == nil {
		t.Fatal("missing requester must fail")
	}

	if err := meta.SetRequester(obj, v1alpha1.Requester{Username: "alice", Groups: []string{"projectcapsule.dev"}}); err != nil {
		t.Fatal(err)
	}

	r, err := meta.GetRequester(obj)
	if err != nil || r.Username != "alice" || len(r.Groups) != 1 {
		t.Fatalf("unexpected requester %+v, %v", r, err)
	}
}
