#!/bin/zsh
# Safe macOS headless import entry.
# - If .godot already exists it is backed up first; on failure the backup is
#   restored so a broken import cannot destroy a working cache.
# - On a fresh project (no prior .godot) the known F4 bug (godot-go class
#   registration + Godot 4.8 headless editor shutdown) makes the FIRST import
#   exit 134 after writing valid artifacts. This script does NOT retry or call
#   that a clean import: it reports KNOWN_F4 and exits with the real code 134.
#   Running the command again (cache present) exits 0 cleanly.
set -u
cd "$(dirname "$0")/.."
GODOT_BIN="${GODOT_BIN:-/Applications/Godot.app/Contents/MacOS/Godot}"
[ -x "$GODOT_BIN" ] || { echo "GODOT_BIN not found: $GODOT_BIN" >&2; exit 2; }
LOG="${FOLDFLY_IMPORT_LOG:-}"
HAD_CACHE=no; BACKUP=""
if [ -d godot/.godot ]; then
  HAD_CACHE=yes
  BACKUP="$(mktemp -d "${TMPDIR:-/tmp}/foldfly-godot-cache.XXXXXX")"
  cp -R godot/.godot "$BACKUP/.godot"
fi
restore() {
  if [ "$HAD_CACHE" = yes ] && [ -n "$BACKUP" ] && [ -d "$BACKUP/.godot" ]; then
    rm -rf godot/.godot
    cp -R "$BACKUP/.godot" godot/.godot
    echo "IMPORT_ROLLBACK: restored previous .godot cache"
  fi
}
cleanup() { [ -n "$BACKUP" ] && rm -rf "$BACKUP"; }
trap cleanup EXIT
OUT_TMP="$(mktemp "${TMPDIR:-/tmp}/foldfly-import-log.XXXXXX")"
"$GODOT_BIN" --headless --path godot --import > "$OUT_TMP" 2>&1
CODE=$?
cat "$OUT_TMP"
[ -n "$LOG" ] && cp "$OUT_TMP" "$LOG"
if [ "$CODE" = 0 ]; then
  echo "IMPORT_CLEAN exit=0 cache_before=$HAD_CACHE"
  rm -f "$OUT_TMP"
  exit 0
fi
CRASH=$(grep -c 'handle_crash' "$OUT_TMP" || true)
ARTIFACTS=no; [ -f godot/.godot/extension_list.cfg ] && ARTIFACTS=yes
rm -f "$OUT_TMP"
if [ "$HAD_CACHE" = no ] && [ "$CODE" = 134 ] && [ "$CRASH" -ge 1 ] && [ "$ARTIFACTS" = yes ]; then
  echo "IMPORT_FRESH_KNOWN_F4 exit=134 crash=1 artifacts=valid (NOT a clean import; artifacts kept; run again for exit=0; minimal repro: scripts/repro-fresh-import-crash.sh)"
  exit 134
fi
restore
echo "IMPORT_FAILED exit=$CODE crash=$CRASH cache_before=$HAD_CACHE" >&2
exit "$CODE"
