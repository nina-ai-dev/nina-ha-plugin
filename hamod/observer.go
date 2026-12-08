package hamod

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// Home Assistant's standard entity classes as her observations (hass.Observer): one adapter per class, never per
// service. An entity's line is what the voice and the tasks see; the services that answer (forecasts, items,
// events) are read with return_response: in the background for her lines (they must not hold her lock), at once for
// her read tools (her task waits for them).

// classes are the entity classes observed (the domain part of an entity id) → her domain.
var classes = map[string]string{
	"weather": "weather", "todo": "tasks", "calendar": "calendar", "timer": "time", "person": "people",
	"media_player": "media", "device_tracker": "people", "location": "location",
}

func class(entity string) (string, bool) {
	cl, _, _ := strings.Cut(entity, ".")
	_, ok := classes[cl]
	return cl, ok
}

type observer struct {
	states  map[string]map[string]any
	lines   map[string]string
	dirty   map[string]bool
	asking  map[string]bool // a line's service read under way
	last    time.Time       // every entity worded again
	refresh time.Duration
}

func newObserver() *observer {
	return &observer{states: map[string]map[string]any{}, lines: map[string]string{}, dirty: map[string]bool{},
		asking: map[string]bool{}, refresh: 10 * time.Minute}
}

// run words the changed entities (at once) and every entity each refresh (what changes without a state change: a
// forecast, an event's start drawing near).
func (o *observer) run(p *P, now time.Time) {
	all := now.Sub(o.last) >= o.refresh
	var ids []string
	for id := range o.states {
		if all || o.dirty[id] {
			ids = append(ids, id)
		}
	}
	o.dirty = map[string]bool{}
	if all {
		o.last = now
	}
	sort.Strings(ids)
	for _, id := range ids {
		if o.asking[id] {
			o.dirty[id] = true // again when the read under way is in
			continue
		}
		id := id
		o.line(p, id, func(line string) { o.took(p, id, line) })
	}
}

// took: an entity's line now; a changed one to her (home_line).
func (o *observer) took(p *P, id, line string) {
	if line == "" || o.lines[id] == line {
		return
	}
	o.lines[id] = line
	p.tell("home_line", obj("key", id, "text", line))
}

// Lines are the observed entities' lines now, in their ids' order.
func (o *observer) Lines() []string {
	var out []string
	for _, id := range jx.Keys(o.lines) {
		out = append(out, o.lines[id])
	}
	return out
}

// named: the entities of a class her read tools show ({"ID", "Name"}: ha.Named's JSON), in their ids' order.
func (o *observer) named(cl string) any {
	var out []any
	for _, id := range jx.Keys(o.states) {
		if c, _ := class(id); c == cl {
			out = append(out, obj("ID", id, "Name", str(jx.Obj(o.states[id]["attributes"]), "friendly_name")))
		}
	}
	if out == nil {
		return nil
	}
	return out
}

// sendObserved: her silent context, Home Assistant's lines, sent again when they changed.
func (p *P) sendObserved() {
	ls := p.obs.Lines()
	var v any
	if ls != nil {
		v = ls
	}
	j := string(jx.Marshal(v))
	if j == p.lastObserved {
		return
	}
	if p.H.Tell("home_observed", jx.Marshal(obj("lines", v))) == nil {
		p.lastObserved = j
	}
}

func name(st map[string]any) string {
	if n := str(jx.Obj(st["attributes"]), "friendly_name"); n != "" {
		return n
	}
	_, n, _ := strings.Cut(str(st, "entity_id"), ".")
	return strings.ReplaceAll(n, "_", " ")
}

// line is an entity's line (its class's words for its state and what its services answer), given to then: at once,
// or when the service's answer is in.
func (o *observer) line(p *P, id string, then func(string)) {
	st, ok := o.states[id]
	state := str(st, "state")
	if !ok || state == "unavailable" || state == "unknown" && !strings.HasPrefix(id, "person.") {
		then("")
		return
	}
	attrs := jx.Obj(st["attributes"])
	cl, _ := class(id)
	n := name(st)
	gen := p.gen
	ask := func(domain, svc string, data map[string]any, word func(r map[string]any, err error) string) {
		o.asking[id] = true
		p.restStart("POST", "/api/services/"+domain+"/"+svc+"?return_response", data, func(_ int, b []byte, err error) {
			if gen != p.gen {
				return
			}
			delete(o.asking, id)
			var r map[string]any
			if err == nil {
				var v any
				if v, err = jx.Decode(b); err == nil {
					r = jx.Obj(jx.Obj(v)["service_response"])
				}
			}
			then(word(r, err))
		})
	}
	switch cl {
	case "weather":
		s := "weather (" + n + "): " + strings.ReplaceAll(state, "-", " ")
		if t, ok := jx.Num(attrs, "temperature"); ok {
			s += ", " + fdec(t, 0) + " °C"
		}
		ask("weather", "get_forecasts", obj("entity_id", id, "type", "daily"), func(r map[string]any, err error) string {
			if err == nil {
				if f := p.forecastWords(r[id], 3); f != "" {
					s += "; " + f
				}
			}
			return s
		})
	case "todo":
		ask("todo", "get_items", obj("entity_id", id, "status", []string{"needs_action"}), func(r map[string]any, err error) string {
			if err != nil {
				return n + ": " + state + " open"
			}
			items := itemWords(r[id])
			if len(items) == 0 {
				return n + ": empty"
			}
			return n + ": " + strings.Join(items, ", ")
		})
	case "calendar":
		now := p.now()
		ask("calendar", "get_events", obj("entity_id", id, "start_date_time", now.Format(time.RFC3339),
			"end_date_time", now.Add(7*24*time.Hour).Format(time.RFC3339)), func(r map[string]any, err error) string {
			evs := p.eventWords(r[id], 5)
			if err != nil || len(evs) == 0 {
				return n + ": nothing in the coming week"
			}
			return n + ", the coming week: " + strings.Join(evs, "; ")
		})
	case "timer":
		if state == "active" {
			if t, err := time.Parse(time.RFC3339, str(attrs, "finishes_at")); err == nil {
				then("timer " + n + ": running, ends at " + p.local(t).Format("15:04"))
				return
			}
		}
		then("timer " + n + ": " + state)
	case "location":
		then(locationLine(st))
	case "person", "device_tracker":
		where := state
		if where == "not_home" {
			where = "away"
		}
		then(n + ": " + where)
	case "media_player":
		s := n + ": " + state
		if t := str(attrs, "media_title"); t != "" {
			s += ", " + t
			if a := str(attrs, "media_artist"); a != "" {
				s += " by " + a
			}
		}
		then(s)
	default:
		then("")
	}
}

// forecastWords is a weather entity's next days in words (its service_response).
func (p *P) forecastWords(resp any, n int) string {
	var parts []string
	for i, x := range jx.Arr(jx.Obj(resp)["forecast"]) {
		if i >= n {
			break
		}
		f := jx.Obj(x)
		t, err := time.Parse(time.RFC3339, str(f, "datetime"))
		if err != nil {
			continue
		}
		day := p.local(t).Format("Mon")
		if i == 0 {
			day = "today"
		}
		s := day + " " + strings.ReplaceAll(str(f, "condition"), "-", " ")
		hi, okh := jx.Num(f, "temperature")
		lo, okl := jx.Num(f, "templow")
		if okh && okl {
			s += " " + fdec(lo, 0) + "/" + fdec(hi, 0) + " °C"
		}
		if pr, ok := jx.Num(f, "precipitation"); ok && pr > 0 {
			s += " " + fdec(pr, 1) + " mm"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

func itemWords(resp any) []string {
	var out []string
	for _, x := range jx.Arr(jx.Obj(resp)["items"]) {
		it := jx.Obj(x)
		s := str(it, "summary")
		if d := str(it, "due"); d != "" {
			s += " (due " + d + ")"
		}
		out = append(out, s)
	}
	return out
}

func (p *P) eventWords(resp any, n int) []string {
	var out []string
	for i, x := range jx.Arr(jx.Obj(resp)["events"]) {
		if i >= n {
			break
		}
		e := jx.Obj(x)
		start := str(e, "start")
		when := start
		if t, err := time.Parse(time.RFC3339, start); err == nil {
			when = p.local(t).Format("Mon 15:04")
		} else if t, err := time.Parse("2006-01-02", start); err == nil {
			when = t.Format("Mon") + " (all day)"
		}
		s := when + " " + str(e, "summary")
		if l := str(e, "location"); l != "" {
			s += " at " + l
		}
		out = append(out, s)
	}
	return out
}

// ---- her read tools: the same services, answered at once

var errNoAnswer = errors.New("no answer for the entity")

func (p *P) forecast(id, kind string, n int) (string, error) {
	r, err := p.service("weather", "get_forecasts", obj("entity_id", id, "type", kind), true)
	if err != nil {
		return "", err
	}
	if _, ok := r[id]; !ok {
		return "", errNoAnswer
	}
	return p.forecastWords(r[id], n), nil
}

func (p *P) items(id, status string) ([]string, error) {
	data := obj("entity_id", id)
	if status != "" {
		data["status"] = []string{status}
	}
	r, err := p.service("todo", "get_items", data, true)
	if err != nil {
		return nil, err
	}
	if _, ok := r[id]; !ok {
		return nil, errNoAnswer
	}
	return itemWords(r[id]), nil
}

func (p *P) events(id string, window time.Duration, n int) ([]string, error) {
	now := p.now()
	r, err := p.service("calendar", "get_events", obj("entity_id", id, "start_date_time", now.Format(time.RFC3339),
		"end_date_time", now.Add(window).Format(time.RFC3339)), true)
	if err != nil {
		return nil, err
	}
	if _, ok := r[id]; !ok {
		return nil, errNoAnswer
	}
	return p.eventWords(r[id], n), nil
}

// locationLine words the home's location (hass.locationLine).
func locationLine(st map[string]any) string {
	a := jx.Obj(st["attributes"])
	f := func(k string) string { return str(a, k) }
	lat, _ := jx.Num(a, "latitude")
	lon, _ := jx.Num(a, "longitude")
	ns, ew := "N", "E"
	if lat < 0 {
		ns, lat = "S", -lat
	}
	if lon < 0 {
		ew, lon = "W", -lon
	}
	where := fdec(lat, 2) + " " + ns + ", " + fdec(lon, 2) + " " + ew
	if n := strings.TrimSpace(str(st, "state")); n != "" && !strings.EqualFold(n, "home") {
		where = n + ", " + where
	}
	s := "the home: " + where
	if c := f("country"); c != "" {
		s += ", country " + c
	}
	if tz := f("time_zone"); tz != "" {
		s += ", time zone " + tz
	}
	if e, ok := jx.Num(a, "elevation"); ok && e != 0 {
		s += ", " + fdec(e, 0) + " m up"
	}
	var u []string
	for _, k := range []string{"temperature_unit", "length_unit", "currency", "language"} {
		if v := f(k); v != "" {
			u = append(u, v)
		}
	}
	if len(u) > 0 {
		s += "; " + strings.Join(u, ", ")
	}
	return s
}
