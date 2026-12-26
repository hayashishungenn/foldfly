//go:build windows

package desktopstore

import (
	"os"
	"syscall"
	"testing"
)

// inodeOf returns a stable file identity on Windows from
// GetFileInformationByHandle (volume serial + NTFS file index) so lock-file
// identity comparisons work on NTFS without relying on Unix Stat_t.
func inodeOf(t *testing.T, path string) uint64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); err != nil {
		t.Fatal(err)
	}
	index := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	return uint64(info.VolumeSerialNumber)<<48 ^ index
}
