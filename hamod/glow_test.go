package hamod

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/nina-ha-plugin/glow"
	"github.com/nina-ai-dev/nina-live/taste"
)

// prefs is a taste that also says which items were scored down, in order.
type prefs struct {
	taste.Client
	mu   sync.Mutex
	down []string
}

func (p *prefs) Prefer(id string, c sw.Context, delta float64) {
	if delta < 0 {
		p.mu.Lock()
		p.down = append(p.down, id)
		p.mu.Unlock()
	}
	p.Client.Prefer(id, c, delta)
}

// Two colours left one after the other, the second before the first one's unlearn has fired (her rules fire in any
// order within a beat: turning the light off and the skip of the colour before it arrive together): each unlearn
// scores its own colour, in the process's glow and in the module's. CONTROL: with one slot for "the colour just left"
// the amber's unlearn scored the sunset and the sunset's scored nothing.
func TestEachSkippedColourIsScoredByItsOwnUnlearn(t *testing.T) {
	now := time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	rec := &prefs{Client: taste.NewMemory()}
	old := &glow.Host{Taste: rec, Now: clock, Say: func(context.Context, []string) error { return nil }}
	h := newHost(t, nil, nil, &now)
	g := &Glow{T: h, Now: clock, Local: func(t time.Time) time.Time { return t }, Say: func([]string) {}}
	both := func(name string) { old.OnEvent(name, nil, nil); g.OnEvent(name, nil, nil) }
	beat := func(want string) {
		t.Helper()
		for who, lines := range map[string][]string{"the process's": old.Tick(nil), "the module's": g.Tick()} {
			if !slicesHas(lines, want) {
				t.Fatalf("CONTROL: %s glow did not tell %s: %q", who, want, lines)
			}
		}
	}
	old.Tick(nil)
	g.Tick()
	both("glow[O=amber]")
	now = now.Add(time.Minute)
	both("something[O=sunset]") // the amber is left within SkipWithin
	now = now.Add(30 * time.Second)
	beat("+skipped(amber)") // the beat: the amber's skip is told her rules ...
	both("off[]")           // ... and in it the light is turned off before that skip's unlearn fires
	both("unlearn[O=amber]")
	beat("+skipped(sunset)")
	both("unlearn[O=sunset]")
	want := []string{"colour:bedroom:amber", "colour:bedroom:sunset"}
	if !reflect.DeepEqual(rec.down, want) {
		t.Fatalf("the process's glow scored down %q, the colours left were %q", rec.down, want)
	}
	var ours []string
	for _, x := range h.tells() {
		if id, ok := strings.CutPrefix(x, "prefer "); ok {
			ours = append(ours, strings.TrimSuffix(id, " -1"))
		}
	}
	if !reflect.DeepEqual(ours, want) {
		t.Fatalf("the module's glow scored down %q, the colours left were %q", ours, want)
	}
}

func slicesHas(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// TestTheGlowAsTheProcesssHost: the module's glow and the process's (glow.Host) given the same events, beats and
// clock say the same lines and send Alexa the same commands (the rules' scenarios themselves run on her core, in
// glow/rig_test.go).
func TestTheGlowAsTheProcesssHost(t *testing.T) {
	now := time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC) // the evening
	clock := func() time.Time { return now }
	var mu sync.Mutex
	var theirs, ours []string
	mem := taste.NewMemory()
	mem.Now = func() float64 { return float64(now.UnixNano()) / 1e9 }
	old := &glow.Host{Taste: mem, Now: clock, Say: func(_ context.Context, c []string) error {
		mu.Lock()
		theirs = append(theirs, strings.Join(c, "; "))
		mu.Unlock()
		return nil
	}}
	h := newHost(t, nil, nil, &now)
	g := &Glow{T: h, Now: clock, Local: func(t time.Time) time.Time { return t }, Say: func(c []string) {
		ours = append(ours, strings.Join(c, "; "))
	}}
	moods := map[string][]string{"calm": {"warm", "calm"}, "focus": {"focus", "bright"}}
	old.SetMoods(moods)
	g.Moods = moods
	step := func(what string, f func(), g2 func()) {
		t.Helper()
		f()
		g2()
		time.Sleep(20 * time.Millisecond) // the process's Say runs in the background
		a, b := old.Tick(nil), g.Tick()
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%s: lines %q, the process's %q", what, b, a)
		}
		mu.Lock()
		sort.Strings(theirs)
		sort.Strings(ours)
		if !reflect.DeepEqual(theirs, ours) {
			t.Fatalf("%s: said %q, the process's %q", what, ours, theirs)
		}
		theirs, ours = nil, nil
		mu.Unlock()
	}
	ev := func(name string, payload map[string]any) (func(), func()) {
		return func() { old.OnEvent(name, nil, payload) }, func() { g.OnEvent(name, nil, payload) }
	}
	nop := func() {}
	step("the first beat", nop, nop)
	a, b := ev("glow[O=amber]", nil)
	step("amber", a, b)
	now = now.Add(time.Minute)
	a, b = ev("something[O=sunset]", nil)
	step("sunset within a minute: amber skipped", a, b)
	a, b = ev("unlearn[]", nil)
	step("unlearn", a, b)
	now = now.Add(31 * time.Minute)
	step("kept", nop, nop)
	a, b = ev("learn[O=sunset]", nil)
	step("learn", a, b)
	a, b = ev("glow[O=gx_colour]", map[string]any{"words": "focus"})
	step("the person's words", a, b)
	a, b = ev("up[]", nil)
	step("up", a, b)
	a, b = ev("down[]", nil)
	step("down", a, b)
	step("her mood", func() { old.HerMood("calm") }, func() { g.HerMood("calm") })
	a, b = ev("mood_glow_on[M=calm,O=warm]", nil)
	step("a mood's glow", a, b)
	a, b = ev("off[]", nil)
	step("off", a, b)
	for _, o := range []string{"amber", "nothing"} {
		x, ok1 := old.Name(o)
		y, ok2 := g.Name(o)
		if x != y || ok1 != ok2 {
			t.Fatalf("name %s: %q, the process's %q", o, y, x)
		}
	}
}

// The sleep mood's sunset: warm, orange, ember, FadeStep apart on her beats; a change of the light ends it.
func TestTheSunsetFadesOnHerTicks(t *testing.T) {
	now := time.Date(2026, 12, 8, 21, 0, 0, 0, time.UTC)
	var said []string
	h := newHost(t, nil, nil, &now)
	g := &Glow{T: h, Now: func() time.Time { return now }, Say: func(c []string) { said = append(said, c[len(c)-2]) }}
	g.OnEvent("mood_glow_on[M=sleep,O=ember]", nil, nil)
	if g.Mood != "sleep" || len(said) != 1 || said[0] != "set LED Geiling lights to warm white" {
		t.Fatalf("%q", said)
	}
	now = now.Add(9 * time.Minute)
	g.tick(now)
	now = now.Add(time.Minute)
	g.tick(now)
	now = now.Add(10 * time.Minute)
	g.tick(now)
	g.tick(now.Add(time.Hour))
	if want := []string{"set LED Geiling lights to warm white", "set LED Geiling lights to orange", "set LED Geiling lights to dark orange"}; !reflect.DeepEqual(said, want) {
		t.Fatalf("%q", said)
	}
	said = nil
	g.OnEvent("mood_glow_on[M=sleep,O=ember]", nil, nil)
	g.OnEvent("glow[O=white]", nil, nil)
	g.tick(now.Add(2 * time.Hour))
	if len(said) != 2 || said[1] != "set LED Geiling lights to white" {
		t.Fatalf("CONTROL: a change ends the fade: %q", said)
	}
}

// TestTheGlowActsOnWhatTheRuleConcluded: over nina_home_host, with a rule's name neither glow knows: its conclusions are
// what counts. CONTROL: the same name without them moves nothing.
func TestTheGlowActsOnWhatTheRuleConcluded(t *testing.T) {
	now := time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)
	var said []string
	p := &P{glow: &Glow{T: newHost(t, nil, nil, &now), Now: func() time.Time { return now }, Say: func(c []string) { said = append(said, c...) }}}
	ev := map[string]any{"package": "glow", "op": "event", "name": "a_new_rule[O=amber]"}
	if _, err := p.host(ev); err != nil || len(said) != 0 {
		t.Fatalf("CONTROL: %v %q", err, said)
	}
	ev["effects"] = []any{"engage(amber,asked)", "ok"}
	if _, err := p.host(ev); err != nil || len(said) != 3 || said[1] != "set LED Geiling lights to amber" {
		t.Fatalf("%v %q", err, said)
	}
}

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

// TestTheGlowLightsOwnStateIsItsGoingOrStill: glow_light's state in Home Assistant, whoever changed it, is the glow's
// going (on) or still (off) for her rules (taste_domain.llp's closed pair): one of the two at every beat. CONTROL:
// another entity's state, or no glow_light set, changes nothing.
func TestTheGlowLightsOwnStateIsItsGoingOrStill(t *testing.T) {
	now := time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)
	p := &P{cfg: Config{GlowLight: "light.invented_bedroom"}, glow: &Glow{T: newHost(t, nil, nil, &now), Now: func() time.Time { return now }, Say: func([]string) {}}}
	has := func(line string) bool {
		for _, l := range p.glow.Tick() {
			if l == line {
				return true
			}
		}
		return false
	}
	if !has("+still") {
		t.Fatalf("before any reading: not still")
	}
	p.glowLit("light.another_lamp", "on")
	if has("+going") || has("-still") {
		t.Fatalf("CONTROL: another lamp lit the glow")
	}
	p.glowLit("light.invented_bedroom", "on")
	if l := p.glow.Tick(); !reflect.DeepEqual(l, []string{"+going", "-still"}) && !reflect.DeepEqual(l, []string{"-still", "+going"}) {
		t.Fatalf("lit by hand: %q", l)
	}
	p.glowLit("light.invented_bedroom", "off")
	if !has("+still") {
		t.Fatalf("off by hand: not still")
	}
	p.cfg.GlowLight = ""
	p.glowLit("light.invented_bedroom", "on")
	if has("+going") {
		t.Fatalf("CONTROL: no glow_light set, a reading lit it")
	}
}
