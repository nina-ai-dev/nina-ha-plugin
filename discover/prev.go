package discover

import (
	"errors"
	"strconv"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// Result is one discovery as her persona keeps it: the map's JSON (world/home.map.json's form), its report's JSON
// (home.discovery.json: her settings show its candidates), a line for her log and what did not fit.
type Result struct {
	Map, Report []byte
	Summary     string
	Notes       []string
}

// Run discovers the home from reg, the slots kept from prev (the last map's JSON; nil: none) and the person's
// corrections (overrides: home.overrides as JSON, {"words": {id: [words]}, "exclude": [ids]}; nil, empty or null:
// none; Nina gives them as JSON, a process given YAML converts it first: ReadOverrides). Moved from nina-live
// app/discover.go.
func Run(reg Registries, prev, overrides []byte) (*Result, error) {
	ov, err := ReadOverrides(overrides)
	if err != nil {
		return nil, err
	}
	m, rep := Discover(reg, ReadMap(prev), ov)
	doc := "Discovered from Home Assistant's registries (nina-ha-plugin discover/): do not edit, correct it in home.overrides."
	r := &Result{Map: m.JSON(doc), Report: append(jx.Indent(nil, jx.Marshal(rep), "", " "), '\n'),
		Summary: strconv.Itoa(len(m.Rooms)) + " rooms, " + strconv.Itoa(len(m.Lights)) + " lights, " + strconv.Itoa(len(m.Units)) +
			" ventilation units, " + strconv.Itoa(len(m.TVs)) + " TVs; " + strconv.Itoa(len(rep.Skipped)) + " left out, " +
			strconv.Itoa(len(rep.Overflow)) + " did not fit"}
	for _, o := range rep.Overflow {
		r.Notes = append(r.Notes, "no slot: "+o)
	}
	return r, nil
}

// ReadOverrides reads home.overrides as JSON (nil, empty or null: none).
func ReadOverrides(b []byte) (Overrides, error) {
	var ov Overrides
	empty := true
	for _, c := range b {
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			empty = false
			break
		}
	}
	if empty {
		return ov, nil
	}
	v, err := jx.Decode(b)
	if err != nil {
		return ov, errors.New("home.overrides: " + err.Error())
	}
	if v == nil {
		return ov, nil
	}
	m := jx.Obj(v)
	if m == nil {
		return ov, errors.New("home.overrides: not an object ({\"words\": …, \"exclude\": …})")
	}
	if w, ok := m["words"]; ok && w != nil {
		wm := jx.Obj(w)
		if wm == nil {
			return ov, errors.New("home.overrides: words is not an object of lists")
		}
		ov.Words = map[string][]string{}
		for k, l := range wm {
			if l != nil && jx.Arr(l) == nil {
				return ov, errors.New("home.overrides: words." + k + " is not a list")
			}
			ov.Words[k] = jx.StrList(wm, k)
		}
	}
	if x, ok := m["exclude"]; ok && x != nil {
		if jx.Arr(x) == nil {
			return ov, errors.New("home.overrides: exclude is not a list")
		}
		ov.Exclude = jx.StrList(m, "exclude")
	}
	return ov, nil
}

// ReadMap is a previous map, for its slots: section by section, a section that does not read (a hand-written map's
// notes among its entries: Pascal's "_note" in thermometers) left out, never the whole map (it was, 2026-11-29: the
// discovery then gave every room a new slot). nil: no map. An entry's fields that do not read are left empty (as
// encoding/json leaves a field of the wrong type).
func ReadMap(b []byte) *Map {
	if len(b) == 0 {
		return nil
	}
	doc, err := jx.Decode(b)
	secs := jx.Obj(doc)
	if err != nil || secs == nil {
		return nil
	}
	m := &Map{}
	each := func(name string, put func(k string, e map[string]any)) {
		sec := jx.Obj(secs[name])
		for k, v := range sec {
			if len(k) > 0 && k[0] != '_' {
				put(k, jx.Obj(v))
			}
		}
	}
	words := func(e map[string]any) []string {
		if jx.Arr(e["words"]) == nil {
			return nil
		}
		return append([]string{}, jx.StrList(e, "words")...)
	}
	entity := func(e map[string]any) *string {
		if s, ok := e["entity"].(string); ok {
			return &s
		}
		return nil
	}
	m.Rooms, m.Lights, m.Units, m.TVs = map[string]Room{}, map[string]Dev{}, map[string]Unit{}, map[string]Dev{}
	each("rooms", func(k string, e map[string]any) {
		m.Rooms[k] = Room{Name: jx.Str(e, "name"), Words: words(e), Area: jx.Str(e, "area")}
	})
	each("lights", func(k string, e map[string]any) {
		m.Lights[k] = Dev{Room: jx.Str(e, "room"), Words: words(e), Entity: entity(e)}
	})
	each("units", func(k string, e map[string]any) {
		m.Units[k] = Unit{Room: jx.Str(e, "room"), Words: words(e), Prefix: jx.Str(e, "prefix")}
	})
	each("tvs", func(k string, e map[string]any) {
		m.TVs[k] = Dev{Room: jx.Str(e, "room"), Words: words(e), Entity: entity(e)}
	})
	if th := jx.Obj(secs["thresholds"]); th != nil {
		m.Thresholds = th
	}
	return m
}
