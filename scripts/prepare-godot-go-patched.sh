#!/bin/sh
# Prepare a unique writable local copy of godot-go v0.3.75 under $TMPDIR with
# the local method_bind_callback.go patch applied, plus build/go.work selecting
# it. Go's -overlay refuses files beneath GOMODCACHE, so bridge builds use
# GOWORK. The upstream file hash is pinned so an unexpected module-cache change
# fails loudly instead of silently losing the patch.
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
MODCACHE="$(go env GOMODCACHE)"
SRC="$MODCACHE/github.com/godot-go/godot-go@v0.3.75/pkg/core/method_bind_callback.go"
PATCHED="$ROOT/third_party/godot-go-patch/method_bind_callback.go.txt"
EXPECTED_SHA="19a4c2e3b0a779b9b15a140b515a9f77f9c898b229fbab2ed77fa31f63da4860"
if [ ! -d "$(dirname "$SRC")" ]; then
  echo "godot-go source not found: $(dirname "$SRC")" >&2
  exit 1
fi
if [ ! -f "$PATCHED" ]; then
  echo "patched godot-go file missing: $PATCHED" >&2
  exit 1
fi
ACTUAL_SHA="$(shasum -a 256 "$SRC" | awk '{print $1}')"
if [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
  echo "godot-go v0.3.75 method_bind_callback.go checksum mismatch: got $ACTUAL_SHA want $EXPECTED_SHA" >&2
  echo "Refusing to apply the Pinner patch to an unexpected upstream file; re-verify and update the patch/checksum intentionally." >&2
  exit 1
fi
TMPBASE="${TMPDIR:-/tmp}"
TMPBASE="${TMPBASE%/}"
HASH="$(printf '%s' "$ROOT" | cksum | awk '{print $1}')"
# Stable path keyed by project root and upstream file checksum so repeated
# builds reuse the Go build cache. Concurrent invocations are serialized by an
# atomic mkdir lock; the patched tree is staged then renamed into place.
DST="$TMPBASE/foldfly-godot-go-patched-$HASH-${EXPECTED_SHA%"${EXPECTED_SHA#??????????}"}"
LOCK="$DST.lock"
READY_MARK="$DST/.foldfly-patched-$EXPECTED_SHA"
if [ ! -f "$READY_MARK" ]; then
  acquired=0
  i=0
  while [ $i -lt 240 ]; do
    if mkdir "$LOCK" 2>/dev/null; then
      acquired=1
      trap 'rmdir "$LOCK" 2>/dev/null || true' EXIT INT TERM
      break
    fi
    i=$((i + 1))
    sleep 0.5
  done
  if [ "$acquired" -ne 1 ]; then
    echo "timed out waiting for godot-go patch lock: $LOCK" >&2
    exit 1
  fi
  if [ ! -f "$READY_MARK" ]; then
    STAGE="$(mktemp -d "$TMPBASE/foldfly-godot-go-patched-$HASH.stage.XXXXXX")"
    cp -R "$(dirname "$(dirname "$(dirname "$SRC")")")"/. "$STAGE"/
    chmod -R u+w "$STAGE"
    cp "$PATCHED" "$STAGE/pkg/core/method_bind_callback.go"
    grep -q 'FOLDFLY_GODOTGO_PINNER_PATCH' "$STAGE/pkg/core/method_bind_callback.go"
    : > "$STAGE/.foldfly-patched-$EXPECTED_SHA"
    rm -rf "$DST"
    mv "$STAGE" "$DST"
  fi
  rmdir "$LOCK" 2>/dev/null || true
  trap - EXIT INT TERM
fi
GO_VERSION="$(awk '/^go /{print $2; exit}' "$ROOT/go.mod")"
if [ -z "$GO_VERSION" ]; then
  echo "cannot read go version from $ROOT/go.mod" >&2
  exit 1
fi
mkdir -p "$ROOT/build"
WORK_TMP="$ROOT/build/go.work.tmp.$$"
cat > "$WORK_TMP" <<WORK
go $GO_VERSION

use ..

replace github.com/godot-go/godot-go v0.3.75 => $DST
WORK
mv -f "$WORK_TMP" "$ROOT/build/go.work"
# Prune stale patched copies older than 2 days (never the stable current one).
find "$TMPBASE" -maxdepth 1 -type d -name "foldfly-godot-go-patched-$HASH.*" ! -name "$(basename "$DST")" -mtime +2 -exec rm -rf {} + 2>/dev/null || true
