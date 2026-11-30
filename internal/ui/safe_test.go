package ui

import (
	"math"
	"strings"
	"testing"
)

func TestEscapeHTMLMatchesSafeTS(t *testing.T) {
	in := `a&b<c>d"e'f`
	want := `a&amp;b&lt;c&gt;d&quot;e&#39;f`
	if got := EscapeHTML(in); got != want {
		t.Fatalf("EscapeHTML = %q, want %q", got, want)
	}
	if got := EscapeAttr(`" onfocus="alert(1)`); got != "&quot; onfocus=&quot;alert(1)" {
		t.Fatalf("attribute escape = %q", got)
	}
}

func TestBuilderSeparatesRawAndEscaped(t *testing.T) {
	var b Builder
	b.Raw(`<p title="`)
	b.Attr(`x"y`)
	b.Raw(`">`)
	b.Text(`<b>&`)
	b.Raw(`</p>`)
	want := `<p title="x&quot;y">&lt;b&gt;&amp;</p>`
	if got := b.String(); got != want {
		t.Fatalf("builder = %q, want %q", got, want)
	}
}

func TestFormatSigned(t *testing.T) {
	cases := map[float64]string{0: "+0.0", 1.25: "+1.3", -2.5: "-2.5"}
	for in, want := range cases {
		if got := FormatSigned(in, 1); got != want {
			t.Errorf("FormatSigned(%v) = %q, want %q", in, got, want)
		}
	}
	if got := FormatSigned(math.Inf(1), 1); got != "+0.0" {
		t.Fatalf("non-finite input = %q", got)
	}
}

func TestTemplatesEscapeUserText(t *testing.T) {
	payload := `"><script>alert('x')</script>`
	view := FlightView(FlightInput{HasFlight: true, StatusDetail: payload}, "zh")
	html := RenderFlightView(view, "zh")
	if strings.Contains(html, "<script>") || strings.Contains(html, `"" on`) {
		t.Fatalf("unescaped payload in flight view: %s", html)
	}
	if !strings.Contains(html, "&lt;script&gt;") || !strings.Contains(html, "&#39;x&#39;") {
		t.Fatalf("escaped payload missing: %s", html)
	}

	workshop := RenderWorkshop(WorkshopInput{
		PlaneName:  payload,
		PaperName:  "A4",
		Dimensions: "210 × 297 mm",
		Draft:      &DraftInfo{PlaneName: payload, Step: 2, Total: 8},
		Planes:     []Option{{ID: payload, Label: payload}},
	}, "zh")
	if strings.Contains(workshop, "<script>") {
		t.Fatalf("unescaped payload in workshop: %s", workshop)
	}
	if !strings.Contains(workshop, "&quot;&gt;&lt;script&gt;") {
		t.Fatalf("attribute-context escaping missing: %s", workshop)
	}
}
