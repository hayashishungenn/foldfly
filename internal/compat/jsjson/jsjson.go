// Package jsjson reproduces JSON.stringify byte order and ECMAScript number formatting.
package jsjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Kind identifies a JSON value type.
type Kind uint8

const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

// Member preserves source key order; encoding/json sorts keys and cannot be used here.
type Member struct {
	Key   string
	Value Value
}

// Value is an ordered JSON tree with float64 numbers (matching JS Number).
type Value struct {
	Kind   Kind
	Bool   bool
	Number float64
	String string
	Array  []Value
	Object []Member
}

// Parse decodes JSON without reordering object keys.
func Parse(data []byte) (Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return Value{}, err
	}
	if _, err := dec.Token(); err == nil {
		return Value{}, fmt.Errorf("trailing JSON data")
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return Value{}, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			v := Value{Kind: Object, Object: []Member{}}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return Value{}, err
				}
				key, ok := keyTok.(string)
				if !ok {
					return Value{}, fmt.Errorf("object key is not a string")
				}
				child, err := parseValue(dec)
				if err != nil {
					return Value{}, err
				}
				v.Object = append(v.Object, Member{Key: key, Value: child})
			}
			if _, err := dec.Token(); err != nil {
				return Value{}, err
			}
			return v, nil
		case '[':
			v := Value{Kind: Array, Array: []Value{}}
			for dec.More() {
				child, err := parseValue(dec)
				if err != nil {
					return Value{}, err
				}
				v.Array = append(v.Array, child)
			}
			if _, err := dec.Token(); err != nil {
				return Value{}, err
			}
			return v, nil
		}
	case string:
		return Value{Kind: String, String: t}, nil
	case json.Number:
		f, err := strconv.ParseFloat(string(t), 64)
		if err != nil {
			return Value{}, err
		}
		return Value{Kind: Number, Number: f}, nil
	case bool:
		return Value{Kind: Bool, Bool: t}, nil
	case nil:
		return Value{Kind: Null}, nil
	}
	return Value{}, fmt.Errorf("unexpected token %v", tok)
}

// Get returns the member value and whether it exists.
func (v Value) Get(key string) (Value, bool) {
	for _, m := range v.Object {
		if m.Key == key {
			return m.Value, true
		}
	}
	return Value{}, false
}

// Marshal emits JSON.stringify-compatible bytes.
func Marshal(v Value) []byte {
	var b bytes.Buffer
	writeValue(&b, v)
	return b.Bytes()
}

func writeValue(b *bytes.Buffer, v Value) {
	switch v.Kind {
	case Null:
		b.WriteString("null")
	case Bool:
		if v.Bool {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case Number:
		b.WriteString(FormatNumber(v.Number))
	case String:
		writeString(b, v.String)
	case Array:
		b.WriteByte('[')
		for i, item := range v.Array {
			if i > 0 {
				b.WriteByte(',')
			}
			writeValue(b, item)
		}
		b.WriteByte(']')
	case Object:
		b.WriteByte('{')
		for i, m := range v.Object {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, m.Key)
			b.WriteByte(':')
			writeValue(b, m.Value)
		}
		b.WriteByte('}')
	}
}

func writeString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// FormatNumber implements ECMAScript Number::toString for JSON.stringify.
func FormatNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	if f == 0 {
		return "0" // JSON.stringify(-0) === "0"
	}
	abs := math.Abs(f)
	if abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	parts := strings.SplitN(s, "e", 2)
	exp := parts[1]
	sign := ""
	switch exp[0] {
	case '+':
		sign = "+"
		exp = exp[1:]
	case '-':
		sign = "-"
		exp = exp[1:]
	}
	exp = strings.TrimLeft(exp, "0")
	if exp == "" {
		exp = "0"
	}
	return parts[0] + "e" + sign + exp
}

// FNV1aString hashes UTF-16 code units exactly like share.ts hashProgram.
func FNV1aString(s string) string {
	var h uint32 = 2166136261
	for _, unit := range utf16.Encode([]rune(s)) {
		h ^= uint32(unit)
		h *= 16777619
	}
	return fmt.Sprintf("%08x", h)
}

// StripMembers removes presentation-only members from every object in an array.
func StripMembers(v Value, keys ...string) Value {
	if v.Kind != Array {
		return v
	}
	out := Value{Kind: Array, Array: make([]Value, 0, len(v.Array))}
	for _, item := range v.Array {
		if item.Kind == Object {
			clone := Value{Kind: Object, Object: []Member{}}
			for _, m := range item.Object {
				skip := false
				for _, key := range keys {
					if m.Key == key {
						skip = true
						break
					}
				}
				if !skip {
					clone.Object = append(clone.Object, m)
				}
			}
			out.Array = append(out.Array, clone)
		} else {
			out.Array = append(out.Array, item)
		}
	}
	return out
}
