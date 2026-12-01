// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
	"github.com/projectcapsule/capsule-addon-velero/internal/kubectl"
)

// phasedClient returns a client whose objects advance by one phase at every Get.
func phasedClient(obj client.Object, advance func(client.Object, int)) client.Client {
	var calls atomic.Int32

	return fake.NewClientBuilder().
		WithScheme(kubectl.NewScheme()).
		WithObjects(obj).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
				if err := c.Get(ctx, key, out, opts...); err != nil {
					return err
				}

				advance(out, int(calls.Add(1)))

				return nil
			},
		}).
		Build()
}

func TestWaitBackup(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		phases  []v1alpha1.BackupPhase
		timeout time.Duration
		err     error
		errText string
		out     []string
	}{
		"completes": {
			phases: []v1alpha1.BackupPhase{"", v1alpha1.BackupPhaseQueued, v1alpha1.BackupPhaseInProgress, v1alpha1.BackupPhaseInProgress, v1alpha1.BackupPhaseCompleted},
			out:    []string{"tenantbackup nightly: Queued", "tenantbackup nightly: InProgress", "tenantbackup nightly: Completed"},
		},
		"partially failed is not an error": {
			phases: []v1alpha1.BackupPhase{v1alpha1.BackupPhaseInProgress, v1alpha1.BackupPhasePartiallyFailed},
		},
		"fails": {
			phases:  []v1alpha1.BackupPhase{v1alpha1.BackupPhaseInProgress, v1alpha1.BackupPhaseFailed},
			err:     kubectl.ErrOperationFailed,
			errText: "storage location unavailable",
		},
		"times out": {
			phases:  []v1alpha1.BackupPhase{v1alpha1.BackupPhaseInProgress},
			timeout: 50 * time.Millisecond,
			errText: "timed out waiting for tenantbackup nightly (last phase: InProgress)",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			b := &v1alpha1.TenantBackup{ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "acme-prod"}}
			c := phasedClient(b, func(o client.Object, call int) {
				out, ok := o.(*v1alpha1.TenantBackup)
				if !ok {
					return
				}

				out.Status.Phase = tc.phases[min(call, len(tc.phases))-1]

				if out.Status.Phase == v1alpha1.BackupPhaseFailed {
					out.Status.FailureReason = "storage location unavailable"
				}
			})

			timeout := tc.timeout
			if timeout == 0 {
				timeout = 5 * time.Second
			}

			var buf bytes.Buffer

			w := &kubectl.Waiter{Client: c, Interval: time.Millisecond, Timeout: timeout, Out: &buf}

			got, err := w.WaitBackup(context.Background(), client.ObjectKeyFromObject(b))

			switch {
			case tc.err == nil && tc.errText == "":
				if err != nil {
					t.Fatal(err)
				}

				if got.Status.Phase != tc.phases[len(tc.phases)-1] {
					t.Fatalf("stopped at %s", got.Status.Phase)
				}
			case err == nil:
				t.Fatal("expected an error")
			default:
				if tc.err != nil && !errors.Is(err, tc.err) {
					t.Fatalf("expected %v, got %v", tc.err, err)
				}

				if !strings.Contains(err.Error(), tc.errText) {
					t.Fatalf("expected %q in %q", tc.errText, err)
				}
			}

			if tc.out != nil {
				lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
				if strings.Join(lines, "|") != strings.Join(tc.out, "|") {
					t.Fatalf("unexpected progress output:\n%s", buf.String())
				}
			}
		})
	}
}

func TestWaitRestore(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		phases []v1alpha1.RestorePhase
		failed bool
	}{
		"dry run completes": {phases: []v1alpha1.RestorePhase{v1alpha1.RestorePhasePending, v1alpha1.RestorePhaseDryRunInProgress, v1alpha1.RestorePhaseDryRunCompleted}},
		"restore completes": {phases: []v1alpha1.RestorePhase{v1alpha1.RestorePhaseDryRunInProgress, v1alpha1.RestorePhaseInProgress, v1alpha1.RestorePhaseCompleted}},
		"restore fails":     {phases: []v1alpha1.RestorePhase{v1alpha1.RestorePhaseQueued, v1alpha1.RestorePhaseFailed}, failed: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := &v1alpha1.TenantRestore{ObjectMeta: metav1.ObjectMeta{Name: "r1", Namespace: "acme-dev"}}
			c := phasedClient(r, func(o client.Object, call int) {
				if out, ok := o.(*v1alpha1.TenantRestore); ok {
					out.Status.Phase = tc.phases[min(call, len(tc.phases))-1]
				}
			})

			w := &kubectl.Waiter{Client: c, Interval: time.Millisecond, Timeout: 5 * time.Second}

			got, err := w.WaitRestore(context.Background(), client.ObjectKeyFromObject(r))
			if tc.failed {
				if !errors.Is(err, kubectl.ErrOperationFailed) {
					t.Fatalf("expected a failure, got %v", err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got.Status.Phase != tc.phases[len(tc.phases)-1] {
				t.Fatalf("stopped at %s", got.Status.Phase)
			}
		})
	}
}

func TestWaitMissingObject(t *testing.T) {
	t.Parallel()

	c := fake.NewClientBuilder().WithScheme(kubectl.NewScheme()).Build()
	w := &kubectl.Waiter{Client: c, Interval: time.Millisecond, Timeout: time.Second}

	if _, err := w.WaitBackup(context.Background(), client.ObjectKey{Namespace: "acme-prod", Name: "gone"}); err == nil {
		t.Fatal("a missing object must fail the wait")
	}
}
