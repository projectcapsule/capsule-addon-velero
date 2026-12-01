// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// BinaryName is the file name of the plugin in the plugins directory of the Velero server.
const BinaryName = "capsule-velero"

// Install copies the running binary into dir, the plugins volume shared with the Velero server.
// The plugin image runs as an init container of Velero, which then discovers the plugin in that volume.
func Install(dir string) (string, error) {
	src, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("unable to locate the plugin binary: %w", err)
	}

	dst := filepath.Join(dir, BinaryName)

	return dst, copyExecutable(src, dst)
}

func copyExecutable(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("unable to read the plugin binary: %w", err)
	}

	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("unable to install the plugin: %w", err)
	}

	defer func() { err = errors.Join(err, out.Close()) }()

	if _, err = io.Copy(out, in); err != nil {
		return fmt.Errorf("unable to install the plugin: %w", err)
	}

	return nil
}
