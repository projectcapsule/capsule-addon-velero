// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package version exposes build information.
package version

import (
	"runtime/debug"
)

// GitTag is set at build time through -ldflags.
var GitTag = "dev"

// BuildInfo returns the module path, the VCS revision and the build time.
func BuildInfo() (string, string, string) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", "", ""
	}

	var sha, buildTime string

	dirty := false

	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			sha = s.Value
		case "vcs.time":
			buildTime = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}

	if dirty {
		sha += ".dirty"
	}

	return info.Main.Path, sha, buildTime
}
