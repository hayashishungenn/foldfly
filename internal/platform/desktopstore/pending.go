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
	m := pendingMarker{
		Version: PendingVersion, EntriesDigest: s.pending.entriesDigest,
		RawSHA256: s.pending.rawSHA256, CreatedAt: markerTimeText(s.now()),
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
	if !exists {
		return
	}
	if unsafe != "" || err != nil {
		reason := unsafe
		if reason == "" && err != nil {
			reason = err.Error()
		}
		s.pending = &pendingPublish{markerCorrupt: true, markerErr: "待确认事务标记路径异常/读取失败: " + reason}
		return
	}
	var m pendingMarker
	if derr := strictjson.DecodeWithLimits(string(raw), &m, MaxMarkerBytes, 4); derr != nil {
		s.pending = &pendingPublish{markerCorrupt: true, markerErr: "待确认事务标记损坏: " + derr.Error()}
		return
	}
	if m.Version != PendingVersion || !isHex64(m.EntriesDigest) || !isHex64(m.RawSHA256) {
		s.pending = &pendingPublish{markerCorrupt: true, markerErr: "待确认事务标记版本或摘要无效"}
		return
	}
	s.pending = &pendingPublish{entriesDigest: m.EntriesDigest, rawSHA256: m.RawSHA256, fromMarker: true}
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
	verified, rerr := os.ReadFile(tmp)
	if rerr != nil || !bytes.Equal(verified, raw) {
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
	if rerr := replaceFile(tmp, s.pendingPath()); rerr != nil {
		cleanup()
		return false, raw, fmt.Errorf("发布待确认标记失败: %w", rerr)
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

// markerAbsentLocked reports whether no durable pending marker path exists
// (regular file, symlink or anything else).
func (s *Store) markerAbsentLocked() bool {
	_, err := os.Lstat(s.pendingPath())
	return os.IsNotExist(err)
}

// reinstallPendingMarkerLocked best-effort restores exact marker bytes after a
// failed cleanup so the on-disk marker and the frozen in-memory state agree
// across a restart. It bypasses fault hooks and intentionally does not follow
// symlinks (O_EXCL create only succeeds when the path is absent).
func (s *Store) reinstallPendingMarkerLocked(raw []byte) bool {
	path := s.pendingPath()
	if len(raw) == 0 {
		return false
	}
	if _, err := os.Lstat(path); err == nil {
		return true // already present; evidence retained
	} else if !os.IsNotExist(err) {
		return false
	}
	if err := writeExclusiveFile(path, raw); err == nil {
		_, lerr := os.Lstat(path)
		return lerr == nil
	}
	return false
}

// removePendingMarkerConfirmedLocked removes the marker and confirms absence
// with a directory sync. On any failure it tries to reinstall the marker bytes
// as evidence so callers can freeze consistently; it reports cleaned only when
// the marker is provably absent after a successful directory sync.
func (s *Store) removePendingMarkerConfirmedLocked(markerRaw []byte) (cleaned bool, detail string) {
	if herr := s.hook("marker_clear"); herr != nil {
		return false, "清理待确认标记失败: " + herr.Error()
	}
	if err := os.Remove(s.pendingPath()); err != nil && !os.IsNotExist(err) {
		return false, "删除待确认标记失败: " + err.Error()
	}
	if !s.markerAbsentLocked() {
		return false, "删除待确认标记后路径仍存在"
	}
	syncErr := s.hook("marker_clear_dir_sync")
	if syncErr == nil {
		syncErr = syncDir(s.dir)
	}
	if syncErr != nil {
		restored := s.reinstallPendingMarkerLocked(markerRaw)
		if restored {
			return false, "同步待确认标记删除失败，已保留标记证据: " + syncErr.Error()
		}
		return false, "同步待确认标记删除失败且无法恢复标记证据: " + syncErr.Error()
	}
	if !s.markerAbsentLocked() {
		restored := s.reinstallPendingMarkerLocked(markerRaw)
		if restored {
			return false, "无法确认待确认标记已删除，已保留标记证据"
		}
		return false, "无法确认待确认标记已删除"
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

// archivePendingMarkerLocked renames the durable marker to a resolved-evidence
// file instead of deleting it, returning the archive base name ("" if absent).
func (s *Store) archivePendingMarkerLocked(prefix string) (string, error) {
	path := s.pendingPath()
	if _, err := os.Lstat(path); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	stamp := s.now().Unix()
	cand := filepath.Join(s.dir, fmt.Sprintf("%s-%d.json", prefix, stamp))
	free := false
	if _, err := os.Lstat(cand); os.IsNotExist(err) {
		free = true
	}
	if !free {
		for n := 1; n < 1000; n++ {
			try := filepath.Join(s.dir, fmt.Sprintf("%s-%d-%d.json", prefix, stamp, n))
			if _, err := os.Lstat(try); os.IsNotExist(err) {
				cand = try
				free = true
				break
			}
		}
	}
	if !free {
		// Never overwrite an existing evidence file; fall back to a unique
		// sequence-suffixed name instead of reusing the last candidate.
		for {
			s.seq++
			try := filepath.Join(s.dir, fmt.Sprintf("%s-%d-u%d.json", prefix, stamp, s.seq))
			if _, err := os.Lstat(try); os.IsNotExist(err) {
				cand = try
				break
			}
		}
	}
	if err := os.Rename(path, cand); err != nil {
		return "", fmt.Errorf("归档待确认标记失败: %w", err)
	}
	if err := syncDir(s.dir); err != nil {
		return filepath.Base(cand), fmt.Errorf("同步标记归档失败: %w", err)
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
	_, mainRaw, unsafe, err := safeRead(s.savePath(), MaxLoadBytes)
	if unsafe != "" || err != nil {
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
	res := RecoverResult{Locked: s.locked, ReadOnly: s.ReadOnly(), Backend: s.backend}
	if s.pending == nil {
		res.Error = "当前没有待确认的存档发布事务"
		return res
	}
	res.NeedsRecovery, res.Frozen = true, true
	res.ExpectedEntriesDigest, res.ExpectedMainSHA256 = s.pending.entriesDigest, s.pending.rawSHA256
	if !s.locked {
		res.Error = "只读模式，无法接受当前主档"
		return res
	}
	mainPath, backupPath := s.savePath(), s.backupPath()
	if bExists, braw, bUnsafe, bErr := safeRead(backupPath, MaxLoadBytes); bExists && bUnsafe == "" && bErr == nil {
		res.BackupSHA256 = sha256Hex(braw)
	}
	mainExists, mainRaw, mainUnsafe, mainErr := safeRead(mainPath, MaxLoadBytes)
	if mainExists && mainUnsafe != "" {
		res.Error = "主存档路径异常（" + mainUnsafe + "），无法接受"
		return res
	}
	if !mainExists {
		res.Error = "主存档不存在，无法接受当前主档"
		return res
	}
	if mainErr != nil {
		res.Error = "读取主存档失败，无法接受: " + mainErr.Error()
		return res
	}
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
	res.OK = true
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
	stamp := s.now().Unix()
	base := filepath.Join(s.dir, fmt.Sprintf("foldfly_save.conflict-%d.json", stamp))
	if _, err := os.Lstat(base); os.IsNotExist(err) {
		return base
	}
	for n := 1; n < 1000; n++ {
		cand := filepath.Join(s.dir, fmt.Sprintf("foldfly_save.conflict-%d-%d.json", stamp, n))
		if _, err := os.Lstat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	s.seq++
	return filepath.Join(s.dir, fmt.Sprintf("foldfly_save.conflict-%d-u%d.json", stamp, s.seq))
}

func writeExclusiveFile(path string, raw []byte) error {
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
	res := RecoverResult{Locked: s.locked, ReadOnly: s.ReadOnly(), Backend: s.backend}
	if s.pending == nil {
		res.Error = "当前没有待确认的存档发布事务"
		return res
	}
	res.NeedsRecovery, res.Frozen = true, true
	res.ExpectedEntriesDigest, res.ExpectedMainSHA256 = s.pending.entriesDigest, s.pending.rawSHA256
	if !s.locked {
		res.Error = "只读模式，无法恢复备份"
		return res
	}
	mainPath, backupPath := s.savePath(), s.backupPath()
	bakExists, bakRaw, bakUnsafe, bakErr := safeRead(backupPath, MaxLoadBytes)
	if !bakExists {
		res.Error = "没有可恢复的备份存档"
		return res
	}
	if bakUnsafe != "" {
		res.Error = "备份存档路径异常（" + bakUnsafe + "），拒绝恢复"
		return res
	}
	if bakErr != nil {
		res.Error = "读取备份存档失败: " + bakErr.Error()
		return res
	}
	bakParsed, bperr := parseSave(bakRaw)
	if bperr != nil {
		res.Error = "备份存档损坏，无法恢复: " + bperr.Error()
		return res
	}
	bakHash := sha256Hex(bakRaw)
	res.BackupSHA256 = bakHash
	// Preserve the current main (conflict/corrupt evidence) before replacing it.
	mainExists, mainRaw, mainUnsafe, mainErr := safeRead(mainPath, MaxLoadBytes)
	if mainExists && mainUnsafe != "" {
		res.Error = "主存档路径异常（" + mainUnsafe + "），拒绝覆盖"
		return res
	}
	if mainExists && mainErr != nil {
		res.Error = "读取当前主存档失败，无法保留证据，拒绝恢复: " + mainErr.Error()
		return res
	}
	conflictName := ""
	conflictPath := ""
	if mainExists {
		conflictPath = s.conflictArchiveName()
		if werr := writeExclusiveFile(conflictPath, mainRaw); werr != nil {
			res.Error = "保留当前主档冲突证据失败，拒绝恢复: " + werr.Error()
			return res
		}
		if serr := syncDir(s.dir); serr != nil {
			res.Error = "同步当前主档冲突证据失败，拒绝恢复: " + serr.Error()
			return res
		}
		conflictName = filepath.Base(conflictPath)
	}
	dropConflict := func() {
		if conflictPath != "" {
			_ = os.Remove(conflictPath)
			conflictPath = ""
			conflictName = ""
		}
	}
	// Atomically replace main with the backup bytes (exclusive temp → fsync →
	// verify → replace → dir fsync → byte read-back).
	tmp, terr := s.newTempPath("foldfly_save.restore.tmp")
	if terr != nil {
		res.Error = "创建恢复临时文件失败: " + terr.Error()
		return res
	}
	if werr := writeExclusiveFile(tmp, bakRaw); werr != nil {
		res.Error = "写入恢复临时文件失败: " + werr.Error()
		return res
	}
	if verr := s.hook("restore_rename"); verr != nil {
		_ = os.Remove(tmp)
		dropConflict()
		res.Error = "恢复替换主存档失败: " + verr.Error()
		return res
	}
	if rerr := replaceFile(tmp, mainPath); rerr != nil {
		_ = os.Remove(tmp)
		dropConflict()
		res.Error = "恢复替换主存档失败: " + rerr.Error()
		return res
	}
	if serr := syncDir(s.dir); serr != nil {
		res.Warning = "备份已恢复到主档，但目录同步失败（断电持久性未保证）: " + serr.Error()
	}
	chkExists, chkRaw, chkUnsafe, chkErr := safeRead(mainPath, MaxLoadBytes)
	if !chkExists || chkUnsafe != "" || chkErr != nil || !bytes.Equal(chkRaw, bakRaw) {
		res.Error = "恢复后主档字节校验失败（备份未改动，冲突证据已保留）"
		return res
	}
	archive, aerr := s.archivePendingMarkerLocked("foldfly_save.pending-restored")
	if aerr != nil {
		res.Error = "主档已恢复，但归档待确认标记失败，写入仍保持冻结: " + aerr.Error()
		return res
	}
	res.OK = true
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
