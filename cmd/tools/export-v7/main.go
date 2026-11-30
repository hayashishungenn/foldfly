// Command export-v7 freezes Go-generated v7 A-level vectors: ordered JSON bytes,
// UTF-16 FNV and the new -f6-a7 key shapes. It never mutates the v6 fixtures.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"foldfly/data"
	"foldfly/internal/aero"
	"foldfly/internal/compat/jsjson"
	"foldfly/internal/fold"
	"foldfly/internal/testutil"
)

const (
	foldEngineVersion  = 6
	flightModelVersion = 7
)

type fileEntry struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type manifest struct {
	Counts map[string]int `json:"counts"`
	Files  []fileEntry    `json:"files"`
}

func num(f float64) jsjson.Value { return jsjson.Value{Kind: jsjson.Number, Number: f} }
func str(s string) jsjson.Value  { return jsjson.Value{Kind: jsjson.String, String: s} }
func obj(members ...jsjson.Member) jsjson.Value {
	return jsjson.Value{Kind: jsjson.Object, Object: members}
}

func member(key string, value jsjson.Value) jsjson.Member {
	return jsjson.Member{Key: key, Value: value}
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeFixture(dir, name string, data []byte) error {
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.Chmod(path, 0o644); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	return os.Chmod(path, 0o444)
}

func ordered(v jsjson.Value) []byte { return jsjson.Marshal(v) }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "export-v7:", err)
		os.Exit(1)
	}
}

func run() error {
	if os.Getenv("FOLDFLY_ASSERT_V7_CONSTANTS") == "1" {
		if aero.FLIGHT_MODEL_VERSION != flightModelVersion || fold.FOLD_ENGINE_VERSION != foldEngineVersion {
			return fmt.Errorf("v7 vectors require aero=%d fold=%d, got aero=%d fold=%d",
				flightModelVersion, foldEngineVersion, aero.FLIGHT_MODEL_VERSION, fold.FOLD_ENGINE_VERSION)
		}
	}
	root := filepath.Join("tests", "golden", "v7")
	v6Bytes, err := os.ReadFile(testutil.GoldenFile("v6", "signatures.json"))
	if err != nil {
		return err
	}
	v6, err := jsjson.Parse(v6Bytes)
	if err != nil {
		return err
	}
	programs, err := fold.AllPlaneSteps()
	if err != nil {
		return err
	}

	signatures := []jsjson.Member{}
	fnv := []jsjson.Member{}
	rawCases := []jsjson.Member{}
	for _, entry := range signaturesOf(v6) {
		id := entry.id
		if id == "" {
			continue
		}
		raw, err := data.FS.ReadFile("planes/" + id + ".steps.json")
		if err != nil {
			return err
		}
		steps, err := jsjson.Parse(raw)
		if err != nil {
			return err
		}
		signature := jsjson.FNV1aString(string(jsjson.Marshal(jsjson.StripMembers(steps, "title", "description"))))
		full := jsjson.FNV1aString(string(jsjson.Marshal(steps)))
		if signature != entry.programSignature {
			return fmt.Errorf("%s programSignature drift %s != %s", id, signature, entry.programSignature)
		}
		ghostKey := strings.ReplaceAll(entry.ghostKey, "-f5-a6", fmt.Sprintf("-f%d-a%d", foldEngineVersion, flightModelVersion))
		if ghostKey == entry.ghostKey {
			return fmt.Errorf("%s ghost key has no legacy suffix", id)
		}
		signatures = append(signatures, member(id, obj(
			member("foldSignature", str(signature)),
			member("programSignature", str(signature)),
			member("legacyFullSteps", str(full)),
			member("foldEngineVersion", num(foldEngineVersion)),
			member("flightModelVersion", num(flightModelVersion)),
			member("ghostKey", str(ghostKey)),
			member("legacyGhostKey", str(entry.ghostKey)),
		)))
		fnv = append(fnv,
			member("program:"+id, str(signature)),
			member("full:"+id, str(full)),
			member("ghostKey:"+id, str(jsjson.FNV1aString(ghostKey))),
		)
		share := obj(
			member("version", num(1)),
			member("plane", str(id)),
			member("paper", str("a4")),
			member("gsm", num(80)),
			member("angle", num(20)),
			member("speed", num(12)),
			member("wind", num(0)),
			member("step", num(float64(len(programs[id])))),
			member("foldSignature", str(signature)),
			member("foldEngineVersion", num(foldEngineVersion)),
			member("modelVersion", num(flightModelVersion)),
		)
		shareBytes := ordered(share)
		rawCases = append(rawCases, member("share:"+id, obj(
			member("json", str(string(shareBytes))),
			member("sha256", str(digest(shareBytes))),
		)))
	}

	design, ok := v6.Get("__designSample")
	if !ok {
		return fmt.Errorf("v6 signatures missing __designSample")
	}
	designValue, _ := design.Get("design")
	designBytes := ordered(designValue)
	rawCases = append(rawCases, member("designSample", obj(
		member("json", str(string(designBytes))),
		member("sha256", str(digest(designBytes))),
	)))

	files := []struct {
		name string
		data []byte
	}{
		{"signatures.json", append(ordered(obj(signatures...)), '\n')},
		{"fnv.json", append(ordered(obj(fnv...)), '\n')},
		{"rawbytes.json", append(ordered(obj(rawCases...)), '\n')},
	}
	entries := []fileEntry{}
	for _, file := range files {
		if err := writeFixture(root, file.name, file.data); err != nil {
			return err
		}
		entries = append(entries, fileEntry{Path: file.name, Bytes: len(file.data), SHA256: digest(file.data)})
	}
	m, err := json.MarshalIndent(manifest{
		Counts: map[string]int{
			"planes": len(signatures), "fnvEntries": len(fnv), "rawByteCases": len(rawCases),
			"foldEngineVersion": foldEngineVersion, "flightModelVersion": flightModelVersion, "fixtureFiles": len(entries),
		},
		Files: entries,
	}, "", "  ")
	if err != nil {
		return err
	}
	m = append(m, '\n')
	if err := writeFixture(root, "MANIFEST.json", m); err != nil {
		return err
	}
	sum := digest(m)
	if err := writeFixture(root, "MANIFEST.sha256", []byte(sum+"  MANIFEST.json\n")); err != nil {
		return err
	}
	fmt.Printf("export-v7: %d files, %d planes, manifest sha256 %s\n", len(entries)+1, len(signatures), sum)
	return nil
}

type signatureRow struct {
	id, programSignature, ghostKey string
}

func signaturesOf(v jsjson.Value) []signatureRow {
	rows := []signatureRow{}
	for _, m := range v.Object {
		if m.Key == "__designSample" {
			continue
		}
		p, ok := m.Value.Get("programSignature")
		if !ok {
			continue
		}
		g, _ := m.Value.Get("ghostKey")
		rows = append(rows, signatureRow{id: m.Key, programSignature: p.String, ghostKey: g.String})
	}
	return rows
}
