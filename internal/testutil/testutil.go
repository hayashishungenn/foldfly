// Package testutil locates immutable golden fixtures for Go tests.
package testutil

import (
	"path/filepath"
	"runtime"
)

// GoldenDir returns the absolute path to tests/golden/<version>.
func GoldenDir(version string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "tests", "golden", version)
}

// GoldenFile joins a path under a golden directory.
func GoldenFile(version string, parts ...string) string {
	return filepath.Join(append([]string{GoldenDir(version)}, parts...)...)
}
