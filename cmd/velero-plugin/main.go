// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Command velero-plugin is the capsule-velero plugin, loaded by the shared Velero instances.
//
// Velero starts its plugins with the go-plugin handshake cookie in the environment. Started
// without it, the binary is the init container of the Velero server: it installs itself into
// the plugins volume, mounted at /target or at the directory given as first argument.
package main

import (
	"fmt"
	"os"

	"github.com/vmware-tanzu/velero/pkg/plugin/framework"

	"github.com/projectcapsule/capsule-addon-velero/internal/plugin"
)

const defaultTarget = "/target"

func main() {
	if handshake := framework.Handshake(); os.Getenv(handshake.MagicCookieKey) != handshake.MagicCookieValue {
		install()

		return
	}

	lookup := &plugin.LazyInClusterLookup{}

	framework.NewServer().
		RegisterBackupItemActionV2(plugin.BackupActionName, plugin.NewBackupActionInitializer(lookup)).
		RegisterRestoreItemActionV2(plugin.RestoreActionName, plugin.NewRestoreActionInitializer(lookup, &plugin.InClusterAdmitter{})).
		Serve()
}

func install() {
	target := defaultTarget
	if len(os.Args) > 1 {
		target = os.Args[1]
	}

	dst, err := plugin.Install(target)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Fprintln(os.Stdout, "installed the capsule-velero plugin into", dst)
}
