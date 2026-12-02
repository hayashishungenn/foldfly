package share_test

import (
	"fmt"
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/share"
)

func planeInfo(t *testing.T) game.PlaneMeta {
	t.Helper()
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := cat.Plane("dart")
	if !ok {
		t.Fatal("missing dart")
	}
	return p
}

func TestLegacyFlightHashReadableAndNotRelabelled(t *testing.T) {
	p := planeInfo(t)
	oldJSON := fmt.Sprintf(`{"version":1,"plane":"dart","paper":"a4","gsm":80,"angle":0,"speed":20,"wind":0,"step":%d}`, p.Steps)
	hash := "#flight=" + game.EncodeURIComponent(oldJSON)
	f, info := share.DecodeFlight(hash)
	if f == nil || info.Invalid || !info.Archive.Readable {
		t.Fatalf("old #flight= rejected: %+v %+v", f, info)
	}
	if !info.Archive.Legacy || info.Archive.Comparable {
		t.Fatalf("old link must be archived/incomparable: %+v", info.Archive)
	}
	if f.FoldEngineVersion != nil || f.ModelVersion != nil {
		t.Fatal("decoder must not inject version tags")
	}
	if _, err := share.EncodeFlight(*f); err == nil {
		t.Fatal("encoding an untagged legacy link must refuse to relabel")
	}

	oldF4 := fmt.Sprintf(`{"version":1,"plane":"dart","paper":"a4","gsm":80,"angle":0,"speed":20,"wind":0,"step":%d,"foldSignature":"00000000","foldEngineVersion":4,"modelVersion":5}`, p.Steps)
	f4, i4 := share.DecodeFlight("#flight=" + game.EncodeURIComponent(oldF4))
	if f4 == nil || !i4.Archive.Legacy || i4.Archive.Comparable || *f4.FoldEngineVersion != 4 || *f4.ModelVersion != 5 {
		t.Fatalf("f4/f5 link not preserved: %+v %+v", f4, i4)
	}
	if !hasNotice(i4.Archive.Notices, game.NoticeLegacyShare) {
		t.Fatal("missing legacy fold notice")
	}
}

func TestCurrentFlightHashRecognised(t *testing.T) {
	p := planeInfo(t)
	raw := fmt.Sprintf(`{"version":1,"plane":"dart","paper":"a4","gsm":80,"angle":0,"speed":20,"wind":0,"step":%d,"foldSignature":%q,"foldEngineVersion":6,"modelVersion":7}`,
		p.Steps, p.Signature)
	f, info := share.DecodeFlight("#flight=" + game.EncodeURIComponent(raw))
	if f == nil || info.Archive.Next || info.Archive.Legacy || !info.Archive.Comparable || *f.ModelVersion != 7 {
		t.Fatalf("f6-a7 link not recognised: %+v %+v", f, info)
	}
}

func TestCurrentFlightHashRoundTripAndInvalid(t *testing.T) {
	p := planeInfo(t)
	in := share.SharedFlight{
		Version: 1, Plane: "dart", Paper: "a4", Gsm: 80, Angle: 20, Speed: 15,
		Wind: -1, Step: p.Steps, FoldSignature: p.Signature,
	}
	hash, err := share.EncodeFlight(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "#flight=") {
		t.Fatalf("bad prefix %s", hash)
	}
	out, info := share.DecodeFlight(hash)
	if out == nil || info.Invalid || !info.Archive.Comparable {
		t.Fatalf("round trip failed: %+v %+v", out, info)
	}
	if _, err := share.EncodeFlight(*out); err != nil {
		t.Fatalf("current link must be re-encodable: %v", err)
	}
	bad := fmt.Sprintf(`{"version":1,"plane":"dart","paper":"a4","gsm":80,"angle":0,"speed":99,"wind":0,"step":%d}`, p.Steps)
	if f, info := share.DecodeFlight("#flight=" + game.EncodeURIComponent(bad)); f != nil || info == nil || !info.Invalid {
		t.Fatal("out-of-range link accepted")
	}
}

func TestLegacyAndInvalidDesignHash(t *testing.T) {
	d := share.Design{
		Version: 1, Sheet: "a4", Name: "test",
		Creases: []share.Crease{{A: [2]float64{0.1, 0.2}, B: [2]float64{0.8, 0.9}, Kind: "valley", Layer: "all"}},
	}
	sig, err := share.DesignSignature(d)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := share.EncodeDesign(d)
	if err != nil {
		t.Fatal(err)
	}
	got, info := share.DecodeDesign(hash)
	if got == nil || info.Invalid || !info.Archive.Comparable || got.Signature != sig {
		t.Fatalf("design round trip failed: %+v %+v", got, info)
	}
	// Old links omit the signature; they must remain readable.
	old := d
	old.Signature = ""
	b, _ := game.CanonicalJSON(old)
	legacy, li := share.DecodeDesign("#design=" + game.EncodeURIComponent(string(b)))
	if legacy == nil || !li.Archive.Legacy || li.Archive.Comparable || !hasNotice(li.Archive.Notices, game.NoticeLegacyShare) {
		t.Fatalf("old #design= rejected: %+v %+v", legacy, li)
	}
	// Unknown versions are archived with a notice instead of being discarded.
	future := d
	future.Version = 2
	b, _ = game.CanonicalJSON(future)
	next, ni := share.DecodeDesign("#design=" + game.EncodeURIComponent(string(b)))
	if next == nil || !ni.Archive.Legacy || next.Version != 2 {
		t.Fatalf("future design rejected: %+v %+v", next, ni)
	}
}

func hasNotice(notices []*game.Meta, key string) bool {
	for _, n := range notices {
		if n != nil && n.Key == key {
			return true
		}
	}
	return false
}
