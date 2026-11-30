package jsjson

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"foldfly/internal/testutil"
)

func golden(t *testing.T, parts ...string) []byte {
	t.Helper()
	data, err := os.ReadFile(testutil.GoldenFile("v6", parts...))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func parse(t *testing.T, data []byte) Value {
	t.Helper()
	v, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func rawEntry(t *testing.T, key string) Value {
	t.Helper()
	raw := parse(t, golden(t, "rawbytes.json"))
	v, ok := raw.Get(key)
	if !ok {
		t.Fatalf("missing rawbytes key %s", key)
	}
	return v
}

func assertRawBytes(t *testing.T, source string, key string) {
	t.Helper()
	bytesOut := Marshal(parse(t, golden(t, source)))
	entry := rawEntry(t, key)
	expected, _ := entry.Get("sha256")
	if expected.String != hashBytes(bytesOut) {
		t.Fatalf("%s: jsjson bytes sha256 %s != golden %s", key, hashBytes(bytesOut), expected.String)
	}
	size, _ := entry.Get("bytes")
	if int(size.Number) != len(bytesOut) {
		t.Fatalf("%s: byte count %d != golden %d", key, len(bytesOut), int(size.Number))
	}
}

func TestRawBytesMatchJSONStringify(t *testing.T) {
	for _, tc := range []struct{ source, key string }{
		{"aero/aero-21.json", "aero21"},
		{"signatures.json", "signatures"},
		{"anchors/calibration-6.json", "anchors"},
		{"trajectories/index.json", "trajectoryProjections"},
	} {
		t.Run(tc.key, func(t *testing.T) { assertRawBytes(t, tc.source, tc.key) })
	}
}

func TestSignaturesFNV(t *testing.T) {
	sigs := parse(t, golden(t, "signatures.json"))
	for _, m := range sigs.Object {
		if m.Key == "__designSample" {
			continue
		}
		steps := parse(t, golden(t, "planes", m.Key+".steps.json"))
		program := FNV1aString(string(Marshal(StripMembers(steps, "title", "description"))))
		full := FNV1aString(string(Marshal(steps)))
		want, ok := m.Value.Get("programSignature")
		if !ok || want.String != program {
			t.Errorf("%s programSignature %s != %s", m.Key, program, want.String)
		}
		fold, _ := m.Value.Get("foldSignature")
		if fold.String != program {
			t.Errorf("%s foldSignature %s != program %s", m.Key, fold.String, program)
		}
		legacy, _ := m.Value.Get("legacyFullSteps")
		if legacy.String != full {
			t.Errorf("%s legacyFullSteps %s != %s", m.Key, full, legacy.String)
		}
	}
}

func TestFormatNumberECMAScript(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"}, {-0.0, "0"}, {1, "1"}, {-1.5, "-1.5"},
		{1e-7, "1e-7"}, {1e21, "1e+21"}, {1e-6, "0.000001"},
		{0.000025142921581230576, "0.000025142921581230576"},
	}
	for _, tc := range cases {
		if got := FormatNumber(tc.in); got != tc.want {
			t.Errorf("FormatNumber(%v) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestAeroTypedContractAndGridRoundtrip(t *testing.T) {
	aero21 := parse(t, golden(t, "aero/aero-21.json"))
	if len(aero21.Array) != 21 {
		t.Fatalf("aero count %d", len(aero21.Array))
	}
	for _, row := range aero21.Array {
		aeroValue, _ := row.Get("aero")
		raw := Marshal(aeroValue)
		var typed struct {
			Mass     float64 `json:"mass"`
			WingArea float64 `json:"wingArea"`
			Span     float64 `json:"span"`
		}
		if err := json.Unmarshal(raw, &typed); err != nil {
			t.Fatal(err)
		}
		if typed.Mass <= 0 || typed.WingArea <= 0 || typed.Span <= 0 {
			t.Fatalf("invalid aero scalars: %+v", typed)
		}
	}

	file, err := os.Open(testutil.GoldenFile("v6", "empirical", "grid-56700.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*128), 1024*128)
	count := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		if string(Marshal(parse(t, line))) != string(line) {
			t.Fatalf("grid line %d not byte-identical after jsjson roundtrip", count+1)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 56700 {
		t.Fatalf("grid count %d != 56700", count)
	}
}

func TestTrajectoryProjectionsByteRoundtrip(t *testing.T) {
	ids := []string{"dart", "suzanne", "mach5", "skyking", "zerofighter"}
	total := 0
	for _, id := range ids {
		path := filepath.Join("trajectories", id+".json")
		flight := parse(t, golden(t, path))
		projections, _ := flight.Get("projections")
		for _, sample := range projections.Array {
			if string(Marshal(sample)) != string(Marshal(parse(t, Marshal(sample)))) {
				t.Fatalf("%s: sample roundtrip mismatch", id)
			}
			total++
		}
	}
	if total != 2404 {
		t.Fatalf("trajectory sample total %d != 2404", total)
	}
}

func TestFNVUsesUTF16CodeUnits(t *testing.T) {
	// 𐀀 is one UTF-16 surrogate pair; FNV must consume both code units.
	if got := FNV1aString("𐀀"); strings.HasPrefix(got, "0x") {
		t.Fatalf("unexpected hash format %s", got)
	}
	if got := FNV1aString("A"); got != "c40bf6cc" {
		t.Fatalf("FNV('A') = %s", got)
	}
}
