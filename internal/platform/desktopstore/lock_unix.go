//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package desktopstore

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// openLockFile opens (creating if needed) the persistent lock file without
// following symlinks. Non-regular paths are rejected; the file is never
// unlinked, so a second process can never lock a fresh inode while the first
// still holds the old one.
func openLockFile(path string) (*FileLock, error) {
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("锁路径是符号链接: %s", path)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("锁路径不是普通文件: %s", path)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	// O_NOFOLLOW closes the Lstat→open race on Unix.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, errors.New("锁路径不是普通文件")
	}
	return &FileLock{f: f, path: path, backend: "flock"}, nil
}

// TryLock attempts a non-blocking exclusive flock on this open file
// description. Two handles in the same process are distinct open file
// descriptions and therefore conflict, as do separate processes.
func (l *FileLock) TryLock() (bool, error) {
	err := syscall.Flock(int(l.f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return false, err
}

// Unlock releases the flock; the file stays in place.
func (l *FileLock) Unlock() error {
	if l == nil || l.f == nil {
		return nil
	}
	return syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
}

// Close unlocks and closes the descriptor. The OS also releases the lock if
// the process exits or is killed without calling Close.
func (l *FileLock) Close() error {
	if l == nil || l.f == nil {
		return nil
	}
	_ = l.Unlock()
	return l.f.Close()
}

// replaceFile atomically replaces target with src (same directory). On POSIX
// rename(2) is atomic and leaves target untouched on failure.
func replaceFile(src, target string) error {
	return os.Rename(src, target)
}

// syncDir fsyncs a directory so the rename is durable across power loss.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
