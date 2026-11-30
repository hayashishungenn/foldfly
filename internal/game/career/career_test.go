package career_test

import (
	"fmt"
	"strings"
	"testing"

	"foldfly/internal/game"
	"foldfly/internal/game/career"
	"foldfly/internal/game/challenge"
	"foldfly/internal/game/competition"
	"foldfly/internal/i18n"
)

func TestTenLevelsReachabilityStructure(t *testing.T) {
	if len(career.CareerChallenges) != 10 {
		t.Fatalf("challenge count %d", len(career.CareerChallenges))
	}
	ids, seeds := map[string]bool{}, map[uint32]bool{}
	cat, err := game.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range career.CareerChallenges {
		if ids[c.ID] || seeds[c.Seed] {
			t.Fatalf("duplicate id or seed: %+v", c)
		}
		ids[c.ID], seeds[c.Seed] = true, true
		if _, ok := cat.Plane(c.Plane); !ok || !game.ValidPaper(c.Paper) || !game.ValidGSM(float64(c.Gsm)) {
			t.Fatalf("invalid fixed config: %+v", c)
		}
		if c.Grade != nil && !game.ValidGrade(*c.Grade) || !game.Finite(c.Target) || c.Target <= 0 {
			t.Fatalf("invalid target or grade: %+v", c)
		}
		if c.Event == competition.EventAccuracy && (c.TargetLine == nil || *c.TargetLine <= 0) {
			t.Fatalf("accuracy level without target line: %s", c.ID)
		}
		if c.Milestone != nil {
			if _, ok := challenge.WorldRecords[*c.Milestone]; !ok {
				t.Fatalf("unknown milestone: %s", c.ID)
			}
		}
		meta := career.GoalMeta(c)
		if meta == nil || i18n.T(i18n.EN, meta.Key) == "" {
			t.Fatalf("goal meta not translatable: %+v", meta)
		}
		for name, value := range meta.Vars {
			if value == "" {
				t.Fatalf("empty goal var %s in %s", name, c.ID)
			}
		}
	}
	state := career.CreateState()
	if !career.IsUnlocked(state, career.CareerChallenges[0].ID) || career.IsUnlocked(state, career.CareerChallenges[1].ID) {
		t.Fatal("initial unlock chain wrong")
	}
	first := career.CareerChallenges[0]
	if !career.IsMet(first, true, first.Target) || career.IsMet(first, false, first.Target+1) {
		t.Fatal("distance threshold wrong")
	}
	updated, changed := career.Complete(state, first, first.Target+2, "2026-01-01T00:00:00Z")
	if !changed || !career.IsUnlocked(updated, career.CareerChallenges[1].ID) {
		t.Fatal("completion did not unlock next level")
	}
	if _, again := career.Complete(updated, first, first.Target, "2026-01-02T00:00:00Z"); again {
		t.Fatal("worse score must not overwrite PB")
	}
	acc := career.CareerChallenges[4]
	if !career.IsMet(acc, true, acc.Target-0.5) || career.IsMet(acc, true, acc.Target+0.5) {
		t.Fatal("accuracy threshold must be upper bound")
	}
	done, total := career.Progress(updated)
	if done != 1 || total != 10 {
		t.Fatalf("progress %d/%d", done, total)
	}
}

func TestLegacyCareerSaveReadableWithoutResetOfSource(t *testing.T) {
	raw := `{"version":2,"completed":{"dart-basics":{"score":12,"finishedAt":"2025-01-01T00:00:00Z"}}}`
	state, info := career.Decode(raw)
	if state == nil || !info.Archive.Readable || info.Archive.Comparable || !info.NeedsReset || state.Version != 2 {
		t.Fatalf("legacy career rejected or relabelled: %+v %+v", state, info)
	}
	if state.Completed["dart-basics"].Score != 12 {
		t.Fatal("legacy progress lost")
	}
	b, err := career.Encode(*state)
	if err != nil || !strings.Contains(string(b), `"version":2`) {
		t.Fatalf("encoding must keep original version: %s %v", b, err)
	}
}

func TestGoalMetaMilestoneSeparateFromTarget(t *testing.T) {
	c, ok := career.ByID("suzanne-glide")
	if !ok || c.Milestone == nil {
		t.Fatal("missing level")
	}
	meta := career.GoalMeta(c)
	if meta.Vars["target"] != "55" || meta.Vars["milestone"] != fmt.Sprintf("%g", 69.14) {
		t.Fatalf("goal vars wrong: %+v", meta.Vars)
	}
}
