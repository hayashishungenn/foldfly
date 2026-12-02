// Command fmtcheck is the portable equivalent of the old
// `test -z "$(gofmt -l ...)"` shell gate in Makefile test-go.
//
// Windows runners (PowerShell) have no `test`, `<()` or `tr`, so the shell
// pipeline cannot run there. This tool uses only the Go standard library
// (go/format) and replicates the CRLF tolerance: golden fixtures are stored
// as LF, a Windows checkout with core.autocrlf=true materializes CRLF, so a
// file that differs from gofmt output only by '\r' is accepted.
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
)

var skipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	".claude":      true,
}

func main() {
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fmtcheck: %v\n", err)
		os.Exit(1)
	}
	var bad []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// Canonicalize CRLF like `tr -d '\r'` in the old shell gate.
		canonical := bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
		canonical = bytes.ReplaceAll(canonical, []byte("\r"), []byte("\n"))
		formatted, err := format.Source(canonical)
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s (parse error: %v)", path, err))
			return nil
		}
		if !bytes.Equal(formatted, canonical) {
			rel, relErr := filepath.Rel(root, path)
			if relErr == nil {
				path = rel
			}
			bad = append(bad, path)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "fmtcheck: walk: %v\n", err)
		os.Exit(1)
	}
	if len(bad) > 0 {
		fmt.Fprintf(os.Stderr, "fmtcheck: %d file(s) need gofmt:\n", len(bad))
		for _, f := range bad {
			fmt.Fprintf(os.Stderr, "  %s\n", f)
		}
		os.Exit(1)
	}
	fmt.Println("fmtcheck: OK (gofmt clean, CRLF-tolerant)")
}
