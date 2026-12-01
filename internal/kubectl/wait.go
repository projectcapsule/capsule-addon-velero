// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/projectcapsule/capsule-addon-velero/api/v1alpha1"
)

// Default polling settings of --wait.
const (
	DefaultPollInterval = 2 * time.Second
	DefaultWaitTimeout  = 30 * time.Minute
)

// ErrOperationFailed is returned when a waited operation ends in the Failed phase.
var ErrOperationFailed = errors.New("operation failed")

// Waiter polls an addon object until its phase is terminal.
type Waiter struct {
	Client   client.Reader
	Interval time.Duration
	Timeout  time.Duration
	Out      io.Writer
}

// WaitBackup waits until the TenantBackup reaches a terminal phase.
// It returns ErrOperationFailed when the backup failed.
func (w *Waiter) WaitBackup(ctx context.Context, key client.ObjectKey) (*v1alpha1.TenantBackup, error) {
	b := &v1alpha1.TenantBackup{}

	if err := w.waitFor(ctx, kindBackup, key, b, func() (string, bool) {
		return string(b.Status.Phase), b.Status.Phase.IsTerminal()
	}); err != nil {
		return b, err
	}

	if b.Status.Phase == v1alpha1.BackupPhaseFailed {
		return b, fmt.Errorf("%w: %s %s: %s", ErrOperationFailed, kindBackup, key.Name, orNone(b.Status.FailureReason))
	}

	return b, nil
}

// WaitRestore waits until the TenantRestore reaches a terminal phase, a completed dry run included.
// It returns ErrOperationFailed when the restore failed.
func (w *Waiter) WaitRestore(ctx context.Context, key client.ObjectKey) (*v1alpha1.TenantRestore, error) {
	r := &v1alpha1.TenantRestore{}

	if err := w.waitFor(ctx, kindRestore, key, r, func() (string, bool) {
		return string(r.Status.Phase), r.Status.Phase.IsTerminal()
	}); err != nil {
		return r, err
	}

	if r.Status.Phase == v1alpha1.RestorePhaseFailed {
		return r, fmt.Errorf("%w: %s %s: %s", ErrOperationFailed, kindRestore, key.Name, orNone(r.Status.FailureReason))
	}

	return r, nil
}

func (w *Waiter) interval() time.Duration {
	if w.Interval <= 0 {
		return DefaultPollInterval
	}

	return w.Interval
}

func (w *Waiter) timeout() time.Duration {
	if w.Timeout <= 0 {
		return DefaultWaitTimeout
	}

	return w.Timeout
}

func (w *Waiter) report(kind string, key client.ObjectKey, phase string) {
	if w.Out == nil || phase == "" {
		return
	}

	_, _ = fmt.Fprintf(w.Out, "%s %s: %s\n", kind, key.Name, phase)
}

// waitFor polls obj until terminal returns true. It prints every phase change.
func (w *Waiter) waitFor(ctx context.Context, kind string, key client.ObjectKey, obj client.Object, phase func() (string, bool)) error {
	var last string

	err := wait.PollUntilContextTimeout(ctx, w.interval(), w.timeout(), true, func(ctx context.Context) (bool, error) {
		if err := w.Client.Get(ctx, key, obj); err != nil {
			return false, err
		}

		current, terminal := phase()
		if current != last {
			w.report(kind, key, current)
			last = current
		}

		return terminal, nil
	})
	if err != nil {
		if wait.Interrupted(err) {
			return fmt.Errorf("timed out waiting for %s %s (last phase: %s)", kind, key.Name, orNone(last))
		}

		return err
	}

	return nil
}
