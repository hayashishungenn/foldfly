// Package check tests architectural boundaries of the desktop application.
package check

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDesktopBoundaries(t *testing.T) {
	for _, root := range []string{"internal", "cmd", "data"} {
		err := filepath.WalkDir("../../"+root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			rel := strings.TrimPrefix(filepath.ToSlash(path), "../../")
			for _, spec := range file.Imports {
				dep, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if dep == "syscall/js" || (strings.HasPrefix(rel, "internal/desktop/") && strings.HasPrefix(dep, "github.com/godot-go/")) {
					t.Errorf("%s imports %s", rel, dep)
				}
				if strings.HasPrefix(rel, "internal/game/") && (dep == "foldfly/internal/aero" || dep == "foldfly/internal/flight") {
					t.Errorf("%s must consume immutable flight results instead of importing %s", rel, dep)
				}
				if (strings.HasPrefix(rel, "internal/fold/") || strings.HasPrefix(rel, "internal/aero/")) && (strings.HasPrefix(dep, "foldfly/internal/platform/") || dep == "foldfly/internal/desktop" || strings.HasPrefix(dep, "github.com/godot-go/")) {
					t.Errorf("%s imports desktop dependency %s", rel, dep)
				}
			}
			if strings.HasPrefix(rel, "cmd/foldflygodot/") || strings.HasPrefix(rel, "internal/desktop/") || strings.HasPrefix(rel, "internal/platform/godot/") {
				body, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				for _, bad := range []string{"aero.Simulate(", "aero.Extract(", "aero.PrepareSolver(", "aero.SolveAero(", "aero.Coefficients("} {
					if strings.Contains(string(body), bad) {
						t.Errorf("%s calls %s directly; use internal/flight", rel, bad)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
