package hamod

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestADeviceActionReachesItsOneEntityOfItsOwnKind (ha_device, UNVALIDATED): an action is called on the one entity
// of its domain its name finds, as that domain's service; a cover's class decides whether it is a shade or a door
// (a garage door is never opened as shading); a light of her own map is refused for on and off (her card's) and
// reached for its brightness; an action not in the table is refused and nothing is sent. CONTROL: the same curtain
// opened as a shade is called.
func TestADeviceActionReachesItsOneEntityOfItsOwnKind(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	h := newHost(t, nil, map[string]any{"url": "http://ha:8123", "token": "t0k"}, &now)
	p := plugin(h)
	p.dev = newDevice(map[string]any{"lights": map[string]any{"l1": map[string]any{"entity": "light.study"}}}, time.Minute)
	sent := func() []string {
		h.mu.Lock()
		defer h.mu.Unlock()
		var out []string
		for _, r := range h.mcp {
			head, body, _ := strings.Cut(r, "\n\n")
			url, _, _ := strings.Cut(head, "\n")
			_, tool, _ := strings.Cut(url, " ")
			out = append(out, tool+" "+body)
		}
		h.mcp = nil
		return out
	}
	results := func(m map[string]string) {
		b, _ := json.Marshal(map[string]any{"entity": map[string]any{"total": len(m), "results": m}})
		h.mu.Lock()
		h.mcpBy = map[string]string{"search__search": string(b), "homeassistant__render_template": h.mcpBy["homeassistant__render_template"],
			"homeassistant__call_action": `{"success": true}`}
		h.mu.Unlock()
	}
	class := func(c string) {
		h.mu.Lock()
		h.mcpBy["homeassistant__render_template"] = `{"result": "` + c + `"}`
		h.mu.Unlock()
	}
	called := func(calls []string) (string, map[string]any) {
		for _, c := range calls {
			if tool, body, _ := strings.Cut(c, " "); tool == "homeassistant__call_action" {
				var a map[string]any
				json.Unmarshal([]byte(body), &a)
				return a["action"].(string), a
			}
		}
		return "", nil
	}

	// a garage door is not a shade: refused, nothing called
	results(map[string]string{"cover.garage_garage_door": "Garage garage door"})
	class("garage")
	if txt, e := tool(p, "ha_device", map[string]any{"action": "shade_open", "name": "Garage garage door"}); !e || !strings.Contains(txt, "class garage") {
		t.Fatalf("a garage door opened as a shade: %v %s", e, txt)
	}
	if a, _ := called(sent()); a != "" {
		t.Fatalf("a refused shade_open called %s", a)
	}
	// as a door it is reached
	if txt, e := tool(p, "ha_device", map[string]any{"action": "door_open", "name": "Garage garage door"}); e {
		t.Fatalf("door_open: %s", txt)
	}
	if a, args := called(sent()); a != "cover.open_cover" || args["target"].(map[string]any)["entity_id"] != "cover.garage_garage_door" {
		t.Fatalf("door_open called %s %v", a, args)
	}
	// CONTROL: a curtain opened as a shade
	results(map[string]string{"cover.master_bedroom_curtain": "Master bedroom curtain", "light.master_bedroom_light": "Master bedroom light"})
	class("curtain")
	if txt, e := tool(p, "ha_device", map[string]any{"action": "shade_set", "name": "master bedroom curtain", "position": 40.0}); e {
		t.Fatalf("shade_set: %s", txt)
	}
	if a, args := called(sent()); a != "cover.set_cover_position" || args["data"].(map[string]any)["position"] != 40.0 {
		t.Fatalf("shade_set called %s %v", a, args)
	}
	// her own light: on and off are her card's; its brightness is this tool's
	results(map[string]string{"light.study": "Study light"})
	if txt, e := tool(p, "ha_device", map[string]any{"action": "light_on", "name": "Study light"}); !e || !strings.Contains(txt, "one of hers") {
		t.Fatalf("her light turned on here: %v %s", e, txt)
	}
	if a, _ := called(sent()); a != "" {
		t.Fatalf("her light's on called %s", a)
	}
	if txt, e := tool(p, "ha_device", map[string]any{"action": "light_set", "name": "Study light", "brightness": 30.0}); e {
		t.Fatalf("light_set: %s", txt)
	}
	if a, args := called(sent()); a != "light.turn_on" || args["data"].(map[string]any)["brightness_pct"] != 30.0 {
		t.Fatalf("light_set called %s %v", a, args)
	}
	// a climate's setting by its argument
	results(map[string]string{"climate.master_bedroom_air_conditioner": "Master bedroom air conditioner"})
	if txt, e := tool(p, "ha_device", map[string]any{"action": "cooling_set", "name": "Master bedroom air conditioner", "swing": "vertical"}); e {
		t.Fatalf("cooling_set: %s", txt)
	}
	if a, args := called(sent()); a != "climate.set_swing_mode" || args["data"].(map[string]any)["swing_mode"] != "vertical" {
		t.Fatalf("cooling_set called %s %v", a, args)
	}
	// Home Assistant refuses the value: in its answer's text, and that is no done
	h.mu.Lock()
	h.mcpBy["homeassistant__call_action"] = `{"error": "Swing mode sideways is not valid. Valid swing modes are: auto, up"}`
	h.mu.Unlock()
	if txt, e := tool(p, "ha_device", map[string]any{"action": "cooling_set", "name": "Master bedroom air conditioner", "swing": "sideways"}); !e || !strings.Contains(txt, "not valid") {
		t.Fatalf("a refused service said done: %v %s", e, txt)
	}
	sent()
	h.mu.Lock()
	h.mcpBy["homeassistant__call_action"] = `{"success": true}`
	h.mu.Unlock()
	// an action not in the table, and a missing value: refused, nothing sent
	for _, a := range []map[string]any{{"action": "lock_open", "name": "Front door"}, {"action": "temperature_set", "name": "Master bedroom air conditioner"}} {
		if txt, e := tool(p, "ha_device", a); !e {
			t.Fatalf("%v not refused: %s", a, txt)
		}
		if s := sent(); len(s) != 0 {
			t.Fatalf("%v sent %v", a, s)
		}
	}
	// two of a kind answer to one name: which is asked
	results(map[string]string{"light.a": "Hall light", "light.b": "Hall light 2"})
	if txt, e := tool(p, "ha_device", map[string]any{"action": "light_set", "name": "hall", "brightness": 10.0}); !e || !strings.Contains(txt, "several") {
		t.Fatalf("an ambiguous name: %v %s", e, txt)
	}
}
