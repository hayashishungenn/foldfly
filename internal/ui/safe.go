// Package ui contains pure HTML template builders for the Go UI.
// It never touches the DOM, storage or the rendering backend.
package ui

import "strings"

// EscapeHTML mirrors src/ui/safe.ts: it is safe in text and double-quoted
// attribute contexts, escaping & < > " and '.
func EscapeHTML(input string) string {
	return strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		`'`, "&#39;",
	).Replace(input)
}

// EscapeAttr is the attribute-context alias of EscapeHTML.
func EscapeAttr(input string) string { return EscapeHTML(input) }

// Builder is a small deterministic HTML builder: Raw is only for trusted
// template fragments, Text/Attr always escape their input.
type Builder struct{ out strings.Builder }

func (b *Builder) Raw(fragment string) { b.out.WriteString(fragment) }
func (b *Builder) Text(value string)   { b.out.WriteString(EscapeHTML(value)) }
func (b *Builder) Attr(value string)   { b.out.WriteString(EscapeAttr(value)) }
func (b *Builder) String() string      { return b.out.String() }
