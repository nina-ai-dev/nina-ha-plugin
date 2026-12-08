// Package jx is the plugin's own small JSON, for its WASM module (nina-live wasmplug/ABI.md: no encoding/json, fmt or
// reflect in a module): a document decoded into Go's plain values (map[string]any, []any, string, float64, bool, nil),
// as encoding/json decodes into an any, and values written back as encoding/json writes them (object keys sorted,
// numbers in its form, strings escaped as it escapes them, with or without its HTML escaping). Only strings,
// strconv, sort, math and unicode/utf8.
package jx

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"unicode/utf8"
)

// Raw is JSON written as it is (its owner made it valid).
type Raw []byte

// Appender is a value that writes itself (a struct in its fields' order, as encoding/json would).
type Appender interface {
	AppendJSON(b []byte, html bool) []byte
}

// ---- decoding

// Decode reads one JSON value (spaces around it allowed, nothing after it).
func Decode(b []byte) (any, error) {
	d := decoder{b: b}
	d.space()
	v, err := d.value(0)
	if err != nil {
		return nil, err
	}
	d.space()
	if d.i != len(d.b) {
		return nil, d.err("text after the value")
	}
	return v, nil
}

// DecodeObject reads a JSON object (anything else: an error).
func DecodeObject(b []byte) (map[string]any, error) {
	v, err := Decode(b)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("json: not an object")
	}
	return m, nil
}

type decoder struct {
	b []byte
	i int
}

func (d *decoder) err(what string) error {
	return errors.New("json: " + what + " at offset " + strconv.Itoa(d.i))
}

func (d *decoder) space() {
	for d.i < len(d.b) {
		switch d.b[d.i] {
		case ' ', '\t', '\n', '\r':
			d.i++
		default:
			return
		}
	}
}

func (d *decoder) value(depth int) (any, error) {
	if depth > 10000 {
		return nil, d.err("too deep")
	}
	if d.i >= len(d.b) {
		return nil, d.err("unexpected end")
	}
	switch c := d.b[d.i]; {
	case c == '{':
		d.i++
		m := map[string]any{}
		d.space()
		if d.i < len(d.b) && d.b[d.i] == '}' {
			d.i++
			return m, nil
		}
		for {
			d.space()
			if d.i >= len(d.b) || d.b[d.i] != '"' {
				return nil, d.err("a key")
			}
			k, err := d.str()
			if err != nil {
				return nil, err
			}
			d.space()
			if d.i >= len(d.b) || d.b[d.i] != ':' {
				return nil, d.err("':'")
			}
			d.i++
			d.space()
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			m[k] = v
			d.space()
			if d.i >= len(d.b) {
				return nil, d.err("unexpected end")
			}
			if d.b[d.i] == ',' {
				d.i++
				continue
			}
			if d.b[d.i] == '}' {
				d.i++
				return m, nil
			}
			return nil, d.err("',' or '}'")
		}
	case c == '[':
		d.i++
		a := []any{}
		d.space()
		if d.i < len(d.b) && d.b[d.i] == ']' {
			d.i++
			return a, nil
		}
		for {
			d.space()
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
			d.space()
			if d.i >= len(d.b) {
				return nil, d.err("unexpected end")
			}
			if d.b[d.i] == ',' {
				d.i++
				continue
			}
			if d.b[d.i] == ']' {
				d.i++
				return a, nil
			}
			return nil, d.err("',' or ']'")
		}
	case c == '"':
		return d.str()
	case c == 't':
		return true, d.word("true")
	case c == 'f':
		return false, d.word("false")
	case c == 'n':
		return nil, d.word("null")
	case c == '-' || c >= '0' && c <= '9':
		return d.num()
	}
	return nil, d.err("a value")
}

func (d *decoder) word(w string) error {
	if len(d.b)-d.i < len(w) || string(d.b[d.i:d.i+len(w)]) != w {
		return d.err("a value")
	}
	d.i += len(w)
	return nil
}

func (d *decoder) num() (float64, error) {
	s := d.i
	if d.b[d.i] == '-' {
		d.i++
	}
	digits := func() int {
		n := 0
		for d.i < len(d.b) && d.b[d.i] >= '0' && d.b[d.i] <= '9' {
			d.i++
			n++
		}
		return n
	}
	if digits() == 0 {
		return 0, d.err("a number")
	}
	if d.i < len(d.b) && d.b[d.i] == '.' {
		d.i++
		if digits() == 0 {
			return 0, d.err("a number")
		}
	}
	if d.i < len(d.b) && (d.b[d.i] == 'e' || d.b[d.i] == 'E') {
		d.i++
		if d.i < len(d.b) && (d.b[d.i] == '+' || d.b[d.i] == '-') {
			d.i++
		}
		if digits() == 0 {
			return 0, d.err("a number")
		}
	}
	f, err := strconv.ParseFloat(string(d.b[s:d.i]), 64)
	if err != nil {
		return 0, d.err("a number")
	}
	return f, nil
}

func hexv(c byte) rune {
	switch {
	case c >= '0' && c <= '9':
		return rune(c - '0')
	case c >= 'a' && c <= 'f':
		return rune(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return rune(c-'A') + 10
	}
	return -1
}

func (d *decoder) u4() (rune, bool) {
	if len(d.b)-d.i < 4 {
		return 0, false
	}
	var r rune
	for k := 0; k < 4; k++ {
		h := hexv(d.b[d.i+k])
		if h < 0 {
			return 0, false
		}
		r = r<<4 | h
	}
	d.i += 4
	return r, true
}

// str reads a string (d.b[d.i] is its quote).
func (d *decoder) str() (string, error) {
	d.i++
	s := d.i
	for d.i < len(d.b) { // the plain case: no escapes, valid UTF-8
		c := d.b[d.i]
		if c == '"' {
			v := d.b[s:d.i]
			d.i++
			if utf8.Valid(v) {
				return string(v), nil
			}
			return string(fixUTF8(v)), nil
		}
		if c == '\\' || c < 0x20 {
			break
		}
		d.i++
	}
	out := append([]byte(nil), d.b[s:d.i]...)
	for d.i < len(d.b) {
		c := d.b[d.i]
		switch {
		case c == '"':
			d.i++
			if !utf8.Valid(out) {
				out = fixUTF8(out)
			}
			return string(out), nil
		case c < 0x20:
			return "", d.err("a control character in a string")
		case c == '\\':
			d.i++
			if d.i >= len(d.b) {
				return "", d.err("unexpected end")
			}
			e := d.b[d.i]
			d.i++
			switch e {
			case '"', '\\', '/':
				out = append(out, e)
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'u':
				r, ok := d.u4()
				if !ok {
					return "", d.err("a \\u escape")
				}
				if r >= 0xD800 && r < 0xDC00 { // a surrogate pair's first half
					save := d.i
					if len(d.b)-d.i >= 2 && d.b[d.i] == '\\' && d.b[d.i+1] == 'u' {
						d.i += 2
						if r2, ok := d.u4(); ok && r2 >= 0xDC00 && r2 < 0xE000 {
							r = (r-0xD800)<<10 | (r2 - 0xDC00) + 0x10000
						} else {
							d.i, r = save, utf8.RuneError
						}
					} else {
						r = utf8.RuneError
					}
				} else if r >= 0xDC00 && r < 0xE000 {
					r = utf8.RuneError
				}
				out = utf8.AppendRune(out, r)
			default:
				return "", d.err("an escape")
			}
		default:
			out = append(out, c)
			d.i++
		}
	}
	return "", d.err("unexpected end")
}

func fixUTF8(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		out = utf8.AppendRune(out, r)
		b = b[n:]
	}
	return out
}

// ---- encoding

// Marshal writes v as encoding/json's Marshal does (HTML escaped).
func Marshal(v any) []byte { return Append(nil, v, true) }

// Text writes v as an Encoder with SetEscapeHTML(false) does (without its newline).
func Text(v any) []byte { return Append(nil, v, false) }

// Append writes v after b. Its values: nil, bool, string, float64, float32, int, int64, uint32, []any, []string,
// []float64, []int, map[string]any, map[string]string, map[string][]string, map[string]bool, map[string]int, Raw, an
// Appender, *string; anything else is null.
func Append(b []byte, v any, html bool) []byte {
	switch x := v.(type) {
	case nil:
		return append(b, "null"...)
	case bool:
		if x {
			return append(b, "true"...)
		}
		return append(b, "false"...)
	case string:
		return AppendString(b, x, html)
	case *string:
		if x == nil {
			return append(b, "null"...)
		}
		return AppendString(b, *x, html)
	case float64:
		return AppendFloat(b, x, 64)
	case float32:
		return AppendFloat(b, float64(x), 32)
	case int:
		return strconv.AppendInt(b, int64(x), 10)
	case int64:
		return strconv.AppendInt(b, x, 10)
	case uint32:
		return strconv.AppendUint(b, uint64(x), 10)
	case Raw:
		if len(x) == 0 {
			return append(b, "null"...)
		}
		return append(b, x...)
	case Appender:
		return x.AppendJSON(b, html)
	case []any:
		if x == nil {
			return append(b, "null"...)
		}
		b = append(b, '[')
		for i, e := range x {
			if i > 0 {
				b = append(b, ',')
			}
			b = Append(b, e, html)
		}
		return append(b, ']')
	case []string:
		return Strings(b, x, html)
	case []float64:
		if x == nil {
			return append(b, "null"...)
		}
		b = append(b, '[')
		for i, e := range x {
			if i > 0 {
				b = append(b, ',')
			}
			b = AppendFloat(b, e, 64)
		}
		return append(b, ']')
	case []int:
		if x == nil {
			return append(b, "null"...)
		}
		b = append(b, '[')
		for i, e := range x {
			if i > 0 {
				b = append(b, ',')
			}
			b = strconv.AppendInt(b, int64(e), 10)
		}
		return append(b, ']')
	case map[string]any:
		if x == nil {
			return append(b, "null"...)
		}
		b = append(b, '{')
		for i, k := range Keys(x) {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(AppendString(b, k, html), ':')
			b = Append(b, x[k], html)
		}
		return append(b, '}')
	case map[string]string:
		if x == nil {
			return append(b, "null"...)
		}
		b = append(b, '{')
		for i, k := range Keys(x) {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(AppendString(b, k, html), ':')
			b = AppendString(b, x[k], html)
		}
		return append(b, '}')
	case map[string][]string:
		if x == nil {
			return append(b, "null"...)
		}
		b = append(b, '{')
		for i, k := range Keys(x) {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(AppendString(b, k, html), ':')
			b = Strings(b, x[k], html)
		}
		return append(b, '}')
	case map[string]bool:
		m := make(map[string]any, len(x))
		for k, v := range x {
			m[k] = v
		}
		return Append(b, m, html)
	case map[string]int:
		m := make(map[string]any, len(x))
		for k, v := range x {
			m[k] = v
		}
		return Append(b, m, html)
	}
	return append(b, "null"...)
}

// Strings writes a list of strings (nil: null).
func Strings(b []byte, l []string, html bool) []byte {
	if l == nil {
		return append(b, "null"...)
	}
	b = append(b, '[')
	for i, s := range l {
		if i > 0 {
			b = append(b, ',')
		}
		b = AppendString(b, s, html)
	}
	return append(b, ']')
}

// Keys are a map's keys, sorted.
func Keys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// AppendFloat writes a number as encoding/json does (NaN and the infinities, which it refuses: null).
func AppendFloat(b []byte, f float64, bits int) []byte {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return append(b, "null"...)
	}
	abs := math.Abs(f)
	format := byte('f')
	if abs != 0 {
		if bits == 64 && (abs < 1e-6 || abs >= 1e21) || bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			format = 'e'
		}
	}
	b = strconv.AppendFloat(b, f, format, -1, bits)
	if format == 'e' { // e-09 → e-9
		n := len(b)
		if n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return b
}

const hexd = "0123456789abcdef"

// AppendString writes s quoted as encoding/json does; html: <, > and & escaped too.
func AppendString(b []byte, s string, html bool) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		if c := s[i]; c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' && (!html || c != '<' && c != '>' && c != '&') {
				i++
				continue
			}
			b = append(b, s[start:i]...)
			switch c {
			case '\\', '"':
				b = append(b, '\\', c)
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			default:
				b = append(b, '\\', 'u', '0', '0', hexd[c>>4], hexd[c&0xF])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, s[start:i]...)
			b = append(b, `�`...)
			i += size
			start = i
			continue
		}
		if r == ' ' || r == ' ' {
			b = append(b, s[start:i]...)
			b = append(b, '\\', 'u', '2', '0', '2', hexd[r&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}

// Indent is src (compact JSON, as Append writes it) indented as encoding/json's Indent does.
func Indent(dst, src []byte, prefix, indent string) []byte {
	depth := 0
	need := false // a newline before the next value (after an opening bracket)
	inStr := false
	nl := func() {
		dst = append(dst, '\n')
		dst = append(dst, prefix...)
		for k := 0; k < depth; k++ {
			dst = append(dst, indent...)
		}
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inStr {
			dst = append(dst, c)
			if c == '\\' && i+1 < len(src) {
				i++
				dst = append(dst, src[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			continue
		}
		if need && c != ']' && c != '}' {
			need = false
			depth++
			nl()
		}
		switch c {
		case '"':
			inStr = true
			dst = append(dst, c)
		case '{', '[':
			need = true
			dst = append(dst, c)
		case ',':
			dst = append(dst, c)
			nl()
		case ':':
			dst = append(dst, c, ' ')
		case '}', ']':
			if need { // empty: kept as {} or []
				need = false
			} else {
				depth--
				nl()
			}
			dst = append(dst, c)
		default:
			dst = append(dst, c)
		}
	}
	return dst
}

// ---- reading decoded values

// Obj is v as an object (nil: not one).
func Obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

// Arr is v as an array (nil: not one).
func Arr(v any) []any { a, _ := v.([]any); return a }

// Str is m[k] when it is a string ("" otherwise).
func Str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// Num is m[k] when it is a number.
func Num(m map[string]any, k string) (float64, bool) { f, ok := m[k].(float64); return f, ok }

// Bool is m[k] when it is a bool.
func Bool(m map[string]any, k string) (bool, bool) { v, ok := m[k].(bool); return v, ok }

// StrList is the strings of the array at m[k] (its other members left out).
func StrList(m map[string]any, k string) []string {
	var out []string
	for _, x := range Arr(m[k]) {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ---- raw values

// Field is the raw JSON of the value at path (each step an object's key) in doc, without decoding the rest: a reading's
// state passed on as Home Assistant wrote it.
func Field(doc []byte, path ...string) ([]byte, bool) {
	b := doc
	for _, key := range path {
		i := skipSpace(b, 0)
		if i >= len(b) || b[i] != '{' {
			return nil, false
		}
		i++
		found := false
		for {
			i = skipSpace(b, i)
			if i >= len(b) || b[i] != '"' {
				return nil, false
			}
			ks := i
			ke := skipValue(b, i)
			if ke < 0 {
				return nil, false
			}
			i = skipSpace(b, ke)
			if i >= len(b) || b[i] != ':' {
				return nil, false
			}
			i = skipSpace(b, i+1)
			ve := skipValue(b, i)
			if ve < 0 {
				return nil, false
			}
			if k, err := (&decoder{b: b[ks:ke]}).str(); err == nil && k == key {
				b, found = b[i:ve], true
				break
			}
			i = skipSpace(b, ve)
			if i >= len(b) || b[i] != ',' {
				return nil, false
			}
			i++
		}
		if !found {
			return nil, false
		}
	}
	return b, true
}

func skipSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// skipValue is the end of the value starting at i (-1: none there).
func skipValue(b []byte, i int) int {
	if i >= len(b) {
		return -1
	}
	switch b[i] {
	case '"':
		for i++; i < len(b); i++ {
			switch b[i] {
			case '\\':
				i++
			case '"':
				return i + 1
			}
		}
		return -1
	case '{', '[':
		depth := 0
		for ; i < len(b); i++ {
			switch b[i] {
			case '"':
				e := skipValue(b, i)
				if e < 0 {
					return -1
				}
				i = e - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
		}
		return -1
	}
	s := i
	for i < len(b) && b[i] != ',' && b[i] != '}' && b[i] != ']' && b[i] != ' ' && b[i] != '\t' && b[i] != '\n' && b[i] != '\r' {
		i++
	}
	if i == s {
		return -1
	}
	return i
}

// Compact appends src (valid JSON) without its insignificant spaces, as encoding/json gives a json.RawMessage it
// marshals: html, <, > and & (and U+2028, U+2029) escaped within its strings.
func Compact(dst, src []byte, html bool) []byte {
	inStr := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if html && (c == '<' || c == '>' || c == '&') {
			dst = append(dst, '\\', 'u', '0', '0', hexd[c>>4], hexd[c&0xf])
			continue
		}
		if html && c == 0xe2 && i+2 < len(src) && src[i+1] == 0x80 && src[i+2]&^1 == 0xa8 { // U+2028, U+2029
			dst = append(dst, '\\', 'u', '2', '0', '2', hexd[src[i+2]&0xf])
			i += 2
			continue
		}
		if inStr {
			dst = append(dst, c)
			if c == '\\' && i+1 < len(src) {
				i++
				dst = append(dst, src[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			continue
		case '"':
			inStr = true
		}
		dst = append(dst, c)
	}
	return dst
}
