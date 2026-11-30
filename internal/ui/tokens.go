package ui

import (
	"fmt"
	"strings"

	"foldfly/internal/theme"
)

// Font families are the two specified in docs/DESIGN.md section 3. No font
// file is loaded or referenced by these constants.
const (
	FontHandFamily = "'LXGW WenKai', 'PingFang SC', 'Noto Sans SC', sans-serif"
	FontMonoFamily = "'IBM Plex Mono', monospace"
)

// HandFont/MonoFont mirror src/ui/theme.ts without emitting bare font names
// anywhere else in the UI or render code.
func HandFont(px int) string { return fmt.Sprintf("%dpx %s", px, FontHandFamily) }
func MonoFont(px int) string { return fmt.Sprintf("%dpx %s", px, FontMonoFamily) }

// ColorTokens returns the ten DESIGN.md color tokens, ordered as in the doc.
func ColorTokens() []string {
	return []string{
		theme.Paper, theme.GridLine, theme.Ink, theme.Pencil, theme.Sky,
		theme.SkyHi, theme.Grass, theme.MarkRed, theme.Gold, theme.PaperBack,
	}
}

// IsAllowedColor reports whether color is one of the ten theme tokens.
// Templates and render commands must not introduce any other color value.
func IsAllowedColor(color string) bool {
	for _, token := range ColorTokens() {
		if color == token {
			return true
		}
	}
	return false
}

// CSSVar converts a DESIGN.md token name (paper, grid-line, mark-red, ...)
// into the CSS custom property used by style.css.
func CSSVar(name string) string {
	if name == "" {
		return ""
	}
	return "var(--" + name + ")"
}

// IsAllowedFont reports whether a CSS font shorthand uses only the two
// specified families and no external font resource.
func IsAllowedFont(css string) bool {
	if css == "" || strings.Contains(strings.ToLower(css), "url(") || strings.Contains(strings.ToLower(css), "@font-face") {
		return false
	}
	lower := strings.ToLower(css)
	if strings.Contains(lower, "wenkai") {
		return strings.Contains(css, FontHandFamily) || strings.Contains(css, "'LXGW WenKai'")
	}
	if strings.Contains(lower, "plex mono") {
		return strings.Contains(css, FontMonoFamily) || strings.Contains(css, "'IBM Plex Mono'")
	}
	return false
}
