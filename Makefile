# FoldFly 门禁入口（G2 补全；G3–G12 继续扩充）
GOROOT_FWD := $(subst \,/,$(shell go env GOROOT))
GO_WASM_EXEC := $(GOROOT_FWD)/lib/wasm/go_js_wasm_exec
WASM_EXEC_JS := $(GOROOT_FWD)/lib/wasm/wasm_exec.js
NP_DIR := tests/golden/g2-numeric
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

.PHONY: gate gate-go gate-golden gate-golden-fast export-golden test test-go build-wasm build-app devserver devserver-app numprobe golden-probe geomarea calibrate-go flight3d-validation e2e-g2 e2e-g11 godot-bridge godot-check godot-bridge-macos godot-bridge-test-macos godot-go-patched godot-import-macos godot-probe-macos godot-probe-main-macos godot-storage-test-macos godot-playthrough-macos godot-test-macos godot-fresh-import-repro-macos godot-export-macos godot-dmg-macos

gate: gate-golden gate-go

gate-golden:
	node scripts/verify-golden.cjs --reload
	node scripts/verify-v7.cjs --reload

gate-golden-fast:
	node scripts/verify-golden.cjs

gate-go: test-go build-wasm numprobe golden-probe calibrate-go flight3d-validation e2e-g2 e2e-g11

test:
	npm test -- --maxWorkers=2

test-go:
	go run ./cmd/tools/fmtcheck
	go vet ./...
	go test $(KERNEL_GCFLAGS) ./... -count=1

export-golden:
	npx vite-node scripts/export-golden.ts

build-wasm:
	mkdir -p cmd/foldfly/web/vendor
	GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o cmd/foldfly/web/main.wasm ./cmd/foldfly
	cp "$(WASM_EXEC_JS)" cmd/foldfly/web/wasm_exec.js
	cp node_modules/three/build/three.module.js cmd/foldfly/web/vendor/three.module.js
	cp node_modules/three/build/three.core.js cmd/foldfly/web/vendor/three.core.js

devserver:
	go run ./cmd/devserver -addr :4174 -root cmd/foldfly/web

build-app:
	mkdir -p cmd/foldflyapp/web/vendor
	GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o cmd/foldflyapp/web/main.wasm ./cmd/foldflyapp
	cp "$(WASM_EXEC_JS)" cmd/foldflyapp/web/wasm_exec.js
	cp node_modules/three/build/three.module.js cmd/foldflyapp/web/vendor/three.module.js
	cp node_modules/three/build/three.core.js cmd/foldflyapp/web/vendor/three.core.js

devserver-app: build-app
	go run ./cmd/devserver -addr :4175 -root cmd/foldflyapp/web

numprobe:
	mkdir -p $(NP_DIR) build
	go run $(TOOLS_GCFLAGS) ./cmd/tools/numprobe > $(NP_DIR)/native.jsonl
	GOOS=js GOARCH=wasm go build -trimpath -o build/numprobe.wasm ./cmd/tools/numprobe
	env -i PATH="$$PATH" bash "$(GO_WASM_EXEC)" build/numprobe.wasm > $(NP_DIR)/wasm.jsonl
	npx vite-node scripts/numprobe.ts $(NP_DIR)/js.jsonl
	node scripts/compare-numprobe.cjs

geomarea:
	npx vite-node scripts/geomarea.ts

golden-probe: geomarea
	mkdir -p tests/golden/g3-geometry
	go run $(TOOLS_GCFLAGS) ./cmd/tools/golden-probe > tests/golden/g3-geometry/probe.json

calibrate-go:
	go run $(TOOLS_GCFLAGS) ./cmd/tools/calibrate

flight3d-validation:
	go run $(TOOLS_GCFLAGS) ./cmd/tools/flight3d-validation

e2e-g2: build-wasm
	npx playwright test --config=playwright.g2.config.ts

e2e-g11: build-app
	npx playwright test --config=playwright.g11.config.ts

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
	mkdir -p godot/extensions
	GOWORK="$(GODOT_GO_WORK)" CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build $(KERNEL_GCFLAGS) -buildmode=c-shared -o godot/extensions/libfoldfly-darwin-arm64.dylib ./cmd/foldflygodot
	cp godot/extensions/foldfly.gdextension.tmpl godot/extensions/foldfly.gdextension
	file godot/extensions/libfoldfly-darwin-arm64.dylib
	nm -gU godot/extensions/libfoldfly-darwin-arm64.dylib | grep -q _FoldFlyInit
	@if grep -aq 'injected-%s' godot/extensions/libfoldfly-darwin-arm64.dylib; then echo "ERROR: test hooks leaked into clean bridge"; exit 1; fi
	@grep -aq 'FOLDFLY_CLEAN_BRIDGE' godot/extensions/libfoldfly-darwin-arm64.dylib || (echo "ERROR: clean bridge stub marker missing"; exit 1)
	@grep -aq 'FOLDFLY_GODOTGO_PINNER_PATCH' godot/extensions/libfoldfly-darwin-arm64.dylib || (echo "ERROR: godot-go pinner overlay patch missing from bridge"; exit 1)

# Test-only bridge build: compiles the fault/clock hooks behind the
# `foldfly_testhooks` build tag. Production builds (godot-bridge-macos /
# export / DMG) omit this tag and always refuse the hooks.
godot-bridge-test-macos: godot-go-patched
	mkdir -p godot/extensions
	GOWORK="$(GODOT_GO_WORK)" CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build $(KERNEL_GCFLAGS) -tags foldfly_testhooks -buildmode=c-shared -o godot/extensions/libfoldfly-darwin-arm64.dylib ./cmd/foldflygodot
	cp godot/extensions/foldfly.gdextension.tmpl godot/extensions/foldfly.gdextension
	@grep -aq 'injected-%s' godot/extensions/libfoldfly-darwin-arm64.dylib || (echo "ERROR: test bridge missing test hooks"; exit 1)
	@grep -aq 'FOLDFLY_GODOTGO_PINNER_PATCH' godot/extensions/libfoldfly-darwin-arm64.dylib || (echo "ERROR: godot-go pinner overlay patch missing from test bridge"; exit 1)

# Safe headless import: backs up an existing .godot cache and restores it on
# failure; a fresh project's known first-import exit 134 is reported honestly,
# never retried into a fake clean pass (see scripts/godot-import-macos.sh).
godot-import-macos:
	./scripts/godot-import-macos.sh

# Reproducible minimal repro for the fresh-import exit crash (isolated temp copy).
godot-fresh-import-repro-macos:
	./scripts/repro-fresh-import-crash.sh

# Full headless bridge contract probe (schema 2): mesh buffers, exact f64
# samples, authoritative flight summary, validation, reset/cancel, 100 rounds.
godot-probe-macos:
	"$(GODOT_MACOS)" --headless --path godot --script res://tests/bridge_contract.gd

# Main-scene boot probe (legacy W1 ping/launch/mesh/sample round trip).
# Uses a fresh private mktemp directory under the current user's TMPDIR and
# cleans it up on exit.
godot-probe-main-macos:
	@set -eu; \
	TMP="$$(mktemp -d "$${TMPDIR:?TMPDIR required}/foldfly-probe-main-XXXXXX")"; \
	trap 'rm -rf "$$TMP"' EXIT; \
	FOLDFLY_SAVE_DIR="$$TMP" FOLDFLY_BRIDGE_PROBE=1 "$(GODOT_MACOS)" --headless --path godot --quit-after 3

# Isolated persistence tests (atomic write, backup rotation, corruption, lock).
# The test creates and cleans its own private marked TMPDIR workspace.
godot-storage-test-macos: godot-bridge-test-macos
	"$(GODOT_MACOS)" --headless --path godot --script res://tests/storage_test.gd

# Headless end-to-end scene playthrough (real Buttons/HSliders, 100 rounds).
# The test creates and cleans its own private marked TMPDIR workspace.
godot-playthrough-macos: godot-bridge-test-macos
	FOLDFLY_REDUCE_MOTION=1 "$(GODOT_MACOS)" --headless --path godot --script res://tests/playthrough.gd

# Run macOS Godot suites sequentially so clean-bridge probes and test-hook
# suites never race over godot/extensions/libfoldfly-darwin-arm64.dylib, and
# always restore the clean bridge even if a suite fails.
godot-test-macos:
	@set -u; rc=0; \
	$(MAKE) godot-bridge-macos || exit $$?; \
	$(MAKE) godot-probe-macos || rc=$$?; \
	if [ "$$rc" -eq 0 ]; then $(MAKE) godot-probe-main-macos || rc=$$?; fi; \
	if [ "$$rc" -eq 0 ]; then $(MAKE) godot-storage-test-macos || rc=$$?; fi; \
	if [ "$$rc" -eq 0 ]; then $(MAKE) godot-playthrough-macos || rc=$$?; fi; \
	restore_rc=0; $(MAKE) godot-bridge-macos || restore_rc=$$?; \
	if [ "$$restore_rc" -ne 0 ]; then \
		echo "ERROR: clean bridge restore failed (rc=$$restore_rc)" >&2; \
		if [ "$$rc" -eq 0 ]; then rc=$$restore_rc; fi; \
	fi; \
	exit "$$rc"

# macOS app + DMG (ad-hoc signed; no Developer ID/notarization certificate is
# available, so Gatekeeper distribution limits are reported honestly).
# Product version 0.7.1 (pure fixes/hardening/tests on top of 0.7.0),
# internal monotonic build number 8.
godot-export-macos: godot-bridge-macos
	@set -eu; \
	grep -aq 'FOLDFLY_CLEAN_BRIDGE' godot/extensions/libfoldfly-darwin-arm64.dylib || { echo "ERROR: clean bridge marker missing"; exit 1; }; \
	if grep -aq 'injected-%s' godot/extensions/libfoldfly-darwin-arm64.dylib; then echo "ERROR: refusing to export with test-hook bridge"; exit 1; fi; \
	mkdir -p build/desktop-macos; \
	STAGE_APP="build/desktop-macos/.FoldFly.app.stage.$$$$.app"; \
	PREV_APP="build/desktop-macos/.FoldFly.app.prev.$$$$.app"; \
	trap 'rm -rf "$$STAGE_APP"' EXIT; \
	"$(GODOT_MACOS)" --headless --path godot --export-release "macOS" "$(CURDIR)/$$STAGE_APP"; \
	codesign --verify --deep --strict "$$STAGE_APP"; \
	if [ -e build/desktop-macos/FoldFly.app ]; then mv build/desktop-macos/FoldFly.app "$$PREV_APP"; fi; \
	if mv "$$STAGE_APP" build/desktop-macos/FoldFly.app; then \
		rm -rf "$$PREV_APP"; \
		trap - EXIT; \
	else \
		if [ -e "$$PREV_APP" ] && [ ! -e build/desktop-macos/FoldFly.app ]; then mv "$$PREV_APP" build/desktop-macos/FoldFly.app; fi; \
		exit 1; \
	fi

godot-dmg-macos: godot-export-macos
	@set -eu; \
	OUT_DMG="build/desktop-macos/FoldFly-macOS-arm64-v0.7.1.dmg"; \
	TMP_DMG="build/desktop-macos/.FoldFly-macOS-arm64-v0.7.1.tmp.$$$$.dmg"; \
	STAGE="$$(mktemp -d)"; \
	trap 'rm -rf "$$STAGE" "$$TMP_DMG"' EXIT; \
	cp -R build/desktop-macos/FoldFly.app "$$STAGE/"; \
	ln -s /Applications "$$STAGE/Applications"; \
	hdiutil create -volname "FoldFly" -srcfolder "$$STAGE" -ov -format UDZO "$$TMP_DMG"; \
	hdiutil verify "$$TMP_DMG"; \
	mv -f "$$TMP_DMG" "$$OUT_DMG"; \
	trap 'rm -rf "$$STAGE"' EXIT
