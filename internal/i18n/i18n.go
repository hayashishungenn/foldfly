// Package i18n serves the embedded zh/en dictionaries and translation helpers.
package i18n

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"foldfly/data"
)

// Language is the supported UI language code.
type Language string

const (
	ZH Language = "zh"
	EN Language = "en"
)

// Vars supplies placeholder replacements for {name} tokens.
type Vars map[string]string

// Meta is the language-neutral dynamic-text contract emitted by pure logic.
type Meta struct {
	Key         string `json:"key"`
	Vars        Vars   `json:"vars,omitempty"`
	VarsAreKeys bool   `json:"varsAreKeys,omitempty"`
}

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

var dictionaries = map[Language]map[string]string{}

func init() {
	for _, lang := range []Language{ZH, EN} {
		raw, err := data.FS.ReadFile(fmt.Sprintf("i18n/%s.json", lang))
		if err != nil {
			panic(err)
		}
		table := map[string]string{}
		if err := json.Unmarshal(raw, &table); err != nil {
			panic(err)
		}
		dictionaries[lang] = table
	}
}

// Dictionary returns the embedded table for a language.
func Dictionary(lang Language) map[string]string {
	return dictionaries[lang]
}

// Keys returns a sorted key list, for deterministic tests and tooling.
func Keys(lang Language) []string {
	table := Dictionary(lang)
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Translate renders a key with optional placeholders; unknown keys fall back to the key itself.
func Translate(lang Language, key string, vars Vars) string {
	table := Dictionary(lang)
	text, ok := table[key]
	if !ok {
		text = key
	}
	if len(vars) == 0 {
		return text
	}
	return placeholder.ReplaceAllStringFunc(text, func(match string) string {
		name := match[1 : len(match)-1]
		if value, ok := vars[name]; ok {
			return value
		}
		return match
	})
}

// T is the short form used by UI code.
func T(lang Language, key string) string { return Translate(lang, key, nil) }

// TWith translates an optional dynamic key, falling back to the source text.
func TWith(lang Language, key string, fallback string, vars Vars) string {
	if key != "" {
		return Translate(lang, key, vars)
	}
	return Translate(lang, fallback, vars)
}

// TMeta translates dynamic metadata from pure logic.
func TMeta(lang Language, meta *Meta, fallback string) string {
	if meta == nil {
		return Translate(lang, fallback, nil)
	}
	vars := meta.Vars
	if meta.VarsAreKeys && len(vars) > 0 {
		resolved := make(Vars, len(vars))
		for name, value := range vars {
			resolved[name] = Translate(lang, value, nil)
		}
		vars = resolved
	}
	return Translate(lang, meta.Key, vars)
}

// PlaceholdersOf returns the ordered unique {name} tokens in a template.
func PlaceholdersOf(text string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, match := range placeholder.FindAllStringSubmatch(text, -1) {
		if !seen[match[1]] {
			seen[match[1]] = true
			out = append(out, match[1])
		}
	}
	return out
}

// HasCJK reports whether a string contains a CJK ideograph.
func HasCJK(text string) bool {
	for _, r := range text {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

// Validate checks key-set and placeholder parity between zh and en.
func Validate() []string {
	problems := []string{}
	zh, en := Dictionary(ZH), Dictionary(EN)
	for _, key := range Keys(ZH) {
		if _, ok := en[key]; !ok {
			problems = append(problems, "missing en key: "+key)
		}
	}
	for _, key := range Keys(EN) {
		if _, ok := zh[key]; !ok {
			problems = append(problems, "missing zh key: "+key)
		}
	}
	for _, key := range Keys(EN) {
		text := en[key]
		if HasCJK(text) {
			problems = append(problems, "en text contains CJK: "+key)
			continue
		}
		a := strings.Join(PlaceholdersOf(zh[key]), ",")
		b := strings.Join(PlaceholdersOf(text), ",")
		if a != b {
			problems = append(problems, fmt.Sprintf("placeholder mismatch %s: zh=%s en=%s", key, a, b))
		}
	}
	return problems
}
