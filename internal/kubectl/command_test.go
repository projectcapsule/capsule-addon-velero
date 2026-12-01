// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/cli-runtime/pkg/genericiooptions"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/kubectl"
)

// run executes the command tree against a fake client, in namespace acme-prod.
func run(t *testing.T, c client.Client, args ...string) (string, error) {
	t.Helper()

	var out, errOut bytes.Buffer

	o := &kubectl.Options{
		Streams:      genericiooptions.IOStreams{Out: &out, ErrOut: &errOut},
		Scheme:       kubectl.NewScheme(),
		NewClient:    func() (client.Client, error) { return c, nil },
		Namespace:    func() (string, error) { return "acme-prod", nil },
		Now:          func() time.Time { return now },
		PollInterval: time.Millisecond,
	}

	cmd := kubectl.NewRootCommand(o)
	cmd.SetArgs(args)

	err := cmd.ExecuteContext(context.Background())

	return out.String(), err
}

func TestCommands(t *testing.T) {
	t.Parallel()

	t.Run("create, get and delete a backup", func(t *testing.T) {
		t.Parallel()

		c := fake.NewClientBuilder().WithScheme(kubectl.NewScheme()).Build()

		out, err := run(t, c, "create", "backup", "before-upgrade", "--ttl", "72h", "--include-namespaces", "acme-prod,acme-dev")
		if err != nil {
			t.Fatal(err)
		}

		if strings.TrimSpace(out) != "tenantbackup/before-upgrade created" {
			t.Fatalf("unexpected output: %q", out)
		}

		b := &v1alpha1.TenantBackup{}
		if err := c.Get(context.Background(), client.ObjectKey{Namespace: "acme-prod", Name: "before-upgrade"}, b); err != nil {
			t.Fatal(err)
		}

		if b.Spec.TTL.Duration != 72*time.Hour || len(b.Spec.IncludedNamespaces) != 2 {
			t.Fatalf("unexpected backup: %+v", b.Spec)
		}

		out, err = run(t, c, "get", "backups")
		if err != nil || !strings.Contains(out, "before-upgrade") {
			t.Fatalf("get must list the backup (%v):\n%s", err, out)
		}

		out, err = run(t, c, "get", "tb", "before-upgrade", "-o", "yaml")
		if err != nil || !strings.Contains(out, "kind: TenantBackup") {
			t.Fatalf("get -o yaml must print the object (%v):\n%s", err, out)
		}

		if _, err = run(t, c, "delete", "backup", "before-upgrade"); err != nil {
			t.Fatal(err)
		}

		err = c.Get(context.Background(), client.ObjectKeyFromObject(b), b)
		if !apierrors.IsNotFound(err) {
			t.Fatalf("the backup must be deleted, got %v", err)
		}
	})

	t.Run("get across namespaces", func(t *testing.T) {
		t.Parallel()

		c := fake.NewClientBuilder().WithScheme(kubectl.NewScheme()).WithObjects(
			&v1alpha1.TenantRestore{ObjectMeta: metav1.ObjectMeta{Name: "r1", Namespace: "acme-prod"}},
			&v1alpha1.TenantRestore{ObjectMeta: metav1.ObjectMeta{Name: "r2", Namespace: "acme-dev"}},
		).Build()

		out, err := run(t, c, "get", "restores")
		if err != nil || strings.Contains(out, "r2") || !strings.Contains(out, "r1") {
			t.Fatalf("get must stay in the current namespace (%v):\n%s", err, out)
		}

		out, err = run(t, c, "get", "restores", "-A")
		if err != nil {
			t.Fatal(err)
		}

		rows := fields(out)
		if len(rows) != 3 || rows[0][0] != "NAMESPACE" || rows[1][0] != "acme-dev" || rows[2][0] != "acme-prod" {
			t.Fatalf("-A must list every namespace, sorted:\n%s", out)
		}

		if _, err := run(t, c, "get", "restores", "r1", "-A"); err == nil {
			t.Fatal("a name cannot be combined with -A")
		}

		if _, err := run(t, c, "get", "restores", "-o", "wide"); err == nil {
			t.Fatal("unsupported output formats must be refused")
		}
	})

	t.Run("restore flags are mutually exclusive", func(t *testing.T) {
		t.Parallel()

		c := fake.NewClientBuilder().WithScheme(kubectl.NewScheme()).Build()

		if _, err := run(t, c, "create", "restore", "r1", "--from-backup", "b", "--from-transfer", "acme/t"); err == nil {
			t.Fatal("--from-backup and --from-transfer must be exclusive")
		}
	})

	t.Run("create a restore and wait for its dry run", func(t *testing.T) {
		t.Parallel()

		base := fake.NewClientBuilder().WithScheme(kubectl.NewScheme()).WithStatusSubresource(&v1alpha1.TenantRestore{}).Build()
		c := &completingClient{Client: base}

		out, err := run(t, c, "create", "restore", "r1", "--from-backup", "nightly", "--dry-run", "--wait")
		if err != nil {
			t.Fatal(err)
		}

		for _, want := range []string{"tenantrestore/r1 created", "tenantrestore r1: DryRunCompleted", "Conflicts:", "Dry run only:"} {
			if !strings.Contains(out, want) {
				t.Errorf("output misses %q:\n%s", want, out)
			}
		}
	})

	t.Run("describe a missing restore", func(t *testing.T) {
		t.Parallel()

		c := fake.NewClientBuilder().WithScheme(kubectl.NewScheme()).Build()

		if _, err := run(t, c, "describe", "restore", "missing"); !apierrors.IsNotFound(err) {
			t.Fatalf("expected not found, got %v", err)
		}
	})
}

// completingClient completes the dry run of every TenantRestore it creates, as the controller would.
type completingClient struct {
	client.Client
}

func (c *completingClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if err := c.Client.Create(ctx, obj, opts...); err != nil {
		return err
	}

	r, ok := obj.(*v1alpha1.TenantRestore)
	if !ok {
		return nil
	}

	r.Status = v1alpha1.TenantRestoreStatus{
		Phase:  v1alpha1.RestorePhaseDryRunCompleted,
		DryRun: &v1alpha1.DryRunReport{Items: 3, CompletionTimestamp: metav1.NewTime(now)},
	}

	return c.Client.Status().Update(ctx, r)
}
