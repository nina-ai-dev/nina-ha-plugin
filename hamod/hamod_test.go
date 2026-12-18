package hamod

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-ha-plugin/ha"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

func clock() *time.Time {
	t := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC) // 20:00 at hers (EET): the evening
	return &t
}

func wiredMap(t *testing.T) string {
	b, err := os.ReadFile("testdata/home.wired.map.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// wired: the plugin over a fake Home Assistant, wired with the lab's map (its readings' socket open).
func wired(t *testing.T, f *fakeHA, conf map[string]any) (*P, *fakeHost, *time.Time) {
	now := clock()
	h := newHost(t, f, conf, now)
	p := plugin(h)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	if txt, e := tool(p, "nina_home_wire", map[string]any{"map": wiredMap(t), "map_path": "/nowhere/home.map.json"}); e {
		t.Fatal(txt)
	}
	return p, h, now
}

// TestThePranaOneFanAtATime (hass): on/off one fan per call (a dropped call tried again), a preset once, normal as
// off then on, a boost back to normal after BoostMax unless the unit was stopped; a light not in Home Assistant is
// not commanded.
func TestThePranaOneFanAtATime(t *testing.T) {
	f := newFakeHA(t)
	p, h, now := wired(t, f, nil)
	h.pump(p, 100*time.Millisecond)
	f.took()
	f.fail = 1
	want := func(what string, w ...string) {
		t.Helper()
		var got []string
		for _, c := range f.took() {
			if !strings.HasPrefix(c, "POST /api/services/") {
				continue
			}
			c = strings.TrimPrefix(c, "POST /api/services/")
			svc, body, _ := strings.Cut(c, " ")
			var a map[string]any
			json.Unmarshal([]byte(body), &a)
			s := svc + " " + a["entity_id"].(string)
			if pm, ok := a["preset_mode"].(string); ok {
				s += " " + pm
			}
			got = append(got, s)
		}
		if !reflect.DeepEqual(got, w) {
			t.Fatalf("%s: %q, want %q", what, got, w)
		}
	}
	do := func(kind, role, op string, value any) bool {
		txt, e := tool(p, "nina_home_do", map[string]any{"kind": kind, "role": role, "op": op, "value": value})
		return !e && txt == `{"ok":true}`
	}
	if !do("unit", "u2", "off", nil) {
		t.Fatal("off refused")
	}
	want("off (the first call dropped, tried once more)", "fan/turn_off fan.lab_supply_fan", "fan/turn_off fan.lab_supply_fan",
		"fan/turn_off fan.lab_extract_fan")
	do("unit", "u2", "preset", "night")
	want("night", "fan/set_preset_mode fan.lab_supply_fan night")
	do("unit", "u2", "preset", "normal")
	want("normal", "fan/turn_off fan.lab_supply_fan", "fan/turn_off fan.lab_extract_fan",
		"fan/turn_on fan.lab_supply_fan", "fan/turn_on fan.lab_extract_fan")
	do("unit", "u2", "preset", "boost")
	want("boost", "fan/set_preset_mode fan.lab_supply_fan boost")
	*now = now.Add(9 * time.Minute)
	p.Tick(*now)
	want("not yet the boost's end")
	*now = now.Add(time.Minute)
	p.Tick(*now)
	want("the boost's end", "fan/turn_off fan.lab_supply_fan", "fan/turn_off fan.lab_extract_fan",
		"fan/turn_on fan.lab_supply_fan", "fan/turn_on fan.lab_extract_fan")
	do("unit", "u2", "preset", "boost")
	do("unit", "u2", "off", nil)
	f.took()
	*now = now.Add(11 * time.Minute)
	p.Tick(*now)
	want("a stopped unit's boost")
	do("unit", "u1", "heater", true)
	want("heater", "switch/turn_on switch.bedroom_badriom_heater")
	do("light", "l3", "on", nil)
	want("light", "light/turn_on light.lab")
	if do("light", "l1", "on", nil) {
		t.Fatal("a light not in Home Assistant was commanded")
	}
	if txt, e := tool(p, "nina_home_do", map[string]any{"kind": "door", "role": "d1", "op": "open"}); e || txt != `{"ok":false}` {
		t.Fatalf("CONTROL: a kind it has not: %s", txt)
	}
}

// TestFollowFeedsTheWorld (hass): Home Assistant's states (and where the home is) and its changes become ha_state
// readings; a lost connection is a feed_down, then a new connection after its wait; a refused token stops it.
// Readings she does not take yet (she is starting) are kept and given in order once she does.
func TestFollowFeedsTheWorld(t *testing.T) {
	f := newFakeHA(t)
	f.states = []map[string]any{{"entity_id": "fan.lab_supply_fan", "state": "off", "attributes": map[string]any{}},
		{"entity_id": "sun.sun", "state": "above_horizon", "attributes": map[string]any{}}}
	f.pushes = []any{map[string]any{"id": 2, "type": "event", "event": map[string]any{"event_type": "state_changed", "data": map[string]any{
		"entity_id": "fan.lab_supply_fan", "old_state": map[string]any{"state": "off"},
		"new_state": map[string]any{"entity_id": "fan.lab_supply_fan", "state": "on", "attributes": map[string]any{"preset_mode": "night"}}}}}}
	f.drop = true
	now := clock()
	h := newHost(t, f, nil, now)
	h.refuse = true // she is starting
	p := plugin(h)
	tool(p, "nina_home_wire", map[string]any{"map": wiredMap(t)})
	h.pump(p, 200*time.Millisecond)
	if len(h.tells()) != 0 {
		t.Fatal("told while she refuses")
	}
	h.refuse = false
	p.Tick(*now)
	got := readings(h.tells())
	want := []string{"ha_state fan.lab_supply_fan=off", "ha_state sun.sun=above_horizon", "ha_state location.home=Home",
		"ha_state fan.lab_supply_fan=on", "feed_down"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("readings %q\nwant %q", got, want)
	}
	// again after its wait (1 s)
	f.mu.Lock()
	f.pushes, f.drop = nil, false
	f.mu.Unlock()
	p.Tick(*now)
	h.pump(p, 50*time.Millisecond)
	if n := len(readings(h.tells())); n != 0 {
		t.Fatalf("connected again before its wait: %d", n)
	}
	*now = now.Add(time.Second)
	p.Tick(*now)
	h.pump(p, 200*time.Millisecond)
	tl := h.tells()
	if got := readings(tl); len(got) != 3 || got[2] != "ha_state location.home=Home" {
		t.Fatalf("again: %q", got)
	}
	// back after a loss (Home Assistant restarted): she is asked to discover the home again, once
	if n := len(slices.DeleteFunc(tl, func(s string) bool { return !strings.HasPrefix(s, "home_rediscover ") })); n != 1 {
		t.Fatalf("a rediscovery asked %d times when it was back", n)
	}
	// the raw state passed on as Home Assistant wrote it
	f.mu.Lock()
	f.token = "other"
	f.mu.Unlock()
	p.f.stop(p)
	p.f.open(p)
	h.pump(p, 200*time.Millisecond)
	if got := readings(h.tells()); !reflect.DeepEqual(got, []string{"feed_down"}) || !p.f.stopped {
		t.Fatalf("a refused token: %q (stopped %v)", got, p.f.stopped)
	}
	*now = now.Add(time.Minute)
	p.Tick(*now)
	h.pump(p, 50*time.Millisecond)
	if len(readings(h.tells())) != 0 {
		t.Fatal("CONTROL: a refused token is not tried again")
	}
}

// Her posts she does not take for a minute are given up (the process's retry), the later ones kept.
func TestPostsGivenUpAfterAMinute(t *testing.T) {
	now := clock()
	h := newHost(t, nil, map[string]any{"token": "x"}, now)
	p := plugin(h)
	h.refuse = true
	p.tell("home_line", map[string]any{"key": "a", "text": "1"})
	*now = now.Add(40 * time.Second)
	p.tell("home_line", map[string]any{"key": "b", "text": "2"})
	*now = now.Add(30 * time.Second)
	p.Tick(*now)
	h.refuse = false
	p.Tick(*now)
	if got := h.tells(); len(got) != 1 || !strings.Contains(got[0], `"key":"b"`) {
		t.Fatalf("%q", got)
	}
}

// TestTheRegistriesAreListed (hass, discover): nina_home_discover lists Home Assistant's registries over its
// websocket (in her call: a pulled socket) and its states over REST, and answers the map as the process did.
func TestTheRegistriesAreListed(t *testing.T) {
	f := newFakeHA(t)
	f.registries["config/area_registry/list"] = []any{map[string]any{"area_id": "hall", "name": "Hall", "aliases": []string{"entrance"}}}
	f.registries["config/device_registry/list"] = []any{map[string]any{"id": "d1", "area_id": "hall", "name": "Hall light"}}
	f.registries["config/entity_registry/list"] = []any{map[string]any{"entity_id": "light.hall", "device_id": "d1", "area_id": nil, "disabled_by": nil}}
	f.states = []map[string]any{{"entity_id": "light.hall", "state": "off", "attributes": map[string]any{"friendly_name": "Hall"}}}
	h := newHost(t, f, nil, clock())
	p := plugin(h)
	txt, e := tool(p, "nina_home_discover", map[string]any{"prev": "", "overrides": `{"words": {"hall": ["foyer"]}}`})
	if e {
		t.Fatal(txt)
	}
	var d struct {
		Map     map[string]any  `json:"map"`
		Report  discover.Report `json:"report"`
		Summary string
		Notes   []string
	}
	if err := json.Unmarshal([]byte(txt), &d); err != nil {
		t.Fatal(err, txt)
	}
	rooms, _ := d.Map["rooms"].(map[string]any)
	r1, _ := rooms["r1"].(map[string]any)
	if d.Summary != "1 rooms, 1 lights, 0 ventilation units, 0 TVs; 0 left out" || r1["area"] != "hall" ||
		!strings.Contains(txt, `"foyer"`) || len(d.Report.Bound) != 1 {
		t.Fatalf("%s", txt)
	}
	if txt, e := tool(p, "nina_home_discover", map[string]any{"overrides": "words: {hall: [foyer]}"}); !e || !strings.Contains(txt, "home.overrides") {
		t.Fatalf("CONTROL: overrides not JSON: %s", txt)
	}
}

// The five-room apartment through the module is what the discovery gives from the same registries.
func TestTheApartmentThroughTheModule(t *testing.T) {
	b, err := os.ReadFile("../discover/testdata/apartment.json")
	if err != nil {
		t.Fatal(err)
	}
	var ap struct {
		Registry struct{ Areas, Devices, Entities []any } `json:"registry"`
		States   []map[string]any                         `json:"states"`
	}
	json.Unmarshal(b, &ap)
	var reg struct {
		Registry struct {
			Areas    []discover.Area   `json:"areas"`
			Devices  []discover.Device `json:"devices"`
			Entities []discover.Entity `json:"entities"`
		} `json:"registry"`
		States []discover.State `json:"states"`
	}
	json.Unmarshal(b, &reg)
	f := newFakeHA(t)
	f.registries["config/area_registry/list"] = ap.Registry.Areas
	f.registries["config/device_registry/list"] = ap.Registry.Devices
	f.registries["config/entity_registry/list"] = ap.Registry.Entities
	f.states = ap.States
	p := plugin(newHost(t, f, nil, clock()))
	txt, e := tool(p, "nina_home_discover", map[string]any{})
	if e {
		t.Fatal(txt)
	}
	want, _ := discover.Run(discover.Registries{Areas: reg.Registry.Areas, Devices: reg.Registry.Devices,
		Entities: reg.Registry.Entities, States: reg.States}, nil, nil)
	var d struct {
		Map    json.RawMessage `json:"map"`
		Report json.RawMessage `json:"report"`
	}
	json.Unmarshal([]byte(txt), &d)
	cm, _ := json.Marshal(json.RawMessage(want.Map))
	cr, _ := json.Marshal(json.RawMessage(want.Report))
	if string(d.Map) != string(cm) || string(d.Report) != string(cr) {
		t.Fatalf("the module's map:\n%s\nwant\n%s", d.Map, cm)
	}
	found := ha.Found("2026.12.1", discover.Registries{Areas: reg.Registry.Areas, Devices: reg.Registry.Devices,
		Entities: reg.Registry.Entities, States: reg.States})
	if s, e := tool(p, "nina_plugin_test", map[string]any{"config": map[string]any{"url": f.srv.URL, "token": f.token}}); e ||
		s != string(jx.Text(found)) || !strings.HasPrefix(found, "connected to Home Assistant 2026.12.1: an 8-room home, 13 lights") {
		t.Fatalf("her Settings' Test: %s", s)
	}
	if s, e := tool(p, "nina_plugin_test", map[string]any{"config": map[string]any{"url": f.srv.URL, "token": "wrong"}}); !e ||
		!strings.Contains(s, "did not answer with this token") {
		t.Fatalf("CONTROL: a wrong token: %s", s)
	}
}

// An answer larger than Nina's sockets deliver (256 KB a message) fails the discovery, saying so.
func TestARegistryTooLargeForHerSockets(t *testing.T) {
	f := newFakeHA(t)
	var ents []any
	for i := 0; i < 3000; i++ {
		ents = append(ents, map[string]any{"entity_id": "sensor.s" + strings.Repeat("x", 80), "device_id": "d", "platform": "p",
			"unique_id": strings.Repeat("u", 40)})
	}
	f.registries["config/area_registry/list"] = []any{}
	f.registries["config/device_registry/list"] = []any{}
	f.registries["config/entity_registry/list"] = ents
	p := plugin(newHost(t, f, nil, clock()))
	if txt, e := tool(p, "nina_home_discover", map[string]any{}); !e || !strings.Contains(txt, "larger than Nina's sockets deliver (needs") {
		t.Fatalf("%s", txt)
	}
}

// TestHerHomesCallsReachHomeAssistant (cmd/nina-ha): the player and her lists crossing as JSON reach Home Assistant
// as its services. CONTROL: an op it does not have is an error.
func TestHerHomesCallsReachHomeAssistant(t *testing.T) {
	f := newFakeHA(t)
	f.responses["todo/get_items todo.shopping_list"] = map[string]any{"items": []any{map[string]any{"summary": "milk"}}}
	p, h, _ := wired(t, f, map[string]any{})
	h.pump(p, 100*time.Millisecond)
	f.took()
	if _, e := tool(p, "nina_home_music", map[string]any{"op": "play", "url": "http://jazz"}); e {
		t.Fatal("play")
	}
	if _, e := tool(p, "nina_home_music", map[string]any{"op": "volume", "volume": 0.3}); e {
		t.Fatal("volume")
	}
	if txt, e := tool(p, "nina_home_agenda", map[string]any{"op": "items", "id": "todo.shopping_list"}); e || txt != `{"items":["milk"]}` {
		t.Fatalf("items: %s %v", txt, e)
	}
	if txt, e := tool(p, "nina_home_music", map[string]any{"op": "rewind"}); !e || txt != `music: no op "rewind"` {
		t.Errorf("CONTROL: an op it has not: %s", txt)
	}
	calls := strings.Join(f.took(), "\n")
	for _, w := range []string{`POST /api/services/media_player/play_media {"entity_id":"media_player.music_player_daemon","media_content_id":"http://jazz","media_content_type":"music"}`,
		`POST /api/services/media_player/volume_set {"entity_id":"media_player.music_player_daemon","volume_level":0.3}`} {
		if !strings.Contains(calls, w) {
			t.Errorf("Home Assistant not asked %s:\n%s", w, calls)
		}
	}
	if txt, e := tool(p, "nina_home_agenda", map[string]any{"op": "add_item", "id": "todo.shopping_list", "summary": "Milk", "note": "Nina's"}); e || txt != "{}" {
		t.Fatalf("add_item: %s", txt)
	}
	// the shopping list has no description: the item added again without it
	if c := f.took(); len(c) != 2 || strings.Contains(c[1], "description") || !strings.Contains(c[1], `"item":"Milk"`) {
		t.Fatalf("the shopping list: %q", c)
	}
}

// TestHerHushReachesHomeAssistant (cmd/nina-ha, ha): the music tool's pause, resume and state reach Home Assistant;
// nina_home_hush pauses only the players listed, plays on only those still paused on the same media. CONTROLS: none
// listed: nothing paused; an op it has not: an error.
func TestHerHushReachesHomeAssistant(t *testing.T) {
	f := newFakeHA(t)
	f.states = []map[string]any{{"entity_id": "media_player.music_player_daemon", "state": "playing", "attributes": map[string]any{"media_content_id": "http://jazz"}},
		{"entity_id": "media_player.tv", "state": "playing", "attributes": map[string]any{"media_content_id": "netflix:1"}},
		{"entity_id": "media_player.speaker", "state": "playing", "attributes": map[string]any{"media_title": "song"}},
		{"entity_id": "media_player.kitchen", "state": "idle", "attributes": map[string]any{}}}
	h := newHost(t, f, map[string]any{"hush_players": "media_player.tv, media_player.music_player_daemon media_player.speaker,media_player.kitchen light.x"}, clock())
	p := plugin(h)
	for _, op := range []string{"pause", "resume"} {
		if txt, e := tool(p, "nina_home_music", map[string]any{"op": op}); e {
			t.Fatalf("%s: %s", op, txt)
		}
	}
	if txt, e := tool(p, "nina_home_music", map[string]any{"op": "state"}); e || txt != `{"state":"playing","media":"http://jazz"}` {
		t.Fatalf("state: %s %v", txt, e)
	}
	if txt, e := tool(p, "nina_home_hush", map[string]any{"op": "hush"}); e || txt != `{"paused":2}` { // her radio is her music host's
		t.Fatalf("hush: %s %v", txt, e)
	}
	if txt, _ := tool(p, "nina_home_hush", map[string]any{"op": "hush"}); txt != `{"paused":0}` {
		t.Fatalf("a second hush: %s", txt)
	}
	f.mu.Lock() // Home Assistant paused them; the person put something else on the speaker
	f.states[1]["state"], f.states[2]["state"] = "paused", "paused"
	f.states[2]["attributes"] = map[string]any{"media_title": "another"}
	f.mu.Unlock()
	if txt, _ := tool(p, "nina_home_hush", map[string]any{"op": "continue"}); txt != `{"played":1}` {
		t.Fatalf("continue: %s", txt)
	}
	if txt, e := tool(p, "nina_home_hush", map[string]any{"op": "louder"}); !e {
		t.Errorf("CONTROL: an op it has not: %s", txt)
	}
	calls := strings.Join(f.took(), "\n")
	for _, w := range []string{"POST /api/services/media_player/media_pause", "POST /api/services/media_player/media_play",
		"GET /api/states/media_player.music_player_daemon", "GET /api/states/media_player.tv"} {
		if !strings.Contains(calls, w) {
			t.Errorf("not asked %s:\n%s", w, calls)
		}
	}
	if strings.Contains(calls, `media_play {"entity_id":"media_player.speaker"}`) || strings.Contains(calls, `media_pause {"entity_id":"media_player.kitchen"}`) {
		t.Errorf("CONTROL: the speaker on something else, the idle kitchen: left be\n%s", calls)
	}
	none := plugin(newHost(t, f, nil, clock()))
	if txt, _ := tool(none, "nina_home_hush", map[string]any{"op": "hush"}); txt != `{"paused":0}` {
		t.Errorf("CONTROL: none listed: %s", txt)
	}
}

// Her Settings without Home Assistant's token: every call says so.
func TestNoTokenNoHome(t *testing.T) {
	p := plugin(newHost(t, nil, map[string]any{"url": "http://ha:8123"}, clock()))
	for _, name := range []string{"nina_home_wire", "nina_home_discover", "nina_home_agenda"} {
		if txt, e := tool(p, name, map[string]any{"op": "items"}); !e || !strings.Contains(txt, "not set") && !strings.Contains(txt, "registries") {
			t.Errorf("%s: %s", name, txt)
		}
	}
}

// The wiring says what it brings, as the process's did.
func TestTheWiringsCapabilities(t *testing.T) {
	f := newFakeHA(t)
	now := clock()
	h := newHost(t, f, map[string]any{"radar": "sensor.nina_viewer", "albums": "yes", "hush_players": []any{"media_player.tv"}}, now)
	p := plugin(h)
	txt, e := tool(p, "nina_home_wire", map[string]any{"map": wiredMap(t)})
	want := `{"agenda":true,"albums":true,"device":true,"handles":{"my_tasks":"todo.my_tasks","nina_cal":"calendar.nina","nina_local":"calendar.nina_local","nina_todo":"todo.nina_local","person_cal":"calendar.aaosdeveloper_gmail_com","shopping":"todo.shopping_list"},"has":["hass"],"hush":true,"music":true,"music_pause":true,"observed":true,"presence":true,"publish":false,"reader":true,"watch":true}`
	if e || txt != want {
		t.Fatalf("%s\nwant\n%s", txt, want)
	}
	if txt, e := tool(p, "nina_home_wire", map[string]any{"map": "not a map"}); !e || !strings.HasPrefix(txt, "the home's map: ") {
		t.Fatalf("CONTROL: a map that does not read: %s", txt)
	}
}

// TestABoostEndsOnlyWhereItStillBoosts (voice-explore, book 1 ch. II: "I own the ventilation"): a boost goes back to
// normal at its end only while the unit still boosts; one a person has set otherwise since (its remote) is left as
// they set it. CONTROL: one still in boost goes back to normal. And its end is counted on her clock (the ticks'),
// not the machine's: with her clock ahead of the machine's, the boost still lasts BoostMax.
func TestABoostEndsOnlyWhereItStillBoosts(t *testing.T) {
	f := newFakeHA(t)
	p, h, now := wired(t, f, nil)
	h.pump(p, 100*time.Millisecond)
	unit := func(state, preset string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, s := range f.states {
			if s["entity_id"] == "fan.lab_supply_fan" {
				s["state"], s["attributes"] = state, map[string]any{"preset_mode": preset}
				return
			}
		}
		f.states = append(f.states, map[string]any{"entity_id": "fan.lab_supply_fan", "state": state, "attributes": map[string]any{"preset_mode": preset}})
	}
	services := func() (n int) {
		for _, c := range f.took() {
			if strings.HasPrefix(c, "POST /api/services/") {
				n++
			}
		}
		return n
	}
	boost := func() {
		t.Helper()
		if txt, e := tool(p, "nina_home_do", map[string]any{"kind": "unit", "role": "u2", "op": "preset", "value": "boost"}); e || txt != `{"ok":true}` {
			t.Fatal("boost refused: " + txt)
		}
		unit("on", "boost")
		f.took()
	}
	p.Tick(*now)

	// CONTROL: still in boost at its end: back to normal (off, on: four calls)
	boost()
	*now = now.Add(10 * time.Minute)
	p.Tick(*now)
	if n := services(); n != 4 {
		t.Fatalf("a unit still in boost at its end: %d service calls, want 4 (off, on)", n)
	}

	// the person set it to night with its remote: left as they set it
	boost()
	unit("on", "night")
	*now = now.Add(10 * time.Minute)
	p.Tick(*now)
	if n := services(); n != 0 {
		t.Fatalf("a unit set to night by hand since the boost: %d service calls at the boost's end, want none", n)
	}

	// her clock 6 minutes ahead of the machine's: the boost still lasts 10 minutes of hers
	machine := now.Add(-6 * time.Minute)
	p.Now = func() time.Time { return machine }
	p.Tick(*now)
	boost()
	*now = now.Add(9 * time.Minute)
	p.Tick(*now)
	if n := services(); n != 0 {
		t.Fatalf("her clock ahead of the machine's: the boost ended after 9 of her minutes (%d service calls)", n)
	}
	*now = now.Add(time.Minute)
	p.Tick(*now)
	if n := services(); n != 4 {
		t.Fatalf("her clock ahead of the machine's: %d service calls after 10 of her minutes, want 4", n)
	}
}
