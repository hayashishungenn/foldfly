// Package strictjson is the shared request-payload contract for the native
// bridges. It rejects ambiguous or malformed JSON instead of silently
// accepting it: the payload must be exactly one JSON object, unknown fields
// fail, null values fail (omit optional fields instead), duplicate object keys
// at any depth fail, and trailing content fails.
package strictjson

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Decode parses raw into target under the strict request contract. Field types
// are checked by encoding/json (numbers must be JSON numbers, not strings);
// missing optional fields keep their Go zero values.
func Decode(raw string, target any) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("空请求")
	}
	if trimmed[0] != '{' {
		return fmt.Errorf("请求必须是 JSON 对象")
	}
	if err := scan(trimmed); err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("JSON 对象后存在尾随内容")
		}
		return fmt.Errorf("尾随内容无效: %w", err)
	}
	return nil
}

// scan walks the token stream once to reject nulls and duplicate object keys
// before the typed decode. json.Decoder.Token validates syntax.
func scan(raw string) error {
	dec := json.NewDecoder(strings.NewReader(raw))
	type frame struct {
		object  bool
		keys    map[string]struct{}
		nextKey bool // next string token is an object key
	}
	stack := []*frame{}
	first := true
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
			case '[':
				stack = append(stack, &frame{object: false})
				top.nextKey = false
			case '}', ']':
				stack = stack[:len(stack)-1]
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
