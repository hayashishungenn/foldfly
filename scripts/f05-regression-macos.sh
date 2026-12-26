#!/bin/sh
# F05 regression harness (v0.7.3): bridge lock + prepare script hardening.
# Runs only in private mktemp workspaces (spaces/Chinese paths); never writes
# the real module cache, godot/extensions or build/ of the repository.
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/foldfly-f05-XXXXXX")" || exit 1
trap 'rm -rf "$WORK"' EXIT
PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); printf 'PASS %s\n' "$1"; }
bad() { FAIL=$((FAIL + 1)); printf 'FAIL %s: %s\n' "$1" "$2"; }
check() { # name condition-desc rc
  if [ "$3" -eq 0 ]; then ok "$1"; else bad "$1" "$2"; fi
}

# ---------------------------------------------------------------------------
# A. with-bridge-lock.sh in a workspace whose path contains spaces + Chinese
# ---------------------------------------------------------------------------
BASE="$WORK/空格 目录 桥接"
mkdir -p "$BASE/godot/extensions" "$BASE/scripts"
cp "$ROOT/scripts/with-bridge-lock.sh" "$BASE/scripts/with-bridge-lock.sh"
S="$BASE/scripts/with-bridge-lock.sh"
L="$BASE/godot/extensions/.bridge.lock"

sh "$S" sh -c 'exit 0' >/dev/null 2>&1
check "A1a exit0 preserved" "rc=$?" $?
sh "$S" sh -c 'exit 7' >/dev/null 2>&1
rc=$?
[ "$rc" -eq 7 ] && [ ! -e "$L" ]
c=$?
check "A1b exit7 preserved and lock released" "rc=$rc lock=$(ls -d "$L" 2>/dev/null)" $c

# A2: forged legacy flag / forged token never re-enter
sh "$S" sh -c "touch '$BASE/held'; sleep 2" >/dev/null 2>&1 &
holder=$!
i=0
while [ ! -e "$BASE/held" ] && [ "$i" -lt 100 ]; do sleep 0.05; i=$((i + 1)); done
FOLDFLY_BRIDGE_LOCK_HELD=1 FOLDFLY_BRIDGE_LOCK_MAX_TRIES=4 FOLDFLY_BRIDGE_LOCK_SLEEP=0.1 \
  sh "$S" sh -c "touch '$BASE/forged-ran'" >/dev/null 2>&1
rc=$?
[ "$rc" -ne 0 ] && [ ! -e "$BASE/forged-ran" ] && [ -d "$L" ]
check "A2a forged FOLDFLY_BRIDGE_LOCK_HELD rejected (waits, times out)" "rc=$rc ran=$(ls "$BASE/forged-ran" 2>/dev/null) lock=$(ls -d "$L" 2>/dev/null)" $?
FOLDFLY_BRIDGE_LOCK_TOKEN=forged-token FOLDFLY_BRIDGE_LOCK_MAX_TRIES=4 FOLDFLY_BRIDGE_LOCK_SLEEP=0.1 \
  sh "$S" sh -c "touch '$BASE/forged-token-ran'" >/dev/null 2>&1
rc=$?
[ "$rc" -ne 0 ] && [ ! -e "$BASE/forged-token-ran" ]
check "A2b forged token rejected" "rc=$rc" $?
wait "$holder" 2>/dev/null
[ ! -e "$L" ]
c=$?
check "A2c holder release leaves no lock" "lock=$(ls -d "$L" 2>/dev/null)" $c

# A3: genuine token re-entry from inside the critical section
sh "$S" sh -c "sh '$S' sh -c \"touch '$BASE/nested'\" && echo nested-rc=\$?" > "$BASE/nested.out" 2>&1
rc=$?
[ "$rc" -eq 0 ] && [ -e "$BASE/nested" ] && grep -q 'nested-rc=0' "$BASE/nested.out" && [ ! -e "$L" ]
check "A3 verified token reentrancy works" "rc=$rc out=$(cat "$BASE/nested.out" 2>/dev/null)" $?

# A4: owner write failure aborts before critical section and releases lock
FOLDFLY_TEST_FAULT_LOCK_OWNER_WRITE=1 sh "$S" sh -c "touch '$BASE/ownerfail-ran'" > "$BASE/ownerfail.out" 2>&1
rc=$?
[ "$rc" -eq 1 ] && [ ! -e "$BASE/ownerfail-ran" ] && [ ! -e "$L" ] && grep -q 'failed to record/verify' "$BASE/ownerfail.out"
c=$?
check "A4 owner write failure releases lock and refuses critical section" "rc=$rc ran=$(ls "$BASE/ownerfail-ran" 2>/dev/null) lock=$(ls -d "$L" 2>/dev/null)" $c

# A5: stale lock with missing owner (old mtime) is reclaimed
mkdir "$L" && touch -t 200001010000 "$L"
sh "$S" sh -c "touch '$BASE/stale-missing-ran'" >/dev/null 2>&1
rc=$?
[ "$rc" -eq 0 ] && [ -e "$BASE/stale-missing-ran" ] && [ ! -e "$L" ]
check "A5 stale lock (no owner, old) reclaimed" "rc=$rc" $?

# A6: stale lock with dead pid owner reclaimed
mkdir "$L" && printf '999999-1-dead 999999\n' > "$L/owner"
sh "$S" sh -c "touch '$BASE/stale-dead-ran'" >/dev/null 2>&1
rc=$?
[ "$rc" -eq 0 ] && [ -e "$BASE/stale-dead-ran" ] && [ ! -e "$L" ]
check "A6 stale lock (dead pid) reclaimed" "rc=$rc" $?

# A7: lock owned by a live foreign pid is never stolen
mkdir "$L" && printf 'live-token %s\n' "$$" > "$L/owner"
FOLDFLY_BRIDGE_LOCK_MAX_TRIES=3 FOLDFLY_BRIDGE_LOCK_SLEEP=0.1 sh "$S" sh -c "touch '$BASE/live-ran'" >/dev/null 2>&1
rc=$?
[ "$rc" -ne 0 ] && [ ! -e "$BASE/live-ran" ] && [ -d "$L" ] && grep -q "live-token" "$L/owner"
c=$?
check "A7 live foreign lock untouched" "rc=$rc" $c
rm -rf "$L"

# A8: parallel contention + one failing job: serialized, no overlap, clean
: > "$BASE/overlap"
pids=""
for n in 1 2 3 4 5 6; do
  sh "$S" sh -c "if [ -e '$BASE/inuse' ]; then echo OVERLAP-$n >> '$BASE/overlap'; fi; touch '$BASE/inuse'; sleep 0.15; rm -f '$BASE/inuse'; exit 0" >/dev/null 2>&1 &
  pids="$pids $!"
done
sh "$S" sh -c "if [ -e '$BASE/inuse' ]; then echo OVERLAP-fail >> '$BASE/overlap'; fi; touch '$BASE/inuse'; sleep 0.15; rm -f '$BASE/inuse'; exit 3" >/dev/null 2>&1 &
failpid=$!
allok=1
for p in $pids; do wait "$p" || allok=0; done
wait "$failpid"; failrc=$?
[ "$allok" -eq 1 ] && [ "$failrc" -eq 3 ] && [ ! -s "$BASE/overlap" ] && [ ! -e "$L" ]
check "A8 parallel jobs serialize, failing job rc=3, lock clean" "allok=$allok failrc=$failrc overlap=$(cat "$BASE/overlap" 2>/dev/null)" $?

# A9/A10: SIGTERM / SIGINT to the lock wrapper kills the whole child tree,
# releases the lock and returns 143/130 (driven by python for real signals).
for sig in TERM INT; do
  if [ "$sig" = TERM ]; then want=143; else want=130; fi
  python3 - "$S" "$BASE" "$sig" "$want" <<'PY'
import os, signal, subprocess, sys, time
S, BASE, sig, want = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4])
gcfile = os.path.join(BASE, "gc-%s.pid" % sig)
held = os.path.join(BASE, "held-%s" % sig)
child_cmd = "sleep 300 & echo $! > '%s'; touch '%s'; wait" % (gcfile, held)
p = subprocess.Popen(["sh", S, "sh", "-c", child_cmd], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
lock = os.path.join(BASE, "godot", "extensions", ".bridge.lock")
deadline = time.time() + 10
while time.time() < deadline and not (os.path.exists(gcfile) and os.path.isdir(lock)):
    time.sleep(0.05)
if not (os.path.exists(gcfile) and os.path.isdir(lock)):
    print("setup-timeout"); sys.exit(2)
gc = int(open(gcfile).read().strip())
os.kill(p.pid, signal.SIGTERM if sig == "TERM" else signal.SIGINT)
rc = p.wait(timeout=15)
time.sleep(0.3)
alive = True
try:
    os.kill(gc, 0)
except ProcessLookupError:
    alive = False
except PermissionError:
    alive = True
lock_gone = not os.path.exists(lock)
print("rc=%d alive=%s lock_gone=%s" % (rc, alive, lock_gone))
sys.exit(0 if (rc == want and not alive and lock_gone) else 1)
PY
  check "A9/A10 SIG$sig terminates child tree, releases lock, rc=$want" "python rc=$?" $?
done

# A11: interrupt during a parallel holder frees the lock for the next job
python3 - "$S" "$BASE" <<'PY'
import os, signal, subprocess, sys, time
S, BASE = sys.argv[1], sys.argv[2]
held = os.path.join(BASE, "held-int2")
p = subprocess.Popen(["sh", S, "sh", "-c", "touch '%s'; sleep 300" % held], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
deadline = time.time() + 10
while time.time() < deadline and not os.path.exists(held):
    time.sleep(0.05)
os.kill(p.pid, signal.SIGTERM)
p.wait(timeout=15)
r = subprocess.run(["sh", S, "sh", "-c", "exit 0"], timeout=15)
sys.exit(0 if r.returncode == 0 else 1)
PY
check "A11 interrupted holder frees lock for next job" "python rc=$?" $?

# ---------------------------------------------------------------------------
# B. prepare-godot-go-patched.sh: spaces/Chinese cache, corrupt cache, faults,
#    source path/link/irregular validation, GOMODCACHE untouched
# ---------------------------------------------------------------------------
REAL_SRC="$(go env GOMODCACHE)/github.com/godot-go/godot-go@v0.3.75"
P="$WORK/预处理 脚本"
mkdir -p "$P/scripts" "$P/third_party/godot-go-patch" "$P/build"
cp "$ROOT/scripts/prepare-godot-go-patched.sh" "$P/scripts/"
cp "$ROOT/go.mod" "$P/go.mod"
cp "$ROOT/third_party/godot-go-patch/method_bind_callback.go.txt" "$P/third_party/godot-go-patch/"
PREP="$P/scripts/prepare-godot-go-patched.sh"
FAKE_MOD="$WORK/模块 缓存/github.com/godot-go"
mkdir -p "$FAKE_MOD"
cp -R "$REAL_SRC" "$FAKE_MOD/godot-go@v0.3.75"
chmod -R u+w "$FAKE_MOD/godot-go@v0.3.75"
FSRC="$FAKE_MOD/godot-go@v0.3.75"
real_manifest_before="$(cd "$REAL_SRC" && find . -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256 | shasum -a 256 | awk '{print $1}')"

C1="$WORK/缓存 一"
GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C1" sh "$PREP" > "$WORK/b1.out" 2>&1
rc=$?
KEY="$(ls "$C1/foldfly/godot-go-patched" 2>/dev/null | grep '^v1-' | grep -v '\.lock$' | grep -v 'invalid' | grep -v '^\.' | head -1)"
[ "$rc" -eq 0 ] && [ -n "$KEY" ] && [ -f "$C1/foldfly/godot-go-patched/$KEY/.foldfly-patched" ] && grep -q "模块 缓存" "$P/build/go.work"
check "B1 prepare builds in space/Chinese paths" "rc=$rc out=$(tail -3 "$WORK/b1.out")" $?

GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C1" sh "$PREP" > "$WORK/b2.out" 2>&1
rc=$?
check "B2 cache hit succeeds" "rc=$rc out=$(tail -3 "$WORK/b2.out")" $?

printf '\ncorrupt\n' >> "$C1/foldfly/godot-go-patched/$KEY/pkg/core/method_bind_callback.go"
GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C1" sh "$PREP" > "$WORK/b3.out" 2>&1
rc=$?
grep -q 'FOLDFLY_GODOTGO_PINNER_PATCH' "$C1/foldfly/godot-go-patched/$KEY/pkg/core/method_bind_callback.go" && cmp -s "$ROOT/third_party/godot-go-patch/method_bind_callback.go.txt" "$C1/foldfly/godot-go-patched/$KEY/pkg/core/method_bind_callback.go"
check "B3 corrupted cache rebuilt and validated" "rc=$rc out=$(tail -3 "$WORK/b3.out")" $?

C2="$WORK/缓存 二"
GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C2" FOLDFLY_TEST_FAULT_LOCK_OWNER_WRITE=1 sh "$PREP" > "$WORK/b4.out" 2>&1
rc=$?
[ "$rc" -ne 0 ] && grep -q 'failed to record/verify lock owner' "$WORK/b4.out" && [ ! -e "$C2/foldfly/godot-go-patched/$KEY" ] && [ ! -e "$C2/foldfly/godot-go-patched/$KEY.lock" ]
check "B4 owner write failure: nonzero, no cache published, lock released" "rc=$rc out=$(tail -3 "$WORK/b4.out")" $?

C3="$WORK/缓存 三"
GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C3" FOLDFLY_TEST_FAULT_TREE_MANIFEST=1 sh "$PREP" > "$WORK/b5.out" 2>&1
rc=$?
[ "$rc" -ne 0 ] && [ ! -e "$C3/foldfly/godot-go-patched/$KEY" ] && [ ! -e "$C3/foldfly/godot-go-patched/$KEY.lock" ]
check "B5 manifest failure: nonzero, nothing published, lock released" "rc=$rc out=$(tail -3 "$WORK/b5.out")" $?

# symlink inside source tree
ln -s /etc/hosts "$FSRC/pkg/core/evil-link"
C4="$WORK/缓存 四"
GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C4" sh "$PREP" > "$WORK/b6.out" 2>&1
rc=$?
rm -f "$FSRC/pkg/core/evil-link"
[ "$rc" -ne 0 ] && grep -q 'contains symlink' "$WORK/b6.out" && [ ! -e "$C4/foldfly/godot-go-patched/$KEY" ]
check "B6 source symlink rejected before copy" "rc=$rc out=$(tail -3 "$WORK/b6.out")" $?

# FIFO inside source tree
mkfifo "$FSRC/pkg/core/evil-fifo"
C5="$WORK/缓存 五"
GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C5" sh "$PREP" > "$WORK/b7.out" 2>&1
rc=$?
rm -f "$FSRC/pkg/core/evil-fifo"
[ "$rc" -ne 0 ] && grep -q 'non-regular files' "$WORK/b7.out" && [ ! -e "$C5/foldfly/godot-go-patched/$KEY" ]
check "B7 source FIFO rejected before copy" "rc=$rc out=$(tail -3 "$WORK/b7.out")" $?

# patch target replaced by a symlink
cp "$FSRC/pkg/core/method_bind_callback.go" "$WORK/target.bak"
target_sha="$(shasum -a 256 "$WORK/target.bak" | awk '{print $1}')"
rm -f "$FSRC/pkg/core/method_bind_callback.go"
ln -s "$WORK/target.bak" "$FSRC/pkg/core/method_bind_callback.go"
C6="$WORK/缓存 六"
GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C6" sh "$PREP" > "$WORK/b8.out" 2>&1
rc=$?
after_sha="$(shasum -a 256 "$WORK/target.bak" | awk '{print $1}')"
rm -f "$FSRC/pkg/core/method_bind_callback.go"
mv "$WORK/target.bak" "$FSRC/pkg/core/method_bind_callback.go"
[ "$rc" -ne 0 ] && grep -q 'symlink' "$WORK/b8.out" && [ ! -e "$C6/foldfly/godot-go-patched/$KEY" ] && [ "$after_sha" = "$target_sha" ]
check "B8 symlinked patch target rejected before patch, external target untouched" "rc=$rc out=$(tail -3 "$WORK/b8.out")" $?

# SRC_DIR itself is a symlink
mv "$FAKE_MOD/godot-go@v0.3.75" "$FAKE_MOD/real-module"
ln -s "$FAKE_MOD/real-module" "$FAKE_MOD/godot-go@v0.3.75"
C7="$WORK/缓存 七"
GOMODCACHE="$WORK/模块 缓存" XDG_CACHE_HOME="$C7" sh "$PREP" > "$WORK/b9.out" 2>&1
rc=$?
rm -f "$FAKE_MOD/godot-go@v0.3.75"
mv "$FAKE_MOD/real-module" "$FAKE_MOD/godot-go@v0.3.75"
[ "$rc" -ne 0 ] && grep -q 'symlink directory' "$WORK/b9.out" && [ ! -e "$C7/foldfly/godot-go-patched/$KEY" ]
check "B9 symlinked source directory rejected" "rc=$rc out=$(tail -3 "$WORK/b9.out")" $?

real_manifest_after="$(cd "$REAL_SRC" && find . -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256 | shasum -a 256 | awk '{print $1}')"
[ "$real_manifest_before" = "$real_manifest_after" ]
check "B10 real GOMODCACHE untouched" "before=$real_manifest_before after=$real_manifest_after" $?

printf 'F05 regression summary: pass=%d fail=%d\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
