package ui

import (
	"strings"
	"testing"

	"foldfly/internal/i18n"
)

func TestRenderGhostRowAndLocalBest(t *testing.T) {
	payload := `"><script>alert('x')</script>`
	best := GhostSummary{Distance: GhostValue(69.14, true), Duration: GhostValue(27.9, true)}
	row := GhostRow{PlaneID: payload, PlaneName: payload, Best: best}
	html := RenderGhostRow(row, i18n.ZH) + RenderLocalBest(best, i18n.EN)
	if strings.Contains(html, "<script>") || strings.Contains(html, `"" on`) {
		t.Fatalf("ghost markup contains unescaped payload: %s", html)
	}
	if !strings.Contains(html, `data-plane="&quot;&gt;&lt;script&gt;`) {
		t.Fatalf("plane id must be escaped in attribute context: %s", html)
	}
	if !strings.Contains(html, "69.1 m") || !strings.Contains(html, "27.9 s") ||
		!strings.Contains(html, "Distance 69.1 m") || !strings.Contains(html, "Airtime 27.9 s") {
		t.Fatalf("ghost numbers missing: %s", html)
	}
	empty := RenderGhostRow(GhostRow{PlaneID: "dart", PlaneName: "Dart", Best: GhostSummary{
		Distance: GhostValue(0, true), Duration: GhostValue(0, false),
	}}, i18n.ZH)
	if strings.Count(empty, "—") != 2 {
		t.Fatalf("missing records should render two dashes: %s", empty)
	}
	note := RenderGhostNote(payload, i18n.ZH)
	if strings.Contains(note, "<script>") || !strings.Contains(note, "&lt;script&gt;") {
		t.Fatalf("ghost note = %s", note)
	}
}

func TestRenderRecordsWall(t *testing.T) {
	payload := `"><script>alert('x')</script>`
	in := RecordsWallInput{
		Planes: []GhostRow{
			{PlaneID: "suzanne", PlaneName: "Suzanne", Best: GhostSummary{Distance: GhostValue(69.14, true)}},
			{PlaneID: payload, PlaneName: payload, Best: GhostSummary{Duration: GhostValue(27.9, true)}},
		},
		PBs: map[string]CompetitionPB{
			"distance": {Score: 88.31, PlayerName: payload},
			"duration": {Score: 27.9, PlayerName: "Toda"},
		},
		Achievements: []AchievementView{
			{ID: "a", Title: payload, Description: payload, Vars: i18n.Vars{"name": payload}, Unlocked: true},
			{ID: "b", Title: "第二次试飞", Description: "再试一次"},
		},
		CareerDone:  3,
		CareerTotal: 10,
	}
	html := RenderRecordsWall(in, i18n.ZH)
	if strings.Contains(html, "<script>") || strings.Contains(html, `"" on`) {
		t.Fatalf("records wall contains unescaped payload: %s", html)
	}
	for _, want := range []string{
		`<details class="records-wall">`, `<div class="achievement unlocked">`,
		`1/2 成就`, `生涯进度 3/10 关`, `69.1 m`, `27.9 s`, `88.31 m`, `Toda`, `—`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("records wall missing %q: %s", want, html)
		}
	}
	events := []string{"距离赛", "滞空赛", "精准赛"}
	last := -1
	for _, label := range events {
		at := strings.Index(html, label)
		if at <= last {
			t.Fatalf("PB events are not in fixed order (%s at %d, last %d)", label, at, last)
		}
		last = at
	}
	if strings.Contains(html, "88.31 m</td><td class=\"mono\">") == false {
		t.Fatal("player name column missing from PB row")
	}
	en := RenderRecordsWall(RecordsWallInput{}, i18n.EN)
	if !strings.Contains(en, "Records Wall") || !strings.Contains(en, "0/0 achievements") {
		t.Fatalf("EN records wall = %s", en)
	}
}

func TestRenderPlaneDetail(t *testing.T) {
	payload := `"><script>alert('x')</script>`
	in := PlaneDetailInput{
		Steps:          []StepView{{Title: payload}, {Title: "折出中线", TitleKey: "将纸张沿长边对折，压出中线。"}},
		Best:           GhostSummary{Distance: GhostValue(69.14, true), Duration: GhostValue(27.9, true)},
		GradeName:      payload,
		RecommendAngle: 15,
		RecommendSpeed: 8,
		Rows: []WeightResult{
			{PaperName: "A4", GSM: 70, Landed: true, Distance: 42.35, Duration: 12.25},
			{PaperName: "A4", GSM: 80, Failed: true},
			{GSM: 100},
		},
	}
	html := RenderPlaneDetail(in, i18n.ZH)
	if strings.Contains(html, "<script>") || strings.Contains(html, `"" on`) {
		t.Fatalf("plane detail contains unescaped payload: %s", html)
	}
	for _, want := range []string{
		`<ol class="plane-steps">`, `<li>&quot;&gt;&lt;script&gt;`, "A4 · 70g", "42.4 m", "12.3 s",
		"折序无法完成", "未落地", "本机最佳：", "15°/8 m/s",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("plane detail missing %q: %s", want, html)
		}
	}
	en := RenderPlaneDetail(PlaneDetailInput{}, i18n.EN)
	if !strings.Contains(en, "Local best:") || !strings.Contains(en, "Distance —") {
		t.Fatalf("EN plane detail = %s", en)
	}
}
