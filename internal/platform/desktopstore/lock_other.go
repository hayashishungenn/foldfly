//go:build !darwin && !linux && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package desktopstore

import (
	"errors"
	"os"
)

func openLockFile(path string) (*FileLock, error) {
	return nil, errors.New("unsupported OS for desktopstore lock")
}
func (l *FileLock) TryLock() (bool, error) { return false, errors.New("unsupported OS") }
func (l *FileLock) Unlock() error          { return nil }
func (l *FileLock) Close() error           { return nil }
func replaceFile(src, target string) error { return errors.New("unsupported OS for atomic replace") }
func syncDir(dir string) error             { return nil }

var _ = os.Rename
