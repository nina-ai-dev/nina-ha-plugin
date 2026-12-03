package discover

import (
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v3"
)

// Result is one discovery as her persona keeps it: the map's JSON (world/home.map.json's form), its report's JSON
// (home.discovery.json: her settings show its candidates), a line for her log and what did not fit.
type Result struct {
	Map, Report []byte
	Summary     string
	Notes       []string
}

// Run discovers the home from reg, the slots kept from prev (the last map's JSON; nil: none) and the person's
// corrections (overrides: home.overrides.yaml's bytes; nil: none). Moved from nina-live app/discover.go.
func Run(reg Registries, prev, overrides []byte) (*Result, error) {
	var ov Overrides
	if err := yaml.Unmarshal(overrides, &ov); err != nil {
		return nil, fmt.Errorf("home.overrides: %w", err)
	}
	m, rep := Discover(reg, ReadMap(prev), ov)
	doc := "Discovered from Home Assistant's registries (nina-ha-plugin discover/): do not edit, correct it in home.overrides."
	rb, _ := json.MarshalIndent(rep, "", " ")
	r := &Result{Map: m.JSON(doc), Report: append(rb, '\n'),
		Summary: fmt.Sprintf("%d rooms, %d lights, %d ventilation units, %d TVs; %d left out, %d did not fit",
			len(m.Rooms), len(m.Lights), len(m.Units), len(m.TVs), len(rep.Skipped), len(rep.Overflow))}
	for _, o := range rep.Overflow {
		r.Notes = append(r.Notes, "no slot: "+o)
	}
	return r, nil
}

// ReadMap is a previous map, for its slots: section by section, a section that does not read (a hand-written map's
// notes among its entries: Pascal's "_note" in thermometers) left out, never the whole map (it was, 2026-11-29: the
// discovery then gave every room a new slot). nil: no map.
func ReadMap(b []byte) *Map {
	var secs map[string]json.RawMessage
	if len(b) == 0 || json.Unmarshal(b, &secs) != nil {
		return nil
	}
	m := &Map{}
	each := func(name string, put func(k string, raw json.RawMessage) error) {
		var raw map[string]json.RawMessage
		if json.Unmarshal(secs[name], &raw) != nil {
			return
		}
		for k, v := range raw {
			if len(k) > 0 && k[0] != '_' {
				_ = put(k, v)
			}
		}
	}
	m.Rooms, m.Lights, m.Units, m.TVs = map[string]Room{}, map[string]Dev{}, map[string]Unit{}, map[string]Dev{}
	each("rooms", func(k string, v json.RawMessage) error {
		var r Room
		err := json.Unmarshal(v, &r)
		m.Rooms[k] = r
		return err
	})
	each("lights", func(k string, v json.RawMessage) error {
		var d Dev
		err := json.Unmarshal(v, &d)
		m.Lights[k] = d
		return err
	})
	each("units", func(k string, v json.RawMessage) error {
		var u Unit
		err := json.Unmarshal(v, &u)
		m.Units[k] = u
		return err
	})
	each("tvs", func(k string, v json.RawMessage) error {
		var d Dev
		err := json.Unmarshal(v, &d)
		m.TVs[k] = d
		return err
	})
	var th map[string]any
	if json.Unmarshal(secs["thresholds"], &th) == nil {
		m.Thresholds = th
	}
	return m
}
