package strictjson

import (
	"encoding/json"
	"strings"
	"testing"
)

type trimIn struct {
	DihedralLeft float64 `json:"dihedralLeft"`
	Winglet      float64 `json:"winglet"`
}

type pointIn struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type sampleReq struct {
	PlaneID   string             `json:"planeId"`
	Angle     float64            `json:"angle"`
	Count     int                `json:"count"`
	Step      *int               `json:"step,omitempty"`
	Trim      *trimIn            `json:"trim,omitempty"`
	Points    []pointIn          `json:"points,omitempty"`
	Labels    []string           `json:"labels,omitempty"`
	Adjust    map[string]trimIn  `json:"adjust,omitempty"`
	Meta      map[string]string  `json:"meta,omitempty"`
	Raw       json.RawMessage    `json:"raw,omitempty"`
	Nested    [][]pointIn        `json:"nested,omitempty"`
	Enabled   bool               `json:"enabled,omitempty"`
	ExtraTags map[string]float64 `json:"extraTags,omitempty"`
}

func TestStrictJSONValidRequests(t *testing.T) {
	good := []string{
		`{}`,
		`{"planeId":"dart","angle":20,"count":3,"step":2,"trim":{"dihedralLeft":10,"winglet":0}}`,
		`{"planeId":"dart","angle":-0.5,"count":0,"trim":null}`,
		`{"planeId":"dart","points":[{"x":1,"y":2},{"x":3,"y":4}],"labels":["a","b"],"enabled":true}`,
		`{"adjust":{"2:0":{"dihedralLeft":1},"A":{"winglet":2},"a":{"winglet":3}},"meta":{"Key":"v","key":"w"}}`,
		`{"nested":[[{"x":1,"y":2}],[{"x":3,"y":4}]]}`,
		`{"raw":{"anything":[1,2,3]},"extraTags":{"a":1,"A":2}}`,
		`  { "planeId" : "dart" }  `,
	}
	for _, raw := range good {
		if strings.Contains(raw, `"trim":null`) {
			// null is never legal; handled in negative tests below.
			continue
		}
		var req sampleReq
		if err := Decode(raw, &req); err != nil {
			t.Errorf("valid request rejected: %s: %v", raw, err)
		}
	}
	var req sampleReq
	if err := Decode(`{"planeId":"dart","angle":20,"count":3,"trim":{"dihedralLeft":10},"points":[{"x":1,"y":2}],"adjust":{"2:0":{"winglet":1}},"meta":{"K":"v"}}`, &req); err != nil {
		t.Fatalf("full valid request rejected: %v", err)
	}
	if req.PlaneID != "dart" || req.Angle != 20 || req.Count != 3 || req.Trim == nil || req.Trim.DihedralLeft != 10 ||
		len(req.Points) != 1 || req.Adjust["2:0"].Winglet != 1 || req.Meta["K"] != "v" {
		t.Fatalf("decoded values wrong: %+v", req)
	}
	// Map user keys differing only in case must NOT be treated as aliases.
	var m sampleReq
	if err := Decode(`{"meta":{"Key":"1","key":"2"},"adjust":{"A":{"winglet":1},"a":{"winglet":2}}}`, &m); err != nil {
		t.Fatalf("map case keys rejected: %v", err)
	}
	if m.Meta["Key"] != "1" || m.Meta["key"] != "2" || m.Adjust["A"].Winglet != 1 || m.Adjust["a"].Winglet != 2 {
		t.Fatalf("map case keys lost: %+v", m)
	}
}

func TestStrictJSONRejectsAliasesUnknownNullDuplicateTrailing(t *testing.T) {
	bad := []struct{ raw, why string }{
		// case-insensitive aliases at every level
		{`{"PlaneID":"dart"}`, "top alias PlaneID"},
		{`{"ANGLE":20}`, "top alias ANGLE"},
		{`{"planeId":"dart","Angle":20}`, "alias alongside canonical"},
		{`{"angle":20,"Angle":30}`, "alias duplicate"},
		{`{"planeId":"dart","trim":{"DihedralLeft":1}}`, "nested alias"},
		{`{"planeId":"dart","trim":{"dihedralLeft":1,"DihedralLeft":2}}`, "nested alias duplicate"},
		{`{"points":[{"X":1,"y":2}]}`, "object in array alias"},
		{`{"points":[{"x":1,"y":2},{"Y":3}]}`, "second object in array alias"},
		{`{"nested":[[{"x":1,"Y":2}]]}`, "deep nested array alias"},
		// unknown fields
		{`{"planeId":"dart","bogus":1}`, "unknown top"},
		{`{"trim":{"bogus":1}}`, "unknown nested"},
		{`{"points":[{"x":1,"bogus":2}]}`, "unknown array object"},
		// null everywhere
		{`{"planeId":null}`, "null string"},
		{`{"angle":null}`, "null number"},
		{`{"trim":null}`, "null struct"},
		{`{"points":null}`, "null slice"},
		{`{"points":[null]}`, "null in array"},
		{`{"meta":{"k":null}}`, "null in map"},
		{`{"raw":null}`, "null raw"},
		// duplicate exact keys at any depth
		{`{"planeId":"dart","planeId":"suzanne"}`, "duplicate top"},
		{`{"trim":{"winglet":1,"winglet":2}}`, "duplicate nested"},
		{`{"points":[{"x":1,"x":2}]}`, "duplicate in array object"},
		{`{"meta":{"k":"1","k":"2"}}`, "duplicate map key"},
		// trailing / root shape
		{`{"planeId":"dart"} trailing`, "trailing text"},
		{`{"planeId":"dart"}{"planeId":"x"}`, "second object"},
		{`{"planeId":"dart"} {}`, "trailing object"},
		{`[]`, "array root"},
		{`null`, "null root"},
		{`"x"`, "string root"},
		{``, "empty"},
		{`   `, "blank"},
		// type mismatches
		{`{"angle":"20"}`, "number as string"},
		{`{"count":2.5}`, "fraction for int"},
		{`{"count":1e3}`, "exponent for int"},
		{`{"count":"2"}`, "int as string"},
		{`{"enabled":"true"}`, "bool as string"},
		{`{"planeId":123}`, "string as number"},
		{`{"points":{"x":1}}`, "object for array"},
		{`{"planeId":"dart",}`, "trailing comma"},
	}
	for _, c := range bad {
		var req sampleReq
		if err := Decode(c.raw, &req); err == nil {
			t.Errorf("accepted %s: %s", c.why, c.raw)
		}
	}
	// Error for a case alias should say so clearly.
	var req sampleReq
	err := Decode(`{"Angle":20}`, &req)
	if err == nil || !strings.Contains(err.Error(), "大小写") {
		t.Fatalf("alias error not explicit: %v", err)
	}
}

func TestStrictJSONLimitsAndUTF8(t *testing.T) {
	// Size limit.
	var req sampleReq
	big := `{"planeId":"` + strings.Repeat("a", 2048) + `"}`
	if err := DecodeWithLimits(big, &req, 512, 32); err == nil || !strings.Contains(err.Error(), "过大") {
		t.Fatalf("size limit not enforced: %v", err)
	}
	if err := DecodeWithLimits(big, &req, 4096, 32); err != nil {
		t.Fatalf("under size limit rejected: %v", err)
	}
	// Depth limit.
	deep := strings.Repeat(`{"nested":[`, 20) + `{}` + strings.Repeat(`]}`, 20)
	if err := DecodeWithLimits(deep, &req, DefaultMaxBytes, 16); err == nil || !strings.Contains(err.Error(), "过深") {
		t.Fatalf("depth limit not enforced: %v", err)
	}
	// Default depth 32: 40 nested arrays inside raw should be rejected too.
	tooDeep := `{"raw":` + strings.Repeat(`[`, 40) + strings.Repeat(`]`, 40) + `}`
	if err := Decode(tooDeep, &req); err == nil || !strings.Contains(err.Error(), "过深") {
		t.Fatalf("default depth not enforced: %v", err)
	}
	// Invalid UTF-8 bytes in a string.
	badUTF8 := string([]byte{'"', 0xff, 0xfe, '"'})
	raw := `{"planeId":` + badUTF8 + `}`
	if err := Decode(raw, &req); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("invalid UTF-8 not rejected: %v", err)
	}
	// Escaped control character / bad escape rejected by decoder.
	if err := Decode(`{"planeId":"\x"}`, &req); err == nil {
		t.Fatal("bad escape accepted")
	}
	// Deeply nested legal struct within limits still works.
	var inner sampleReq
	if err := Decode(`{"raw":[1,[2,[3,[4]]]]}`, &inner); err != nil {
		t.Fatalf("valid nesting rejected: %v", err)
	}
}
