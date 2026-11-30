package ui

import (
	"strings"
	"testing"

	"foldfly/internal/i18n"
)

func TestFlightViewStates(t *testing.T) {
	ready := FlightView(FlightInput{}, i18n.ZH)
	if ready.Throw.Disabled || !ready.Throw.Visible {
		t.Fatalf("ready throw button: %+v", ready.Throw)
	}
	if ready.Results != [3]string{"—", "—", "—"} {
		t.Fatalf("ready results = %v", ready.Results)
	}
	if ready.Inputs.Angle {
		t.Fatal("unlocked angle should be enabled before flight")
	}

	flying := FlightView(FlightInput{HasFlight: true}, i18n.ZH)
	if !flying.Throw.Disabled || !flying.Pause.Visible || flying.Pause.Disabled {
		t.Fatalf("flying buttons: throw=%+v pause=%+v", flying.Throw, flying.Pause)
	}
	if !flying.Inputs.Angle || !flying.Inputs.TrimRight || !flying.AuxDisabled {
		t.Fatal("inputs must be blocked while flying")
	}

	paused := FlightView(FlightInput{HasFlight: true, Paused: true}, i18n.ZH)
	if paused.Pause.Label != "继续飞行" {
		t.Fatalf("paused label = %q", paused.Pause.Label)
	}

	done := FlightView(FlightInput{
		HasFlight: true, Finished: true, Landed: true,
		Distance: 69.14, Duration: 12.25, Height: 8.5,
		ChallengeTarget: 70, ChallengeValue: 69.14, ChallengeUnit: "m",
	}, i18n.ZH)
	if done.Results != [3]string{"69.1", "12.3", "8.5"} {
		t.Fatalf("results = %v", done.Results)
	}
	if !strings.Contains(done.ChallengeResult, "0.9 m") {
		t.Fatalf("challenge result = %q", done.ChallengeResult)
	}
	if !strings.Contains(done.Announcement, "69.1") {
		t.Fatalf("announcement = %q", done.Announcement)
	}

	official := FlightView(FlightInput{Mode: "official", CompetitionRecorded: true, NoteText: "已计分"}, i18n.ZH)
	if official.Throw.Visible {
		t.Fatal("official competition throw button must be hidden after scoring")
	}
}

func TestRenderedTemplatesUseOnlyTokens(t *testing.T) {
	html := RenderFlightView(FlightView(FlightInput{}, i18n.ZH), i18n.ZH) +
		RenderWorkshop(WorkshopInput{PaperName: "A4", GSM: 80, PlaneName: "Dart"}, i18n.EN)
	for _, forbidden := range []string{"#FAF6EE", "#1F3A5F", "rgb(", "Comic Sans", "<script"} {
		if strings.Contains(html, forbidden) {
			t.Errorf("template contains forbidden presentation value %q", forbidden)
		}
	}
}
