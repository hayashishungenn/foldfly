//go:build !unix

package desktopstore

import "os"

// openNoFollow fallback for platforms without O_NOFOLLOW: safeRead still
// verifies Lstat/Stat identity with os.SameFile after opening.
func openNoFollow(path string) (*os.File, error) {
	return os.Open(path)
}
