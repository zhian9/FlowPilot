// Package template implements the restricted {{ path }} template language
// (docs/workflow-engine.md section 6.1). It is pure logic with no IO.
package template

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Segment is one step of a reference path: either .Key or [Index].
type Segment struct {
	Key     string
	Index   int
	IsIndex bool
}

// Reference is one parsed {{ root.path[index] }} expression.
type Reference struct {
	Root     string
	Segments []Segment
	// Expr is the trimmed path text between the braces (for messages).
	Expr string
	// Offset is the byte offset of "{{" in the template string.
	Offset int
}

// Path returns the dotted/bracketed path string, e.g. "start.q.items[0]".
func (r Reference) Path() string {
	var b strings.Builder
	b.WriteString(r.Root)
	for _, seg := range r.Segments {
		if seg.IsIndex {
			fmt.Fprintf(&b, "[%d]", seg.Index)
		} else {
			b.WriteByte('.')
			b.WriteString(seg.Key)
		}
	}
	return b.String()
}

// Part is either a literal string or a reference.
type Part struct {
	Literal string
	Ref     *Reference
}

// Template is a parsed template string.
type Template struct {
	Raw   string
	Parts []Part
	// SingleRef is true when the whole template is exactly one reference
	// (optionally surrounded by whitespace); Eval then preserves the raw type.
	SingleRef bool
}

// SyntaxError reports a TEMPLATE_SYNTAX problem.
type SyntaxError struct {
	Offset  int
	Message string
}

// Error implements the error interface.
func (e *SyntaxError) Error() string {
	return fmt.Sprintf("template syntax error at offset %d: %s", e.Offset, e.Message)
}

// ResolveError reports a TEMPLATE_RESOLVE_ERROR problem.
type ResolveError struct {
	Template string
	Path     string
	Reason   string
}

// Error implements the error interface.
func (e *ResolveError) Error() string {
	return fmt.Sprintf("template %q: failed to resolve path %q: %s", e.Template, e.Path, e.Reason)
}

// Parse parses s. Any "{{" that does not start a valid {{ path }} expression
// is a syntax error; literal "{{" escaping is not supported.
func Parse(s string) (*Template, error) {
	t := &Template{Raw: s}
	refCount := 0
	onlyWhitespaceLiterals := true

	i := 0
	for i < len(s) {
		idx := strings.Index(s[i:], "{{")
		if idx < 0 {
			if i < len(s) {
				literal := s[i:]
				t.Parts = append(t.Parts, Part{Literal: literal})
				if strings.TrimSpace(literal) != "" {
					onlyWhitespaceLiterals = false
				}
			}
			break
		}
		start := i + idx
		if start > i {
			literal := s[i:start]
			t.Parts = append(t.Parts, Part{Literal: literal})
			if strings.TrimSpace(literal) != "" {
				onlyWhitespaceLiterals = false
			}
		}
		endRel := strings.Index(s[start+2:], "}}")
		if endRel < 0 {
			return nil, &SyntaxError{Offset: start, Message: "未闭合的 {{"}
		}
		end := start + 2 + endRel
		inner := s[start+2 : end]
		ref, err := parseReference(inner, start)
		if err != nil {
			return nil, err
		}
		t.Parts = append(t.Parts, Part{Ref: ref})
		refCount++
		i = end + 2
	}

	t.SingleRef = refCount == 1 && onlyWhitespaceLiterals
	return t, nil
}

func parseReference(inner string, offset int) (*Reference, error) {
	trimmed := strings.TrimSpace(inner)
	if trimmed == "" {
		return nil, &SyntaxError{Offset: offset, Message: "空的模板引用"}
	}
	pos := 0
	readIdent := func() string {
		start := pos
		if pos >= len(trimmed) || !isIdentStart(trimmed[pos]) {
			return ""
		}
		pos++
		for pos < len(trimmed) && isIdentPart(trimmed[pos]) {
			pos++
		}
		return trimmed[start:pos]
	}
	root := readIdent()
	if root == "" {
		return nil, &SyntaxError{Offset: offset, Message: fmt.Sprintf("无效的引用路径 %q", trimmed)}
	}
	ref := &Reference{Root: root, Expr: trimmed, Offset: offset}
	for pos < len(trimmed) {
		switch trimmed[pos] {
		case '.':
			pos++
			key := readIdent()
			if key == "" {
				return nil, &SyntaxError{Offset: offset, Message: fmt.Sprintf("无效的引用路径 %q", trimmed)}
			}
			ref.Segments = append(ref.Segments, Segment{Key: key})
		case '[':
			closeRel := strings.IndexByte(trimmed[pos+1:], ']')
			if closeRel < 0 {
				return nil, &SyntaxError{Offset: offset, Message: fmt.Sprintf("无效的引用路径 %q", trimmed)}
			}
			closePos := pos + 1 + closeRel
			indexStr := trimmed[pos+1 : closePos]
			if indexStr == "" || !allDigits(indexStr) {
				return nil, &SyntaxError{Offset: offset, Message: fmt.Sprintf("无效的数组下标 %q", indexStr)}
			}
			idx, err := strconv.Atoi(indexStr)
			if err != nil || idx < 0 {
				return nil, &SyntaxError{Offset: offset, Message: fmt.Sprintf("无效的数组下标 %q", indexStr)}
			}
			ref.Segments = append(ref.Segments, Segment{Index: idx, IsIndex: true})
			pos = closePos + 1
		default:
			return nil, &SyntaxError{Offset: offset, Message: fmt.Sprintf("无效的引用路径 %q", trimmed)}
		}
	}
	return ref, nil
}

func isIdentStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9'
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// References returns all references in the template in order of appearance.
func (t *Template) References() []Reference {
	out := make([]Reference, 0, len(t.Parts))
	for _, p := range t.Parts {
		if p.Ref != nil {
			out = append(out, *p.Ref)
		}
	}
	return out
}

// Eval evaluates the template against scope. When the template is a single
// reference, the raw referenced value is returned; otherwise a string is
// produced by interpolation.
func (t *Template) Eval(scope map[string]any) (any, error) {
	if t.SingleRef {
		for _, p := range t.Parts {
			if p.Ref != nil {
				return t.resolve(*p.Ref, scope)
			}
		}
	}
	var b strings.Builder
	for _, p := range t.Parts {
		if p.Ref == nil {
			b.WriteString(p.Literal)
			continue
		}
		v, err := t.resolve(*p.Ref, scope)
		if err != nil {
			return nil, err
		}
		s, err := Stringify(v)
		if err != nil {
			return nil, err
		}
		b.WriteString(s)
	}
	return b.String(), nil
}

func (t *Template) resolve(ref Reference, scope map[string]any) (any, error) {
	cur, ok := scope[ref.Root]
	if !ok {
		return nil, &ResolveError{Template: t.Raw, Path: ref.Root, Reason: "引用的变量不存在"}
	}
	path := ref.Root
	for _, seg := range ref.Segments {
		if seg.IsIndex {
			arr, ok := cur.([]any)
			if !ok {
				return nil, &ResolveError{
					Template: t.Raw,
					Path:     fmt.Sprintf("%s[%d]", path, seg.Index),
					Reason:   typeReason(cur, "数组"),
				}
			}
			if seg.Index < 0 || seg.Index >= len(arr) {
				return nil, &ResolveError{
					Template: t.Raw,
					Path:     fmt.Sprintf("%s[%d]", path, seg.Index),
					Reason:   "数组下标越界",
				}
			}
			cur = arr[seg.Index]
			path = fmt.Sprintf("%s[%d]", path, seg.Index)
			continue
		}
		switch m := cur.(type) {
		case map[string]any:
			v, exists := m[seg.Key]
			if !exists {
				return nil, &ResolveError{Template: t.Raw, Path: path + "." + seg.Key, Reason: "字段不存在"}
			}
			cur = v
		case map[string]string:
			v, exists := m[seg.Key]
			if !exists {
				return nil, &ResolveError{Template: t.Raw, Path: path + "." + seg.Key, Reason: "字段不存在"}
			}
			cur = v
		default:
			return nil, &ResolveError{
				Template: t.Raw,
				Path:     path + "." + seg.Key,
				Reason:   typeReason(cur, "对象"),
			}
		}
		path += "." + seg.Key
	}
	return cur, nil
}

func typeReason(cur any, want string) string {
	if cur == nil {
		return "不能对 null 取值"
	}
	return fmt.Sprintf("当前值不是%s", want)
}

// Stringify converts a template value to its string interpolation form:
// null -> "", strings verbatim, numbers decimal, booleans true/false,
// objects/arrays compact JSON.
func Stringify(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case bool:
		if x {
			return "true", nil
		}
		return "false", nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), nil
	case int:
		return strconv.Itoa(x), nil
	case int8:
		return strconv.FormatInt(int64(x), 10), nil
	case int16:
		return strconv.FormatInt(int64(x), 10), nil
	case int32:
		return strconv.FormatInt(int64(x), 10), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case uint:
		return strconv.FormatUint(uint64(x), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(x), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(x), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(x), 10), nil
	case uint64:
		return strconv.FormatUint(x, 10), nil
	case json.Number:
		return x.String(), nil
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return "", fmt.Errorf("marshal template value: %w", err)
		}
		return string(b), nil
	}
}
