//go:build windows

package desktopstore

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32          = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx    = kernel32.NewProc("LockFileEx")
	procUnlockFileEx  = kernel32.NewProc("UnlockFileEx")
	procMoveFileExW   = kernel32.NewProc("MoveFileExW")
	procFlushFileBuff = kernel32.NewProc("FlushFileBuffers")
)

const (
	lockfileExclusiveLock   = 0x0002
	lockfileFailImmediately = 0x0001
	movefileReplaceExisting = 0x0001
	movefileWriteThrough    = 0x0008
	errLockViolation        = syscall.Errno(33)
)

// openLockFile opens (creating if needed) the persistent lock file, rejecting
// symlinks/reparse-point directories conservatively.
func openLockFile(path string) (*FileLock, error) {
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
			return nil, fmt.Errorf("锁路径不是普通文件: %s", path)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("锁路径是目录: %s", path)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	return &FileLock{f: f, path: path, backend: "LockFileEx"}, nil
}

// TryLock acquires a non-blocking exclusive LockFileEx on byte range 0..1 of
// the persistent lock file. The OS releases it when the process exits/crashes.
func (l *FileLock) TryLock() (bool, error) {
	var ov syscall.Overlapped
	r1, _, e := procLockFileEx.Call(
		l.f.Fd(),
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ov)),
	)
	if r1 != 0 {
		return true, nil
	}
	if errors.Is(e, errLockViolation) || errors.Is(e, syscall.ERROR_IO_PENDING) {
		return false, nil
	}
	return false, e
}

// Unlock releases the byte-range lock; the file stays in place.
func (l *FileLock) Unlock() error {
	if l == nil || l.f == nil {
		return nil
	}
	var ov syscall.Overlapped
	r1, _, e := procUnlockFileEx.Call(l.f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
	if r1 == 0 {
		return e
	}
	return nil
}

// Close unlocks and closes the handle.
func (l *FileLock) Close() error {
	if l == nil || l.f == nil {
		return nil
	}
	_ = l.Unlock()
	return l.f.Close()
}

// replaceFile uses MoveFileExW with REPLACE_EXISTING|WRITE_THROUGH: an atomic
// same-volume replacement that leaves the target intact on failure. There is
// deliberately no delete-then-rename fallback.
func replaceFile(src, target string) error {
	srcW, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	targetW, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	r1, _, e := procMoveFileExW.Call(
		uintptr(unsafe.Pointer(srcW)),
		uintptr(unsafe.Pointer(targetW)),
		uintptr(movefileReplaceExisting|movefileWriteThrough),
	)
	if r1 == 0 {
		return e
	}
	return nil
}

// syncDir is a no-op on Windows: MoveFileExW WRITE_THROUGH already requests a
// durable metadata update; directory handles are not fsync-able via os.File.
func syncDir(dir string) error {
	_ = procFlushFileBuff
	return nil
}
