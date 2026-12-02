package i18n

import "testing"

func TestDictionaryParity(t *testing.T) {
	if got := len(Keys(ZH)); got != 778 {
		t.Fatalf("zh key count %d", got)
	}
	if got := len(Keys(EN)); got != 778 {
		t.Fatalf("en key count %d", got)
	}
	if problems := Validate(); len(problems) > 0 {
		t.Fatalf("i18n parity problems: %v", problems[:min(len(problems), 8)])
	}
}

func TestTranslateFallbackAndPlaceholders(t *testing.T) {
	if got := Translate(EN, "不存在的键", nil); got != "不存在的键" {
		t.Fatalf("fallback = %q", got)
	}
	const key = "（占 {share}%）"
	if got := Translate(EN, key, Vars{"share": "42"}); got != "(42% of total distance)" {
		t.Fatalf("placeholder rendering = %q", got)
	}
	if got := Translate(ZH, key, Vars{}); got != key {
		t.Fatalf("missing placeholder preserved: %q", got)
	}
}

func TestTMetaAndTWith(t *testing.T) {
	fallback := "（占 {share}%）"
	if got := TMeta(EN, &Meta{Key: fallback, Vars: Vars{"share": "7"}}, fallback); got != "(7% of total distance)" {
		t.Fatalf("TMeta = %q", got)
	}
	if got := TWith(EN, "", fallback, Vars{"share": "8"}); got != "(8% of total distance)" {
		t.Fatalf("TWith = %q", got)
	}
}

func TestPlaceholdersOf(t *testing.T) {
	got := PlaceholdersOf("{a} {b} {a}")
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("placeholders %v", got)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
