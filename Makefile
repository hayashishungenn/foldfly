# FoldFly 门禁入口（G2 补全；G3–G12 继续扩充）
GOROOT_FWD := $(subst \,/,$(shell go env GOROOT))
GO_WASM_EXEC := $(GOROOT_FWD)/lib/wasm/go_js_wasm_exec
WASM_EXEC_JS := $(GOROOT_FWD)/lib/wasm/wasm_exec.js
NP_DIR := tests/golden/g2-numeric

.PHONY: gate gate-go gate-golden gate-golden-fast export-golden test test-go build-wasm build-app devserver devserver-app numprobe golden-probe geomarea calibrate-go flight3d-validation e2e-g2 e2e-g11 godot-bridge godot-check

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
	go test ./... -count=1

export-golden:
	npx vite-node scripts/export-golden.ts

build-wasm:
	mkdir -p cmd/foldfly/web/vendor
	GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o cmd/foldfly/web/main.wasm ./cmd/foldfly
	cp $(WASM_EXEC_JS) cmd/foldfly/web/wasm_exec.js
	cp node_modules/three/build/three.module.js cmd/foldfly/web/vendor/three.module.js
	cp node_modules/three/build/three.core.js cmd/foldfly/web/vendor/three.core.js

devserver:
	go run ./cmd/devserver -addr :4174 -root cmd/foldfly/web

build-app:
	mkdir -p cmd/foldflyapp/web/vendor
	GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o cmd/foldflyapp/web/main.wasm ./cmd/foldflyapp
	cp $(WASM_EXEC_JS) cmd/foldflyapp/web/wasm_exec.js
	cp node_modules/three/build/three.module.js cmd/foldflyapp/web/vendor/three.module.js
	cp node_modules/three/build/three.core.js cmd/foldflyapp/web/vendor/three.core.js

devserver-app: build-app
	go run ./cmd/devserver -addr :4175 -root cmd/foldflyapp/web

numprobe:
	mkdir -p $(NP_DIR) build
	go run ./cmd/tools/numprobe > $(NP_DIR)/native.jsonl
	GOOS=js GOARCH=wasm go build -trimpath -o build/numprobe.wasm ./cmd/tools/numprobe
	env -i PATH="$$PATH" bash $(GO_WASM_EXEC) build/numprobe.wasm > $(NP_DIR)/wasm.jsonl
	npx vite-node scripts/numprobe.ts $(NP_DIR)/js.jsonl
	node scripts/compare-numprobe.cjs

geomarea:
	npx vite-node scripts/geomarea.ts

golden-probe: geomarea
	mkdir -p tests/golden/g3-geometry
	go run ./cmd/tools/golden-probe > tests/golden/g3-geometry/probe.json

calibrate-go:
	go run ./cmd/tools/calibrate

flight3d-validation:
	go run ./cmd/tools/flight3d-validation

e2e-g2:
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
godot-export:
	bash -c 'mkdir -p build/desktop && "$$GODOT_BIN" --headless --path godot --export-release "Windows Desktop" "$(CURDIR)/build/desktop/FoldFly.exe"'
