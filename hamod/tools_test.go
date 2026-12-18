package hamod

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestTheTasksToolsReachTheirBackends (hatools): writes refused (nothing sent); the others reach ha-mcp or Home
// Assistant's own server, the latter with its token; no ha-mcp set: said so; an answer cut at 6000 characters.
func TestTheTasksToolsReachTheirBackends(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	h := newHost(t, nil, map[string]any{"url": "http://ha:8123", "token": "t0k", "config_mcp": "http://ha-mcp:8086/mcp"}, &now)
	p := plugin(h)
	last := func() (string, map[string]any) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if len(h.mcp) == 0 {
			return "", nil
		}
		head, body, _ := strings.Cut(h.mcp[len(h.mcp)-1], "\n\n")
		var a map[string]any
		json.Unmarshal([]byte(body), &a)
		h.mcp = nil
		return head, a
	}
	for _, act := range []string{"set", "remove"} {
		if txt, e := tool(p, "ha_automation", map[string]any{"action": act, "id": "automation.x"}); e || !strings.Contains(txt, "not mine yet") {
			t.Fatalf("%s: %s", act, txt)
		}
		if head, _ := last(); head != "" {
			t.Fatalf("%s sent %s", act, head)
		}
	}
	tool(p, "ha_automation", map[string]any{"action": "runs", "id": "automation.x"})
	if head, a := last(); head != "http://ha-mcp:8086/mcp ha_get_automation_traces" || a["automation_id"] != "automation.x" {
		t.Fatalf("runs: %s %v", head, a)
	}
	tool(p, "ha_find", map[string]any{"words": "bedroom", "kind": "automation"})
	if head, a := last(); !strings.HasSuffix(head, " ha_search") || a["query"] != "bedroom" {
		t.Fatalf("find: %s %v", head, a)
	}
	tool(p, "ha_diagnose", map[string]any{"what": "history", "about": "light.bedroom_led, sensor.x", "hours": 2.0})
	if head, a := last(); head != "http://ha:8123/api/mcp history__get_history\nAuthorization: Bearer t0k" ||
		len(a["entity_ids"].([]any)) != 2 || a["start_time"] != "2026-11-25T10:00:00Z" {
		t.Fatalf("history: %s %v", head, a)
	}
	tool(p, "ha_diagnose", map[string]any{"what": "log"})
	if head, a := last(); !strings.HasSuffix(head, "system_log__get_entries\nAuthorization: Bearer t0k") || a["level"] != "error" {
		t.Fatalf("log: %s %v", head, a)
	}
	h.mcpText = strings.Repeat("x", 7000)
	if txt, e := tool(p, "ha_diagnose", map[string]any{"what": "log"}); e || len(txt) != 6000+len("\n…(cut)") {
		t.Fatalf("cut: %d", len(txt))
	}
	none := plugin(newHost(t, nil, map[string]any{"url": "http://ha:8123", "token": "t0k"}, &now))
	if txt, e := tool(none, "ha_find", map[string]any{"words": "x"}); !e || !strings.Contains(txt, "ha-mcp") {
		t.Fatalf("CONTROL: no ha-mcp: %s", txt)
	}
}

// TestLocationLine (hass): the home's location in words.
func TestLocationLine(t *testing.T) {
	st := map[string]any{"entity_id": "location.home", "state": "Home", "attributes": map[string]any{
		"latitude": 45.77, "longitude": 21.21, "elevation": 0.0, "time_zone": "Europe/Bucharest", "country": "RO",
		"language": "en", "currency": "RON", "temperature_unit": "°C", "length_unit": "km"}}
	if got, want := locationLine(st), "the home: 45.77 N, 21.21 E, country RO, time zone Europe/Bucharest; °C, km, RON, en"; got != want {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
	st["state"] = "Timișoara"
	if got := locationLine(st); !strings.HasPrefix(got, "the home: Timișoara, 45.77 N") {
		t.Fatalf("a named place: %q", got)
	}
}

// The observed lines: a changed entity's line at once (its service read in the background), to her as home_line, and
// her silent context sent when the set changed.
func TestObservedLines(t *testing.T) {
	f := newFakeHA(t)
	f.states = []map[string]any{{"entity_id": "todo.shopping_list", "state": "1", "attributes": map[string]any{"friendly_name": "Shopping"}},
		{"entity_id": "person.ana", "state": "not_home", "attributes": map[string]any{"friendly_name": "Ana"}}}
	f.responses["todo/get_items todo.shopping_list"] = map[string]any{"items": []any{map[string]any{"summary": "milk"}}}
	p, h, now := wired(t, f, nil)
	h.pump(p, 200*time.Millisecond)
	h.tells()
	*now = now.Add(3 * time.Second)
	p.Tick(*now)
	h.drain(p)
	*now = now.Add(3 * time.Second)
	p.Tick(*now)
	var lines, observed []string
	for _, s := range h.tells() {
		if a, ok := strings.CutPrefix(s, "home_line "); ok {
			lines = append(lines, a)
		} else if a, ok := strings.CutPrefix(s, "home_observed "); ok {
			observed = append(observed, a)
		}
	}
	sort.Strings(lines)
	if want := []string{`{"key":"location.home","text":"the home: 45.77 N, 21.21 E, country RO, time zone Europe/Bucharest; °C, km, RON, en"}`,
		`{"key":"person.ana","text":"Ana: away"}`, `{"key":"todo.shopping_list","text":"Shopping: milk"}`}; !reflect.DeepEqual(lines, want) {
		t.Fatalf("lines %q", lines)
	}
	if len(observed) == 0 || !strings.HasSuffix(observed[len(observed)-1], `"Ana: away","Shopping: milk"]}`) {
		t.Fatalf("observed %q", observed)
	}
	*now = now.Add(3 * time.Second)
	p.Tick(*now)
	h.drain(p)
	if got := h.tells(); len(got) != 0 {
		t.Fatalf("CONTROL: nothing changed, nothing told: %q", got)
	}
	if txt, _ := tool(p, "nina_home_read", map[string]any{"op": "named"}); txt != `{"Calendars":null,"Lists":[{"ID":"todo.shopping_list","Name":"Shopping"}],"Weathers":null}` {
		t.Fatalf("named: %s", txt)
	}
}
