package desktopstore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"foldfly/internal/strictjson"
)

const (
	// PendingName is the durable "publish intent" marker written BEFORE the
	// backup/main replacement and removed only after the new main has been
	// byte-verified. Its presence freezes writes across process restarts until
	// an explicit verify / accept / restore decision is confirmed.
	PendingName       = "foldfly_save.pending.json"
	PendingVersion    = 1
	MaxMarkerBytes    = 64 << 10
	PendingStateNone  = ""
	PendingStateReady = "verified"       // main bytes match the pending marker; Recover can verify + lift
	PendingStateStuck = "needs_decision" // main differs/corrupt; user must accept valid main or restore backup
)

type pendingMarker struct {
	Version          int    `json:"version"`
	EntriesDigest    string `json:"entriesDigest"`
	RawSHA256        string `json:"rawSha256"`
	CreatedAt        string `json:"createdAt,omitempty"`
	PrevMainSHA256   string `json:"prevMainSha256,omitempty"`
	PrevBackupSHA256 string `json:"prevBackupSha256,omitempty"`
}

func (s *Store) pendingPath() string {
	return filepath.Join(s.dir, PendingName)
}

// pendingMarkerRawLocked returns the on-disk marker bytes (preferred) or a
// minimal reconstructable marker from the in-memory pending state so a failed
// cleanup can always restore evidence.
func (s *Store) pendingMarkerRawLocked() []byte {
	if exists, raw, unsafe, err := safeRead(s.pendingPath(), MaxMarkerBytes); exists && unsafe == "" && err == nil && len(raw) > 0 {
		return raw
	}
	if s.pending == nil {
		return nil
	}
	if len(s.pending.rawMarker) > 0 {
		return append([]byte(nil), s.pending.rawMarker...)
	}
	if s.pending.markerCorrupt {
		// Do not fabricate a valid-looking marker for corrupt evidence.
		return nil
	}
	m := pendingMarker{
		Version: PendingVersion, EntriesDigest: s.pending.entriesDigest,
		RawSHA256: s.pending.rawSHA256, CreatedAt: s.pending.createdAt,
		PrevMainSHA256: s.pending.prevMainSHA256, PrevBackupSHA256: s.pending.prevBackupSHA256,
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return raw
}

func isHex64(v string) bool {
	if len(v) != 64 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// loadPendingMarkerLocked restores a durable pending transaction marker into
// memory (Open calls this after acquiring/losing the lock). Corrupt, unsafe or
// oversized marker paths are kept conservative: pending becomes a corrupt
// marker that freezes writes until an explicit accept/restore archives it.
func (s *Store) loadPendingMarkerLocked() {
	path := s.pendingPath()
	exists, raw, unsafe, err := safeRead(path, MaxMarkerBytes)
	if unsafe != "" || err != nil {
		reason := unsafe
		if reason == "" && err != nil {
			reason = err.Error()
		}
		// Even if exists is false, an unsafe/err result means absence could not
		// be proven: fail closed and retain whatever raw evidence was readable.
		s.pending = &pendingPublish{markerCorrupt: true, markerErr: "待确认事务标记路径异常/读取失败: " + reason, rawMarker: append([]byte(nil), raw...)}
		return
	}
	if !exists {
		return
	}
	var m pendingMarker
	if derr := strictjson.DecodeWithLimits(string(raw), &m, MaxMarkerBytes, 4); derr != nil {
		s.pending = &pendingPublish{markerCorrupt: true, markerErr: "待确认事务标记损坏: " + derr.Error(), rawMarker: append([]byte(nil), raw...)}
		return
	}
	if m.Version != PendingVersion || !isHex64(m.EntriesDigest) || !isHex64(m.RawSHA256) ||
		(m.PrevMainSHA256 != "" && !isHex64(m.PrevMainSHA256)) ||
		(m.PrevBackupSHA256 != "" && !isHex64(m.PrevBackupSHA256)) {
		s.pending = &pendingPublish{markerCorrupt: true, markerErr: "待确认事务标记版本或摘要无效", rawMarker: append([]byte(nil), raw...)}
		return
	}
	s.pending = &pendingPublish{
		entriesDigest: m.EntriesDigest, rawSHA256: m.RawSHA256, fromMarker: true,
		prevMainSHA256: m.PrevMainSHA256, prevBackupSHA256: m.PrevBackupSHA256,
		createdAt: m.CreatedAt, rawMarker: append([]byte(nil), raw...),
	}
}

// writePendingMarkerLocked atomically creates the durable publish-intent
// marker (exclusive temp → fsync → byte verify → replace → dir fsync). It runs
// while the store mutex and OS lock are held and BEFORE backup/main changes;
// any failure leaves main/backup untouched and aborts the save pre-publish.
func (s *Store) writePendingMarkerLocked(m pendingMarker) (installed bool, raw []byte, err error) {
	raw, err = json.Marshal(m)
	if err != nil {
		return false, nil, fmt.Errorf("无法序列化待确认标记: %w", err)
	}
	if len(raw) > MaxMarkerBytes {
		return false, raw, fmt.Errorf("待确认标记过大: %d 字节", len(raw))
	}
	if err := s.hook("marker_write"); err != nil {
		return false, raw, fmt.Errorf("写入待确认标记失败: %w", err)
	}
	tmp, err := s.newTempPath("foldfly_save.pending.json.tmp")
	if err != nil {
		return false, raw, err
	}
	cleanup := func() { _ = os.Remove(tmp) }
	f, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, raw, fmt.Errorf("创建待确认标记失败: %w", err)
	}
	if _, werr := f.Write(raw); werr != nil {
		_ = f.Close()
		cleanup()
		return false, raw, fmt.Errorf("写入待确认标记失败: %w", werr)
	}
	if err := s.hook("marker_sync"); err != nil {
		_ = f.Close()
		cleanup()
		return false, raw, fmt.Errorf("同步待确认标记失败: %w", err)
	}
	if serr := f.Sync(); serr != nil {
		_ = f.Close()
		cleanup()
		return false, raw, fmt.Errorf("同步待确认标记失败: %w", serr)
	}
	if cerr := f.Close(); cerr != nil {
		cleanup()
		return false, raw, fmt.Errorf("关闭待确认标记失败: %w", cerr)
	}
	// F03: read the temp back through safeRead (regular file, no symlink, same
	// inode, bounded) instead of os.ReadFile by path.
	vexists, verified, vunsafe, rerr := safeRead(tmp, MaxMarkerBytes)
	if vunsafe != "" || rerr != nil || !vexists || !bytes.Equal(verified, raw) {
		cleanup()
		return false, raw, fmt.Errorf("待确认标记回读校验失败")
	}
	if verr := s.hook("marker_verify"); verr != nil {
		cleanup()
		return false, raw, fmt.Errorf("待确认标记校验失败: %w", verr)
	}
	if rerr := s.hook("marker_rename"); rerr != nil {
		cleanup()
		return false, raw, fmt.Errorf("发布待确认标记失败: %w", rerr)
	}
	// F03: publish the marker without ever replacing an existing path. A hard
	// link fails with EEXIST when a marker appeared concurrently, so an
	// external/unknown marker file is never overwritten; the temp is removed.
	if lerr := os.Link(tmp, s.pendingPath()); lerr != nil {
		cleanup()
		return false, raw, fmt.Errorf("发布待确认标记失败（不覆盖既有路径）: %w", lerr)
	}
	if rerr := os.Remove(tmp); rerr != nil {
		// The marker link is installed; leave the temp for the caller's failure
		// handling (cleanup path removes only the marker this attempt installed).
		return true, raw, fmt.Errorf("清理待确认标记临时文件失败: %w", rerr)
	}
	// From here on the durable marker IS installed on disk; callers MUST treat
	// any error as marker-present (freeze or attempt confirmed cleanup).
	if herr := s.hook("marker_dir_sync"); herr != nil {
		return true, raw, fmt.Errorf("同步待确认标记目录失败: %w", herr)
	}
	if derr := syncDir(s.dir); derr != nil {
		return true, raw, fmt.Errorf("同步待确认标记目录失败: %w", derr)
	}
	return true, raw, nil
}

// markerPathState classifies the durable pending marker path (S12).
type markerPathState int

const (
	markerStateUnknown markerPathState = iota // Lstat failed with a non-ENOENT error
	markerStateAbsent
	markerStatePresent
)

// markerPathStateLocked classifies the durable pending marker path with Lstat,
// distinguishing provably absent, present and unknown (any non-ENOENT error).
func (s *Store) markerPathStateLocked() (markerPathState, error) {
	if herr := s.hook("marker_state_check"); herr != nil {
		return markerStateUnknown, herr
	}
	_, err := os.Lstat(s.pendingPath())
	if err == nil {
		return markerStatePresent, nil
	}
	if os.IsNotExist(err) {
		return markerStateAbsent, nil
	}
	return markerStateUnknown, err
}

// markerAbsentLocked reports whether the marker path is provably absent. A
// non-ENOENT Lstat error is "unknown" and is never reported absent (fail-closed,
// S12): callers must attempt to reinstall evidence or keep an explicit frozen
// error instead of assuming the path is still present.
func (s *Store) markerAbsentLocked() bool {
	st, _ := s.markerPathStateLocked()
	return st == markerStateAbsent
}

// reinstallPendingMarkerLocked best-effort restores exact marker bytes after a
// failed cleanup so the on-disk marker and the frozen in-memory state agree
// across a restart. Evidence only counts when the path is a regular file whose
// bytes equal raw (S14): different bytes, a symlink, a FIFO or an unreadable
// path are rejected. It bypasses fault hooks on purpose and never overwrites
// or follows an existing path (O_EXCL create only succeeds when the path is
// absent; if something else is there the create fails and is not accepted).
func (s *Store) reinstallPendingMarkerLocked(raw []byte) bool {
	path := s.pendingPath()
	if len(raw) == 0 {
		return false
	}
	match := func() bool {
		exists, existing, unsafe, err := safeRead(path, MaxMarkerBytes)
		return err == nil && unsafe == "" && exists && bytes.Equal(existing, raw)
	}
	if match() {
		return true
	}
	if werr := writeExclusiveSynced(path, raw); werr == nil {
		if herr := s.hook("marker_reinstall_dir_sync"); herr != nil {
			return false
		}
		if serr := syncDir(s.dir); serr != nil {
			return false
		}
	}
	// Confirm the path now holds exactly the expected regular-file bytes. This
	// also covers unknown-state paths and a concurrent writer that won the race.
	return match()
}

// removePendingMarkerConfirmedLocked removes the marker and confirms absence
// with a directory sync. On any failure it tries to reinstall the marker bytes
// as evidence so callers can freeze consistently; it reports cleaned only when
// the marker is provably absent after a successful directory sync.
func (s *Store) removePendingMarkerConfirmedLocked(markerRaw []byte) (cleaned bool, detail string) {
	if herr := s.hook("marker_clear"); herr != nil {
		return false, "清理待确认标记失败: " + herr.Error()
	}
	// F02/F03: never remove a marker path that is not provably the exact
	// regular-file bytes this transaction installed. Missing, rewritten,
	// symlinked, FIFO or directory paths are unknown evidence and are preserved.
	if len(markerRaw) > 0 {
		snap := capturePath(s.pendingPath(), MaxMarkerBytes)
		if snap.state != pathPresent {
			return false, "待确认标记在清理前状态异常（" + snap.describe() + "），拒绝删除，保留现场证据"
		}
		if !bytes.Equal(snap.raw, markerRaw) {
			return false, "待确认标记内容与本次事务不一致（可能被外部改写），拒绝删除，保留现场证据"
		}
	}
	if err := os.Remove(s.pendingPath()); err != nil && !os.IsNotExist(err) {
		return false, "删除待确认标记失败: " + err.Error()
	}
	if st, lerr := s.markerPathStateLocked(); st != markerStateAbsent {
		if st == markerStateUnknown {
			// Transient Lstat error after a successful remove: absence is not
			// proven. Reinstall exact evidence so the durable freeze cannot be
			// lost on restart; otherwise keep an explicit frozen error (S12).
			if s.reinstallPendingMarkerLocked(markerRaw) {
				return false, "删除待确认标记后无法确认路径状态（" + lerr.Error() + "），磁盘待确认标记证据已恢复"
			}
			return false, "删除待确认标记后无法确认路径状态（" + lerr.Error() + "）且无法恢复磁盘证据（仅内存冻结）"
		}
		return false, "删除待确认标记后路径仍存在"
	}
	syncErr := s.hook("marker_clear_dir_sync")
	if syncErr == nil {
		syncErr = syncDir(s.dir)
	}
	if syncErr != nil {
		restored := s.reinstallPendingMarkerLocked(markerRaw)
		if restored {
			return false, "同步待确认标记删除失败，磁盘待确认标记证据已恢复: " + syncErr.Error()
		}
		return false, "同步待确认标记删除失败且无法恢复标记证据（仅内存冻结）: " + syncErr.Error()
	}
	if !s.markerAbsentLocked() {
		restored := s.reinstallPendingMarkerLocked(markerRaw)
		if restored {
			return false, "无法确认待确认标记已删除，磁盘待确认标记证据已保留"
		}
		return false, "无法确认待确认标记已删除且未能保留磁盘证据（仅内存冻结）"
	}
	return true, ""
}

// clearPendingMarkerLocked removes the durable marker and fsyncs the directory.
func (s *Store) clearPendingMarkerLocked() error {
	if herr := s.hook("marker_clear"); herr != nil {
		return fmt.Errorf("清理待确认标记失败: %w", herr)
	}
	if err := os.Remove(s.pendingPath()); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("删除待确认标记失败: %w", err)
	}
	if err := syncDir(s.dir); err != nil {
		return fmt.Errorf("同步待确认标记删除失败: %w", err)
	}
	return nil
}

// archivePendingMarkerLocked atomically moves the durable marker to a
// resolved-evidence file without ever overwriting an existing file: it creates
// a hard link at a unique candidate (fails on EEXIST) then removes the marker
// path. If directory sync fails the marker link is restored so memory and disk
// stay consistent and frozen.
func (s *Store) archivePendingMarkerLocked(prefix string) (string, error) {
	path := s.pendingPath()
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	// F03: only a regular file holding the exact marker bytes already loaded
	// into this store may be archived. A symlink, FIFO, directory or rewritten
	// marker is unknown evidence: refuse without linking or removing it.
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", fmt.Errorf("待确认标记路径异常（不是普通文件），拒绝归档并保留现场证据")
	}
	markerSnap := capturePath(path, MaxMarkerBytes)
	if markerSnap.state != pathPresent {
		return "", fmt.Errorf("待确认标记无法读取（%s），拒绝归档并保留现场证据", markerSnap.describe())
	}
	if s.pending != nil && len(s.pending.rawMarker) > 0 && !bytes.Equal(markerSnap.raw, s.pending.rawMarker) {
		return "", fmt.Errorf("待确认标记内容与已加载事务不一致，拒绝归档并保留现场证据")
	}
	stamp := s.now().Unix()
	nameFor := func(n int) string {
		if n == 0 {
			return fmt.Sprintf("%s-%d.json", prefix, stamp)
		}
		return fmt.Sprintf("%s-%d-%d.json", prefix, stamp, n)
	}
	var cand string
	free := false
	// Probe bounded candidates; non-ENOENT stat errors abort instead of looping.
	probe := func(c string) (bool, error) {
		_, err := os.Lstat(c)
		if err == nil {
			return false, nil
		}
		if os.IsNotExist(err) {
			return true, nil
		}
		return false, err
	}
	ok, err := probe(filepath.Join(s.dir, nameFor(0)))
	if err != nil {
		return "", err
	}
	if ok {
		cand, free = filepath.Join(s.dir, nameFor(0)), true
	}
	for n := 1; !free && n < 1000; n++ {
		c := filepath.Join(s.dir, nameFor(n))
		ok, err = probe(c)
		if err != nil {
			return "", err
		}
		if ok {
			cand, free = c, true
		}
	}
	if !free {
		for attempts := 0; attempts < 1000; attempts++ {
			s.seq++
			c := filepath.Join(s.dir, fmt.Sprintf("%s-%d-u%d.json", prefix, stamp, s.seq))
			ok, err = probe(c)
			if err != nil {
				return "", err
			}
			if ok {
				cand, free = c, true
				break
			}
		}
	}
	if !free {
		return "", fmt.Errorf("无法为待确认标记找到唯一归档文件名")
	}
	if err := s.hook("archive_marker_link"); err != nil {
		return "", fmt.Errorf("归档待确认标记失败: %w", err)
	}
	if err := os.Link(path, cand); err != nil {
		return "", fmt.Errorf("归档待确认标记失败（不覆盖已有证据）: %w", err)
	}
	// F03: re-verify the active marker path is still the same inode and exact
	// bytes after the link, before anything is removed or synced.
	if !sameInode(path, cand) {
		// path was replaced by a different file after our link: keep the
		// archive as evidence of the original marker, never remove the new path.
		return filepath.Base(cand), fmt.Errorf("待确认标记在归档链接后被外部替换，未移除当前标记路径（原标记证据保留于 %s）", filepath.Base(cand))
	}
	if !markerSnap.stillMatches(path, MaxMarkerBytes) {
		_ = os.Remove(cand)
		return "", fmt.Errorf("待确认标记在归档链接后被外部改写，拒绝归档并保留现场证据")
	}
	// Make the archive link durable before removing the active marker path.
	if err := syncDir(s.dir); err != nil {
		_ = os.Remove(cand)
		return "", fmt.Errorf("同步归档链接目录失败，活动待确认标记保留: %w", err)
	}
	if err := os.Remove(path); err != nil {
		_ = os.Remove(cand)
		return "", fmt.Errorf("移除已归档待确认标记失败: %w", err)
	}
	if herr := s.hook("archive_marker_dir_sync"); herr != nil {
		// Restore the marker path as a hard link and sync dir so restart still sees pending.
		if lerr := os.Link(cand, path); lerr != nil {
			return filepath.Base(cand), fmt.Errorf("同步标记归档失败且无法恢复活动待确认标记（仅归档 %s 存在，冻结未解除）: %v (%v)", filepath.Base(cand), herr, lerr)
		}
		if serr := syncDir(s.dir); serr != nil {
			return filepath.Base(cand), fmt.Errorf("同步标记归档失败，恢复待确认标记后目录同步仍失败: %v (%v)", herr, serr)
		}
		return "", fmt.Errorf("同步标记归档失败，已恢复待确认标记: %w", herr)
	}
	if err := syncDir(s.dir); err != nil {
		if lerr := os.Link(cand, path); lerr != nil {
			return filepath.Base(cand), fmt.Errorf("同步标记归档失败且无法恢复活动待确认标记（仅归档 %s 存在，冻结未解除）: %v (%v)", filepath.Base(cand), err, lerr)
		}
		if serr := syncDir(s.dir); serr != nil {
			return filepath.Base(cand), fmt.Errorf("同步标记归档失败，恢复待确认标记后目录同步仍失败: %v (%v)", err, serr)
		}
		return "", fmt.Errorf("同步标记归档失败，已恢复待确认标记: %w", err)
	}
	// The active marker path must be provably gone before callers may unfreeze;
	// a marker that reappeared externally keeps the store frozen.
	if st, lerr := s.markerPathStateLocked(); st != markerStateAbsent {
		return filepath.Base(cand), fmt.Errorf("归档后待确认标记路径仍存在或状态未知（%v），写入保持冻结", lerr)
	}
	return filepath.Base(cand), nil
}

// PendingInfo reports whether a durable/in-memory pending publish exists and
// its expected entries digest (read-only, safe for the bridge/UI).
func (s *Store) PendingInfo() (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return false, ""
	}
	return true, s.pending.entriesDigest
}

// pendingStateLocked reports whether main currently matches the pending
// marker bytes + entries (ready for verify) or differs/corrupt (needs a
// user decision). It is advisory for UI text only.
func (s *Store) pendingStateLocked() string {
	if s.pending == nil {
		return PendingStateNone
	}
	exists, mainRaw, unsafe, err := safeRead(s.savePath(), MaxLoadBytes)
	if !exists || unsafe != "" || err != nil {
		return PendingStateStuck
	}
	parsed, perr := parseSave(mainRaw)
	if perr != nil {
		return PendingStateStuck
	}
	if s.pending.entriesDigest != "" && entriesDigest(parsed.Entries) == s.pending.entriesDigest &&
		s.pending.rawSHA256 != "" && sha256Hex(mainRaw) == s.pending.rawSHA256 {
		return PendingStateReady
	}
	return PendingStateStuck
}

// AcceptCurrent explicitly accepts a valid current main file as authoritative
// after a pending/unconfirmed publish. The marker is archived as evidence, the
// main file is left byte-identical, and the old backup is preserved.
func (s *Store) AcceptCurrent() RecoverResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	res := RecoverResult{Status: RecoverStatusFrozen, Locked: s.locked, ReadOnly: s.readOnlyLocked(), Backend: s.backend}
	if s.pending == nil {
		res.Status = RecoverStatusFailed
		res.Error = "当前没有待确认的存档发布事务"
		return res
	}
	res.NeedsRecovery, res.Frozen = true, true
	res.ExpectedEntriesDigest, res.ExpectedMainSHA256 = s.pending.entriesDigest, s.pending.rawSHA256
	if !s.locked || s.readOnlyLocked() {
		res.Status = RecoverStatusReadOnly
		res.Error = "只读模式，无法接受当前主档（主存档、备份与待确认标记均未修改）"
		return res
	}
	if !s.dirIdentityOKLocked() {
		res.Error = "存档目录身份发生变化（可能被重命名或替换），拒绝接受当前主档"
		return res
	}
	mainPath, backupPath := s.savePath(), s.backupPath()
	bakSnap := capturePath(backupPath, MaxLoadBytes)
	if bakSnap.state == pathPresent {
		res.BackupSHA256 = bakSnap.sha
	}
	if bakSnap.state == pathUnknown {
		res.Error = "备份存档状态无法确认（" + bakSnap.reason + "），拒绝接受当前主档"
		return res
	}
	mainSnap := capturePath(mainPath, MaxLoadBytes)
	if mainSnap.state == pathPresent {
		res.MainSHA256 = mainSnap.sha
	}
	if mainSnap.state == pathUnknown {
		res.Error = "主存档路径异常或无法读取（" + mainSnap.reason + "），无法接受"
		return res
	}
	if mainSnap.state == pathAbsent {
		res.Error = "主存档不存在，无法接受当前主档"
		return res
	}
	mainRaw := mainSnap.raw
	parsed, perr := parseSave(mainRaw)
	if perr != nil {
		res.Error = "当前主档无法解析，拒绝接受；请选择恢复已验证备份: " + perr.Error()
		return res
	}
	archive, aerr := s.archivePendingMarkerLocked("foldfly_save.pending-resolved")
	if aerr != nil {
		res.Error = "保留待确认标记证据失败，未接受当前主档: " + aerr.Error()
		return res
	}
	// F02 barrier: after the marker evidence was archived, re-verify that main
	// and backup still hold the exact bytes that were just validated. An
	// external rewrite in the archive window must never be reported as
	// accepted: reinstall the exact marker bytes and stay frozen.
	if !mainSnap.stillMatches(mainPath, MaxLoadBytes) || !bakSnap.stillMatches(backupPath, MaxLoadBytes) {
		mRaw := s.pendingMarkerRawLocked()
		restored := s.reinstallPendingMarkerLocked(mRaw)
		note := "磁盘待确认标记证据已重新安装"
		if !restored {
			note = "无法重新安装待确认标记（仅内存冻结）"
		}
		res.OK = false
		res.Recovered = false
		res.Accepted = false
		res.NeedsRecovery, res.Frozen = true, true
		res.Status = RecoverStatusFrozen
		res.Error = "归档待确认标记后主存档或备份发生外部变化，未接受当前主档（写入保持冻结；" + note + "）"
		if archive != "" {
			res.Notice = "旧事务标记已归档为 " + archive
		}
		return res
	}
	res.OK = true
	res.Status = RecoverStatusRecovered
	res.Recovered = true
	res.Accepted = true
	res.Entries = parsed.Entries
	res.EntriesDigest = entriesDigest(parsed.Entries)
	res.MainSHA256 = sha256Hex(mainRaw)
	res.MatchesPending = s.pending.entriesDigest != "" && res.EntriesDigest == s.pending.entriesDigest && s.pending.rawSHA256 != "" && res.MainSHA256 == s.pending.rawSHA256
	res.NeedsRecovery, res.Frozen = false, false
	res.Notice = "已接受经校验的当前主档并重新加载，写入冻结已解除（旧事务标记已归档"
	if archive != "" {
		res.Notice += "为 " + archive
	}
	res.Notice += "；原备份保留）"
	s.pending = nil
	return res
}

// conflictArchiveName picks a free side file name for preserving the conflicting
// main bytes before restoring a verified backup.
func (s *Store) conflictArchiveName() string {
	// Last resort names are still published via writeExclusiveSynced (O_EXCL)
	// so existing evidence can never be overwritten.
	return s.uniqueArchivePathLocked("foldfly_save.conflict")
}

// writeExclusiveSynced creates path exclusively (O_EXCL), writes raw, fsyncs
// and closes it. On failure it removes only the file this call created. Shared
// by backup-restore conflict evidence and rollback temp writes.
func writeExclusiveSynced(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, werr := f.Write(raw); werr != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return werr
	}
	if serr := f.Sync(); serr != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return serr
	}
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(path)
		return cerr
	}
	return nil
}

// RestoreBackup explicitly restores the verified one-generation backup to the
// main file after archiving the current main bytes as conflict evidence. The
// marker is archived; backup content is not deleted or altered.
func (s *Store) RestoreBackup() RecoverResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	res := RecoverResult{Status: RecoverStatusFrozen, Locked: s.locked, ReadOnly: s.readOnlyLocked(), Backend: s.backend}
	if s.pending == nil {
		res.Status = RecoverStatusFailed
		res.Error = "当前没有待确认的存档发布事务"
		return res
	}
	res.NeedsRecovery, res.Frozen = true, true
	res.ExpectedEntriesDigest, res.ExpectedMainSHA256 = s.pending.entriesDigest, s.pending.rawSHA256
	if !s.locked || s.readOnlyLocked() {
		res.Status = RecoverStatusReadOnly
		res.Error = "只读模式，无法恢复备份（主存档、备份与待确认标记均未修改）"
		return res
	}
	if !s.dirIdentityOKLocked() {
		res.Error = "存档目录身份发生变化（可能被重命名或替换），拒绝恢复备份"
		return res
	}
	mainPath, backupPath := s.savePath(), s.backupPath()
	bakSnap := capturePath(backupPath, MaxLoadBytes)
	if bakSnap.state == pathUnknown {
		res.Error = "读取备份存档失败: " + bakSnap.reason
		return res
	}
	if bakSnap.state == pathAbsent {
		res.Error = "没有可恢复的备份存档"
		return res
	}
	bakRaw := bakSnap.raw
	bakParsed, bperr := parseSave(bakRaw)
	if bperr != nil {
		res.Error = "备份存档损坏，无法恢复: " + bperr.Error()
		return res
	}
	bakHash := sha256Hex(bakRaw)
	res.BackupSHA256 = bakHash
	// Preserve the current main (conflict/corrupt evidence) before replacing it.
	mainSnap := capturePath(mainPath, MaxLoadBytes)
	if mainSnap.state == pathUnknown {
		res.Error = "主存档路径异常或无法读取（" + mainSnap.reason + "），拒绝覆盖"
		return res
	}
	mainExists := mainSnap.state == pathPresent
	mainRaw := mainSnap.raw
	conflictName := ""
	conflictPath := ""
	dropConflict := func() {
		if conflictPath != "" {
			_ = os.Remove(conflictPath)
			conflictPath = ""
			conflictName = ""
		}
	}
	// If main already equals the verified backup (e.g. retry after a prior
	// interrupted restore), do not create a redundant conflict copy.
	if mainExists && !bytes.Equal(mainRaw, bakRaw) {
		conflictPath = s.conflictArchiveName()
		if werr := writeExclusiveSynced(conflictPath, mainRaw); werr != nil {
			res.Error = "保留当前主档冲突证据失败，拒绝恢复: " + werr.Error()
			return res
		}
		if serr := syncDir(s.dir); serr != nil {
			dropConflict()
			res.Error = "同步当前主档冲突证据失败，拒绝恢复: " + serr.Error()
			return res
		}
		conflictName = filepath.Base(conflictPath)
	}
	// Atomically replace main with the backup bytes (exclusive temp → fsync →
	// verify → replace → dir fsync → byte read-back).
	tmp, terr := s.newTempPath("foldfly_save.restore.tmp")
	if terr != nil {
		dropConflict()
		res.Error = "创建恢复临时文件失败: " + terr.Error()
		return res
	}
	if werr := writeExclusiveSynced(tmp, bakRaw); werr != nil {
		dropConflict()
		res.Error = "写入恢复临时文件失败: " + werr.Error()
		return res
	}
	// Verify temporary file bytes BEFORE displacing the existing main save.
	if tSnap := capturePath(tmp, MaxLoadBytes); tSnap.state != pathPresent || !bytes.Equal(tSnap.raw, bakRaw) {
		_ = os.Remove(tmp)
		dropConflict()
		res.Error = "恢复临时文件回读校验失败，未替换主存档"
		return res
	}
	// S15 + F03: re-verify BOTH main and backup bytes were not changed while
	// the restore temp was prepared. Never let the atomic replace clobber a
	// main rewritten after we read it, and never restore from a backup that was
	// rewritten after we verified it: abort and keep external bytes + marker.
	abortChanged := func(msg string) RecoverResult {
		_ = os.Remove(tmp)
		dropConflict()
		res.OK = false
		res.Restored = false
		res.Recovered = false
		res.Frozen = true
		res.NeedsRecovery = true
		res.Status = RecoverStatusFrozen
		res.Error = msg
		return res
	}
	if !mainSnap.stillMatches(mainPath, MaxLoadBytes) {
		return abortChanged("恢复准备期间主存档发生外部变化，拒绝替换（新主存档、备份与待确认标记均保留）")
	}
	if !bakSnap.stillMatches(backupPath, MaxLoadBytes) {
		return abortChanged("恢复准备期间备份存档发生外部变化，拒绝替换（主存档、外部备份与待确认标记均保留）")
	}
	if verr := s.hook("restore_rename"); verr != nil {
		_ = os.Remove(tmp)
		dropConflict()
		res.Error = "恢复替换主存档失败: " + verr.Error()
		return res
	}
	// Re-check once more immediately before the replace so an external rewrite
	// (including one injected at the restore_rename hook) is not overwritten.
	if !mainSnap.stillMatches(mainPath, MaxLoadBytes) {
		return abortChanged("恢复准备期间主存档发生外部变化，拒绝替换（新主存档、备份与待确认标记均保留）")
	}
	if !bakSnap.stillMatches(backupPath, MaxLoadBytes) {
		return abortChanged("恢复准备期间备份存档发生外部变化，拒绝替换（主存档、外部备份与待确认标记均保留）")
	}
	if rerr := replaceFile(tmp, mainPath); rerr != nil {
		_ = os.Remove(tmp)
		dropConflict()
		res.Error = "恢复替换主存档失败: " + rerr.Error()
		return res
	}
	syncErr := s.hook("restore_dir_sync")
	if syncErr == nil {
		syncErr = syncDir(s.dir)
	}
	if serr := syncErr; serr != nil {
		// Main was replaced but directory durability is not proven: keep the
		// pending marker and freeze rather than claiming recovery completed.
		res.OK = false
		res.Restored = false
		res.Recovered = false
		res.Frozen = true
		res.NeedsRecovery = true
		res.Status = RecoverStatusUnconfirmed
		res.Warning = ""
		res.Error = "备份已恢复到主档，但目录同步失败（断电持久性未保证），写入仍保持冻结: " + serr.Error()
		return res
	}
	chkSnap := capturePath(mainPath, MaxLoadBytes)
	if chkSnap.state != pathPresent || !bytes.Equal(chkSnap.raw, bakRaw) {
		res.OK = false
		res.Restored = false
		res.Recovered = false
		res.Frozen = true
		res.NeedsRecovery = true
		res.Status = RecoverStatusUnconfirmed
		res.Warning = ""
		res.Error = "恢复后主档字节校验失败（备份未改动，冲突证据已保留）"
		return res
	}
	// F02 barrier before archiving the marker: backup must still hold the
	// verified bytes; otherwise keep the active marker and stay frozen.
	if !bakSnap.stillMatches(backupPath, MaxLoadBytes) {
		res.OK = false
		res.Restored = false
		res.Recovered = false
		res.Frozen = true
		res.NeedsRecovery = true
		res.Status = RecoverStatusFrozen
		res.Warning = ""
		res.Error = "恢复后备份存档发生外部变化，未归档待确认标记，写入保持冻结（冲突证据已保留）"
		return res
	}
	archive, aerr := s.archivePendingMarkerLocked("foldfly_save.pending-restored")
	if aerr != nil {
		res.OK = false
		res.Restored = false
		res.Recovered = false
		res.Frozen = true
		res.NeedsRecovery = true
		res.Status = RecoverStatusFrozen
		res.Warning = ""
		res.Error = "主档已恢复，但归档待确认标记失败，写入仍保持冻结: " + aerr.Error()
		return res
	}
	// F02 post-archive barrier: main and backup must still hold the restored
	// bytes after the marker evidence was archived. An external rewrite in
	// that window must not be reported as restored: reinstall the marker.
	if !snapshotOfExisting(true, bakRaw).stillMatches(mainPath, MaxLoadBytes) || !bakSnap.stillMatches(backupPath, MaxLoadBytes) {
		mRaw := s.pendingMarkerRawLocked()
		restored := s.reinstallPendingMarkerLocked(mRaw)
		note := "磁盘待确认标记证据已重新安装"
		if !restored {
			note = "无法重新安装待确认标记（仅内存冻结）"
		}
		res.OK = false
		res.Restored = false
		res.Recovered = false
		res.Frozen = true
		res.NeedsRecovery = true
		res.Status = RecoverStatusFrozen
		res.Warning = ""
		res.Error = "归档待确认标记后主存档或备份发生外部变化，恢复未确认（写入保持冻结；" + note + "）"
		if archive != "" {
			res.Notice = "旧事务标记已归档为 " + archive
		}
		return res
	}
	res.OK = true
	res.Status = RecoverStatusRecovered
	res.Recovered = true
	res.Restored = true
	res.Entries = bakParsed.Entries
	res.EntriesDigest = entriesDigest(bakParsed.Entries)
	res.MainSHA256, res.BackupSHA256 = bakHash, bakHash
	res.NeedsRecovery, res.Frozen = false, false
	res.Notice = "已恢复已验证备份到主档并重新加载，写入冻结已解除（"
	if conflictName != "" {
		res.Notice += "冲突主档已归档为 " + conflictName + "；"
	}
	if archive != "" {
		res.Notice += "旧事务标记已归档为 " + archive + "；"
	}
	res.Notice += "备份保留）"
	s.pending = nil
	return res
}

// markerTimeText is kept for deterministic marker timestamps in tests.
func markerTimeText(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
