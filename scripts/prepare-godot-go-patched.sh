#!/bin/sh
# Prepare a private, content-addressed, read-only-by-policy local copy of
# godot-go v0.3.75 with the local method_bind_callback.go patch applied, plus
# build/go.work selecting it. Go's -overlay refuses files beneath GOMODCACHE,
# so bridge builds use GOWORK.
#
# Safety properties (M7):
#   - Never writes to GOMODCACHE (third-party files are copied, never rewritten).
#   - Cache lives only in the current user's private cache directory
#     ($XDG_CACHE_HOME or ~/Library/Caches)/foldfly/godot-go-patched, verified
#     owned by this uid with no group/other permissions; no shared /tmp fallback.
#   - Cache key includes upstream file SHA-256 + full local patch SHA-256 + go
#     version from go.mod; a cache hit is validated (marker + patch byte compare
#     + upstream checksum + output marker). Stale/invalid cache dirs are moved
#     aside, never trusted and never deleted recursively here.
#   - mkdir lock serializes concurrent preparations; stale locks from dead PIDs
#     are moved aside safely; timeout exits non-zero.
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
MODCACHE="$(go env GOMODCACHE)"
SRC_DIR="$MODCACHE/github.com/godot-go/godot-go@v0.3.75"
SRC="$SRC_DIR/pkg/core/method_bind_callback.go"
PATCHED="$ROOT/third_party/godot-go-patch/method_bind_callback.go.txt"
EXPECTED_UPSTREAM_SHA="19a4c2e3b0a779b9b15a140b515a9f77f9c898b229fbab2ed77fa31f63da4860"
if [ ! -d "$SRC_DIR" ]; then
  echo "godot-go source not found: $SRC_DIR" >&2
  exit 1
fi
if [ ! -f "$PATCHED" ]; then
  echo "patched godot-go file missing: $PATCHED" >&2
  exit 1
fi
ACTUAL_UPSTREAM_SHA="$(shasum -a 256 "$SRC" | awk '{print $1}')"
if [ "$ACTUAL_UPSTREAM_SHA" != "$EXPECTED_UPSTREAM_SHA" ]; then
  echo "godot-go v0.3.75 method_bind_callback.go checksum mismatch: got $ACTUAL_UPSTREAM_SHA want $EXPECTED_UPSTREAM_SHA" >&2
  echo "Refusing to apply the Pinner patch to an unexpected upstream file; re-verify and update the patch/checksum intentionally." >&2
  exit 1
fi
PATCH_SHA="$(shasum -a 256 "$PATCHED" | awk '{print $1}')"
GO_VERSION="$(awk '/^go /{print $2; exit}' "$ROOT/go.mod")"
if [ -z "$GO_VERSION" ]; then
  echo "cannot read go version from $ROOT/go.mod" >&2
  exit 1
fi
UID_NUM="$(/usr/bin/id -u)"
if [ -z "$HOME" ] || [ "${HOME#/}" = "$HOME" ] || [ "$HOME" = "/" ]; then
  echo "HOME is unset or not an absolute non-root path; refusing to use a shared cache" >&2
  exit 1
fi
if [ -n "${XDG_CACHE_HOME:-}" ]; then
  CACHE_ROOT="${XDG_CACHE_HOME%/}/foldfly/godot-go-patched"
else
  CACHE_ROOT="${HOME%/}/Library/Caches/foldfly/godot-go-patched"
fi
# Reject symlinked or non-private cache paths up to CACHE_ROOT; create missing
# directories with 0700 and verify ownership/mode after creation.
mkdir -p "$CACHE_ROOT"
/bin/chmod 700 "$CACHE_ROOT" 2>/dev/null || true
if [ -L "$CACHE_ROOT" ] || [ ! -d "$CACHE_ROOT" ]; then
  echo "unsafe cache path (symlink or not a directory): $CACHE_ROOT" >&2
  exit 1
fi
REAL_CACHE="$(/bin/realpath "$CACHE_ROOT")"
CACHE_STAT="$(/usr/bin/stat -f '%u|%Lp|%HT' "$REAL_CACHE")"
CACHE_UID="${CACHE_STAT%%|*}"
CACHE_REST="${CACHE_STAT#*|}"
CACHE_MODE="${CACHE_REST%%|*}"
CACHE_TYPE="${CACHE_REST#*|}"
if [ "$CACHE_TYPE" != "Directory" ] || [ "$CACHE_UID" != "$UID_NUM" ]; then
  echo "cache directory ownership/type check failed: $REAL_CACHE ($CACHE_STAT)" >&2
  exit 1
fi
case "$CACHE_MODE" in
  *00) ;;
  *) echo "cache directory permissions too broad (need 0700): $CACHE_MODE" >&2; exit 1 ;;
esac
# Exact key: upstream SHA + full patch SHA + go version.
KEY="v1-${EXPECTED_UPSTREAM_SHA}-${PATCH_SHA}-go${GO_VERSION}"
DST="$REAL_CACHE/$KEY"
READY_MARK="$DST/.foldfly-patched"
LOCK="$REAL_CACHE/$KEY.lock"
EXPECTED_MARKER="$(printf 'version=1\nkey=%s\nupstream=%s\npatch=%s\ngo=%s' "$KEY" "$EXPECTED_UPSTREAM_SHA" "$PATCH_SHA" "$GO_VERSION")"

cache_valid() {
  [ -d "$DST" ] && [ ! -L "$DST" ] || return 1
  [ "$(/usr/bin/stat -f '%u' "$DST")" = "$UID_NUM" ] || return 1
  [ -f "$READY_MARK" ] && [ ! -L "$READY_MARK" ] || return 1
  [ "$(cat "$READY_MARK" 2>/dev/null || true)" = "$EXPECTED_MARKER" ] || return 1
  [ -f "$DST/pkg/core/method_bind_callback.go" ] || return 1
  cmp -s "$PATCHED" "$DST/pkg/core/method_bind_callback.go" || return 1
  [ "$(shasum -a 256 "$DST/pkg/core/method_bind_callback.go" | awk '{print $1}')" = "$PATCH_SHA" ] || return 1
  grep -q 'FOLDFLY_GODOTGO_PINNER_PATCH' "$DST/pkg/core/method_bind_callback.go" || return 1
  return 0
}

acquire_lock() {
  tries=0
  while [ "$tries" -lt 240 ]; do
    if mkdir "$LOCK" 2>/dev/null; then
      echo "$$ $KEY" > "$LOCK/owner"
      return 0
    fi
    if [ -d "$LOCK" ] && [ ! -L "$LOCK" ]; then
      owner="$(cat "$LOCK/owner" 2>/dev/null || true)"
      pid="${owner%% *}"
      stale=0
      case "$pid" in
        ''|*[!0-9]*)
          # Owner file may not be written yet; only treat as stale when old.
          mtime="$(/usr/bin/stat -f '%m' "$LOCK" 2>/dev/null || echo 0)"
          now="$(date +%s)"
          if [ $((now - mtime)) -gt 60 ]; then stale=1; fi
          ;;
        *)
          if ! kill -0 "$pid" 2>/dev/null; then stale=1; fi
          ;;
      esac
      if [ "$stale" -eq 1 ]; then
        stale_dir="$LOCK.stale.$$"
        if mv "$LOCK" "$stale_dir" 2>/dev/null; then
          if [ -f "$stale_dir/owner" ]; then rm -f "$stale_dir/owner"; fi
          rmdir "$stale_dir" 2>/dev/null || true
        fi
        continue
      fi
    fi
    tries=$((tries + 1))
    sleep 0.5
  done
  echo "timed out waiting for godot-go patch lock: $LOCK" >&2
  return 1
}

release_lock() {
  if [ -d "$LOCK" ] && [ ! -L "$LOCK" ]; then
    if [ -f "$LOCK/owner" ]; then rm -f "$LOCK/owner"; fi
    rmdir "$LOCK" 2>/dev/null || true
  fi
}

if ! cache_valid; then
  acquire_lock || exit 1
  trap 'release_lock' EXIT INT TERM
  if ! cache_valid; then
    STAGE="$(mktemp -d "$REAL_CACHE/.stage-$KEY.XXXXXX")"
    /bin/chmod 700 "$STAGE"
    cp -R "$SRC_DIR"/. "$STAGE"/
    /bin/chmod -R u+w "$STAGE"
    cp "$PATCHED" "$STAGE/pkg/core/method_bind_callback.go"
    cmp -s "$PATCHED" "$STAGE/pkg/core/method_bind_callback.go" || { echo "staged patch byte compare failed" >&2; exit 1; }
    grep -q 'FOLDFLY_GODOTGO_PINNER_PATCH' "$STAGE/pkg/core/method_bind_callback.go" || { echo "staged patch marker missing" >&2; exit 1; }
    [ "$(shasum -a 256 "$STAGE/pkg/core/method_bind_callback.go" | awk '{print $1}')" = "$PATCH_SHA" ] || { echo "staged patch hash mismatch" >&2; exit 1; }
    printf '%s' "$EXPECTED_MARKER" > "$STAGE/.foldfly-patched"
    [ "$(cat "$STAGE/.foldfly-patched")" = "$EXPECTED_MARKER" ] || { echo "staged marker read-back failed" >&2; exit 1; }
    if [ -e "$DST" ] || [ -L "$DST" ]; then
      mv "$DST" "$REAL_CACHE/$KEY.invalid.$$"
    fi
    mv "$STAGE" "$DST"
    cache_valid || { echo "cache validation failed after staging: $DST" >&2; exit 1; }
  fi
  release_lock
  trap - EXIT INT TERM
fi

mkdir -p "$ROOT/build"
WORK_TMP="$ROOT/build/go.work.tmp.$$"
cat > "$WORK_TMP" <<WORK
go $GO_VERSION

use ..

replace github.com/godot-go/godot-go v0.3.75 => $DST
WORK
mv -f "$WORK_TMP" "$ROOT/build/go.work"
printf 'godot-go patched workspace: %s\n' "$DST"
