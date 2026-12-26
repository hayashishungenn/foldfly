#!/bin/sh
# Serialize every operation that writes or consumes the shared macOS bridge
# dylib (godot/extensions/libfoldfly-darwin-arm64.dylib).
#
# Reentrancy is proven by a random token recorded in the lock directory, never
# by a boolean environment flag: a nested invocation must present the exact
# token of the live owner process (read back from $LOCK/owner), otherwise it
# ignores the environment value and waits for the lock like any other process.
#
# Signals: INT/TERM are forwarded to the whole descendant process tree of the
# critical-section command; the lock stays held until that tree has actually
# exited (bounded TERM grace, then KILL). `wait` is never allowed to abort the
# script under `set -u`/nonzero exits; the real child exit code is preserved.
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
LOCK="$ROOT/godot/extensions/.bridge.lock"
# Test-only knobs (regression tests shorten the wait); production defaults apply.
MAX_TRIES="${FOLDFLY_BRIDGE_LOCK_MAX_TRIES:-2400}"
SLEEP="${FOLDFLY_BRIDGE_LOCK_SLEEP:-0.25}"

lock_is_real_dir() {
  [ -d "$1" ] && [ ! -L "$1" ]
}

# Print the owner record only for a regular, non-symlink, single-line file.
read_owner() {
  dir="$1"
  [ -f "$dir/owner" ] && [ ! -L "$dir/owner" ] || return 1
  owner="$(cat "$dir/owner" 2>/dev/null)" || return 1
  case "$owner" in
    ''|*"
"*) return 1 ;;
  esac
  printf '%s' "$owner"
}

pid_alive() {
  case "$1" in
    ''|*[!0-9]*) return 1 ;;
  esac
  kill -0 "$1" 2>/dev/null
}

random_hex() {
  od -An -N"$1" -tx1 /dev/urandom 2>/dev/null | tr -d ' \n'
}

# token_valid <lock-dir> <token>: the lock dir is real, the owner record names
# exactly this token, and the recorded owner pid is still alive.
token_valid() {
  lock_dir="$1"
  want="$2"
  [ -n "$want" ] || return 1
  lock_is_real_dir "$lock_dir" || return 1
  owner="$(read_owner "$lock_dir")" || return 1
  tok="${owner%% *}"
  rest="${owner#* }"
  pid="${rest%% *}"
  [ "$tok" = "$want" ] || return 1
  pid_alive "$pid" || return 1
  return 0
}

if [ -n "${FOLDFLY_BRIDGE_LOCK_TOKEN:-}" ]; then
  if token_valid "$LOCK" "$FOLDFLY_BRIDGE_LOCK_TOKEN"; then
    "$@"
    exit $?
  fi
  # A forged/stale token is never trusted: drop it and acquire normally.
  unset FOLDFLY_BRIDGE_LOCK_TOKEN
fi

mkdir -p "$ROOT/godot/extensions" || exit 1
if [ -L "$LOCK" ]; then
  echo "ERROR: bridge lock path is a symlink: $LOCK" >&2
  exit 1
fi

# Remove a lock directory we own (token verified) during normal exit.
cleanup() {
  owner="$(read_owner "$LOCK" 2>/dev/null || true)"
  if [ -n "$owner" ] && [ "${owner%% *}" = "$TOKEN" ]; then
    rm -f "$LOCK/owner" 2>/dev/null || true
    rmdir "$LOCK" 2>/dev/null || true
  fi
}

# Reclaim a dead/unknown-owner lock while holding the short-lived reclaim
# guard. The guard itself carries a verified owner record; a failed owner
# write never enters the critical section.
try_reclaim_stale() {
  guard="$LOCK.reclaim"
  if mkdir "$guard" 2>/dev/null; then
    gtoken="$$-$(date +%s)-$(random_hex 6)"
    if [ -n "$gtoken" ] && printf '%s %s\n' "$gtoken" "$$" > "$guard/owner" 2>/dev/null && [ "$(cat "$guard/owner" 2>/dev/null || true)" = "$gtoken $$" ]; then
      if lock_is_real_dir "$LOCK"; then
        owner="$(read_owner "$LOCK" || true)"
        stale=0
        if [ -z "$owner" ]; then
          mtime="$(/usr/bin/stat -f '%m' "$LOCK" 2>/dev/null || echo 0)"
          now="$(date +%s)"
          if [ $((now - mtime)) -gt 30 ]; then stale=1; fi
        else
          rest="${owner#* }"
          pid="${rest%% *}"
          if ! pid_alive "$pid"; then stale=1; fi
        fi
        if [ "$stale" -eq 1 ]; then
          # Re-read immediately before moving away; if the owner changed, a
          # live process took the lock and must be left untouched.
          owner2="$(read_owner "$LOCK" || true)"
          if [ "$owner2" = "$owner" ]; then
            stale_dir="$LOCK.stale.$$.$gtoken"
            if mv "$LOCK" "$stale_dir" 2>/dev/null; then
              rm -f "$stale_dir/owner" 2>/dev/null || true
              rmdir "$stale_dir" 2>/dev/null || true
            fi
          fi
        fi
      fi
    fi
    rm -f "$guard/owner" 2>/dev/null || true
    rmdir "$guard" 2>/dev/null || true
    return 0
  fi
  # Guard held by another contender: only reclaim it if its owner is provably
  # dead or the guard is old and has no valid owner record.
  gowner="$(read_owner "$guard" || true)"
  gstale=0
  if [ -n "$gowner" ]; then
    gpid="${gowner#* }"
    gpid="${gpid%% *}"
    if ! pid_alive "$gpid"; then gstale=1; fi
  else
    gmtime="$(/usr/bin/stat -f '%m' "$guard" 2>/dev/null || echo 0)"
    gnow="$(date +%s)"
    if [ $((gnow - gmtime)) -gt 30 ]; then gstale=1; fi
  fi
  if [ "$gstale" -eq 1 ]; then
    gowner2="$(read_owner "$guard" || true)"
    if [ "$gowner2" = "$gowner" ]; then
      gstale_dir="$guard.stale.$$"
      if mv "$guard" "$gstale_dir" 2>/dev/null; then
        rm -f "$gstale_dir/owner" 2>/dev/null || true
        rmdir "$gstale_dir" 2>/dev/null || true
      fi
    fi
  fi
}

TOKEN=""
i=0
while [ "$i" -lt "$MAX_TRIES" ]; do
  if mkdir "$LOCK" 2>/dev/null; then
    TOKEN="$$-$(date +%s)-$(random_hex 8)"
    # Record and read back the owner BEFORE running anything; any failure
    # releases the lock and aborts without relying on traps.
    if [ "${FOLDFLY_TEST_FAULT_LOCK_OWNER_WRITE:-0}" != "1" ] && [ -n "$TOKEN" ] && printf '%s %s\n' "$TOKEN" "$$" > "$LOCK/owner" 2>/dev/null; then
      if [ "$(cat "$LOCK/owner" 2>/dev/null || true)" = "$TOKEN $$" ]; then
        break
      fi
    fi
    TOKEN=""
    rm -f "$LOCK/owner" 2>/dev/null || true
    rmdir "$LOCK" 2>/dev/null || true
    echo "ERROR: failed to record/verify bridge lock owner; lock released" >&2
    exit 1
  fi
  if lock_is_real_dir "$LOCK"; then
    try_reclaim_stale
  fi
  i=$((i + 1))
  sleep "$SLEEP"
done
if [ -z "$TOKEN" ]; then
  echo "ERROR: bridge lock timeout: $LOCK" >&2
  exit 1
fi

# Print pid then descendants (children after parents) using ps.
tree_pids() {
  ps -axo pid=,ppid= 2>/dev/null | awk -v root="$1" '
    { parent[$1]=$2 }
    END {
      n=1; order[1]=root
      for (i=1; i<=n; i++) {
        for (p in parent) if (parent[p]==order[i]) { n++; order[n]=p }
      }
      for (i=1; i<=n; i++) print order[i]
    }'
}

terminate_tree() {
  pid="$1"
  [ -n "$pid" ] && [ "$pid" -gt 0 ] 2>/dev/null || return 0
  pids="$(tree_pids "$pid" 2>/dev/null || true)"
  [ -n "$pids" ] || pids="$pid"
  rev="$(printf '%s\n' "$pids" | awk '{a[NR]=$1} END{for(i=NR;i>=1;i--) print a[i]}')"
  for p in $rev; do kill -TERM "$p" 2>/dev/null || true; done
  n=0
  while [ "$n" -lt 600 ]; do
    alive=0
    for p in $rev; do
      if kill -0 "$p" 2>/dev/null; then alive=1; fi
    done
    [ "$alive" -eq 0 ] && break
    sleep 0.1
    n=$((n + 1))
  done
  for p in $rev; do kill -KILL "$p" 2>/dev/null || true; done
}

child=0
got_sig=""
on_signal() {
  got_sig="$1"
  if [ "$child" -gt 0 ]; then
    terminate_tree "$child"
  fi
}
trap cleanup EXIT
trap 'on_signal 130' INT
trap 'on_signal 143' TERM

export FOLDFLY_BRIDGE_LOCK_TOKEN="$TOKEN"
"$@" &
child=$!
rc=0
while :; do
  if wait "$child"; then
    rc=0
  else
    rc=$?
  fi
  if kill -0 "$child" 2>/dev/null; then
    continue
  fi
  break
done
child=0
if [ -n "$got_sig" ]; then
  exit "$got_sig"
fi
exit "$rc"
