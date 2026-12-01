// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/projectcapsule/capsule-addon-velero/internal/plugin"
)

func TestInstall(t *testing.T) {
	dir := t.TempDir()

	dst, err := plugin.Install(dir)
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	if want := filepath.Join(dir, plugin.BinaryName); dst != want {
		t.Fatalf("Install() = %q, want %q", dst, want)
	}

	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("installed plugin mode = %v, want executable", info.Mode())
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	want, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		t.Error("installed plugin differs from the running binary")
	}
}

func TestInstallMissingDirectory(t *testing.T) {
	if _, err := plugin.Install(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("Install() into a missing directory succeeded, want an error")
	}
}
