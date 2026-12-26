#!/bin/sh
# Independent macOS bridge artifacts (v0.7.3 F05):
#   build/bridge/clean/libfoldfly-darwin-arm64.dylib       (production)
#   build/bridge/testhooks/libfoldfly-darwin-arm64.dylib   (test-only build)
# Only the currently installed artifact is copied to the GDExtension path
# godot/extensions/libfoldfly-darwin-arm64.dylib. A test-hook install writes
# godot/extensions/.testhooks-active; guard-export refuses packaging while it
# exists or while the installed dylib carries test hooks.
set -eu
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
EXT="$ROOT/godot/extensions"
LOADED="$EXT/libfoldfly-darwin-arm64.dylib"
ACTIVE="$EXT/.testhooks-active"
CLEAN_ART="$ROOT/build/bridge/clean/libfoldfly-darwin-arm64.dylib"

verify() {
  path="$1"
  kind="$2"
  [ -f "$path" ] && [ ! -L "$path" ] || { echo "ERROR: bridge artifact missing/not regular: $path" >&2; return 1; }
  file "$path" | grep -q "Mach-O 64-bit dynamically linked shared library arm64" || { echo "ERROR: bridge artifact is not an arm64 Mach-O dylib: $path" >&2; return 1; }
  nm -gU "$path" | grep -q _FoldFlyInit || { echo "ERROR: bridge entry symbol _FoldFlyInit missing: $path" >&2; return 1; }
  grep -aq FOLDFLY_GODOTGO_PINNER_PATCH "$path" || { echo "ERROR: godot-go pinner overlay patch missing: $path" >&2; return 1; }
  case "$kind" in
    clean)
      grep -aq FOLDFLY_CLEAN_BRIDGE "$path" || { echo "ERROR: clean bridge marker missing: $path" >&2; return 1; }
      if grep -aq "injected-%s" "$path"; then echo "ERROR: test hooks leaked into clean bridge: $path" >&2; return 1; fi
      ;;
    testhooks)
      grep -aq "injected-%s" "$path" || { echo "ERROR: test-hook bridge missing injected hooks: $path" >&2; return 1; }
      if grep -aq FOLDFLY_CLEAN_BRIDGE "$path"; then echo "ERROR: test-hook bridge unexpectedly carries clean marker: $path" >&2; return 1; fi
      ;;
    *)
      echo "ERROR: unknown bridge artifact kind: $kind" >&2
      return 1
      ;;
  esac
  printf 'bridge artifact verified (%s): %s\n' "$kind" "$path"
}

install_kind() {
  kind="$1"
  src="$2"
  verify "$src" "$kind"
  mkdir -p "$EXT"
  if [ -L "$LOADED" ]; then
    echo "ERROR: installed bridge path is a symlink: $LOADED" >&2
    return 1
  fi
  tmp="$EXT/.libfoldfly-install.$$.tmp"
  cp "$src" "$tmp" || { rm -f "$tmp"; return 1; }
  mv -f "$tmp" "$LOADED" || { rm -f "$tmp"; return 1; }
  verify "$LOADED" "$kind"
  if [ "$kind" = "testhooks" ]; then
    sha="$(shasum -a 256 "$LOADED" | awk '{print $1}')"
    printf 'testhooks %s\n' "$sha" > "$ACTIVE"
    [ -f "$ACTIVE" ] && [ ! -L "$ACTIVE" ] || { echo "ERROR: failed to record test-hook active marker" >&2; return 1; }
  else
    rm -f "$ACTIVE"
  fi
}

case "${1:-}" in
  verify)
    verify "$3" "$2"
    ;;
  install)
    install_kind "$2" "$3"
    ;;
  restore-clean)
    if [ -f "$CLEAN_ART" ] && [ ! -L "$CLEAN_ART" ]; then
      install_kind clean "$CLEAN_ART"
    else
      echo "RESTORE_NEEDS_BUILD: clean artifact missing: $CLEAN_ART" >&2
      exit 2
    fi
    ;;
  guard-export)
    if [ -e "$ACTIVE" ] || [ -L "$ACTIVE" ]; then
      echo "ERROR: test-hook bridge is active (.testhooks-active present); refusing to package" >&2
      exit 1
    fi
    verify "$LOADED" clean
    ;;
  *)
    echo "usage: $0 verify <clean|testhooks> <path> | install <clean|testhooks> <path> | restore-clean | guard-export" >&2
    exit 64
    ;;
esac
