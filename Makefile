GODOT_GO_WORK := $(CURDIR)/build/go.work
UNAME_S := $(shell uname -s)
UNAME_M := $(shell uname -m)
# macOS arm64: the Go compiler contracts a*b+c into FMAs, while the frozen
# Windows/amd64 golden fixtures were recorded without contraction.
# `-d=fmahash=n` is an internal compiler bisect/debug flag (not a documented
# user `-mno-fma` toggle), empirically verified on go1.27.5 darwin/arm64 to
# trigger `[DISABLED] [bisect-match]` and emit separate FMULD/FADDD instead of
# FMADDD (M8 verification, 2026-12-25). Re-verify whenever Go is upgraded.
KERNEL_GCFLAGS :=
ifeq ($(UNAME_S)-$(UNAME_M),Darwin-arm64)
KERNEL_GCFLAGS := -gcflags=foldfly/internal/...=-d=fmahash=n
TOOLS_GCFLAGS := -gcflags=foldfly/...=-d=fmahash=n
endif
GODOT_MACOS ?= $(shell if [ -n "$$GODOT_BIN" ]; then echo "$$GODOT_BIN"; elif [ -x /Applications/Godot.app/Contents/MacOS/Godot ]; then echo /Applications/Godot.app/Contents/MacOS/Godot; else command -v godot; fi)
# F05: clean and test-hook bridges are built into independent artifacts
# (build/bridge/clean, build/bridge/testhooks) and only one is installed at
# godot/extensions/libfoldfly-darwin-arm64.dylib; every target that writes or
# consumes it runs through this token-verified lock.
BRIDGE_LOCK := ./scripts/with-bridge-lock.sh

.PHONY: gate gate-go gate-golden test test-go golden-probe calibrate-go flight3d-validation godot-export godot-bridge godot-check godot-bridge-macos godot-bridge-test-macos godot-go-patched godot-import-macos godot-probe-macos godot-probe-main-macos godot-storage-test-macos godot-playthrough-macos godot-test-macos godot-fresh-import-repro-macos godot-export-macos godot-dmg-macos

gate: gate-go
ifeq ($(UNAME_S)-$(UNAME_M),Darwin-arm64)
gate: godot-test-macos
	@$(BRIDGE_LOCK) "$(GODOT_MACOS)" --headless --path godot --script res://tests/policy_test.gd
endif

gate-go: test-go golden-probe calibrate-go flight3d-validation

gate-golden:
	go test $(KERNEL_GCFLAGS) ./internal/check -run TestGolden -count=1 -v

test: test-go

test-go:
	go run ./cmd/tools/fmtcheck
	go vet ./...
	go test $(KERNEL_GCFLAGS) ./... -count=1

golden-probe:
	go run $(TOOLS_GCFLAGS) ./cmd/tools/golden-probe

calibrate-go:
	go run $(TOOLS_GCFLAGS) ./cmd/tools/calibrate

flight3d-validation:
	go run $(TOOLS_GCFLAGS) ./cmd/tools/flight3d-validation

# Godot desktop bridge (W1): builds the GDExtension DLL and materializes
# the .gdextension config from its template. Requires gcc + clang-format
# and the locked godot-go module (see go.mod replace during bring-up).
godot-bridge:
	mkdir -p godot/extensions
	CGO_ENABLED=1 go build -buildmode=c-shared -o godot/extensions/libfoldfly-windows-amd64.dll ./cmd/foldflygodot
	cp godot/extensions/foldfly.gdextension.tmpl godot/extensions/foldfly.gdextension

godot-check:
	bash -c 'GODOT="$$GODOT_BIN"; if [ -z "$$GODOT" ]; then GODOT="$$(which godot)"; fi; "$$GODOT" --headless --path godot --import && "$$GODOT" --headless --path godot --quit-after 2'

# Windows desktop export (W6). GODOT_BIN must point at the Godot 4.8
# console binary; export templates for 4.8.stable.mono must be installed
# under %APPDATA%/Godot/export_templates/4.8.stable.mono.
godot-export: godot-bridge
	bash -c 'mkdir -p build/desktop && "$$GODOT_BIN" --headless --path godot --export-release "Windows Desktop" "$(CURDIR)/build/desktop/FoldFly.exe"'

# --- macOS arm64 desktop bridge (2026-12-24) -------------------------------
# Builds the real arm64 GDExtension dylib from the same cmd/foldflygodot
# package the Windows DLL uses, then materializes the .gdextension config.
# Windows targets above are untouched and can still be built on Windows.
godot-go-patched:
	./scripts/prepare-godot-go-patched.sh

godot-bridge-macos: godot-go-patched
	@$(BRIDGE_LOCK) sh -c 'set -eu; \
	mkdir -p build/bridge/clean godot/extensions; \
	OUT="build/bridge/clean/libfoldfly-darwin-arm64.dylib"; \
	TMP="build/bridge/clean/.libfoldfly-clean.$$$$.tmp.dylib"; \
	rm -f "$$TMP" "$${TMP%.dylib}.h"; \
	if ! GOWORK="$(GODOT_GO_WORK)" CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build $(KERNEL_GCFLAGS) -buildmode=c-shared -o "$$TMP" ./cmd/foldflygodot; then rm -f "$$TMP" "$${TMP%.dylib}.h"; exit 1; fi; \
	mv -f "$$TMP" "$$OUT"; \
	rm -f "$${TMP%.dylib}.h"; \
	cp godot/extensions/foldfly.gdextension.tmpl godot/extensions/foldfly.gdextension; \
	./scripts/bridge-artifact-macos.sh install clean "$$OUT"'

# Test-only bridge build: compiles the fault/clock hooks behind the
# `foldfly_testhooks` build tag into its OWN artifact
# (build/bridge/testhooks/...). Production builds (godot-bridge-macos /
# export / DMG) use build/bridge/clean/... and never copy the test artifact.
godot-bridge-test-macos: godot-go-patched
	@$(BRIDGE_LOCK) sh -c 'set -eu; \
	mkdir -p build/bridge/testhooks godot/extensions; \
	OUT="build/bridge/testhooks/libfoldfly-darwin-arm64.dylib"; \
	TMP="build/bridge/testhooks/.libfoldfly-testhooks.$$$$.tmp.dylib"; \
	rm -f "$$TMP" "$${TMP%.dylib}.h"; \
	if ! GOWORK="$(GODOT_GO_WORK)" CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build $(KERNEL_GCFLAGS) -tags foldfly_testhooks -buildmode=c-shared -o "$$TMP" ./cmd/foldflygodot; then rm -f "$$TMP" "$${TMP%.dylib}.h"; exit 1; fi; \
	mv -f "$$TMP" "$$OUT"; \
	rm -f "$${TMP%.dylib}.h"; \
	cp godot/extensions/foldfly.gdextension.tmpl godot/extensions/foldfly.gdextension; \
	./scripts/bridge-artifact-macos.sh install testhooks "$$OUT"'

# Safe headless import: backs up an existing .godot cache and restores it on
# failure; a fresh project's known first-import exit 134 is reported honestly,
# never retried into a fake clean pass (see scripts/godot-import-macos.sh).
godot-import-macos:
	./scripts/godot-import-macos.sh

# Reproducible minimal repro for the fresh-import exit crash (isolated temp copy).
godot-fresh-import-repro-macos:
	./scripts/repro-fresh-import-crash.sh

# Full headless bridge contract probe (schema 4): mesh buffers, exact f64
# samples, authoritative flight summary, validation, reset/cancel, 100 rounds.
godot-probe-macos:
	@$(BRIDGE_LOCK) "$(GODOT_MACOS)" --headless --path godot --script res://tests/bridge_contract.gd

# Main-scene boot probe (legacy W1 ping/launch/mesh/sample round trip).
# Uses a fresh private mktemp directory under the current user's TMPDIR and
# cleans it up on exit.
godot-probe-main-macos:
	@$(BRIDGE_LOCK) sh -c 'set -eu; \
	TMP="$$(mktemp -d "$${TMPDIR:?TMPDIR required}/foldfly-probe-main-XXXXXX")"; \
	cleanup_probe() { rm -rf "$$TMP"; }; \
	trap cleanup_probe EXIT; \
	FOLDFLY_SAVE_DIR="$$TMP" FOLDFLY_BRIDGE_PROBE=1 "$(GODOT_MACOS)" --headless --path godot --quit-after 3'

# Isolated persistence tests (atomic write, backup rotation, corruption, lock).
# The test creates and cleans its own private marked TMPDIR workspace.
godot-storage-test-macos: godot-bridge-test-macos
	@$(BRIDGE_LOCK) "$(GODOT_MACOS)" --headless --path godot --script res://tests/storage_test.gd

# Headless end-to-end scene playthrough (real Buttons/HSliders, 100 rounds).
# The test creates and cleans its own private marked TMPDIR workspace.
godot-playthrough-macos: godot-bridge-test-macos
	@FOLDFLY_REDUCE_MOTION=1 $(BRIDGE_LOCK) "$(GODOT_MACOS)" --headless --path godot --script res://tests/playthrough.gd

# Run macOS Godot suites sequentially under the bridge lock; the helper always
# restores the clean bridge, including on INT/TERM interrupts (B11/B12).
godot-test-macos:
	@./scripts/with-bridge-lock.sh ./scripts/godot-test-macos.sh

# macOS app + DMG (ad-hoc signed; no Developer ID/notarization certificate is
# available, so Gatekeeper distribution limits are reported honestly).
# Standalone desktop 0.8.0, build 11.
godot-export-macos: godot-bridge-macos
	@$(BRIDGE_LOCK) sh -c 'set -eu; \
	./scripts/bridge-artifact-macos.sh guard-export; \
	mkdir -p build/desktop-macos; \
	STAGE_APP="build/desktop-macos/.FoldFly.app.stage.$$$$.app"; \
	PREV_APP="build/desktop-macos/.FoldFly.app.prev.$$$$.app"; \
	SMOKE_DIR=""; \
	cleanup_export() { if [ -n "$$SMOKE_DIR" ]; then rm -rf "$$SMOKE_DIR"; fi; rm -rf "$$STAGE_APP"; }; \
	trap cleanup_export EXIT; \
	"$(GODOT_MACOS)" --headless --path godot --export-release "macOS" "$(CURDIR)/$$STAGE_APP"; \
	codesign --verify --deep --strict "$$STAGE_APP"; \
	APP_DYLIB="$$(find "$$STAGE_APP" -name libfoldfly-darwin-arm64.dylib -type f -print -quit)"; \
	[ -n "$$APP_DYLIB" ] || { echo "ERROR: exported app missing bridge dylib"; exit 1; }; \
	grep -aq FOLDFLY_CLEAN_BRIDGE "$$APP_DYLIB" || { echo "ERROR: exported app dylib missing clean marker"; exit 1; }; \
	if grep -aq "injected-%s" "$$APP_DYLIB"; then echo "ERROR: exported app contains test-hook bridge"; exit 1; fi; \
	SMOKE_DIR="$$(mktemp -d "$${TMPDIR:?TMPDIR required}/foldfly-boot-smoke-XXXXXX")"; \
	SMOKE_LOG="$$SMOKE_DIR/boot.log"; \
	if ! FOLDFLY_SAVE_DIR="$$SMOKE_DIR/save" FOLDFLY_BRIDGE_PROBE=1 "$$STAGE_APP/Contents/MacOS/FoldFly" --headless --quit-after 6 > "$$SMOKE_LOG" 2>&1; then \
		echo "ERROR: exported app boot smoke failed to exit cleanly"; cat "$$SMOKE_LOG"; exit 1; \
	fi; \
	if ! grep -q "FoldFly desktop boot, bridge=true" "$$SMOKE_LOG" || ! grep -q "FoldFly bridge contract schema=" "$$SMOKE_LOG" || ! grep -q "version=foldfly-bridge/v7" "$$SMOKE_LOG"; then \
		echo "ERROR: exported app boot smoke did not confirm the Go bridge"; cat "$$SMOKE_LOG"; exit 1; \
	fi; \
	rm -rf "$$SMOKE_DIR"; SMOKE_DIR=""; \
	if [ -e build/desktop-macos/FoldFly.app ]; then mv build/desktop-macos/FoldFly.app "$$PREV_APP"; fi; \
	if mv "$$STAGE_APP" build/desktop-macos/FoldFly.app; then \
		rm -rf "$$PREV_APP"; \
		FINAL_DYLIB="$$(find build/desktop-macos/FoldFly.app -name libfoldfly-darwin-arm64.dylib -type f -print -quit)"; \
		[ -n "$$FINAL_DYLIB" ] || { echo "ERROR: final app missing bridge dylib"; exit 1; }; \
		grep -aq FOLDFLY_CLEAN_BRIDGE "$$FINAL_DYLIB" || { echo "ERROR: final app dylib missing clean marker"; exit 1; }; \
		if grep -aq "injected-%s" "$$FINAL_DYLIB"; then echo "ERROR: final app contains test-hook bridge"; exit 1; fi; \
		trap - EXIT; \
	else \
		if [ -e "$$PREV_APP" ] && [ ! -e build/desktop-macos/FoldFly.app ]; then mv "$$PREV_APP" build/desktop-macos/FoldFly.app; fi; \
		exit 1; \
	fi'

godot-dmg-macos: godot-export-macos
	@set -eu; \
	OUT_DMG="build/desktop-macos/FoldFly-macOS-arm64-v0.8.0.dmg"; \
	TMP_DMG="build/desktop-macos/.FoldFly-macOS-arm64-v0.8.0.tmp.$$$$.dmg"; \
	STAGE="$$(mktemp -d)"; \
	trap 'rm -rf "$$STAGE" "$$TMP_DMG"' EXIT; \
	cp -R build/desktop-macos/FoldFly.app "$$STAGE/"; \
	ln -s /Applications "$$STAGE/Applications"; \
	SIZE_MB=$$(du -sm "$$STAGE" | cut -f1); \
	hdiutil create -size "$$((SIZE_MB + 64))m" -volname "FoldFly" -srcfolder "$$STAGE" -ov -format UDZO "$$TMP_DMG"; \
	hdiutil verify "$$TMP_DMG"; \
	mv -f "$$TMP_DMG" "$$OUT_DMG"; \
	trap 'rm -rf "$$STAGE"' EXIT
