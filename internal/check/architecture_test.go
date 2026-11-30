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
	pure := []string{"model", "paperdata", "theme", "compat", "check", "testutil", "fold", "aero", "game", "i18n", "geomunion"}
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
