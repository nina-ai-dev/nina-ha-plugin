package discover

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

// JSON is the map as world/home.map.json is written: its sections in their order, each section's slots in their
// number's order (r1, r2 … r10: the host reads a section's roles in the file's order).
func (m *Map) JSON(doc string) []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	if doc != "" {
		b.WriteString(`  "_doc": ` + js(doc) + ",\n")
	}
	sec := func(name string, keys []string, val func(k string) any, last bool) {
		b.WriteString("  " + js(name) + ": {")
		sortSlots(keys)
		for i, k := range keys {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString("\n    " + js(k) + ": " + js(val(k)))
		}
		if len(keys) > 0 {
			b.WriteString("\n  ")
		}
		b.WriteString("}")
		if !last {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	sec("rooms", keys(m.Rooms), func(k string) any { return m.Rooms[k] }, false)
	sec("lights", keys(m.Lights), func(k string) any { return m.Lights[k] }, false)
	sec("units", keys(m.Units), func(k string) any { return m.Units[k] }, false)
	sec("tvs", keys(m.TVs), func(k string) any { return m.TVs[k] }, false)
	sec("ir", keys(m.IR), func(k string) any { return m.IR[k] }, false)
	b.WriteString(`  "unnamed": ` + js(m.Unnamed) + ",\n")
	sec("radar", keys(m.Radar), func(k string) any { return m.Radar[k] }, false)
	sec("thermometers", keys(m.Thermometers), func(k string) any { return m.Thermometers[k] }, false)
	if m.Sun != "" {
		b.WriteString(`  "sun": ` + js(m.Sun) + ",\n")
	}
	b.WriteString(`  "thresholds": ` + js(m.Thresholds) + "\n}\n")
	return b.Bytes()
}

func js(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSpace(b.String())
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// sortSlots: r2 before r10 (by the number after the letters), then by name.
func sortSlots(ks []string) {
	num := func(s string) int { n, _ := strconv.Atoi(strings.TrimLeft(s, "abcdefghijklmnopqrstuvwxyz")); return n }
	sort.Slice(ks, func(i, j int) bool {
		if a, b := num(ks[i]), num(ks[j]); a != b {
			return a < b
		}
		return ks[i] < ks[j]
	})
}
