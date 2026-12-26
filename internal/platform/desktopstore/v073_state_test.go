package desktopstore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// v0.7.3 M10.1 structured contract and unified barrier primitive checks.

func TestV073StateRecoverStatusContract(t *testing.T) {
	statuses := map[string]string{
		"failed":      RecoverStatusFailed,
		"recovered":   RecoverStatusRecovered,
		"read_only":   RecoverStatusReadOnly,
		"frozen":      RecoverStatusFrozen,
		"unconfirmed": RecoverStatusUnconfirmed,
	}
	seen := map[string]string{}
	for want, got := range statuses {
		if got != want {
			t.Fatalf("RecoverStatus constant mismatch: want %q got %q", want, got)
		}
		if prev, dup := seen[got]; dup {
			t.Fatalf("duplicate status %q (%s vs %s)", got, prev, want)
		}
		seen[got] = want
	}
	saveStatuses := []string{SaveStatusFailed, SaveStatusSaved, SaveStatusUnconfirmed, SaveStatusFrozen, SaveStatusReadOnly}
	for _, s := range saveStatuses {
		if s == "" {
			t.Fatal("empty SaveStatus constant")
		}
	}
	raw, err := json.Marshal(RecoverResult{Status: RecoverStatusReadOnly, ReadOnly: true, Frozen: true, NeedsRecovery: true})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["status"] != "read_only" || decoded["read_only"] != true || decoded["frozen"] != true || decoded["needs_recovery"] != true {
		t.Fatalf("RecoverResult JSON must carry structured status/read_only/frozen: %s", raw)
	}
}

func TestV073StatePathSnapshotThreeStates(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if snap := capturePath(missing, MaxLoadBytes); snap.state != pathAbsent || !snap.matches(snapshotOfExisting(false, nil)) {
		t.Fatalf("missing path must be pathAbsent: %s", snap.describe())
	}
	present := filepath.Join(dir, "present")
	if err := os.WriteFile(present, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap := capturePath(present, MaxLoadBytes)
	if snap.state != pathPresent || !snap.stillMatches(present, MaxLoadBytes) || !snap.matches(snapshotOfExisting(true, []byte("hello"))) {
		t.Fatalf("present path snapshot mismatch: %s", snap.describe())
	}
	// A directory (never a regular file) and an unknown path must be pathUnknown.
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if d := capturePath(sub, MaxLoadBytes); d.state != pathUnknown {
		t.Fatalf("directory must be pathUnknown: %s", d.describe())
	}
	// A path whose parent is a regular file fails Lstat with ENOTDIR (not
	// ENOENT) and must be pathUnknown rather than provably absent.
	if u := capturePath(filepath.Join(present, "child"), MaxLoadBytes); u.state != pathUnknown {
		t.Fatalf("unreadable path must be pathUnknown: %s", u.describe())
	}
	if m := capturePath(filepath.Join(dir, "no", "such", "parent"), MaxLoadBytes); m.state != pathAbsent {
		t.Fatalf("missing entry with missing parent is provably absent: %s", m.describe())
	}
	if snap.matches(pathSnapshot{state: pathUnknown}) || (pathSnapshot{state: pathUnknown}).matches(snap) {
		t.Fatal("pathUnknown must never match anything")
	}
	// External rewrite invalidates the snapshot.
	if err := os.WriteFile(present, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if snap.stillMatches(present, MaxLoadBytes) {
		t.Fatal("snapshot must not match after external rewrite")
	}
}

func TestV073StateCheckedRollbackPrimitives(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	expect := snapshotOfExisting(true, []byte("original"))
	// External rewrite between capture and rollback: refuse and preserve bytes.
	if err := os.WriteFile(target, []byte("external"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeDirectAtomicChecked(target, expect, []byte("rollback")); !errors.Is(err, errPathChanged) {
		t.Fatalf("rollback over changed target must return errPathChanged, got %v", err)
	}
	if raw, _ := os.ReadFile(target); string(raw) != "external" {
		t.Fatalf("changed target must be preserved, got %q", raw)
	}
	if err := removeIfUnchanged(target, []byte("original")); !errors.Is(err, errPathChanged) {
		t.Fatalf("removeIfUnchanged must refuse changed target, got %v", err)
	}
	if _, err := os.Lstat(target); err != nil {
		t.Fatalf("changed target must not be removed: %v", err)
	}
	// Unknown expectation is always refused.
	if err := writeDirectAtomicChecked(target, pathSnapshot{state: pathUnknown}, []byte("x")); !errors.Is(err, errPathChanged) {
		t.Fatalf("unknown expectation must be refused, got %v", err)
	}
	// Matching expectation succeeds atomically and leaves no temp files.
	expect = snapshotOfExisting(true, []byte("external"))
	if err := writeDirectAtomicChecked(target, expect, []byte("rollback")); err != nil {
		t.Fatalf("checked rollback over unchanged target failed: %v", err)
	}
	if raw, _ := os.ReadFile(target); string(raw) != "rollback" {
		t.Fatalf("rollback bytes mismatch: %q", raw)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "target" {
		t.Fatalf("rollback left extra files: %v", entries)
	}
	if err := removeIfUnchanged(target, []byte("rollback")); err != nil {
		t.Fatalf("removeIfUnchanged over matching bytes failed: %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("matching target should be removed: %v", err)
	}
	// sameInode: same path yes; different files no; missing no.
	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !sameInode(a, a) || sameInode(a, b) || sameInode(a, filepath.Join(dir, "missing")) {
		t.Fatal("sameInode semantics broken")
	}
}
