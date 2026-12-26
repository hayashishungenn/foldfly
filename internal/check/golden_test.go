package check

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoldenFixtures(t *testing.T) {
	for _, version := range []string{"v6", "v7"} {
		t.Run(version, func(t *testing.T) {
			read := func(name string) []byte {
				t.Helper()
				data, err := os.ReadFile(filepath.Join("../../tests/golden", version, name))
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			manifest := read("MANIFEST.json")
			if fmt.Sprintf("%x  MANIFEST.json", sha256.Sum256(manifest)) != strings.TrimSpace(string(read("MANIFEST.sha256"))) {
				t.Fatal("manifest checksum mismatch")
			}
			var m struct {
				Files []struct {
					Path   string
					Bytes  int
					SHA256 string
				}
			}
			if err := json.Unmarshal(manifest, &m); err != nil {
				t.Fatal(err)
			}
			if len(m.Files) == 0 {
				t.Fatal("empty manifest")
			}
			for _, entry := range m.Files {
				data := read(entry.Path)
				if len(data) != entry.Bytes || fmt.Sprintf("%x", sha256.Sum256(data)) != entry.SHA256 {
					t.Errorf("fixture changed: %s", entry.Path)
				}
			}
			t.Logf("verified %d fixtures", len(m.Files))
		})
	}
}
