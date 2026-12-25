// Package desktopstore implements the native desktop save file with OS-level
// cross-process locking and verified atomic commits.
//
// Design (stage 3 P0):
//   - Lock: a persistent regular lock file `foldfly_save.flock` held by an OS
//     file lock (flock on Darwin/Linux, LockFileEx on Windows) for the whole
//     lifetime of the Store. Locks are never removed or guessed by PID; the OS
//     releases them automatically when a process exits or crashes. A legacy
//     `foldfly_save.lock` path (directory or file) or a symlink/non-regular
//     lock path is treated conservatively: the store opens read-only and never
//     deletes, renames or inspects unknown files.
//   - Commit: exclusive temporary file in the same directory → write → fsync →
//     read-back parse + deep entries comparison → rotate valid main to `.bak`
//     (or archive corrupt main) → atomic replace of main → fsync directory →
//     final read-back verification. No failure path deletes the main or backup
//     file; pre-publish failures leave both byte-identical. Post-publish
//     failures report the truth (Published=true) instead of pretending the
//     save did not happen.
//   - Load: never modifies files. Corrupt/empty/unsupported main triggers
//     read-only fallback to a valid one-generation backup with a warning; raw
//     bytes stay untouched until a later successful commit archives them.
package desktopstore

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"foldfly/internal/strictjson"
)

const (
	SaveName       = "foldfly_save.json"
	BackupName     = "foldfly_save.json.bak"
	LockName       = "foldfly_save.flock"
	LegacyLockName = "foldfly_save.lock"
	Schema         = 1

	MaxSaveBytes = 8 << 20
	MaxLoadBytes = 16 << 20
)

// FaultHook lets tests inject failures at named stages of a commit. Returning
// a non-nil error fails that stage with the returned error. Hooks are nil in
// production and never persisted.
type FaultHook func(stage string) error

// FileLock is one OS-level exclusive lock held on an open file descriptor.
type FileLock struct {
	f       *os.File
	path    string
	backend string
}

// Backend reports the OS primitive used ("flock" or "LockFileEx").
func (l *FileLock) Backend() string { return l.backend }

// OpenResult is the JSON shape returned by store_open.
type OpenResult struct {
	OK            bool              `json:"ok"`
	Locked        bool              `json:"locked"`
	ReadOnly      bool              `json:"read_only"`
	LockError     string            `json:"lock_error,omitempty"`
	Backend       string            `json:"backend,omitempty"`
	LegacyLock    bool              `json:"legacy_lock,omitempty"`
	Entries       map[string]string `json:"entries"`
	Notice        string            `json:"notice,omitempty"`
	NoticeTone    string            `json:"notice_tone,omitempty"`
	Recovered     bool              `json:"recovered,omitempty"`
	CorruptMain   bool              `json:"corrupt_main,omitempty"`
	CorruptBackup bool              `json:"corrupt_backup,omitempty"`
	Empty         bool              `json:"empty,omitempty"`
	UnsafePath    bool              `json:"unsafe_path,omitempty"`
	NeedsRecovery bool              `json:"needs_recovery,omitempty"`
	Frozen        bool              `json:"frozen,omitempty"`
	PendingDigest string            `json:"pending_digest,omitempty"`
	PendingState  string            `json:"pending_state,omitempty"`
}

// Save status values (structured persistence result, stage 4 P0).
const (
	SaveStatusFailed      = "failed"      // pre-publish failure or refusal: nothing was written, main/backup unchanged
	SaveStatusSaved       = "saved"       // published AND read-back confirmed (Warning may report dir_sync durability loss)
	SaveStatusUnconfirmed = "unconfirmed" // published (main_may_have_changed) but final read-back failed: writes frozen until Recover
	SaveStatusFrozen      = "frozen"      // a previous unconfirmed publish is still pending; this Save was refused untouched
	SaveStatusReadOnly    = "read_only"   // OS lock not held: nothing was written
)

// SaveResult is the JSON shape returned by store_save and carried (mapped)
// across Session → GDExtension → UI. Callers must branch on Status/OK/
// Published/Confirmed/NeedsRecovery rather than parsing Error text.
type SaveResult struct {
	OK            bool   `json:"ok"`
	Status        string `json:"status"`
	Published     bool   `json:"published"`
	MainChanged   bool   `json:"main_changed"`
	Confirmed     bool   `json:"confirmed"`
	NeedsRecovery bool   `json:"needs_recovery,omitempty"`
	Frozen        bool   `json:"frozen,omitempty"`
	Warning       string `json:"warning,omitempty"`
	Error         string `json:"error,omitempty"`
	MainSHA256    string `json:"main_sha256,omitempty"`
	BackupSHA256  string `json:"backup_sha256,omitempty"`
	EntriesDigest string `json:"entries_digest,omitempty"`
	Archived      string `json:"archived,omitempty"`
	Locked        bool   `json:"locked"`
	ReadOnly      bool   `json:"read_only"`
	Backend       string `json:"backend,omitempty"`
}

// RecoverResult is the JSON shape returned by store_recover / the
// `reload_store` session action. It re-reads the main save from disk and
// compares its entries digest with the unconfirmed publish. Only an exact
// match lifts the write freeze.
type RecoverResult struct {
	OK                    bool              `json:"ok"`
	Recovered             bool              `json:"recovered"`
	Accepted              bool              `json:"accepted,omitempty"`
	Restored              bool              `json:"restored,omitempty"`
	NeedsRecovery         bool              `json:"needs_recovery"`
	Frozen                bool              `json:"frozen"`
	MatchesPending        bool              `json:"matches_pending"`
	Error                 string            `json:"error,omitempty"`
	Warning               string            `json:"warning,omitempty"`
	Notice                string            `json:"notice,omitempty"`
	Entries               map[string]string `json:"entries,omitempty"`
	EntriesDigest         string            `json:"entries_digest,omitempty"`
	ExpectedEntriesDigest string            `json:"expected_entries_digest,omitempty"`
	ExpectedMainSHA256    string            `json:"expected_main_sha256,omitempty"`
	MainSHA256            string            `json:"main_sha256,omitempty"`
	BackupSHA256          string            `json:"backup_sha256,omitempty"`
	Locked                bool              `json:"locked"`
	ReadOnly              bool              `json:"read_only"`
	Backend               string            `json:"backend,omitempty"`
}

// pendingPublish records one published-but-unconfirmed save. While non-nil,
// Save refuses to touch main/backup until Recover confirms the on-disk main
// matches these exact entries.
type pendingPublish struct {
	entries       map[string]string // nil when restored from the durable marker
	entriesDigest string
	// rawSHA256 is the exact byte hash of the document written to the temp
	// file that was atomically published. Confirmation and recovery require
	// both semantic (entries digest) and byte-level equality with it.
	rawSHA256        string
	prevMainSHA256   string
	prevBackupSHA256 string
	createdAt        string
	rawMarker        []byte
	fromMarker       bool
	markerCorrupt    bool
	markerErr        string
}

// Store owns one directory's save file, backup, OS lock and corrupt archive.
type Store struct {
	dir        string
	lock       *FileLock
	dirInfo    os.FileInfo
	locked     bool
	readOnly   bool
	lockErr    string
	backend    string
	legacyLock bool
	closeOnce  bool
	pending    *pendingPublish
	mu         sync.Mutex

	// Hook is test-only fault injection; nil in production.
	Hook FaultHook
	// Now is injectable for deterministic timestamps in tests.
	Now func() time.Time
	seq uint64
}

// Open prepares dir, tries to acquire the OS lock (non-blocking) and records
// the lock state. Lock contention never blocks the UI: the store becomes
// read-only with a clear reason. Call Load() to read entries.
func Open(dir string) *Store {
	if dir != "" {
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
	}
	s := &Store{dir: dir, Now: func() time.Time { return time.Now().UTC() }}
	if dir == "" {
		s.readOnly = true
		s.lockErr = "存档目录为空"
		return s
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		s.readOnly = true
		s.lockErr = "无法创建存档目录: " + err.Error()
		return s
	}
	// Legacy directory lock (stage 1/2) or any other legacy path: refuse
	// conservatively, never touch or remove it.
	legacyPath := filepath.Join(dir, LegacyLockName)
	if info, err := os.Lstat(legacyPath); err == nil {
		s.legacyLock = true
		s.readOnly = true
		if info.Mode().IsRegular() && info.Size() == 0 {
			s.lockErr = "检测到旧版锁文件 foldfly_save.lock，为安全起见以只读方式打开；请确认没有其他 FoldFly 实例后手动移除"
		} else {
			s.lockErr = "检测到旧版锁目录或未知锁路径 foldfly_save.lock，为安全起见以只读方式打开；请确认没有其他 FoldFly 实例后手动移除"
		}
		return s
	} else if !os.IsNotExist(err) {
		s.readOnly = true
		s.lockErr = "无法检查旧版锁路径: " + err.Error()
		return s
	}
	lockPath := filepath.Join(dir, LockName)
	fl, err := openLockFile(lockPath)
	if err != nil {
		s.readOnly = true
		s.lockErr = "无法打开存档锁: " + err.Error()
		return s
	}
	ok, err := fl.TryLock()
	if err != nil {
		_ = fl.Close()
		s.readOnly = true
		s.lockErr = "无法获取存档锁: " + err.Error()
		return s
	}
	s.backend = fl.Backend()
	if !ok {
		// Another live instance owns the OS lock. Close our handle; never
		// unlink or alter the lock file or the holder's data. A pending marker
		// (if present) is still surfaced read-only for conservative display.
		_ = fl.Close()
		s.readOnly = true
		s.lockErr = "另一个 FoldFly 实例正在使用该存档（OS 文件锁活跃），本实例为只读"
		s.loadPendingMarkerLocked()
		return s
	}
	s.lock = fl
	s.locked = true
	if di, diErr := os.Stat(dir); diErr == nil {
		s.dirInfo = di
	}
	s.loadPendingMarkerLocked()
	return s
}

func (s *Store) dirIdentityOKLocked() bool {
	if s.dirInfo == nil {
		return true
	}
	cur, err := os.Stat(s.dir)
	if err != nil {
		return false
	}
	return os.SameFile(s.dirInfo, cur)
}

// Close releases the OS lock (unlock + close). The lock file itself is kept so
// another process can never race a deleted inode; the OS also releases the
// lock automatically if the process crashes.
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closeOnce {
		return
	}
	s.closeOnce = true
	if s.lock != nil {
		_ = s.lock.Close()
		s.lock = nil
	}
	s.pending = nil
	s.locked = false
}

func (s *Store) Dir() string { return s.dir }

// readOnlyLocked is the internal lock-held variant of ReadOnly (sync.Mutex is
// not reentrant).
func (s *Store) readOnlyLocked() bool { return s.readOnly || !s.locked }

// Locked / ReadOnly are safe to call concurrently with Save/Recover/Load/Close.
func (s *Store) Locked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.locked
}

func (s *Store) ReadOnly() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readOnlyLocked()
}

// LockError / Backend / LegacyLock describe immutable state set during Open
// before the Store pointer is returned, so they need no locking.
func (s *Store) LockError() string { return s.lockErr }
func (s *Store) Backend() string   { return s.backend }
func (s *Store) LegacyLock() bool  { return s.legacyLock }

func (s *Store) hook(stage string) error {
	if s.Hook == nil {
		return nil
	}
	return s.Hook(stage)
}

// SetHook installs or clears the test-only fault hook under the store mutex.
// Fault hooks run while the Store mutex is held; they MUST NOT call methods on
// the same Store (Save/Recover/Load/Close/SetHook/...), which would self-deadlock
// because sync.Mutex is not reentrant. Hooks are for file/ports/fault injection
// only and are nil in production.
func (s *Store) SetHook(h FaultHook) {
	s.mu.Lock()
	s.Hook = h
	s.mu.Unlock()
}

func (s *Store) savePath() string   { return filepath.Join(s.dir, SaveName) }
func (s *Store) backupPath() string { return filepath.Join(s.dir, BackupName) }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}

// safeRead reads a regular file without following symlinks. A symlink or other
// non-regular path is reported as unsafe and its target is never opened.
func safeRead(path string, limit int64) (exists bool, raw []byte, unsafeReason string, err error) {
	linfo, lerr := os.Lstat(path)
	if os.IsNotExist(lerr) {
		return false, nil, "", nil
	}
	if lerr != nil {
		return false, nil, "", lerr
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return true, nil, "路径是符号链接", nil
	}
	if !linfo.Mode().IsRegular() {
		return true, nil, "路径不是普通文件", nil
	}
	if linfo.Size() > limit {
		return true, nil, fmt.Sprintf("文件过大: %d 字节", linfo.Size()), nil
	}
	// Open without following a final symlink, then verify the opened
	// descriptor still refers to the same regular inode/size we inspected
	// (closes the Lstat→Open TOCTOU window).
	f, oerr := openNoFollow(path)
	if oerr != nil {
		return true, nil, "", oerr
	}
	defer f.Close()
	finfo, serr := f.Stat()
	if serr != nil {
		return true, nil, "", serr
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return true, nil, "路径在读取期间发生变化（文件身份不一致）", nil
	}
	if finfo.Size() > limit {
		return true, nil, fmt.Sprintf("文件过大: %d 字节", finfo.Size()), nil
	}
	raw, rerr := io.ReadAll(io.LimitReader(f, limit+1))
	if rerr != nil {
		return true, nil, "", rerr
	}
	if int64(len(raw)) > limit {
		return true, nil, fmt.Sprintf("文件过大: 超过 %d 字节", limit), nil
	}
	return true, raw, "", nil
}

// parsedSave is the validated on-disk document.
type parsedSave struct {
	Schema  int
	SavedAt string
	Entries map[string]string
}

// parseSave validates a save document strictly via internal/strictjson:
// one JSON object, schema 1, optional savedAt string, entries object whose
// values are all strings. Unknown/aliased fields, duplicate keys (which Go
// map decoding would otherwise silently collapse), null values and trailing
// content are rejected.
func parseSave(raw []byte) (*parsedSave, error) {
	if len(raw) > MaxLoadBytes {
		return nil, fmt.Errorf("存档过大: %d 字节", len(raw))
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, errors.New("空文件")
	}
	var doc struct {
		Schema  *int              `json:"schema"`
		SavedAt *string           `json:"savedAt"`
		Entries map[string]string `json:"entries"`
	}
	if err := strictjson.DecodeWithLimits(string(raw), &doc, MaxLoadBytes, 32); err != nil {
		return nil, err
	}
	if doc.Schema == nil || *doc.Schema != Schema {
		return nil, errors.New("不支持的存档 schema")
	}
	if doc.Entries == nil {
		return nil, errors.New("缺少 entries 对象")
	}
	savedAt := ""
	if doc.SavedAt != nil {
		savedAt = *doc.SavedAt
	}
	return &parsedSave{Schema: *doc.Schema, SavedAt: savedAt, Entries: doc.Entries}, nil
}

func entriesEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// entriesDigest is the canonical digest of an entries map (encoding/json sorts
// map keys, so it is stable across processes and platforms).
func entriesDigest(entries map[string]string) string {
	if entries == nil {
		entries = map[string]string{}
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return ""
	}
	return sha256Hex(raw)
}

func cloneEntries(entries map[string]string) map[string]string {
	out := make(map[string]string, len(entries))
	for k, v := range entries {
		out[k] = v
	}
	return out
}

// markUnconfirmed records a published-but-unverified save and freezes writes.
func (s *Store) markUnconfirmed(res *SaveResult, entries map[string]string, raw []byte, msg string) SaveResult {
	res.OK = false
	res.Status = SaveStatusUnconfirmed
	res.Published = true
	res.MainChanged = true
	res.Confirmed = false
	res.NeedsRecovery = true
	res.Frozen = true
	res.Error = msg
	res.EntriesDigest = entriesDigest(entries)
	s.pending = &pendingPublish{entries: cloneEntries(entries), entriesDigest: res.EntriesDigest, rawSHA256: sha256Hex(raw), fromMarker: true}
	s.fillHashes(res, s.savePath(), s.backupPath())
	return *res
}

func (s *Store) corruptArchiveName() string {
	stamp := s.now().Unix()
	base := filepath.Join(s.dir, fmt.Sprintf("foldfly_save.corrupt-%d.json", stamp))
	if _, err := os.Lstat(base); os.IsNotExist(err) {
		return base
	}
	for n := 1; n < 1000; n++ {
		cand := filepath.Join(s.dir, fmt.Sprintf("foldfly_save.corrupt-%d-%d.json", stamp, n))
		if _, err := os.Lstat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	for attempt := 0; attempt < 1000; attempt++ {
		s.seq++
		cand := filepath.Join(s.dir, fmt.Sprintf("foldfly_save.corrupt-%d-u%d.json", stamp, s.seq))
		if _, err := os.Lstat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(s.dir, fmt.Sprintf("foldfly_save.corrupt-%d-u%d-%d.json", stamp, os.Getpid(), s.now().UnixNano()))
}

// Load reads the current save (or one-generation backup fallback) without
// modifying any file. Lock state is reported alongside the entries so a
// read-only instance can still display the existing records with a notice.
func (s *Store) Load() OpenResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	res := s.loadLocked()
	s.decoratePendingLocked(&res)
	return res
}

func (s *Store) decoratePendingLocked(res *OpenResult) {
	if s.pending == nil {
		return
	}
	res.NeedsRecovery = true
	res.Frozen = true
	res.PendingDigest = s.pending.entriesDigest
	if s.pending.markerCorrupt {
		res.PendingState = "corrupt_marker"
		msg := "检测到损坏/异常的待确认保存标记（" + s.pending.markerErr + "），写入已冻结；请选择接受当前主档或恢复已验证备份"
		if res.Notice != "" {
			msg += "；" + res.Notice
		}
		res.Notice, res.NoticeTone = msg, "warn"
		return
	}
	res.PendingState = s.pendingStateLocked()
	var msg string
	if res.PendingState == PendingStateReady {
		msg = "检测到上次保存未确认完成：当前主档与待确认写入字节一致，可核对摘要解除冻结，或恢复已验证备份"
	} else {
		msg = "检测到上次保存未确认完成，写入已冻结；请选择接受经校验的当前主档或恢复已验证备份"
	}
	if res.Notice != "" {
		msg += "；" + res.Notice
	}
	res.Notice, res.NoticeTone = msg, "warn"
}

func (s *Store) loadLocked() OpenResult {
	res := OpenResult{
		Entries:    map[string]string{},
		Locked:     s.locked,
		ReadOnly:   s.readOnlyLocked(),
		LockError:  s.lockErr,
		Backend:    s.backend,
		LegacyLock: s.legacyLock,
	}
	if !s.dirIdentityOKLocked() {
		res.ReadOnly = true
		res.Notice = "存档目录身份发生变化（可能被重命名或替换），拒绝读取与写入"
		res.NoticeTone = "warn"
		return res
	}
	mainPath := s.savePath()
	mainExists, mainRaw, mainUnsafe, mainErr := safeRead(mainPath, MaxLoadBytes)
	if mainExists && mainUnsafe != "" {
		res.OK = false
		res.ReadOnly = true
		res.CorruptMain = true
		res.UnsafePath = true
		res.Notice = "主存档路径异常（" + mainUnsafe + "），已拒绝读取与写入（原文件保留）"
		res.NoticeTone = "warn"
		return res
	}
	mainProblem := ""
	if mainExists && mainErr != nil {
		mainProblem = "读取失败: " + mainErr.Error()
	}
	if mainExists && mainErr == nil {
		parsed, err := parseSave(mainRaw)
		if err == nil {
			res.OK = true
			res.Entries = parsed.Entries
			return res
		}
		mainProblem = errorReason(err)
	}
	// Main missing/corrupt: try one-generation backup read-only.
	backupPath := s.backupPath()
	bakExists, bakRaw, bakUnsafe, bakErr := safeRead(backupPath, MaxLoadBytes)
	if bakExists {
		if bakUnsafe == "" && bakErr == nil {
			parsed, err := parseSave(bakRaw)
			if err == nil {
				detail := "主存档缺失"
				if mainExists {
					if mainProblem == "空文件" {
						detail = "主存档为空文件"
					} else {
						detail = "主存档损坏"
					}
				}
				res.OK = true
				res.Entries = parsed.Entries
				res.Recovered = true
				res.CorruptMain = mainExists
				res.Notice = detail + "，已从备份恢复（原文件保留，不会自动覆盖）"
				res.NoticeTone = "warn"
				return res
			}
			reason := "损坏（" + err.Error() + "）"
			res.OK = false
			res.ReadOnly = true
			res.CorruptBackup = true
			res.CorruptMain = mainExists
			res.NoticeTone = "warn"
			if mainExists {
				res.Notice = "主存档与备份均不可用（主存档: " + mainProblem + "；备份: " + reason + "），已按空存档只读启动（原文件保留），保存前请先处理"
			} else {
				res.Notice = "备份存档" + reason + "，已按空存档只读启动（原文件保留）"
			}
			return res
		}
		reason := bakUnsafe
		if reason == "" && bakErr != nil {
			reason = "读取失败: " + bakErr.Error()
		}
		res.OK = false
		res.ReadOnly = true
		res.CorruptBackup = true
		res.CorruptMain = mainExists
		res.NoticeTone = "warn"
		if mainExists {
			res.Notice = "主存档与备份均不可用（主存档: " + mainProblem + "；备份: " + reason + "），已按空存档只读启动（原文件保留），保存前请先处理"
		} else {
			res.Notice = "备份存档路径异常或不可用（" + reason + "），已按空存档只读启动（原文件保留）"
		}
		return res
	}
	if mainExists {
		reason := mainProblem
		if reason == "" {
			reason = "损坏"
		}
		if reason == "空文件" {
			reason = "为空文件"
		} else if !strings.HasPrefix(reason, "读取失败") && !strings.HasPrefix(reason, "空文件") {
			reason = "损坏（" + reason + "）"
		}
		res.OK = false
		res.CorruptMain = true
		res.Notice = "存档" + reason + "且无可用备份，已按空存档启动（原文件保留）"
		res.NoticeTone = "warn"
		return res
	}
	res.OK = true
	res.Empty = true
	return res
}

func errorReason(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if msg == "空文件" {
		return "空文件"
	}
	return msg
}

func (s *Store) newTempPath(prefix string) (string, error) {
	for attempt := 0; attempt < 16; attempt++ {
		s.seq++
		var rnd [6]byte
		if _, err := rand.Read(rnd[:]); err != nil {
			return "", err
		}
		name := fmt.Sprintf(".%s-%d-%d-%s", prefix, os.Getpid(), s.seq, hex.EncodeToString(rnd[:]))
		return filepath.Join(s.dir, name), nil
	}
	return "", errors.New("无法生成唯一临时文件名")
}

// writeTempFile writes raw into a brand-new exclusive temp file in the store
// directory, fsyncs it, closes it and verifies its bytes/parse/entries. Any
// failure removes only the temp file it created.
func (s *Store) writeTempFile(prefix string, raw []byte, entries map[string]string, syncStage, verifyStage string) (string, error) {
	tmp, err := s.newTempPath(prefix)
	if err != nil {
		return "", err
	}
	if err := s.hook("write"); err != nil {
		return "", fmt.Errorf("写入临时存档失败: %w", err)
	}
	f, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("创建临时存档失败: %w", err)
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	n, werr := f.Write(raw)
	if werr != nil {
		cleanup()
		return "", fmt.Errorf("写入临时存档失败: %w", werr)
	}
	if n != len(raw) {
		cleanup()
		return "", fmt.Errorf("写入临时存档不完整: %d/%d", n, len(raw))
	}
	if err := s.hook(syncStage); err != nil {
		cleanup()
		return "", fmt.Errorf("同步临时存档失败: %w", err)
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return "", fmt.Errorf("同步临时存档失败: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("关闭临时存档失败: %w", err)
	}
	// Verify the temp file round-trips exactly before touching main/backup.
	verified, rerr := os.ReadFile(tmp)
	if rerr != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("回读临时存档失败: %w", rerr)
	}
	if len(verified) != len(raw) || string(verified) != string(raw) {
		_ = os.Remove(tmp)
		return "", errors.New("临时存档回读字节不一致")
	}
	parsed, perr := parseSave(verified)
	if perr != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("临时存档校验失败: %w", perr)
	}
	if entries != nil && !entriesEqual(parsed.Entries, entries) {
		_ = os.Remove(tmp)
		return "", errors.New("临时存档 entries 深比较不一致")
	}
	if verifyStage != "" {
		if err := s.hook(verifyStage); err != nil {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("临时存档校验失败: %w", err)
		}
	}
	return tmp, nil
}

// writeDirectAtomic writes raw into target via an exclusive same-directory temp
// file, fsyncs it and atomically replaces target. Used only to roll back a
// backup rotation after a later publish failure.
func writeDirectAtomic(target string, raw []byte) error {
	dir := filepath.Dir(target)
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".rollback-%d-%s", os.Getpid(), hex.EncodeToString(rnd[:])))
	f, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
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

// Save commits entries atomically under the held OS lock. Truthfulness rules
// (Status is the structured contract; Error/Warning are human text):
//   - any pre-publish failure: OK=false, Status=failed, Published=false,
//     MainChanged=false and main/backup are byte-identical to before (temp cleaned)
//   - post-publish read-back verification failure: OK=false, Status=unconfirmed,
//     Published=true, MainChanged=true, Confirmed=false, NeedsRecovery=true,
//     Frozen=true; writes are frozen until Recover confirms the main digest.
//     The backup keeps the previous valid generation; never reported as "not saved".
//   - post-publish directory sync failure + confirmed read-back: OK=true,
//     Status=saved, Confirmed=true, Warning set (main is in place, durability
//     across power loss is not guaranteed)
//   - while an unconfirmed publish is pending: every Save is refused untouched
//     with OK=false, Status=frozen, NeedsRecovery=true, Frozen=true.
func (s *Store) Save(entries map[string]string) SaveResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	res := SaveResult{Status: SaveStatusFailed, Locked: s.locked, ReadOnly: s.readOnlyLocked(), Backend: s.backend}
	if s.pending != nil {
		res.Status = SaveStatusFrozen
		res.NeedsRecovery = true
		res.Frozen = true
		res.EntriesDigest = s.pending.entriesDigest
		res.Error = "上次发布结果尚未确认，写入已冻结；请先重新加载存档并核对主存档摘要，禁止自动重试覆盖"
		if s.pending.markerCorrupt {
			res.Error = "检测到损坏/异常的待确认保存标记，写入已冻结；请选择接受当前主档或恢复已验证备份（" + s.pending.markerErr + "）"
		}
		s.fillHashes(&res, s.savePath(), s.backupPath())
		return res
	}
	if !s.dirIdentityOKLocked() {
		res.Status = SaveStatusFailed
		res.Error = "存档目录身份发生变化（可能被重命名或替换），拒绝写入"
		return res
	}
	if !s.locked {
		res.Status = SaveStatusReadOnly
		if s.lockErr != "" {
			res.Error = "只读模式，未保存: " + s.lockErr
		} else {
			res.Error = "只读模式：未持有独占存档锁，未保存"
		}
		return res
	}
	// A durable marker that was not loaded into pending (e.g. appeared after
	// Open, or an unreadable marker path) must never be attributed to this new
	// Save attempt: freeze and report the existing marker as the pending cause.
	if s.pending == nil && !s.markerAbsentLocked() {
		s.loadPendingMarkerLocked()
		if s.pending == nil {
			s.pending = &pendingPublish{markerCorrupt: true, markerErr: "磁盘存在未加载的待确认标记"}
		}
		res.Status = SaveStatusFrozen
		res.NeedsRecovery = true
		res.Frozen = true
		res.EntriesDigest = s.pending.entriesDigest
		res.Error = "发现已存在的待确认保存标记，写入已冻结；请先核对或显式恢复，禁止自动覆盖"
		s.fillHashes(&res, s.savePath(), s.backupPath())
		return res
	}
	if entries == nil {
		entries = map[string]string{}
	}
	for k := range entries {
		if strings.ContainsRune(k, 0) {
			res.Error = "存档键包含非法 NUL 字符"
			return res
		}
	}
	doc := struct {
		Schema  int               `json:"schema"`
		SavedAt string            `json:"savedAt"`
		Entries map[string]string `json:"entries"`
	}{Schema: Schema, SavedAt: s.now().Format(time.RFC3339Nano), Entries: entries}
	raw, err := json.Marshal(doc)
	if err != nil {
		res.Error = "无法序列化存档: " + err.Error()
		return res
	}
	if len(raw) > MaxSaveBytes {
		res.Error = fmt.Sprintf("存档过大: %d 字节（上限 %d）", len(raw), MaxSaveBytes)
		return res
	}
	// Preflight and commit; main/backup symlinks and non-regular paths are
	// rejected inside saveWithPaths before anything is written.
	return s.saveWithPaths(raw, entries, s.savePath(), s.backupPath())
}

func (s *Store) saveWithPaths(raw []byte, entries map[string]string, mainPath, backupPath string) SaveResult {
	res := SaveResult{Status: SaveStatusFailed, Locked: s.locked, ReadOnly: s.readOnlyLocked(), Backend: s.backend, EntriesDigest: entriesDigest(entries)}
	// 1) Preflight main/backup paths (Lstat, no symlink following).
	mainExists, mainRaw, mainUnsafe, mainReadErr := safeRead(mainPath, MaxLoadBytes)
	if mainUnsafe != "" {
		res.Error = "主存档路径异常（" + mainUnsafe + "），拒绝写入，原文件未改动"
		return res
	}
	if mainExists && mainReadErr != nil {
		res.Error = "读取原主存档失败，未写入: " + mainReadErr.Error()
		return res
	}
	bakExists, bakRaw, bakUnsafe, bakReadErr := safeRead(backupPath, MaxLoadBytes)
	if bakUnsafe != "" {
		res.Error = "备份存档路径异常（" + bakUnsafe + "），拒绝写入，主存档未改动"
		return res
	}
	if bakExists && bakReadErr != nil {
		res.Error = "读取原备份失败，未写入: " + bakReadErr.Error()
		return res
	}
	if err := s.hook("read_main"); err != nil {
		res.Error = "读取原主存档失败，未写入: " + err.Error()
		return res
	}

	// 2) Write + fsync + verify the exclusive temp file.
	tmp, err := s.writeTempFile("foldfly_save.json.tmp", raw, entries, "file_sync", "verify_tmp")
	if err != nil {
		res.Error = err.Error()
		return res
	}
	cleanupTmp := func() {
		if tmp != "" {
			_ = os.Remove(tmp)
		}
	}

	// 2b) Durable publish-intent marker BEFORE touching backup/main. A crash
	// after this point leaves a marker that freezes the next process until an
	// explicit verify/accept/restore decision; a pre-publish failure removes
	// the marker so the untouched main/backup are not falsely frozen.
	markerWritten := false
	mainDisplaced := false
	backupDisplaced := false
	var markerRaw []byte
	sameAsPreflight := func() bool {
		return sameFileBytes(mainPath, mainExists, mainRaw) && sameFileBytes(backupPath, bakExists, bakRaw)
	}
	preFail := func(msg string) SaveResult {
		if markerWritten {
			// Check byte equality BEFORE removing the durable marker so a
			// failed rollback never drops the recovery barrier (S01).
			unchanged := sameAsPreflight()
			if unchanged && !mainDisplaced && !backupDisplaced {
				cleaned, detail := s.removePendingMarkerConfirmedLocked(markerRaw)
				unchangedAfter := sameAsPreflight()
				if cleaned && s.markerAbsentLocked() && unchangedAfter {
					markerWritten = false
					res.Status = SaveStatusFailed
					res.Published = false
					res.MainChanged = false
					res.Frozen = false
					res.NeedsRecovery = false
					res.Error = msg
					s.fillHashes(&res, mainPath, backupPath)
					return res
				}
				if s.markerAbsentLocked() {
					if !s.reinstallPendingMarkerLocked(markerRaw) {
						if detail != "" {
							detail += "；"
						}
						detail += "重装待确认标记失败（仅内存冻结）"
					}
				}
				reason := detail
				if !unchangedAfter {
					if reason != "" {
						reason += "；"
					}
					reason += "主存档或备份字节与写入前不一致"
				}
				if reason != "" {
					msg += "；预发布失败未能确认清理/回滚（写入冻结）: " + reason
				}
			} else {
				reason := "主存档或备份字节与写入前不一致，保留待确认标记"
				if mainDisplaced {
					reason = "原损坏主存档已移位且未能回滚（见 Archived），保留待确认标记"
				} else if backupDisplaced {
					reason = "原备份已改动且未能回滚，保留待确认标记"
				}
				msg += "；预发布失败且回滚未证实（写入冻结）: " + reason
			}
			res.Status = SaveStatusFrozen
			res.Published = false
			res.MainChanged = mainDisplaced
			res.NeedsRecovery = true
			res.Frozen = true
			res.EntriesDigest = entriesDigest(entries)
			s.pending = &pendingPublish{entries: cloneEntries(entries), entriesDigest: res.EntriesDigest, rawSHA256: sha256Hex(raw), fromMarker: true}
			markerWritten = false
		}
		res.Error = msg
		s.fillHashes(&res, mainPath, backupPath)
		return res
	}
	marker := pendingMarker{
		Version: PendingVersion, EntriesDigest: entriesDigest(entries), RawSHA256: sha256Hex(raw),
		CreatedAt: markerTimeText(s.now()),
	}
	if mainExists {
		marker.PrevMainSHA256 = sha256Hex(mainRaw)
	}
	if bakExists {
		marker.PrevBackupSHA256 = sha256Hex(bakRaw)
	}
	installed, mraw, merr := s.writePendingMarkerLocked(marker)
	markerRaw = mraw
	if merr != nil {
		cleanupTmp()
		if !installed {
			if s.markerAbsentLocked() {
				res.Status = SaveStatusFailed
				res.Published = false
				res.MainChanged = false
				res.Frozen = false
				res.NeedsRecovery = false
				res.Error = "待确认保存标记写入失败，主存档与备份未修改: " + merr.Error()
				s.fillHashes(&res, mainPath, backupPath)
				return res
			}
			// A marker path exists although this attempt did not install it:
			// never delete or misattribute unknown evidence; reload the actual
			// on-disk marker and freeze conservatively.
			s.loadPendingMarkerLocked()
			if s.pending == nil {
				s.pending = &pendingPublish{markerCorrupt: true, markerErr: "写入时发现既有标记但回读失败，保守冻结", fromMarker: true}
			}
			res.Status = SaveStatusFrozen
			res.Published = false
			res.MainChanged = false
			res.NeedsRecovery = true
			res.Frozen = true
			if s.pending != nil && !s.pending.markerCorrupt {
				res.EntriesDigest = s.pending.entriesDigest
			}
			res.Error = "待确认保存标记写入失败但磁盘存在既有标记，写入已冻结（主存档与备份未修改）: " + merr.Error()
			s.fillHashes(&res, mainPath, backupPath)
			return res
		}
		// The marker was replaced onto disk, then dir sync failed. Attempt a
		// confirmed cleanup; return an ordinary pre-publish failure ONLY if the
		// marker is provably gone and main/backup bytes are unchanged.
		cleaned, detail := s.removePendingMarkerConfirmedLocked(mraw)
		unchanged := sameAsPreflight()
		if cleaned && s.markerAbsentLocked() && unchanged {
			res.Status = SaveStatusFailed
			res.Published = false
			res.MainChanged = false
			res.Frozen = false
			res.NeedsRecovery = false
			res.Error = "待确认保存标记目录同步失败，已确认清理标记且主存档与备份未修改: " + merr.Error()
			s.fillHashes(&res, mainPath, backupPath)
			return res
		}
		markerRetained := !strings.Contains(detail, "无法恢复标记证据") && !s.markerAbsentLocked()
		if !markerRetained && s.markerAbsentLocked() {
			markerRetained = s.reinstallPendingMarkerLocked(mraw)
		}
		reason := detail
		if cleaned && !unchanged {
			reason = "预检后主存档或备份字节发生变化"
		}
		s.pending = &pendingPublish{entries: cloneEntries(entries), entriesDigest: entriesDigest(entries), rawSHA256: sha256Hex(raw), fromMarker: true}
		res.Status = SaveStatusFrozen
		res.Published = false
		res.MainChanged = false
		res.Confirmed = false
		res.NeedsRecovery = true
		res.Frozen = true
		res.EntriesDigest = entriesDigest(entries)
		evNote := "磁盘标记证据已保留"
		if !markerRetained {
			evNote = "未能确认磁盘标记存在，仅内存冻结"
		}
		res.Error = "待确认保存标记目录同步失败且无法确认清理，写入已冻结（主存档与备份未修改，" + evNote + "）: " + merr.Error()
		if reason != "" {
			res.Error += "；" + reason
		}
		s.fillHashes(&res, mainPath, backupPath)
		return res
	}
	markerWritten = true

	// 3) Rotate or archive the existing main BEFORE publishing the new one.
	// If publishing later fails, the original backup/main bytes are restored so
	// a failed save leaves main and backup byte-identical (or reports truthfully
	// when rollback itself fails).
	var mainValid bool
	if mainExists {
		if _, perr := parseSave(mainRaw); perr == nil {
			mainValid = true
		}
	}
	rotatedBackup := false
	archivedPath := ""
	rollbackPrePublish := func() string {
		notes := []string{}
		if archivedPath != "" {
			if rerr := os.Rename(archivedPath, mainPath); rerr != nil {
				mainDisplaced = true
				notes = append(notes, "原损坏主存档回滚失败（保留于 "+filepath.Base(archivedPath)+"）")
				res.Archived = filepath.Base(archivedPath)
			} else {
				archivedPath = ""
			}
		}
		if rotatedBackup {
			if bakExists {
				if rerr := writeDirectAtomic(backupPath, bakRaw); rerr != nil {
					backupDisplaced = true
					notes = append(notes, "原备份回滚失败: "+rerr.Error())
				}
			} else if rerr := os.Remove(backupPath); rerr != nil && !os.IsNotExist(rerr) {
				backupDisplaced = true
				notes = append(notes, "移除刚生成的备份失败: "+rerr.Error())
			}
		}
		if len(notes) == 0 {
			return ""
		}
		return "；回滚异常: " + strings.Join(notes, "；")
	}
	if mainExists && mainValid {
		// Previous valid main → backup (write temp, fsync, verify, replace).
		btmp, berr := s.writeTempFile("foldfly_save.json.bak.tmp", mainRaw, nil, "backup_sync", "backup_verify")
		if berr != nil {
			cleanupTmp()
			return preFail("备份轮换失败，主存档未修改: " + berr.Error())
		}
		if err := s.hook("backup_rename"); err != nil {
			_ = os.Remove(btmp)
			cleanupTmp()
			return preFail("备份轮换失败，主存档未修改: " + err.Error())
		}
		if rerr := replaceFile(btmp, backupPath); rerr != nil {
			_ = os.Remove(btmp)
			cleanupTmp()
			return preFail("备份轮换替换失败，主存档未修改: " + rerr.Error())
		}
		rotatedBackup = true
	} else if mainExists {
		// Corrupt/empty main: archive raw evidence, never overwrite it silently.
		if err := s.hook("archive_rename"); err != nil {
			cleanupTmp()
			return preFail("损坏主存档归档失败，未覆盖主存档: " + err.Error())
		}
		archivePath := s.corruptArchiveName()
		if err := os.Link(mainPath, archivePath); err != nil {
			cleanupTmp()
			return preFail("损坏主存档归档失败（不覆盖已有证据），未覆盖主存档: " + err.Error())
		}
		if err := os.Remove(mainPath); err != nil {
			_ = os.Remove(archivePath)
			cleanupTmp()
			return preFail("损坏主存档归档失败（移除原主档失败），未覆盖主存档: " + err.Error())
		}
		archivedPath = archivePath
		res.Archived = filepath.Base(archivePath)
	}
	// Make the backup rotation / corrupt archive rename durable before
	// publishing the new main. Failure rolls back both and is a pre-publish
	// failure (marker cleaned/frozen truthfully by preFail).
	if rotatedBackup || archivedPath != "" {
		if derr := syncDir(s.dir); derr != nil {
			cleanupTmp()
			note := rollbackPrePublish()
			return preFail("同步备份/归档目录失败，主存档未修改: " + derr.Error() + note)
		}
	}

	// 4) Publish: atomic replace of main with the verified temp file.
	if err := s.hook("publish_rename"); err != nil {
		cleanupTmp()
		note := rollbackPrePublish()
		return preFail("原子替换主存档失败，主存档与备份保持原样: " + err.Error() + note)
	}
	if rerr := replaceFile(tmp, mainPath); rerr != nil {
		cleanupTmp()
		note := rollbackPrePublish()
		return preFail("原子替换主存档失败，主存档与备份保持原样: " + rerr.Error() + note)
	}
	tmp = ""
	res.Published = true
	res.MainChanged = true

	// Post-publish hook: tests may inject an error here or mutate/remove the
	// freshly published main to reproduce real read-back anomalies.
	if herr := s.hook("post_publish"); herr != nil {
		return s.markUnconfirmed(&res, entries, raw, "主存档已替换，但发布后处理失败（备份保留上一有效版本）: "+herr.Error())
	}

	// 5) fsync directory. After publish, a failure is a durability warning, not
	// a false "save failed" report.
	if derr := s.hook("dir_sync"); derr != nil {
		res.Warning = "主存档已写入，但目录同步失败（断电持久性未保证）: " + derr.Error()
	} else if serr := syncDir(s.dir); serr != nil {
		res.Warning = "主存档已写入，但目录同步失败（断电持久性未保证）: " + serr.Error()
	}

	// 6) Final read-back verification. If the published main cannot be read
	// back and confirmed, the result is unconfirmed: writes freeze until a
	// reload compares the main digest with the intended entries.
	if err := s.hook("verify_final"); err != nil {
		return s.markUnconfirmed(&res, entries, raw, "主存档已替换，但回读校验失败（备份保留上一有效版本）: "+err.Error())
	}
	ffExists, finalRaw, ffUnsafe, ferr := safeRead(mainPath, MaxLoadBytes)
	if !ffExists {
		return s.markUnconfirmed(&res, entries, raw, "主存档已替换，但回读时主档缺失（备份保留上一有效版本）")
	}
	if ffUnsafe != "" {
		return s.markUnconfirmed(&res, entries, raw, "主存档已替换，但回读路径异常（"+ffUnsafe+"；备份保留上一有效版本）")
	}
	if ferr != nil {
		return s.markUnconfirmed(&res, entries, raw, "主存档已替换，但回读失败（备份保留上一有效版本）: "+ferr.Error())
	}
	// Byte-exact confirmation: the published file must equal the exact bytes
	// written to the verified temp file. Same entries with extra metadata or
	// trailing bytes is NOT a confirmed save.
	if !bytes.Equal(finalRaw, raw) {
		finalHash := sha256Hex(finalRaw)
		return s.markUnconfirmed(&res, entries, raw, "主存档已替换，但回读字节与写入内容不一致（可能被外部改写或附加元数据；写入摘要 "+sha256Hex(raw)+"，实际 "+finalHash+"；备份保留上一有效版本）")
	}
	finalParsed, perr := parseSave(finalRaw)
	if perr != nil {
		return s.markUnconfirmed(&res, entries, raw, "主存档已替换，但回读解析失败（备份保留上一有效版本）: "+perr.Error())
	}
	if !entriesEqual(finalParsed.Entries, entries) {
		return s.markUnconfirmed(&res, entries, raw, "主存档已替换，但回读 entries 与预期不一致（备份保留上一有效版本）")
	}
	// Confirmed bytes: clear the durable marker with proof of deletion. A
	// cleanup/sync failure restores the marker bytes as evidence and keeps the
	// publish unconfirmed/frozen so the next start cannot bypass it silently.
	if cleaned, detail := s.removePendingMarkerConfirmedLocked(markerRaw); !cleaned {
		if s.markerAbsentLocked() {
			if !s.reinstallPendingMarkerLocked(markerRaw) {
				detail += "；重装待确认标记失败"
			}
		}
		return s.markUnconfirmed(&res, entries, raw, "主存档已写入并核对一致，但待确认标记清理失败（写入冻结，故障证据保留）: "+detail)
	}
	res.OK = true
	res.Status = SaveStatusSaved
	res.Confirmed = true
	res.NeedsRecovery = false
	res.Frozen = false
	res.Error = ""
	res.EntriesDigest = entriesDigest(entries)
	s.fillHashes(&res, mainPath, backupPath)
	return res
}

// Recover reloads the main save from disk and compares it with an unconfirmed
// publish. Only an exact entries match clears the pending freeze; any read,
// parse or digest mismatch keeps writes frozen and leaves both files intact.
// It never writes, rotates or deletes anything.
func (s *Store) Recover() RecoverResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	res := RecoverResult{
		Locked:        s.locked,
		ReadOnly:      s.readOnlyLocked(),
		Backend:       s.backend,
		NeedsRecovery: s.pending != nil,
		Frozen:        s.pending != nil,
	}
	if s.pending != nil {
		res.ExpectedEntriesDigest = s.pending.entriesDigest
		res.ExpectedMainSHA256 = s.pending.rawSHA256
	}
	if !s.dirIdentityOKLocked() {
		res.Error = "存档目录身份发生变化（可能被重命名或替换），拒绝核对恢复"
		return res
	}
	mainPath := s.savePath()
	backupPath := s.backupPath()
	if bExists, braw, bUnsafe, bErr := safeRead(backupPath, MaxLoadBytes); bExists && bUnsafe == "" && bErr == nil {
		res.BackupSHA256 = sha256Hex(braw)
	}
	mainExists, mainRaw, mainUnsafe, mainErr := safeRead(mainPath, MaxLoadBytes)
	if mainExists && mainRaw != nil {
		res.MainSHA256 = sha256Hex(mainRaw)
	}
	if s.pending != nil {
		if s.pending.markerCorrupt {
			res.Error = "待确认保存标记损坏/异常，无法自动核对；请选择接受当前主档或恢复已验证备份（" + s.pending.markerErr + "）"
			return res
		}
		if s.pending.entriesDigest == "" || s.pending.rawSHA256 == "" {
			res.Error = "待确认发布缺少期望条目摘要或原始字节哈希，拒绝自动解锁（fail-closed）"
			return res
		}
	}
	if mainExists && mainUnsafe != "" {
		res.Error = "主存档路径异常（" + mainUnsafe + "），无法重新加载核对"
		return res
	}
	if !mainExists {
		res.Error = "主存档不存在，无法重新加载核对"
		return res
	}
	if mainErr != nil {
		res.Error = "重新加载主存档失败: " + mainErr.Error()
		return res
	}
	res.MainSHA256 = sha256Hex(mainRaw)
	parsed, perr := parseSave(mainRaw)
	if perr != nil {
		res.Error = "主存档无法解析，重新加载核对失败: " + perr.Error()
		return res
	}
	res.Entries = parsed.Entries
	res.EntriesDigest = entriesDigest(parsed.Entries)
	if s.pending == nil {
		res.OK = true
		res.Notice = "已重新加载主存档"
		return res
	}
	if res.EntriesDigest != s.pending.entriesDigest || (s.pending.entries != nil && !entriesEqual(parsed.Entries, s.pending.entries)) {
		res.MatchesPending = false
		res.Error = fmt.Sprintf("主存档与待确认内容不一致（期望摘要 %s，实际摘要 %s）；继续保持写入冻结，原备份保留", s.pending.entriesDigest, res.EntriesDigest)
		return res
	}
	// Fail-closed: a missing/mismatched raw byte hash never unlocks.
	if s.pending.rawSHA256 == "" || res.MainSHA256 != s.pending.rawSHA256 {
		res.MatchesPending = false
		res.Error = fmt.Sprintf("主存档字节与待确认写入不一致（期望 %s，实际 %s）；业务内容可能相同但元数据/尾随字节不同，继续保持写入冻结，原备份保留", s.pending.rawSHA256, res.MainSHA256)
		return res
	}
	// Re-verify exact main bytes immediately before lifting the freeze so an
	// external change between initial read and marker removal cannot unlock (S08).
	if !sameFileBytes(mainPath, true, mainRaw) {
		res.MatchesPending = false
		res.Error = "核对期间主存档发生外部变化，继续保持写入冻结"
		return res
	}
	mRaw := s.pendingMarkerRawLocked()
	if cleaned, detail := s.removePendingMarkerConfirmedLocked(mRaw); !cleaned {
		if s.markerAbsentLocked() {
			if !s.reinstallPendingMarkerLocked(mRaw) {
				detail += "；重装待确认标记失败（仅内存冻结）"
			}
		}
		res.Error = "主档摘要已一致，但清理待确认标记失败，继续保持写入冻结: " + detail
		return res
	}
	s.pending = nil
	res.OK = true
	res.Recovered = true
	res.MatchesPending = true
	res.NeedsRecovery = false
	res.Frozen = false
	res.Notice = "已重新加载主存档并核对摘要一致，写入已恢复"
	return res
}

// sameFileBytes reports whether path has exactly the expected existence and
// byte content, read through safeRead (bounded, no-follow).
func sameFileBytes(path string, exists bool, orig []byte) bool {
	ex, raw, unsafe, err := safeRead(path, MaxLoadBytes)
	if unsafe != "" || err != nil || ex != exists {
		return false
	}
	if !exists {
		return true
	}
	return bytes.Equal(raw, orig)
}

func (s *Store) fillHashes(res *SaveResult, mainPath, backupPath string) {
	if exists, raw, unsafe, err := safeRead(mainPath, MaxLoadBytes); exists && unsafe == "" && err == nil {
		res.MainSHA256 = sha256Hex(raw)
	}
	if exists, raw, unsafe, err := safeRead(backupPath, MaxLoadBytes); exists && unsafe == "" && err == nil {
		res.BackupSHA256 = sha256Hex(raw)
	}
}
