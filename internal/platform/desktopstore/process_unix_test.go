//go:build unix

package desktopstore

import (
	"os"
	"syscall"
	"testing"
)

// inodeOf returns the inode number of path on Unix so lock-file identity can
// be compared across holder crash/restart without rewriting the lock file.
func inodeOf(t *testing.T, path string) uint64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("no stat_t")
	}
	return st.Ino
}
