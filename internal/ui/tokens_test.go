package ui

import (
	"strings"
	"testing"

	"foldfly/internal/theme"
)

func TestColorTokenWhitelist(t *testing.T) {
	tokens := ColorTokens()
	want := []string{
		theme.Paper, theme.GridLine, theme.Ink, theme.Pencil, theme.Sky,
		theme.SkyHi, theme.Grass, theme.MarkRed, theme.Gold, theme.PaperBack,
	}
	if len(tokens) != 10 || len(want) != 10 {
		t.Fatalf("expected 10 tokens, got %d", len(tokens))
	}
	for i := range want {
		if tokens[i] != want[i] {
			t.Errorf("token %d = %q, want %q", i, tokens[i], want[i])
		}
		if !IsAllowedColor(want[i]) {
			t.Errorf("token %q rejected by whitelist", want[i])
		}
	}
	for _, forbidden := range []string{"#000000", "white", "rgb(31,58,95)", "rgba(31,58,95,.5)", ""} {
		if IsAllowedColor(forbidden) {
			t.Errorf("forbidden color %q accepted", forbidden)
		}
	}
}

func TestDesignFontsOnly(t *testing.T) {
	hand, mono := HandFont(13), MonoFont(12)
	for _, css := range []string{hand, mono} {
		if !IsAllowedFont(css) {
			t.Errorf("design font rejected: %q", css)
		}
	}
	for _, bad := range []string{
		"12px Comic Sans MS",
		"12px 'LXGW WenKai', url(evil.woff2)",
		"@font-face { font-family: x }",
	} {
		if IsAllowedFont(bad) {
			t.Errorf("unapproved font accepted: %q", bad)
		}
	}
	if !strings.Contains(hand, "LXGW WenKai") || !strings.Contains(mono, "IBM Plex Mono") {
		t.Fatalf("wrong font families: %q / %q", hand, mono)
	}
}

func TestCSSVar(t *testing.T) {
	if got := CSSVar("mark-red"); got != "var(--mark-red)" {
		t.Fatalf("CSSVar = %q", got)
	}
	if got := CSSVar(""); got != "" {
		t.Fatalf("empty CSSVar = %q", got)
	}
}
