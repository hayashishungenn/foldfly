package desktopstore

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// v0.7.3 M10.1 unified path/byte barrier primitives shared by Save, Recover,
// AcceptCurrent, RestoreBackup and the marker helpers.
//
// A pathSnapshot classifies a save-side path (main, backup or pending marker)
// into three states: provably absent, present (a regular file with exact
// bytes), or unknown (any Lstat/read error, symlink, FIFO, directory, oversize
// or mid-read identity change). Unknown is never treated as absent: callers
// fail closed and freeze with the evidence preserved.
//
// Lock scope: the OS flock/LockFileEx only coordinates cooperating FoldFly
// stores. A non-cooperating program that writes main/backup/marker outside the
// lock cannot be made atomic by these barriers; every barrier re-checks the
// exact path state immediately before and after each mutation so such writes
// are detected and frozen instead of being overwritten or reported as saved.

type pathState int

const (
	pathUnknown pathState = iota
	pathAbsent
	pathPresent
)

type pathSnapshot struct {
	state  pathState
	raw    []byte
	sha    string
	reason string
}

// capturePath takes a bounded, no-follow snapshot of path.
func capturePath(path string, limit int64) pathSnapshot {
	exists, raw, unsafe, err := safeRead(path, limit)
	if unsafe != "" {
		return pathSnapshot{state: pathUnknown, reason: unsafe}
	}
	if err != nil {
		return pathSnapshot{state: pathUnknown, reason: err.Error()}
	}
	if !exists {
		return pathSnapshot{state: pathAbsent}
	}
	return pathSnapshot{state: pathPresent, raw: raw, sha: sha256Hex(raw)}
}

// snapshotOfExisting builds the expected snapshot for "path held raw" (or was
// absent when raw == nil).
func snapshotOfExisting(exists bool, raw []byte) pathSnapshot {
	if !exists {
		return pathSnapshot{state: pathAbsent}
	}
	return pathSnapshot{state: pathPresent, raw: raw, sha: sha256Hex(raw)}
}

// matches reports whether two snapshots describe the same provable state.
// Unknown never matches anything.
func (p pathSnapshot) matches(other pathSnapshot) bool {
	if p.state == pathUnknown || other.state == pathUnknown || p.state != other.state {
		return false
	}
	if p.state == pathPresent {
		return bytes.Equal(p.raw, other.raw)
	}
	return true
}

func (p pathSnapshot) describe() string {
	switch p.state {
	case pathAbsent:
		return "absent"
	case pathPresent:
		return "present(" + p.sha + ")"
	default:
		return "unknown(" + p.reason + ")"
	}
}

// stillMatches re-reads path and compares it with snap.
func (p pathSnapshot) stillMatches(path string, limit int64) bool {
	return capturePath(path, limit).matches(p)
}

var errPathChanged = errors.New("目标路径已被外部修改")

// writeDirectAtomicChecked is the rollback primitive: it writes raw to an
// exclusive temp file, fsyncs it, re-checks that target still equals expect
// immediately before the atomic replace, and only then replaces it. If target
// changed externally (or its state is unknown) it returns errPathChanged and
// leaves the external file untouched.
func writeDirectAtomicChecked(target string, expect pathSnapshot, raw []byte) error {
	if expect.state == pathUnknown {
		return errPathChanged
	}
	if !expect.stillMatches(target, MaxLoadBytes) {
		return errPathChanged
	}
	dir := filepath.Dir(target)
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".rollback-%d-%s", os.Getpid(), hex.EncodeToString(rnd[:])))
	if err := writeExclusiveSynced(tmp, raw); err != nil {
		return err
	}
	// Final re-check immediately before the atomic replace.
	if !expect.stillMatches(target, MaxLoadBytes) {
		_ = os.Remove(tmp)
		return errPathChanged
	}
	if err := replaceFile(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("同步回滚目标目录失败: %w", err)
	}
	return nil
}

// sameInode reports whether both paths currently refer to the same file.
func sameInode(a, b string) bool {
	ai, aerr := os.Lstat(a)
	bi, berr := os.Lstat(b)
	if aerr != nil || berr != nil {
		return false
	}
	return os.SameFile(ai, bi)
}

// removeIfUnchanged removes target only when it still holds exactly raw.
func removeIfUnchanged(target string, raw []byte) error {
	expect := snapshotOfExisting(true, raw)
	if !expect.stillMatches(target, MaxLoadBytes) {
		return errPathChanged
	}
	return os.Remove(target)
}
