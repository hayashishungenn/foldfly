package ghost_test

import (
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/ghost"
)

func settledFlight(distance, duration float64) game.Flight {
	return game.Flight{
		Distance: distance, Duration: duration, Height: 3, Landed: true,
		Samples: []game.Sample{
			{T: 0, X: 0, Y: 0, Pitch: 0},
			{T: duration / 2, X: distance / 2, Y: 3, Pitch: 0.1},
			{T: duration, X: distance, Y: 0, Pitch: -0.1},
		},
	}
}

func TestGhostKeysLegacyCurrentAndNext(t *testing.T) {
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("mach5")
	cases := []struct {
		key   string
		class game.TagClass
	}{
		{ghost.CurrentKey("mach5", ghost.ModeDistance, p.Signature), game.TagCurrent},
		{ghost.NextKey("mach5", ghost.ModeDuration, p.Signature), game.TagCurrent},
		{"foldfly-ghost-v4-mach5-distance-" + p.Signature + "-f5-a6", game.TagLegacy},
		{"foldfly-ghost-v4-mach5-distance-" + p.Signature + "-f4-a5", game.TagLegacy},
		{"foldfly-ghost-v4-mach5-duration-" + p.Signature, game.TagLegacy},
	}
	for _, tc := range cases {
		info, ok := ghost.ParseKey(tc.key)
		if !ok || info.Class != tc.class || !info.Readable || info.Key != tc.key {
			t.Fatalf("parse %s failed: %+v %v", tc.key, info, ok)
		}
		if !info.Verify(cat) {
			t.Fatalf("catalog verify failed for %s", tc.key)
		}
		if tc.class == game.TagCurrent && !info.Tags.Comparable() {
			t.Fatal("current key must be comparable")
		}
		if tc.class != game.TagCurrent && info.Tags.Comparable() {
			t.Fatal("archived key must not be comparable")
		}
	}
	if !strings.HasSuffix(ghost.NextKey("mach5", ghost.ModeDistance, p.Signature), "-f6-a7") {
		t.Fatal("new suffix missing")
	}
}

func TestGhostLookupKeepsOriginalKey(t *testing.T) {
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := cat.Plane("dart")
	// An old-generation key stays readable under its own key; lookup never
	// re-labels it to the current key.
	old := ghost.GhostStorageKey("dart", ghost.ModeDistance, p.Signature, game.VersionTags{FoldEngine: 5, FlightModel: 6})
	store := map[string]string{
		old: ghost.EncodeGhost(ghost.ModeDistance, settledFlight(12, 5)),
	}
	key, raw, info, found := ghost.Lookup(func(k string) string { return store[k] }, "dart", ghost.ModeDistance, p.Signature)
	if !found || key != old || raw == "" || info.Class != game.TagLegacy {
		t.Fatalf("lookup failed: %q %+v %v", key, info, found)
	}
	if key == ghost.CurrentKey("dart", ghost.ModeDistance, p.Signature) {
		t.Fatal("archived key was relabelled to current")
	}
}

func TestGhostDecodeAndBest(t *testing.T) {
	f := settledFlight(21.5, 6)
	serialized := ghost.EncodeGhost(ghost.ModeDistance, f)
	got, info := ghost.DecodeGhost(serialized, ghost.ModeDistance)
	if got == nil || info.Reason != nil || got.Distance != 21.5 {
		t.Fatalf("decode failed: %+v %+v", got, info)
	}
	cur := ghost.BestFlight(ghost.ModeDistance, nil, got)
	if best := ghost.BestFlight(ghost.ModeDistance, cur, &game.Flight{Distance: 99, Landed: false}); best != cur {
		t.Fatal("non-landed candidate must not replace PB")
	}
	better := settledFlight(30, 9)
	if best := ghost.BestFlight(ghost.ModeDistance, cur, &better); best != &better {
		t.Fatal("better landed flight must replace PB")
	}
	if _, bad := ghost.DecodeGhost(serialized, ghost.ModeDuration); bad == nil {
		t.Fatal("mode mismatch accepted")
	}
}
