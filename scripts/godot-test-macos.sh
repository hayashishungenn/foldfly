#!/bin/sh
# Runs the macOS Godot suites sequentially under the bridge lock (the caller
# must be scripts/with-bridge-lock.sh; this script never sets a reentrancy
# flag — the lock token is inherited and verified by the lock script) and
# ALWAYS restores the clean bridge afterwards: normal failure, success, and
# INT/TERM interrupts all end with the clean artifact installed and the
# .testhooks-active marker removed (F05). Restore failure blocks export: the
# marker stays in place unless the clean dylib is verified in position.
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT" || exit 1
rc=0
restored=0
child=0
restore_clean() {
  if [ "$restored" -eq 1 ]; then
    return 0
  fi
  restored=1
  restore_rc=0
  ./scripts/bridge-artifact-macos.sh restore-clean || restore_rc=$?
  if [ "$restore_rc" -eq 2 ]; then
    # Clean artifact missing: rebuild it from source (still under the token).
    restore_rc=0
    make godot-bridge-macos || restore_rc=$?
  fi
  if [ "$restore_rc" -ne 0 ]; then
    echo "ERROR: clean bridge restore failed (rc=$restore_rc); test-hook marker left in place to block export" >&2
    return "$restore_rc"
  fi
  if [ -e godot/extensions/.testhooks-active ]; then
    echo "ERROR: test-hook marker still present after clean restore" >&2
    return 1
  fi
  ./scripts/bridge-artifact-macos.sh guard-export || return 1
  echo "clean bridge restored and verified"
  return 0
}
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
  while [ "$n" -lt 50 ]; do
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
on_signal() {
  echo "INTERRUPTED (signal $1): stopping suites and restoring clean bridge" >&2
  if [ "$child" -gt 0 ]; then
    terminate_tree "$child"
    child=0
  fi
  restore_clean || true
  exit "$1"
}
trap 'on_signal 130' INT
trap 'on_signal 143' TERM
make godot-bridge-test-macos || exit $?
for step in godot-probe-macos godot-probe-main-macos godot-storage-test-macos godot-playthrough-macos; do
  make "$step" &
  child=$!
  step_rc=0
  while :; do
    if wait "$child"; then
      step_rc=0
    else
      step_rc=$?
    fi
    if kill -0 "$child" 2>/dev/null; then
      continue
    fi
    break
  done
  child=0
  if [ "$step_rc" -ne 0 ]; then
    rc=$step_rc
    break
  fi
done
restore_clean || {
  r=$?
  if [ "$rc" -eq 0 ]; then
    rc=$r
  fi
}
exit "$rc"
