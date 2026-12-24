// Package strictjson is the shared request-payload contract for the native
// bridges and save files. It rejects ambiguous or malformed JSON instead of
// silently accepting it:
//
//   - the payload must be exactly one JSON object (top-level request)
//   - size and nesting depth are bounded
//   - invalid UTF-8 is rejected
//   - any JSON null token is rejected (optional fields are omitted, never null)
//   - duplicate object keys at any depth are rejected
//   - struct field names are matched against declared JSON tags
//     case-sensitively: "Angle" does not alias "angle", nested structs and
//     objects inside arrays are validated too; map user keys are exempt from
//     field-name matching (their exact duplicate keys are still rejected)
//   - trailing content after the object is rejected
//   - primitive JSON kinds must match the Go field kinds (no number strings,
//     no fractional numbers for integer fields)
package strictjson

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	DefaultMaxBytes = 1 << 20
	DefaultMaxDepth = 32
)

// Decode parses raw into target with the default size/depth limits.
func Decode(raw string, target any) error {
	return DecodeWithLimits(raw, target, DefaultMaxBytes, DefaultMaxDepth)
}

// DecodeWithLimits parses raw into target under explicit size and depth limits.
func DecodeWithLimits(raw string, target any, maxBytes, maxDepth int) error {
	if target == nil {
		return fmt.Errorf("strictjson: nil target")
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if maxDepth <= 0 {
		maxDepth = DefaultMaxDepth
	}
	if len(raw) > maxBytes {
		return fmt.Errorf("请求过大: %d 字节（上限 %d）", len(raw), maxBytes)
	}
	if !utf8.ValidString(raw) {
		return fmt.Errorf("请求不是合法 UTF-8")
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("空请求")
	}
	if trimmed[0] != '{' {
		return fmt.Errorf("请求必须是 JSON 对象")
	}
	if err := scanTokens(trimmed, maxDepth); err != nil {
		return err
	}
	// Parse a generic tree with json.Number to validate the schema precisely.
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return err
	}
	// Token scan guarantees a single root object and no trailing tokens.
	if err := validateValue(reflect.TypeOf(target), tree, ""); err != nil {
		return err
	}
	// Final typed decode (defense in depth: DisallowUnknownFields + trailing check).
	td := json.NewDecoder(strings.NewReader(trimmed))
	td.DisallowUnknownFields()
	if err := td.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := td.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("JSON 对象后存在尾随内容")
		}
		return fmt.Errorf("尾随内容无效: %w", err)
	}
	return nil
}

// scanTokens walks the token stream once to reject nulls, duplicate exact keys,
// excessive nesting depth and trailing content before any typed decoding.
func scanTokens(raw string, maxDepth int) error {
	dec := json.NewDecoder(strings.NewReader(raw))
	type frame struct {
		object  bool
		keys    map[string]struct{}
		nextKey bool
	}
	stack := []*frame{}
	first := true
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if first {
			first = false
			if d, ok := tok.(json.Delim); !ok || d != '{' {
				return fmt.Errorf("请求必须是 JSON 对象")
			}
			stack = append(stack, &frame{object: true, keys: map[string]struct{}{}, nextKey: true})
			depth = 1
			if depth > maxDepth {
				return fmt.Errorf("JSON 嵌套过深（上限 %d 层）", maxDepth)
			}
			continue
		}
		if tok == nil {
			return fmt.Errorf("不允许 null 值（可选字段请省略）")
		}
		if len(stack) == 0 {
			return fmt.Errorf("JSON 对象后存在尾随内容")
		}
		top := stack[len(stack)-1]
		switch v := tok.(type) {
		case json.Delim:
			switch v {
			case '{':
				stack = append(stack, &frame{object: true, keys: map[string]struct{}{}, nextKey: true})
				depth++
				if depth > maxDepth {
					return fmt.Errorf("JSON 嵌套过深（上限 %d 层）", maxDepth)
				}
			case '[':
				stack = append(stack, &frame{object: false})
				top.nextKey = false
				depth++
				if depth > maxDepth {
					return fmt.Errorf("JSON 嵌套过深（上限 %d 层）", maxDepth)
				}
			case '}', ']':
				stack = stack[:len(stack)-1]
				depth--
				if len(stack) > 0 && stack[len(stack)-1].object {
					stack[len(stack)-1].nextKey = true
				}
			default:
				return fmt.Errorf("意外的 JSON 分隔符 %q", v)
			}
		case string:
			if top.object && top.nextKey {
				if _, dup := top.keys[v]; dup {
					return fmt.Errorf("重复的字段名 %q", v)
				}
				top.keys[v] = struct{}{}
				top.nextKey = false
			} else if top.object {
				top.nextKey = true
			}
		default:
			if top.object {
				top.nextKey = true
			}
		}
	}
	if len(stack) != 0 {
		return fmt.Errorf("JSON 不完整")
	}
	return nil
}

var (
	jsonUnmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	rawMessageType      = reflect.TypeOf(json.RawMessage{})
)

// validateValue checks one decoded JSON value against a Go type. It enforces
// exact JSON-tag names for structs (rejecting case-insensitive aliases),
// recurses into nested structs, maps and arrays, and checks primitive kinds.
func validateValue(t reflect.Type, v any, path string) error {
	where := func() string {
		if path == "" {
			return "请求"
		}
		return "字段 " + path
	}
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t == rawMessageType {
		return nil
	}
	if t.Implements(jsonUnmarshalerType) || reflect.PtrTo(t).Implements(jsonUnmarshalerType) {
		return nil
	}
	switch t.Kind() {
	case reflect.Interface:
		return nil
	case reflect.Struct:
		obj, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s 必须是 JSON 对象", where())
		}
		fields := structFields(t)
		for key, val := range obj {
			ft, ok := fields.tags[key]
			if !ok {
				// Case-insensitive alias of a declared tag? Reject explicitly.
				for tag := range fields.tags {
					if strings.EqualFold(key, tag) {
						return fmt.Errorf("%s 字段名大小写不匹配: %q（应为 %q）", where(), key, tag)
					}
				}
				return fmt.Errorf("%s 含未知字段 %q", where(), key)
			}
			child := key
			if path != "" {
				child = path + "." + key
			}
			if err := validateValue(ft, val, child); err != nil {
				return err
			}
		}
		return nil
	case reflect.Map:
		obj, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s 必须是 JSON 对象", where())
		}
		if t.Key().Kind() != reflect.String {
			return nil // unsupported map key kinds are left to encoding/json
		}
		for key, val := range obj {
			// Map keys are user data (adjustment keys, storage keys): case
			// variants are legitimate and never treated as field aliases.
			child := fmt.Sprintf("%s[%q]", path, key)
			if path == "" {
				child = fmt.Sprintf("[%q]", key)
			}
			if err := validateValue(t.Elem(), val, child); err != nil {
				return err
			}
		}
		return nil
	case reflect.Slice, reflect.Array:
		arr, ok := v.([]any)
		if !ok {
			return fmt.Errorf("%s 必须是 JSON 数组", where())
		}
		for i, item := range arr {
			child := fmt.Sprintf("%s[%d]", path, i)
			if path == "" {
				child = fmt.Sprintf("[%d]", i)
			}
			if err := validateValue(t.Elem(), item, child); err != nil {
				return err
			}
		}
		return nil
	case reflect.String:
		if _, ok := v.(string); !ok {
			return fmt.Errorf("%s 必须是字符串", where())
		}
		return nil
	case reflect.Bool:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%s 必须是布尔值", where())
		}
		return nil
	case reflect.Float32, reflect.Float64:
		num, ok := v.(json.Number)
		if !ok {
			return fmt.Errorf("%s 必须是 JSON 数字", where())
		}
		f, err := strconv.ParseFloat(num.String(), 64)
		if err != nil || f != f || f > 1.7976931348623157e308 || f < -1.7976931348623157e308 {
			return fmt.Errorf("%s 数字无效或溢出: %s", where(), num.String())
		}
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		num, ok := v.(json.Number)
		if !ok {
			return fmt.Errorf("%s 必须是整数", where())
		}
		if _, err := strconv.ParseInt(num.String(), 10, t.Bits()); err != nil {
			return fmt.Errorf("%s 必须是范围内的整数: %s", where(), num.String())
		}
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		num, ok := v.(json.Number)
		if !ok {
			return fmt.Errorf("%s 必须是非负整数", where())
		}
		if _, err := strconv.ParseUint(num.String(), 10, t.Bits()); err != nil {
			return fmt.Errorf("%s 必须是非负范围内的整数: %s", where(), num.String())
		}
		return nil
	default:
		return nil
	}
}

type fieldTable struct {
	tags map[string]reflect.Type
}

func structFields(t reflect.Type) fieldTable {
	ft := fieldTable{tags: map[string]reflect.Type{}}
	collectFields(t, ft.tags)
	return ft
}

func collectFields(t reflect.Type, out map[string]reflect.Type) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" && !f.Anonymous {
			continue // unexported
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if f.Anonymous && name == "" {
			base := f.Type
			for base.Kind() == reflect.Ptr {
				base = base.Elem()
			}
			if base.Kind() == reflect.Struct {
				collectFields(base, out)
				continue
			}
		}
		if name == "" {
			name = f.Name
		}
		if _, exists := out[name]; !exists {
			out[name] = f.Type
		}
	}
}
