package hamod

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// TestTheHomeIsToldAsTheWorldTakesIt (HOME-MODEL.md step 6): beside the slot model's map, nina_home_discover tells
// the home as the semantic world's discovered event takes it (floors, rooms with their readings, devices with what
// they can do), and what her model has no kind for; an order of the world's is carried by its act on its entity,
// checked against the entity's own bounds.
func TestTheHomeIsToldAsTheWorldTakesIt(t *testing.T) {
	f := newFakeHA(t)
	f.registries["config/floor_registry/list"] = []any{map[string]any{"floor_id": "ground", "name": "Ground floor", "aliases": []string{}}}
	f.registries["config/area_registry/list"] = []any{map[string]any{"area_id": "hall", "name": "Hall", "floor_id": "ground", "aliases": []string{"entrance"}}}
	f.registries["config/device_registry/list"] = []any{map[string]any{"id": "d1", "area_id": "hall", "name": "Hall light"},
		map[string]any{"id": "d2", "area_id": "hall", "name": "Hall thermostat"}}
	f.registries["config/entity_registry/list"] = []any{
		map[string]any{"id": "u1", "entity_id": "light.hall", "device_id": "d1"},
		map[string]any{"id": "u2", "entity_id": "climate.hall", "device_id": "d2"},
		map[string]any{"id": "u3", "entity_id": "sensor.hall_temperature", "device_id": "d2"},
		map[string]any{"id": "u4", "entity_id": "lock.front", "area_id": "hall"}}
	f.states = []map[string]any{
		{"entity_id": "light.hall", "state": "on", "attributes": map[string]any{"brightness": 128.0, "supported_color_modes": []any{"brightness"}}},
		{"entity_id": "climate.hall", "state": "heat", "attributes": map[string]any{"supported_features": 1.0, "min_temp": 7.0, "max_temp": 35.0, "hvac_modes": []any{"off", "heat"}}},
		{"entity_id": "sensor.hall_temperature", "state": "20.5", "attributes": map[string]any{"device_class": "temperature"}},
		{"entity_id": "lock.front", "state": "locked", "attributes": map[string]any{}}}
	h := newHost(t, f, nil, clock())
	p := plugin(h)
	txt, e := tool(p, "nina_home_discover", map[string]any{})
	if e {
		t.Fatal(txt)
	}
	var d struct {
		Home struct {
			Floors  []map[string]any
			Rooms   []map[string]any
			Devices []map[string]any
		}
		Unmodelled []map[string]string
	}
	if err := json.Unmarshal([]byte(txt), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Home.Floors) != 1 || len(d.Home.Rooms) != 1 || d.Home.Rooms[0]["floor"] != "ground" || d.Home.Rooms[0]["temperature"] != "sensor.hall_temperature" {
		t.Fatalf("floors and rooms: %s", txt)
	}
	if len(d.Home.Devices) != 2 || d.Home.Devices[0]["kind"] != "light" || d.Home.Devices[1]["kind"] != "climate" || d.Home.Devices[0]["uid"] != "u1" {
		t.Fatalf("devices: %s", txt)
	}
	if len(d.Unmodelled) != 1 || d.Unmodelled[0]["entity"] != "lock.front" {
		t.Fatalf("unmodelled: %v", d.Unmodelled)
	}
	f.took()
	if txt, e := tool(p, "nina_home_do", map[string]any{"act": "turn_off", "entity": "light.hall"}); e || txt != `{"ok":true}` {
		t.Fatalf("turn_off: %s", txt)
	}
	if txt, e := tool(p, "nina_home_do", map[string]any{"act": "set", "entity": "climate.hall", "what": "temperature", "value": "21.5"}); e || txt != `{"ok":true}` {
		t.Fatalf("set: %s", txt)
	}
	got := f.took()
	want := []string{`POST /api/services/light/turn_off {"entity_id":"light.hall"}`,
		`POST /api/services/climate/set_temperature {"entity_id":"climate.hall","temperature":21.5}`}
	if !slices.Equal(got, want) {
		t.Fatalf("carried %q\nwant %q", got, want)
	}
	if txt, _ := tool(p, "nina_home_do", map[string]any{"act": "set", "entity": "climate.hall", "what": "temperature", "value": "40"}); !strings.Contains(txt, `"ok":false`) || !strings.Contains(txt, "between 7 and 35") || len(f.took()) != 0 {
		t.Fatalf("CONTROL: out of its bounds: %s", txt)
	}
}
