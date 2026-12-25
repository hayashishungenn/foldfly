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
# Reject symlinked or non-private cache paths up to CACHE_ROOT BEFORE any
# mkdir/chmod touches the filesystem. Every existing ancestor component from
# '/' down to CACHE_ROOT is checked with -L so an ancestor symlink cannot
# redirect chmod or cache writes onto an unrelated target.
check_no_symlink_ancestors() {
  target="$1"
  case "$target" in
    /*) ;;
    *) echo "cache path must be absolute: $target" >&2; return 1 ;;
  esac
  # Normalize repeated slashes for component walking while rejecting '..'.
  cur=""
  old_ifs="$IFS"
  IFS='/'
  for seg in $target; do
    IFS="$old_ifs"
    case "$seg" in
      ''|'.') continue ;;
      '..') echo "unsafe cache path contains '..': $target" >&2; return 1 ;;
    esac
    cur="$cur/$seg"
    if [ -L "$cur" ]; then
      # On macOS /var -> private/var, /tmp -> private/tmp and /etc -> private/etc
      # are immutable OS symlinks. Reject every other symlink component so an
      # ancestor symlink cannot redirect chmod or cache writes elsewhere.
      case "$cur" in
        /var|/tmp|/etc) continue ;;
      esac
      echo "unsafe cache path (symlink component $cur): $target" >&2
      return 1
    fi
  done
  IFS="$old_ifs"
  return 0
}
mkdir_private_chain() {
  target="$1"
  cur=""
  old_ifs="$IFS"
  IFS='/'
  for seg in $target; do
    IFS="$old_ifs"
    case "$seg" in
      ''|'.') continue ;;
      '..') echo "unsafe cache path contains '..': $target" >&2; return 1 ;;
    esac
    cur="$cur/$seg"
    if [ -L "$cur" ]; then
      case "$cur" in
        /var|/tmp|/etc) continue ;;
      esac
      echo "unsafe cache path (symlink component $cur): $target" >&2
      return 1
    fi
    if [ ! -e "$cur" ]; then
      mkdir -m 700 "$cur" || return 1
    fi
    if [ -L "$cur" ] || [ ! -d "$cur" ]; then
      echo "unsafe cache path (not a real directory): $cur" >&2
      return 1
    fi
  done
  IFS="$old_ifs"
  return 0
}
check_no_symlink_ancestors "$CACHE_ROOT" || exit 1
mkdir_private_chain "$CACHE_ROOT" || exit 1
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
  *)
    /bin/chmod 700 "$REAL_CACHE" || exit 1
    CACHE_MODE="$(/usr/bin/stat -f '%Lp' "$REAL_CACHE")"
    case "$CACHE_MODE" in
      *00) ;;
      *) echo "cache directory permissions too broad (need 0700): $CACHE_MODE" >&2; exit 1 ;;
    esac
    ;;
esac
tree_manifest_sha() {
  dir="$1"
  if [ -n "$(find "$dir" -type l -print -quit)" ]; then
    echo "unsafe cache tree contains symlink: $dir" >&2
    return 1
  fi
  (cd "$dir" && find . -type f ! -name '.foldfly-patched' -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256 | shasum -a 256 | awk '{print $1}')
}

# Exact key: upstream SHA + full patch SHA + go version.
KEY="v1-${EXPECTED_UPSTREAM_SHA}-${PATCH_SHA}-go${GO_VERSION}"
DST="$REAL_CACHE/$KEY"
READY_MARK="$DST/.foldfly-patched"
LOCK="$REAL_CACHE/$KEY.lock"
EXPECTED_MARKER_PREFIX="$(printf 'version=1\nkey=%s\nupstream=%s\npatch=%s\ngo=%s\ntree=' "$KEY" "$EXPECTED_UPSTREAM_SHA" "$PATCH_SHA" "$GO_VERSION")"

cache_valid() {
  [ -d "$DST" ] && [ ! -L "$DST" ] || return 1
  [ "$(/usr/bin/stat -f '%u' "$DST")" = "$UID_NUM" ] || return 1
  [ -f "$READY_MARK" ] && [ ! -L "$READY_MARK" ] || return 1
  [ -f "$DST/pkg/core/method_bind_callback.go" ] || return 1
  cmp -s "$PATCHED" "$DST/pkg/core/method_bind_callback.go" || return 1
  [ "$(shasum -a 256 "$DST/pkg/core/method_bind_callback.go" | awk '{print $1}')" = "$PATCH_SHA" ] || return 1
  grep -q 'FOLDFLY_GODOTGO_PINNER_PATCH' "$DST/pkg/core/method_bind_callback.go" || return 1
  cur_tree="$(tree_manifest_sha "$DST")"
  [ -n "$cur_tree" ] || return 1
  want_marker="${EXPECTED_MARKER_PREFIX}${cur_tree}"
  [ "$(cat "$READY_MARK" 2>/dev/null || true)" = "$want_marker" ] || return 1
  return 0
}

LOCK_TOKEN="$$-$(date +%s)-$RANDOM"
STALE_GUARD="$REAL_CACHE/$KEY.stale-guard"
LOCK_HELD=0

lock_owner_matches() {
  [ -d "$LOCK" ] && [ ! -L "$LOCK" ] || return 1
  owner="$(cat "$LOCK/owner" 2>/dev/null || true)"
  [ "$owner" = "$LOCK_TOKEN $KEY" ]
}

acquire_lock() {
  tries=0
  while [ "$tries" -lt 240 ]; do
    if mkdir "$LOCK" 2>/dev/null; then
      printf '%s %s\n' "$LOCK_TOKEN" "$KEY" > "$LOCK/owner"
      LOCK_HELD=1
      return 0
    fi
    if [ -d "$LOCK" ] && [ ! -L "$LOCK" ]; then
      # Serialize stale-lock reclamation with a short-lived guard directory so
      # two contenders cannot both declare the lock stale and move away a live
      # lock acquired by the winner.
      if mkdir "$STALE_GUARD" 2>/dev/null; then
        printf '%s\n' "$$" > "$STALE_GUARD/pid" 2>/dev/null || true
        stale=0
        if [ -d "$LOCK" ] && [ ! -L "$LOCK" ]; then
          owner="$(cat "$LOCK/owner" 2>/dev/null || true)"
          tok="${owner%% *}"
          pid="${tok%%-*}"
          case "$pid" in
            ''|*[!0-9]*)
              mtime="$(/usr/bin/stat -f '%m' "$LOCK" 2>/dev/null || echo 0)"
              now="$(date +%s)"
              if [ $((now - mtime)) -gt 60 ]; then stale=1; fi
              ;;
            *)
              if ! kill -0 "$pid" 2>/dev/null; then stale=1; fi
              ;;
          esac
          if [ "$stale" -eq 1 ]; then
            # Re-read owner immediately before reclaiming; if it changed, a new
            # owner holds the lock and we must leave it untouched.
            owner2="$(cat "$LOCK/owner" 2>/dev/null || true)"
            if [ "$owner2" = "$owner" ]; then
              stale_dir="$LOCK.stale.$$"
              if mv "$LOCK" "$stale_dir" 2>/dev/null; then
                if [ -f "$stale_dir/owner" ]; then rm -f "$stale_dir/owner"; fi
                rmdir "$stale_dir" 2>/dev/null || true
              fi
            fi
          fi
        fi
        rm -f "$STALE_GUARD/pid" 2>/dev/null || true
        rmdir "$STALE_GUARD" 2>/dev/null || true
        if [ "$stale" -eq 1 ]; then
          tries=$((tries + 1))
          sleep 0.1
          continue
        fi
      elif [ -d "$STALE_GUARD" ] && [ ! -L "$STALE_GUARD" ]; then
        # Recover an abandoned STALE_GUARD if its owner died or is >30s old.
        gpid="$(cat "$STALE_GUARD/pid" 2>/dev/null || true)"
        gstale=0
        case "$gpid" in
          ''|*[!0-9]*)
            gmtime="$(/usr/bin/stat -f '%m' "$STALE_GUARD" 2>/dev/null || echo 0)"
            gnow="$(date +%s)"
            if [ $((gnow - gmtime)) -gt 30 ]; then gstale=1; fi
            ;;
          *)
            if ! kill -0 "$gpid" 2>/dev/null; then gstale=1; fi
            ;;
        esac
        if [ "$gstale" -eq 1 ]; then
          gpid2="$(cat "$STALE_GUARD/pid" 2>/dev/null || true)"
          if [ "$gpid2" = "$gpid" ]; then
            gdir="$STALE_GUARD.stale.$$"
            if mv "$STALE_GUARD" "$gdir" 2>/dev/null; then
              rm -f "$gdir/pid" 2>/dev/null || true
              rmdir "$gdir" 2>/dev/null || true
            fi
          fi
          tries=$((tries + 1))
          sleep 0.1
          continue
        fi
      fi
    fi
    tries=$((tries + 1))
    sleep 0.5
  done
  echo "timed out waiting for godot-go patch lock: $LOCK" >&2
  return 1
}

release_lock() {
  if [ "$LOCK_HELD" -ne 1 ]; then
    return 0
  fi
  LOCK_HELD=0
  if lock_owner_matches; then
    rm -f "$LOCK/owner"
    rmdir "$LOCK" 2>/dev/null || true
  fi
}

if ! cache_valid; then
  acquire_lock || exit 1
  trap 'release_lock' EXIT
  trap 'release_lock; exit 130' INT
  trap 'release_lock; exit 143' TERM
  if ! cache_valid; then
    STAGE="$(mktemp -d "$REAL_CACHE/.stage-$KEY.XXXXXX")"
    /bin/chmod 700 "$STAGE"
    cp -R "$SRC_DIR"/. "$STAGE"/
    /bin/chmod -R u+w "$STAGE"
    cp "$PATCHED" "$STAGE/pkg/core/method_bind_callback.go"
    cmp -s "$PATCHED" "$STAGE/pkg/core/method_bind_callback.go" || { echo "staged patch byte compare failed" >&2; exit 1; }
    grep -q 'FOLDFLY_GODOTGO_PINNER_PATCH' "$STAGE/pkg/core/method_bind_callback.go" || { echo "staged patch marker missing" >&2; exit 1; }
    [ "$(shasum -a 256 "$STAGE/pkg/core/method_bind_callback.go" | awk '{print $1}')" = "$PATCH_SHA" ] || { echo "staged patch hash mismatch" >&2; exit 1; }
    STAGE_TREE_SHA="$(tree_manifest_sha "$STAGE")"
    [ -n "$STAGE_TREE_SHA" ] || { echo "staged tree manifest empty" >&2; exit 1; }
    EXPECTED_MARKER="${EXPECTED_MARKER_PREFIX}${STAGE_TREE_SHA}"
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
# Go's go.work syntax supports double-quoted paths when spaces or special
# characters are present. Always quote safely using backslash/double-quote escape.
DST_QUOTED="$(printf '%s' "$DST" | sed 's/\\/\\\\/g; s/"/\\"/g')"
WORK_TMP="$ROOT/build/go.work.tmp.$$"
cat > "$WORK_TMP" <<WORK
go $GO_VERSION

use ..

replace github.com/godot-go/godot-go v0.3.75 => "$DST_QUOTED"
WORK
mv -f "$WORK_TMP" "$ROOT/build/go.work"
printf 'godot-go patched workspace: %s\n' "$DST"
