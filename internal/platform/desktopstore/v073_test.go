package desktopstore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"foldfly/internal/strictjson"
)

// v0.7.3 M10.1 behavioral red tests. They intentionally use only the public
// Store API + fault hooks that exist in the v0.7.2 baseline so the baseline
// fails on behavior (not on compilation).

const (
	v073ExternalMain   = `{"schema":1,"savedAt":"2026-12-26T05:00:00Z","entries":{"external":"changed"}}`
	v073ExternalBackup = `{"schema":1,"savedAt":"2026-12-26T05:01:00Z","entries":{"external":"backup"}}`
)

// v073DirSnapshot returns name → sha256 (or "<dir>") for every entry in dir so
// tests can assert that no file was created, removed or rewritten.
func v073DirSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() {
			out[e.Name()] = "<dir>"
			continue
		}
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			out[e.Name()] = "<unreadable:" + rerr.Error() + ">"
			continue
		}
		sum := sha256.Sum256(raw)
		out[e.Name()] = hex.EncodeToString(sum[:])
	}
	return out
}

func v073SnapshotEqual(a, b map[string]string) (bool, string) {
	if len(a) != len(b) {
		return false, "entry count differs"
	}
	names := make([]string, 0, len(a))
	for k := range a {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if b[k] != a[k] {
			return false, "entry " + k + " changed"
		}
	}
	return true, ""
}

func v073SnapshotDiff(a, b map[string]string) string {
	names := map[string]bool{}
	for k := range a {
		names[k] = true
	}
	for k := range b {
		names[k] = true
	}
	sorted := make([]string, 0, len(names))
	for k := range names {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	var parts []string
	for _, k := range sorted {
		if a[k] != b[k] {
			parts = append(parts, k+": "+a[k]+" -> "+b[k])
		}
	}
	return strings.Join(parts, "; ")
}

// v073CreatePending leaves store s in the real unconfirmed/pending state:
// main=v2, backup=v1, durable marker present.
func v073CreatePending(t *testing.T, s *Store) SaveResult {
	t.Helper()
	if r := s.Save(map[string]string{"v": "1"}); !r.OK {
		t.Fatalf("setup save v1 failed: %+v", r)
	}
	s.Hook = func(stage string) error {
		if stage == "verify_final" {
			return errors.New("injected-verify-final")
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "2"})
	s.Hook = nil
	if r.OK || r.Status != SaveStatusUnconfirmed || !r.Frozen || !r.NeedsRecovery {
		t.Fatalf("setup save v2 must be unconfirmed/frozen: %+v", r)
	}
	return r
}

// F01: a read-only contender (lock not held) calling Recover with a real
// pending marker must be refused and must not delete/reinstall/archive the
// marker or touch main/backup. Only the lock holder may explicitly recover.
func TestV073_F01_ReadOnlyRecoverRefusedAndPreservesEvidence(t *testing.T) {
	dir := t.TempDir()
	a := newStore(t, dir)
	v073CreatePending(t, a)
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	markerPath := filepath.Join(dir, PendingName)

	snapBefore := v073DirSnapshot(t, dir)
	if _, ok := snapBefore[PendingName]; !ok {
		t.Fatalf("setup did not leave a durable marker: %v", snapBefore)
	}
	mainBefore, bakBefore, markerBefore := mustHash(t, mainPath), mustHash(t, bakPath), mustHash(t, markerPath)

	b := Open(dir)
	defer b.Close()
	if b.Locked() || !b.ReadOnly() {
		t.Fatalf("contender B must be read-only: locked=%v readOnly=%v", b.Locked(), b.ReadOnly())
	}
	bl := b.Load()
	t.Logf("B load (read-only): ok=%v frozen=%v needsRecovery=%v notice=%q", bl.OK, bl.Frozen, bl.NeedsRecovery, bl.Notice)
	rec := b.Recover()
	if rec.OK || rec.Recovered {
		t.Fatalf("F01: read-only Recover must be refused, got %+v", rec)
	}
	if !rec.ReadOnly || !rec.Frozen || !rec.NeedsRecovery {
		t.Fatalf("F01: refused read-only Recover must report read_only+frozen+needs_recovery: %+v", rec)
	}
	if rec.Error == "" {
		t.Fatalf("F01: refused read-only Recover must explain why: %+v", rec)
	}
	// Nothing on disk may change: marker, main, backup and every other entry.
	snapAfter := v073DirSnapshot(t, dir)
	if ok, _ := v073SnapshotEqual(snapBefore, snapAfter); !ok {
		t.Fatalf("F01: read-only Recover mutated the save directory: %s", v073SnapshotDiff(snapBefore, snapAfter))
	}
	if _, err := os.Lstat(markerPath); err != nil {
		t.Fatalf("F01: read-only Recover removed the pending marker: %v", err)
	}
	if mustHash(t, mainPath) != mainBefore || mustHash(t, bakPath) != bakBefore || mustHash(t, markerPath) != markerBefore {
		t.Fatalf("F01: read-only Recover changed main/backup/marker bytes")
	}
	// B stays frozen and cannot write.
	bs := b.Save(map[string]string{"v": "rogue"})
	if bs.OK || bs.Published || !(bs.Status == SaveStatusReadOnly || bs.Status == SaveStatusFrozen || bs.ReadOnly) {
		t.Fatalf("F01: read-only Save after refused Recover must be refused: %+v", bs)
	}
	// A (the lock holder) is still frozen and only A may explicitly recover.
	if pending, _ := a.PendingInfo(); !pending {
		t.Fatalf("F01: holder A lost its pending state")
	}
	as := a.Save(map[string]string{"v": "while-frozen"})
	if as.OK || !as.Frozen || as.Status != SaveStatusFrozen {
		t.Fatalf("F01: holder A must still be frozen before explicit Recover: %+v", as)
	}
	recA := a.Recover()
	if !recA.OK || !recA.Recovered || recA.Frozen || recA.NeedsRecovery {
		t.Fatalf("F01: lock holder explicit Recover should succeed: %+v", recA)
	}
	if _, err := os.Lstat(markerPath); !os.IsNotExist(err) {
		t.Fatalf("F01: marker should be gone after holder Recover, err=%v", err)
	}
	if mustHash(t, mainPath) != mainBefore || mustHash(t, bakPath) != bakBefore {
		t.Fatalf("F01: holder Recover changed main/backup bytes")
	}
	if ok := a.Save(map[string]string{"v": "3"}); !ok.OK {
		t.Fatalf("F01: save after holder Recover failed: %+v", ok)
	}
}

// F01: a read-only store with NO pending publish may reload (read-only) but
// must not mutate anything.
func TestV073_F01_ReadOnlyReloadWithoutPendingOnlyReads(t *testing.T) {
	dir := t.TempDir()
	a := newStore(t, dir)
	if r := a.Save(map[string]string{"v": "1"}); !r.OK {
		t.Fatal(r)
	}
	snapBefore := v073DirSnapshot(t, dir)

	b := Open(dir)
	defer b.Close()
	if b.Locked() || !b.ReadOnly() {
		t.Fatalf("contender B must be read-only")
	}
	rec := b.Recover()
	if !rec.OK || rec.Recovered || rec.Frozen || rec.NeedsRecovery {
		t.Fatalf("F01: read-only reload without pending should succeed read-only: %+v", rec)
	}
	if !rec.ReadOnly || rec.Entries["v"] != "1" || rec.Error != "" {
		t.Fatalf("F01: read-only reload result wrong: %+v", rec)
	}
	snapAfter := v073DirSnapshot(t, dir)
	if ok, _ := v073SnapshotEqual(snapBefore, snapAfter); !ok {
		t.Fatalf("F01: read-only reload mutated the save directory: %s", v073SnapshotDiff(snapBefore, snapAfter))
	}
}

// F02: the marker_clear hook rewrites the published main with a valid external
// payload. Save must NOT report OK/Confirmed/saved and must keep the store
// frozen with the external bytes preserved and real transaction evidence kept.
func TestV073_F02_MarkerClearExternalMainRewriteNeverReportedSaved(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"a": "1"}); !r.OK {
		t.Fatalf("setup save a=1 failed: %+v", r)
	}
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	markerPath := filepath.Join(dir, PendingName)
	// The save under test legitimately rotates the previous confirmed main
	// (a=1) into backup before publishing a=2; that rotated generation must
	// stay byte-identical when confirmation fails.
	rotatedMainRaw := mustRead(t, mainPath)

	s.Hook = func(stage string) error {
		if stage == "marker_clear" {
			return os.WriteFile(mainPath, []byte(v073ExternalMain), 0o600)
		}
		return nil
	}
	r := s.Save(map[string]string{"a": "2"})
	s.Hook = nil

	if r.OK || r.Confirmed || r.Status == SaveStatusSaved {
		t.Fatalf("F02: Save reported confirmed success while main was rewritten at marker_clear: %+v", r)
	}
	if !r.Frozen || !r.NeedsRecovery || r.Published == false {
		t.Fatalf("F02: Save must stay frozen/needs_recovery with published=true: %+v", r)
	}
	if r.MainSHA256 != sha256Hex([]byte(v073ExternalMain)) {
		t.Fatalf("F02: result main hash must reflect the external bytes: %+v", r)
	}
	if got := mustRead(t, mainPath); got != v073ExternalMain {
		t.Fatalf("F02: external main bytes must be preserved, got %q", got)
	}
	if got := mustRead(t, bakPath); got != rotatedMainRaw {
		t.Fatalf("F02: backup bytes changed during failed confirmation: got %q want %q", got, rotatedMainRaw)
	}
	// Real transaction evidence must survive: the durable marker (exact pending
	// bytes for a=2) or an equivalent evidence archive, never silently deleted.
	markerRaw, merr := os.ReadFile(markerPath)
	if merr != nil {
		t.Fatalf("F02: durable pending marker evidence is missing after marker_clear: %v", merr)
	}
	var m pendingMarker
	if derr := strictjson.DecodeWithLimits(string(markerRaw), &m, MaxMarkerBytes, 4); derr != nil {
		t.Fatalf("F02: marker evidence is not a valid pending marker: %v (%s)", derr, markerRaw)
	}
	if m.EntriesDigest != entriesDigest(map[string]string{"a": "2"}) {
		t.Fatalf("F02: marker evidence does not describe the interrupted transaction: %+v", m)
	}
	// In-memory state stays frozen: no further write, no silent auto-recover.
	if rs := s.Save(map[string]string{"a": "3"}); rs.OK || !rs.Frozen {
		t.Fatalf("F02: store must refuse further saves while frozen: %+v", rs)
	}
	if rec := s.Recover(); rec.OK || !rec.Frozen {
		t.Fatalf("F02: Recover must not silently unlock against external bytes: %+v", rec)
	}
	// Restart still refuses writes and preserves the external main + evidence.
	s.Close()
	s2 := Open(dir)
	defer s2.Close()
	if !s2.Locked() {
		t.Fatalf("reopen lock failed: %s", s2.LockError())
	}
	l := s2.Load()
	if !l.OK || !l.Frozen {
		t.Fatalf("F02: reopened store must load frozen on the pending marker: %+v", l)
	}
	if got := mustRead(t, mainPath); got != v073ExternalMain {
		t.Fatalf("F02: reopened main changed: %q", got)
	}
	if rs := s2.Save(map[string]string{"a": "4"}); rs.OK || !rs.Frozen {
		t.Fatalf("F02: reopened store must refuse writes: %+v", rs)
	}
}

// F02 (Accept): archive_marker_link hook rewrites main. AcceptCurrent must not
// report accepted/unfrozen; external bytes preserved; marker evidence kept.
func TestV073_F02_AcceptArchiveHookExternalMainRewriteKeepsFrozen(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	v073CreatePending(t, s)
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	markerPath := filepath.Join(dir, PendingName)
	bakBefore := mustHash(t, bakPath)

	s.Hook = func(stage string) error {
		if stage == "archive_marker_link" {
			return os.WriteFile(mainPath, []byte(v073ExternalMain), 0o600)
		}
		return nil
	}
	res := s.AcceptCurrent()
	s.Hook = nil

	if res.OK || res.Accepted || res.Recovered {
		t.Fatalf("F02/Accept: must not report accepted after external main rewrite: %+v", res)
	}
	if !res.Frozen || !res.NeedsRecovery {
		t.Fatalf("F02/Accept: must stay frozen/needs_recovery: %+v", res)
	}
	if res.Error == "" {
		t.Fatalf("F02/Accept: frozen result must explain the external change")
	}
	if got := mustRead(t, mainPath); got != v073ExternalMain {
		t.Fatalf("F02/Accept: external main bytes must be preserved, got %q", got)
	}
	if mustHash(t, bakPath) != bakBefore {
		t.Fatalf("F02/Accept: backup must stay byte-identical")
	}
	// The pending marker evidence must still be present (active path or archive).
	if _, err := os.Lstat(markerPath); err != nil {
		t.Fatalf("F02/Accept: active pending marker vanished without evidence: %v", err)
	}
	if rs := s.Save(map[string]string{"v": "3"}); rs.OK || !rs.Frozen {
		t.Fatalf("F02/Accept: store must remain frozen: %+v", rs)
	}
	s.Close()
	s2 := Open(dir)
	defer s2.Close()
	if !s2.Locked() {
		t.Fatalf("reopen lock failed: %s", s2.LockError())
	}
	if l := s2.Load(); !l.OK || !l.Frozen {
		t.Fatalf("F02/Accept: reopened store must be frozen: %+v", l)
	}
	if rs := s2.Save(map[string]string{"v": "4"}); rs.OK || !rs.Frozen {
		t.Fatalf("F02/Accept: reopened store must refuse writes: %+v", rs)
	}
}

// F02 (Restore): archive_marker_link hook rewrites main after the backup was
// restored. RestoreBackup must not report restored/unfrozen.
func TestV073_F02_RestoreArchiveHookExternalMainRewriteKeepsFrozen(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	v073CreatePending(t, s)
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	markerPath := filepath.Join(dir, PendingName)
	bakBefore := mustHash(t, bakPath)

	s.Hook = func(stage string) error {
		if stage == "archive_marker_link" {
			return os.WriteFile(mainPath, []byte(v073ExternalMain), 0o600)
		}
		return nil
	}
	res := s.RestoreBackup()
	s.Hook = nil

	if res.OK || res.Restored || res.Recovered {
		t.Fatalf("F02/Restore: must not report restored after external main rewrite: %+v", res)
	}
	if !res.Frozen || !res.NeedsRecovery {
		t.Fatalf("F02/Restore: must stay frozen/needs_recovery: %+v", res)
	}
	if res.Error == "" {
		t.Fatalf("F02/Restore: frozen result must explain the external change")
	}
	if got := mustRead(t, mainPath); got != v073ExternalMain {
		t.Fatalf("F02/Restore: external main bytes must be preserved, got %q", got)
	}
	if mustHash(t, bakPath) != bakBefore {
		t.Fatalf("F02/Restore: backup must stay byte-identical")
	}
	if _, err := os.Lstat(markerPath); err != nil {
		t.Fatalf("F02/Restore: active pending marker vanished without evidence: %v", err)
	}
	if rs := s.Save(map[string]string{"v": "3"}); rs.OK || !rs.Frozen {
		t.Fatalf("F02/Restore: store must remain frozen: %+v", rs)
	}
	s.Close()
	s2 := Open(dir)
	defer s2.Close()
	if !s2.Locked() {
		t.Fatalf("reopen lock failed: %s", s2.LockError())
	}
	if l := s2.Load(); !l.OK || !l.Frozen {
		t.Fatalf("F02/Restore: reopened store must be frozen: %+v", l)
	}
	if rs := s2.Save(map[string]string{"v": "4"}); rs.OK || !rs.Frozen {
		t.Fatalf("F02/Restore: reopened store must refuse writes: %+v", rs)
	}
}

// F03 (restore): the backup is rewritten externally at restore_rename. Restore
// must not overwrite the external backup, must abort before replacing main, and
// must keep external bytes + marker evidence with a frozen result.
func TestV073_F02_RestoreRejectsExternalBackupRewrite(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	v073CreatePending(t, s)
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	markerPath := filepath.Join(dir, PendingName)
	mainBefore := mustHash(t, mainPath)
	markerBefore := mustHash(t, markerPath)

	s.Hook = func(stage string) error {
		if stage == "restore_rename" {
			return os.WriteFile(bakPath, []byte(v073ExternalBackup), 0o600)
		}
		return nil
	}
	res := s.RestoreBackup()
	s.Hook = nil

	if res.OK || res.Restored {
		t.Fatalf("F02/Restore: must not report restored when backup changed externally: %+v", res)
	}
	if !res.Frozen || !res.NeedsRecovery {
		t.Fatalf("F02/Restore: must stay frozen/needs_recovery: %+v", res)
	}
	if got := mustRead(t, bakPath); got != v073ExternalBackup {
		t.Fatalf("F02/Restore: external backup bytes must be preserved, got %q", got)
	}
	if mustHash(t, mainPath) != mainBefore {
		t.Fatalf("F02/Restore: main must not be replaced when backup changed externally")
	}
	if _, err := os.Lstat(markerPath); err != nil {
		t.Fatalf("F02/Restore: marker evidence must survive: %v", err)
	}
	if mustHash(t, markerPath) != markerBefore {
		t.Fatalf("F02/Restore: marker bytes changed")
	}
	if rs := s.Save(map[string]string{"v": "3"}); rs.OK || !rs.Frozen {
		t.Fatalf("F02/Restore: store must remain frozen: %+v", rs)
	}
}

// F03: existing backup is rewritten with a valid external payload while Save
// publishes. Save must refuse to publish (or keep external backup untouched),
// stay frozen, preserve external backup bytes, keep main + marker evidence, and
// keep refusing writes after reopen.
func TestV073_F03_PublishRenameExternalBackupRewriteFreezesAndPreservesBackup(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "one"}); !r.OK {
		t.Fatalf("setup save one failed: %+v", r)
	}
	if r := s.Save(map[string]string{"v": "two"}); !r.OK {
		t.Fatalf("setup save two failed: %+v", r)
	}
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	markerPath := filepath.Join(dir, PendingName)
	mainBefore := mustHash(t, mainPath)

	s.Hook = func(stage string) error {
		if stage == "publish_rename" {
			return os.WriteFile(bakPath, []byte(v073ExternalBackup), 0o600)
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "three"})
	s.Hook = nil

	if r.OK || r.Confirmed || r.Status == SaveStatusSaved {
		t.Fatalf("F03: Save must not succeed when backup was rewritten before publish: %+v", r)
	}
	if !r.Frozen || !r.NeedsRecovery {
		t.Fatalf("F03: Save must freeze (not report failed/Frozen=false) when rollback cannot prove state: %+v", r)
	}
	if got := mustRead(t, bakPath); got != v073ExternalBackup {
		t.Fatalf("F03: rollback overwrote external backup bytes: got %q", got)
	}
	if mustHash(t, mainPath) != mainBefore {
		t.Fatalf("F03: main must not be replaced after the abort")
	}
	markerRaw, merr := os.ReadFile(markerPath)
	if merr != nil {
		t.Fatalf("F03: durable pending marker evidence is missing: %v", merr)
	}
	var m pendingMarker
	if derr := strictjson.DecodeWithLimits(string(markerRaw), &m, MaxMarkerBytes, 4); derr != nil {
		t.Fatalf("F03: marker evidence invalid: %v (%s)", derr, markerRaw)
	}
	if m.EntriesDigest != entriesDigest(map[string]string{"v": "three"}) {
		t.Fatalf("F03: marker evidence does not describe the interrupted save: %+v", m)
	}
	// In-memory store stays frozen.
	if rs := s.Save(map[string]string{"v": "four"}); rs.OK || !rs.Frozen {
		t.Fatalf("F03: store must keep refusing writes while frozen: %+v", rs)
	}
	// Reopen: still refuses writes, external backup + main + evidence intact.
	s.Close()
	s2 := Open(dir)
	defer s2.Close()
	if !s2.Locked() {
		t.Fatalf("reopen lock failed: %s", s2.LockError())
	}
	if l := s2.Load(); !l.OK || !l.Frozen {
		t.Fatalf("F03: reopened store must load frozen: %+v", l)
	}
	if rs := s2.Save(map[string]string{"v": "five"}); rs.OK || !rs.Frozen {
		t.Fatalf("F03: reopened store must refuse writes: %+v", rs)
	}
	if got := mustRead(t, bakPath); got != v073ExternalBackup {
		t.Fatalf("F03: external backup changed after reopen: %q", got)
	}
	if mustHash(t, mainPath) != mainBefore {
		t.Fatalf("F03: main changed after reopen")
	}
	if got := mustRead(t, markerPath); got != string(markerRaw) {
		t.Fatalf("F03: marker evidence changed after reopen: %q", got)
	}
}

// F03: backup_rename hook rewrites the existing backup. Rotation must not
// overwrite those external bytes; the transaction aborts frozen.
func TestV073_F03_BackupRenameExternalBackupRewriteNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	if r := s.Save(map[string]string{"v": "one"}); !r.OK {
		t.Fatalf("setup save one failed: %+v", r)
	}
	if r := s.Save(map[string]string{"v": "two"}); !r.OK {
		t.Fatalf("setup save two failed: %+v", r)
	}
	mainPath := filepath.Join(dir, SaveName)
	bakPath := filepath.Join(dir, BackupName)
	markerPath := filepath.Join(dir, PendingName)
	mainBefore := mustHash(t, mainPath)

	s.Hook = func(stage string) error {
		if stage == "backup_rename" {
			return os.WriteFile(bakPath, []byte(v073ExternalBackup), 0o600)
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "three"})
	s.Hook = nil

	if r.OK || r.Confirmed {
		t.Fatalf("F03/backup_rename: Save must not succeed: %+v", r)
	}
	if got := mustRead(t, bakPath); got != v073ExternalBackup {
		t.Fatalf("F03/backup_rename: rotation overwrote external backup bytes: got %q", got)
	}
	if mustHash(t, mainPath) != mainBefore && (r.Frozen || r.NeedsRecovery) {
		t.Fatalf("F03/backup_rename: frozen transaction must not replace main")
	}
	if len(tempLeftovers(t, dir)) != 0 {
		t.Fatalf("F03/backup_rename: left temp files: %v", tempLeftovers(t, dir))
	}
	if _, err := os.Lstat(markerPath); err != nil {
		// A clean abort (no external main/backup damage beyond what was already
		// externally rewritten) may clean the marker only when it reports a
		// truthful failure without claiming success; frozen state must keep it.
		if r.Frozen || r.NeedsRecovery {
			t.Fatalf("F03/backup_rename: frozen result lost marker evidence: %v", err)
		}
	}
}

// F03: corrupt-main archive. The archive_rename hook rewrites main with a valid
// external payload; archiving must not link/remove that external file, must not
// publish over it, and must keep it in place with a frozen result.
func TestV073_F03_ArchiveLinkExternalMainSwapNotRemoved(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t, dir)
	mainPath := filepath.Join(dir, SaveName)
	writeFile(t, mainPath, "{not valid json")

	s.Hook = func(stage string) error {
		if stage == "archive_rename" {
			return os.WriteFile(mainPath, []byte(v073ExternalMain), 0o600)
		}
		return nil
	}
	r := s.Save(map[string]string{"v": "new"})
	s.Hook = nil

	if r.OK || r.Confirmed {
		t.Fatalf("F03/archive: Save must not succeed after external main swap: %+v", r)
	}
	if got := mustRead(t, mainPath); got != v073ExternalMain {
		t.Fatalf("F03/archive: external main was removed or overwritten: got %q", got)
	}
	if !r.Frozen || !r.NeedsRecovery {
		t.Fatalf("F03/archive: external change must freeze the save: %+v", r)
	}
	// No corrupt archive may claim to hold the external bytes unless it is a
	// separate preserved copy; the live main must remain the external file.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "foldfly_save.corrupt-") {
			raw, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			if string(raw) == v073ExternalMain {
				t.Logf("note: archive %s links the external bytes (same inode content); live main preserved", e.Name())
			}
		}
	}
	if rs := s.Save(map[string]string{"v": "next"}); rs.OK || !rs.Frozen {
		t.Fatalf("F03/archive: store must remain frozen: %+v", rs)
	}
}

// F01 (two processes): parent A holds the lock with a real pending marker; a
// second process B opens read-only and attempts Recover. B must be refused and
// leave every file byte-identical; A is still frozen and only A's explicit
// Recover succeeds.
func TestV073_F01_TwoProcessReadOnlyRecoverRefused(t *testing.T) {
	dir := t.TempDir()
	a := newStore(t, dir)
	v073CreatePending(t, a)
	snapBefore := v073DirSnapshot(t, dir)
	if _, ok := snapBefore[PendingName]; !ok {
		t.Fatalf("setup left no marker")
	}
	result := filepath.Join(t.TempDir(), "child.json")
	cmd := startHelper(t, helperSpec{mode: "recover_try", dir: dir, result: result})
	if err := cmd.Wait(); err != nil {
		t.Fatalf("helper failed: %v", err)
	}
	res := waitFile(t, result, 5*time.Second)
	if locked, _ := res["locked"].(bool); locked {
		t.Fatalf("child B must not hold the lock: %v", res)
	}
	if ro, _ := res["read_only"].(bool); !ro {
		t.Fatalf("child B must be read-only: %v", res)
	}
	if ok, _ := res["recover_ok"].(bool); ok {
		t.Fatalf("F01(two-process): read-only child Recover must be refused: %v", res)
	}
	if recovered, _ := res["recover_recovered"].(bool); recovered {
		t.Fatalf("F01(two-process): read-only child must not report recovered: %v", res)
	}
	if frozen, _ := res["recover_frozen"].(bool); !frozen {
		t.Fatalf("F01(two-process): refused child Recover must report frozen: %v", res)
	}
	if nr, _ := res["recover_needs_recovery"].(bool); !nr {
		t.Fatalf("F01(two-process): refused child Recover must report needs_recovery: %v", res)
	}
	snapAfter := v073DirSnapshot(t, dir)
	if ok, _ := v073SnapshotEqual(snapBefore, snapAfter); !ok {
		t.Fatalf("F01(two-process): read-only child mutated the save directory: %s", v073SnapshotDiff(snapBefore, snapAfter))
	}
	if pending, _ := a.PendingInfo(); !pending {
		t.Fatalf("F01(two-process): holder A lost pending state")
	}
	if as := a.Save(map[string]string{"v": "x"}); as.OK || !as.Frozen {
		t.Fatalf("F01(two-process): holder A must still be frozen: %+v", as)
	}
	recA := a.Recover()
	if !recA.OK || !recA.Recovered || recA.Frozen {
		t.Fatalf("F01(two-process): holder A explicit Recover should succeed: %+v", recA)
	}
	if _, err := os.Lstat(filepath.Join(dir, PendingName)); !os.IsNotExist(err) {
		t.Fatalf("F01(two-process): marker should be gone after holder Recover: %v", err)
	}
}
