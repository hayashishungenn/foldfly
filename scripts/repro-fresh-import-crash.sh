#!/bin/zsh
# Reproducible minimal repro for the known macOS headless fresh-import exit crash
# (F4, 2026-12-24). It runs only on an isolated copy of godot/ in a temp dir,
# never touching the repository working tree, and asserts the current behaviour:
#   1st `--import` on a project without .godot : exit 134 + handle_crash
#   2nd `--import` (cache present)             : exit 0
# It exits non-zero when the behaviour changes (e.g. upstream fixed), so the
# workaround can be revisited instead of silently remaining stale.
set -u
cd "$(dirname "$0")/.."
GODOT_BIN="${GODOT_BIN:-/Applications/Godot.app/Contents/MacOS/Godot}"
[ -x "$GODOT_BIN" ] || { echo "GODOT_BIN not found: $GODOT_BIN" >&2; exit 2; }
LOG_DIR="${1:-}"
TMP="$(mktemp -d "${TMPDIR:-/tmp}/foldfly-fresh-import.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/project"
cp -R godot/. "$TMP/project/"
rm -rf "$TMP/project/.godot"
[ -f "$TMP/project/extensions/libfoldfly-darwin-arm64.dylib" ] || { echo "missing built dylib; run make godot-bridge-macos first" >&2; exit 2; }
LOG1="$TMP/first.log"; LOG2="$TMP/second.log"
"$GODOT_BIN" --headless --path "$TMP/project" --import > "$LOG1" 2>&1; X1=$?
"$GODOT_BIN" --headless --path "$TMP/project" --import > "$LOG2" 2>&1; X2=$?
CRASH1=$(grep -c 'handle_crash' "$LOG1" || true)
ARTIFACTS=no
[ -f "$TMP/project/.godot/extension_list.cfg" ] && ARTIFACTS=yes
echo "FRESH_IMPORT_FIRST exit=$X1 crash=$CRASH1 artifacts=$ARTIFACTS"
echo "FRESH_IMPORT_SECOND exit=$X2 crash=$(grep -c 'handle_crash' "$LOG2" || true)"
if [ -n "$LOG_DIR" ]; then
  mkdir -p "$LOG_DIR"
  cp "$LOG1" "$LOG_DIR/fresh-import-repro-first.log"
  cp "$LOG2" "$LOG_DIR/fresh-import-repro-second.log"
fi
if [ "$X1" = 134 ] && [ "$CRASH1" -ge 1 ] && [ "$ARTIFACTS" = yes ] && [ "$X2" = 0 ]; then
  echo "REPRO_CONFIRMED: fresh first --import exits 134 at editor shutdown; artifacts valid; second import exits 0 (dead-pid lock aside, runtime/exported apps unaffected)"
  exit 0
fi
echo "BEHAVIOUR_CHANGED: F4 repro no longer matches; re-evaluate workaround (see docs stage 2 report)" >&2
exit 1
