#!/bin/sh
# Prepare a writable local copy of godot-go v0.3.75 under build/ with the
# local method_bind_callback.go patch applied, plus build/go.work selecting it.
# Go's -overlay refuses files beneath GOMODCACHE, so bridge builds use GOWORK.
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
MODCACHE="$(go env GOMODCACHE)"
SRC="$MODCACHE/github.com/godot-go/godot-go@v0.3.75"
HASH="$(printf '%s' "$ROOT" | cksum | awk '{print $1}')"
TMPBASE="${TMPDIR:-/tmp}"
TMPBASE="${TMPBASE%/}"
DST="$TMPBASE/foldfly-godot-go-patched-$HASH"
PATCHED="$ROOT/third_party/godot-go-patch/method_bind_callback.go.txt"
if [ ! -d "$SRC" ]; then
  echo "godot-go source not found: $SRC" >&2
  exit 1
fi
if [ ! -f "$PATCHED" ]; then
  echo "patched godot-go file missing: $PATCHED" >&2
  exit 1
fi
rm -rf "$DST"
mkdir -p "$DST"
cp -R "$SRC"/. "$DST"/
chmod -R u+w "$DST"
cp "$PATCHED" "$DST/pkg/core/method_bind_callback.go"
grep -q 'FOLDFLY_GODOTGO_PINNER_PATCH' "$DST/pkg/core/method_bind_callback.go"
cat > "$ROOT/build/go.work" <<WORK
go 1.27.4

use ..

replace github.com/godot-go/godot-go v0.3.75 => $DST
WORK
