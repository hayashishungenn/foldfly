//go:build unix

package desktopstore

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO swapped in after Lstat must never block openNoFollow/safeRead: the
// Unix open uses O_NONBLOCK and the post-open fstat rejects non-regular files.
func TestOpenNoFollowDoesNotBlockOnFIFO(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		f, err := openNoFollow(fifo)
		if err != nil {
			done <- err
			return
		}
		info, serr := f.Stat()
		_ = f.Close()
		if serr != nil {
			done <- serr
			return
		}
		if info.Mode().IsRegular() {
			done <- os.ErrInvalid
			return
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("openNoFollow on FIFO returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("openNoFollow blocked on FIFO (missing O_NONBLOCK)")
	}
	// safeRead rejects the FIFO at Lstat without opening/blocking.
	start := time.Now()
	exists, _, unsafe, err := safeRead(fifo, 1024)
	if !exists || unsafe == "" || err != nil || time.Since(start) > time.Second {
		t.Fatalf("safeRead FIFO must reject quickly without blocking: exists=%v unsafe=%q err=%v elapsed=%s", exists, unsafe, err, time.Since(start))
	}
}
