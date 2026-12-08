package discover

import (
	"bytes"
	"sort"
	"strconv"
	"strings"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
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

// js is v as an encoder with SetEscapeHTML(false) writes it (jx: no encoding/json in the module).
func js(v any) string { return string(jx.Text(v)) }

// The map's entries write themselves as encoding/json writes their structs: their fields in order.

func (r Room) AppendJSON(b []byte, html bool) []byte {
	b = append(jx.AppendString(append(b, `{"name":`...), r.Name, html), `,"words":`...)
	b = jx.Strings(b, r.Words, html)
	if r.Area != "" {
		b = jx.AppendString(append(b, `,"area":`...), r.Area, html)
	}
	return append(b, '}')
}

func (d Dev) AppendJSON(b []byte, html bool) []byte {
	b = append(jx.AppendString(append(b, `{"room":`...), d.Room, html), `,"words":`...)
	b = jx.Strings(b, d.Words, html)
	return append(jx.Append(append(b, `,"entity":`...), d.Entity, html), '}')
}

func (u Unit) AppendJSON(b []byte, html bool) []byte {
	b = append(jx.AppendString(append(b, `{"room":`...), u.Room, html), `,"words":`...)
	b = jx.Strings(b, u.Words, html)
	return append(jx.AppendString(append(b, `,"prefix":`...), u.Prefix, html), '}')
}

func (t Thermo) AppendJSON(b []byte, html bool) []byte {
	b = jx.AppendString(append(b, `{"temperature":`...), t.Temperature, html)
	return append(jx.AppendString(append(b, `,"humidity":`...), t.Humidity, html), '}')
}

func (c Candidate) AppendJSON(b []byte, html bool) []byte {
	b = jx.AppendString(append(b, `{"entity":`...), c.Entity, html)
	if c.Device != "" {
		b = jx.AppendString(append(b, `,"device":`...), c.Device, html)
	}
	b = jx.AppendString(append(b, `,"kind":`...), c.Kind, html)
	for _, f := range [][2]string{{"room", c.Room}, {"name", c.Name}, {"slot", c.Slot}} {
		if f[1] != "" {
			b = jx.AppendString(append(append(append(b, `,"`...), f[0]...), `":`...), f[1], html)
		}
	}
	b = jx.AppendString(append(b, `,"status":`...), c.Status, html)
	if c.Reason != "" {
		b = jx.AppendString(append(b, `,"reason":`...), c.Reason, html)
	}
	return append(b, '}')
}

func (r Report) AppendJSON(b []byte, html bool) []byte {
	b = jx.Strings(append(b, `{"bound":`...), r.Bound, html)
	b = jx.Strings(append(b, `,"skipped":`...), r.Skipped, html)
	if len(r.Overflow) > 0 {
		b = jx.Strings(append(b, `,"overflow":`...), r.Overflow, html)
	}
	b = append(b, `,"candidates":`...)
	if r.Candidates == nil {
		b = append(b, "null"...)
	} else {
		b = append(b, '[')
		for i, c := range r.Candidates {
			if i > 0 {
				b = append(b, ',')
			}
			b = c.AppendJSON(b, html)
		}
		b = append(b, ']')
	}
	return append(b, '}')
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
	sort.Sort(slotOrder{ks, num})
}

// slotOrder sorts without sort.Slice's reflection (the module).
type slotOrder struct {
	ks  []string
	num func(string) int
}

func (o slotOrder) Len() int      { return len(o.ks) }
func (o slotOrder) Swap(i, j int) { o.ks[i], o.ks[j] = o.ks[j], o.ks[i] }
func (o slotOrder) Less(i, j int) bool {
	if a, b := o.num(o.ks[i]), o.num(o.ks[j]); a != b {
		return a < b
	}
	return o.ks[i] < o.ks[j]
}
