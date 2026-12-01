// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Command kubectl-capsule_backup is the `kubectl capsule-backup` plugin of capsule-velero.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"k8s.io/cli-runtime/pkg/genericiooptions"

	"github.com/projectcapsule/capsule-addon-velero/internal/kubectl"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	streams := genericiooptions.IOStreams{In: os.Stdin, Out: os.Stdout, ErrOut: os.Stderr}
	cmd := kubectl.NewRootCommand(kubectl.NewOptions(streams))

	err := cmd.ExecuteContext(ctx)

	stop()

	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "error:", err)

		os.Exit(1)
	}
}
