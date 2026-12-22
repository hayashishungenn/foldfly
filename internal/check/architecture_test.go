// Package check contains architecture invariant tests for the Go rewrite.
package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Pure packages must never import syscall/js or rendering packages.
func TestPurePackagesDoNotImportJS(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	pure := []string{"model", "paperdata", "theme", "compat", "check", "testutil", "fold", "aero", "flight", "game", "i18n", "geomunion"}
	for _, name := range pure {
		dir := filepath.Join(root, "internal", name)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(body)
			for _, forbidden := range []string{`"syscall/js"`, `"foldfly/internal/render2d"`, `"foldfly/internal/platform/js"`} {
				if strings.Contains(text, forbidden) {
					t.Errorf("%s imports forbidden %s", path, forbidden)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Game rules and renderers must not reach into the physics packages: rules
// consume immutable results, renderers consume presentation snapshots.
func TestGameAndRenderBoundaries(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	checkNoImports := func(dir string, forbidden []string) {
		t.Helper()
		err := filepath.WalkDir(filepath.Join(root, "internal", dir), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text := string(body)
			for _, bad := range forbidden {
				if strings.Contains(text, `"foldfly/internal/`+bad+`"`) {
					t.Errorf("%s imports forbidden internal/%s", path, bad)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	checkNoImports("game", []string{"aero", "flight"})
	checkNoImports("render2d", []string{"aero", "flight", "fold"})
}

// The browser application must enter physics only through internal/flight and
// its production page must not reference the frozen TS runtime.
func TestAppUsesFlightFacade(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{"aero.Simulate(", "aero.Extract(", "aero.PrepareSolver(", "aero.SolveAero(", "aero.Coefficients("}
	err = filepath.WalkDir(filepath.Join(root, "cmd", "foldflyapp"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, bad := range forbidden {
			if strings.Contains(string(body), bad) {
				t.Errorf("%s calls %s directly; use internal/flight", path, bad)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	htmlPath := filepath.Join(root, "cmd", "foldflyapp", "web", "index.html")
	html, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(html)
	for _, bad := range []string{"/src/", "main.ts"} {
		if strings.Contains(text, bad) {
			t.Errorf("production index.html must not reference legacy TS (%s)", bad)
		}
	}
	for _, want := range []string{"wasm_exec.js", "main.wasm", "boot-error"} {
		if !strings.Contains(text, want) {
			t.Errorf("production index.html missing %s", want)
		}
	}
}

// The JS bridge must be the only package with a syscall/js import outside cmd.
func TestJSOnlyInBridge(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(root, "internal", "platform", "js")
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(body), `"syscall/js"`) && !strings.HasPrefix(path, allowed) {
			t.Errorf("unexpected syscall/js import outside bridge: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
