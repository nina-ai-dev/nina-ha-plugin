// Package discover (moved from nina-live discover/, 2026-12-03: Home Assistant's, the plugin's) maps a home from Home Assistant's registries onto the rules' fixed slots (the user, 2026-11-29:
// "discover apartment topology and devices connected … enumerate the data in the Home Assistant … and mapping in the
// semantic world"). Home Assistant keeps the home: its areas (rooms, with aliases), its devices (each in an area),
// their entities (an entity's own area over its device's). This turns them into the home's map
// (world/home.map.json's form): each room, light, ventilation unit and TV bound to a slot of the rules
// (nina-narratives shared/home_map.llp: r1..r8, l1..l16, u1..u8, t1..t4), with the words a person says for it, and
// the sensors each room has. Live state is not here: the world follows Home Assistant's states as before.
//
// A slot, once given, stays: the previous map (the last discovery's, or the hand-written one) binds its Home
// Assistant ids to their slots, and only what is new takes a free slot. The overrides (a file the person or the
// installer writes) add words and leave things out. What does not fit (more lights than slots) is reported, never
// silently dropped.
package discover

import (
	"sort"
	"strconv"
	"strings"
)

// Registries is what Home Assistant's websocket lists (config/{area,device,entity}_registry/list, get_states).
type Registries struct {
	Floors   []Floor // config/floor_registry/list (none from a Home Assistant before 2024.4)
	Areas    []Area
	Devices  []Device
	Entities []Entity
	States   []State
}

type Area struct {
	ID      string   `json:"area_id"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
	Floor   string   `json:"floor_id"`
}

type Device struct {
	ID         string `json:"id"`
	Area       string `json:"area_id"`
	Name       string `json:"name"`
	NameByUser string `json:"name_by_user"`
	Disabled   string `json:"disabled_by"`
}

type Entity struct {
	ID       string `json:"entity_id"`
	Device   string `json:"device_id"`
	Area     string `json:"area_id"`
	Name     string `json:"name"`
	Original string `json:"original_name"`
	Platform string `json:"platform"`
	Disabled string `json:"disabled_by"`
	Hidden   string `json:"hidden_by"`
	Category string `json:"entity_category"`
	// UID: its registry entry's id (stays when the entity is renamed); HasEntityName: its name is its device's and
	// its own (the world's discovery)
	UID           string `json:"id"`
	HasEntityName bool   `json:"has_entity_name"`
}

type State struct {
	ID         string         `json:"entity_id"`
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes"`
}

// Overrides are the person's corrections: words to add (by an area's or an entity's id, a unit's by its supply
// fan's), Home Assistant ids to leave out.
type Overrides struct {
	Words   map[string][]string `yaml:"words" json:"words"`
	Exclude []string            `yaml:"exclude" json:"exclude"`
}

// Slots are the rules' fixed pools (shared/home_map.llp): a section's prefix and size.
var Slots = map[string]struct {
	Prefix string
	N      int
}{"rooms": {"r", 8}, "lights": {"l", 16}, "units": {"u", 8}, "tvs": {"t", 4}}

// Map is the home's map, in world/home.map.json's form.
type Map struct {
	Rooms        map[string]Room   `json:"rooms"`
	Lights       map[string]Dev    `json:"lights"`
	Units        map[string]Unit   `json:"units"`
	TVs          map[string]Dev    `json:"tvs"`
	IR           map[string]any    `json:"ir"`
	Unnamed      map[string]any    `json:"unnamed,omitempty"`
	Radar        map[string]string `json:"radar"`
	Thermometers map[string]Thermo `json:"thermometers"`
	Sun          string            `json:"sun,omitempty"`
	Thresholds   map[string]any    `json:"thresholds,omitempty"`
}

type Room struct {
	Name  string   `json:"name"`
	Words []string `json:"words"`
	Area  string   `json:"area,omitempty"` // Home Assistant's area_id: the slot's binding
}

type Dev struct {
	Room   string   `json:"room"`
	Words  []string `json:"words"`
	Entity *string  `json:"entity"`
}

type Unit struct {
	Room   string   `json:"room"`
	Words  []string `json:"words"`
	Prefix string   `json:"prefix"`
}

type Thermo struct {
	Temperature string `json:"temperature"`
	Humidity    string `json:"humidity"`
}

// Report is what the discovery did: what it bound, what it left out and why, what did not fit.
type Report struct {
	Bound    []string `json:"bound"`   // "l3 light.bedroom_ceiling (bedroom)"
	Skipped  []string `json:"skipped"` // "light.old_lamp: disabled"
	Overflow []string `json:"overflow,omitempty"`
	// Candidates is every room and device discovery saw, bound or not, for her settings' "what she controls" (read
	// only: Home Assistant's token decides what she may reach; the deployment's own home.overrides exclude stays)
	Candidates []Candidate `json:"candidates"`
}

// Candidate is one room or device as discovery saw it.
type Candidate struct {
	Entity string `json:"entity"`           // its Home Assistant id (a room: its area; a ventilation unit: its supply fan)
	Device string `json:"device,omitempty"` // its device (a unit's: excluding it leaves the unit out)
	Kind   string `json:"kind"`             // room, light, ventilation, tv, media, sensor, heating, switch, cover, …
	Room   string `json:"room,omitempty"`   // its room's name
	Name   string `json:"name,omitempty"`   // her name for it
	Slot   string `json:"slot,omitempty"`   // the rules' slot it is bound to (bound)
	Status string `json:"status"`           // bound | excluded | skipped | overflow | unsupported (no rules for its kind yet)
	Reason string `json:"reason,omitempty"` // why not bound
}

// kindOf is a device's kind for her settings.
func kindOf(id string, st State) string {
	switch d := domain(id); d {
	case "fan":
		return "ventilation"
	case "media_player":
		if isTV(id, st) {
			return "tv"
		}
		return "media"
	case "binary_sensor":
		return "sensor"
	case "climate", "water_heater":
		return "heating"
	default:
		return d
	}
}

// actuators no rules bind yet: listed (unsupported) so her settings can show what the home has
var unsupported = map[string]bool{"climate": true, "water_heater": true, "switch": true, "cover": true, "lock": true,
	"vacuum": true, "valve": true, "humidifier": true, "siren": true}

// candidate is a bound or unbound device of a section.
func candidate(section string, it item, room, slot, status, reason string) Candidate {
	c := Candidate{Entity: it.key, Room: room, Slot: slot, Status: status, Reason: reason, Device: it.device}
	if len(it.words) > 0 {
		c.Name = it.words[0]
	}
	switch section {
	case "lights":
		c.Kind = "light"
	case "units":
		c.Kind, c.Entity = "ventilation", "fan."+it.key+"_supply_fan"
	case "tvs":
		c.Kind = "tv"
	}
	return c
}

// the unnamed words: a kind's device named without its room (the rules' la, ua)
var unnamed = map[string]any{
	"lights": map[string]any{"handle": "la", "noun": "light", "words": []string{"light", "lights", "lamp", "the light", "the lights"}},
	"units":  map[string]any{"handle": "ua", "noun": "ventilation unit", "words": []string{"ventilation", "vent", "fan", "recuperator", "the ventilation"}},
}

var thresholds = map[string]any{"vacant_after_s": []float64{600, 0}, "outside_cold_c": []float64{8, 10},
	"room_cold_c": []float64{19, 20}, "room_warm_c": []float64{26, 25}, "humid_pct": []float64{65, 60}}

// item is one thing to bind: its key (the Home Assistant id the slot remembers) and its room's area.
type item struct {
	key, area, name string
	words           []string
	device          string // its device (a candidate's)
}

// Discover maps reg onto the slots, prev's bindings kept (nil: none), with ov's corrections.
func Discover(reg Registries, prev *Map, ov Overrides) (*Map, Report) {
	var rep Report
	excluded := map[string]bool{}
	for _, x := range ov.Exclude {
		excluded[x] = true
	}
	devs := map[string]Device{}
	for _, d := range reg.Devices {
		devs[d.ID] = d
	}
	states := map[string]State{}
	for _, s := range reg.States {
		states[s.ID] = s
	}
	areas := map[string]Area{}
	for _, a := range reg.Areas {
		areas[a.ID] = a
	}

	// the rooms: every area, in the registry's order
	var rooms []item
	for _, a := range reg.Areas {
		if excluded[a.ID] {
			rep.Skipped = append(rep.Skipped, a.ID+": excluded")
			rep.Candidates = append(rep.Candidates, Candidate{Entity: a.ID, Kind: "room", Name: lower(a.Name), Status: "excluded", Reason: "excluded"})
			continue
		}
		w := []string{lower(a.Name)}
		for _, al := range a.Aliases {
			w = append(w, lower(al))
		}
		rooms = append(rooms, item{key: a.ID, area: a.ID, name: lower(a.Name), words: uniq(append(w, ov.Words[a.ID]...))})
	}

	// the entities that count: enabled, shown, not diagnostic or configuration, in an area
	type ent struct {
		Entity
		area, friendly string
		dev            Device
	}
	var ents []ent
	for _, e := range reg.Entities {
		d := devs[e.Device]
		why := ""
		switch {
		case excluded[e.ID] || (e.Device != "" && excluded[e.Device]):
			why = "excluded"
		case e.Disabled != "" || d.Disabled != "":
			why = "disabled"
		case e.Hidden != "":
			why = "hidden"
		case e.Category != "":
			why = e.Category
		}
		area := e.Area
		if area == "" {
			area = d.Area
		}
		if why == "" && area == "" && wanted(e.ID) {
			why = "no area"
		}
		if why == "" && area != "" {
			if _, ok := areas[area]; !ok || excluded[area] {
				why = "its area " + area + " is not a room"
			}
		}
		if why != "" {
			if wanted(e.ID) || unsupported[domain(e.ID)] {
				if wanted(e.ID) {
					rep.Skipped = append(rep.Skipped, e.ID+": "+why)
				}
				st := "skipped"
				if why == "excluded" {
					st = "excluded"
				}
				rep.Candidates = append(rep.Candidates, Candidate{Entity: e.ID, Device: e.Device, Kind: kindOf(e.ID, states[e.ID]),
					Room: lower(areas[area].Name), Name: friendly(e, d, states[e.ID]), Status: st, Reason: why})
			}
			continue
		}
		if area == "" {
			continue
		}
		if unsupported[domain(e.ID)] {
			rep.Candidates = append(rep.Candidates, Candidate{Entity: e.ID, Device: e.Device, Kind: kindOf(e.ID, states[e.ID]),
				Room: lower(areas[area].Name), Name: friendly(e, d, states[e.ID]), Status: "unsupported", Reason: "no rules for " + domain(e.ID) + " yet"})
		}
		ents = append(ents, ent{Entity: e, area: area, friendly: friendly(e, d, states[e.ID]), dev: d})
	}
	roomName := map[string]string{}
	for _, r := range rooms {
		roomName[r.area] = r.name
	}
	aliases := func(area string) []string {
		var out []string
		for _, al := range areas[area].Aliases {
			out = append(out, lower(al))
		}
		return out
	}
	inRoom := func(words []string, area, noun string, alone bool) []string {
		if !alone {
			return words
		}
		words = append(words, roomName[area]+" "+noun)
		for _, al := range aliases(area) {
			words = append(words, al+" "+noun)
		}
		return words
	}

	// the lights: light.* (a group is a group, not a light)
	count := map[string]int{}
	for _, e := range ents {
		if domain(e.ID) == "light" && e.Platform != "group" {
			count[e.area]++
		}
	}
	var lights []item
	for _, e := range ents {
		if domain(e.ID) != "light" || e.Platform == "group" {
			continue
		}
		w := []string{e.friendly} // the first word is her name for it ("the living room ceiling light"): the clearest first
		if !endsLikeALight(e.friendly) {
			w = []string{e.friendly + " light", e.friendly}
		}
		if own := lower(firstOf(e.Name, e.Original)); own != "" && e.Area != "" && e.Area != e.dev.Area {
			w = append([]string{own}, w...) // placed in another room than its device: the device's name would mislead
		}
		w = inRoom(w, e.area, "light", count[e.area] == 1)
		lights = append(lights, item{key: e.ID, area: e.area, words: uniq(append(w, ov.Words[e.ID]...)), device: e.Device})
	}

	// the ventilation units: a device's supply and extract fans (fan.<prefix>_supply_fan, fan.<prefix>_extract_fan),
	// the host's convention (its heater and winter switches: switch.<prefix>_heater, _winter)
	have := map[string]bool{}
	for _, e := range ents {
		have[e.ID] = true
	}
	var units []item
	ucount := map[string]int{}
	type u struct {
		prefix string
		e      ent
	}
	var us []u
	for _, e := range ents {
		if p, ok := strings.CutSuffix(e.ID, "_supply_fan"); ok && strings.HasPrefix(p, "fan.") && have[p+"_extract_fan"] {
			us = append(us, u{strings.TrimPrefix(p, "fan."), e})
			ucount[e.area]++
		}
	}
	for _, x := range us {
		name := lower(x.e.dev.NameByUser)
		if name == "" {
			name = lower(x.e.dev.Name)
		}
		if name == "" {
			name = strings.ReplaceAll(x.prefix, "_", " ")
		}
		w := []string{name} // "the lab ventilation", not "the lab" (Pascal, 2026-11-29: "I start the lab")
		if !strings.Contains(name, "ventilation") && !strings.Contains(name, "recuperator") {
			w = []string{name + " ventilation", name, name + " fan"}
		}
		for _, noun := range []string{"ventilation", "vent", "fan", "recuperator"} {
			w = inRoom(w, x.e.area, noun, ucount[x.e.area] == 1)
		}
		units = append(units, item{key: x.prefix, area: x.e.area, words: uniq(append(w, ov.Words["fan."+x.prefix+"_supply_fan"]...)), device: x.e.Device})
	}

	// the TVs: a media player whose device class is tv
	tcount := map[string]int{}
	for _, e := range ents {
		if isTV(e.ID, states[e.ID]) {
			tcount[e.area]++
		}
	}
	var tvs []item
	for _, e := range ents {
		if !isTV(e.ID, states[e.ID]) {
			continue
		}
		w := inRoom([]string{e.friendly}, e.area, "tv", tcount[e.area] == 1)
		tvs = append(tvs, item{key: e.ID, area: e.area, words: uniq(append(w, ov.Words[e.ID]...)), device: e.Device})
	}

	// the slots: prev's bindings kept, the new in order to the lowest free one
	m := &Map{Rooms: map[string]Room{}, Lights: map[string]Dev{}, Units: map[string]Unit{}, TVs: map[string]Dev{},
		IR: map[string]any{}, Unnamed: unnamed, Radar: map[string]string{}, Thermometers: map[string]Thermo{},
		Thresholds: thresholds}
	if prev != nil && prev.Thresholds != nil {
		m.Thresholds = prev.Thresholds
	}
	roomSlot := bind("rooms", rooms, prevKeys(prev, "rooms"), &rep)
	for _, r := range rooms {
		if s, ok := roomSlot[r.key]; ok {
			m.Rooms[s] = Room{Name: r.name, Words: r.words, Area: r.key}
			rep.Candidates = append(rep.Candidates, Candidate{Entity: r.key, Kind: "room", Name: r.name, Slot: s, Status: "bound"})
		}
	}
	placed := func(it item) (string, bool) { s, ok := roomSlot[it.area]; return s, ok }
	for _, sec := range []struct {
		name  string
		items []item
		put   func(slot, room string, it item)
	}{
		{"lights", lights, func(s, r string, it item) { e := it.key; m.Lights[s] = Dev{Room: r, Words: it.words, Entity: &e} }},
		{"units", units, func(s, r string, it item) { m.Units[s] = Unit{Room: r, Words: it.words, Prefix: it.key} }},
		{"tvs", tvs, func(s, r string, it item) { e := it.key; m.TVs[s] = Dev{Room: r, Words: it.words, Entity: &e} }},
	} {
		slots := bind(sec.name, sec.items, prevKeys(prev, sec.name), &rep)
		for _, it := range sec.items {
			s, ok := slots[it.key]
			if !ok {
				continue
			}
			r, _ := placed(it)
			sec.put(s, r, it)
			rep.Bound = append(rep.Bound, s+" "+it.key+" ("+roomName[it.area]+")")
			rep.Candidates = append(rep.Candidates, candidate(sec.name, it, roomName[it.area], s, "bound", ""))
		}
	}

	// the sensors of each room: its presence (occupancy over motion) and its thermometer. A ventilation unit's own
	// sensors measure the air it moves, and an outside one the weather: neither is the room's (Pascal's recuperators'
	// outside temperature was taken for their rooms', 2026-11-29)
	unitDev := map[string]bool{}
	for _, x := range us {
		unitDev[x.e.Device] = x.e.Device != ""
	}
	occupied, moved := map[string]string{}, map[string]string{}
	for _, e := range ents {
		if unitDev[e.Device] || outside(e.ID+" "+e.friendly) {
			continue
		}
		r, ok := roomSlot[e.area]
		if !ok {
			continue
		}
		dc, _ := states[e.ID].Attributes["device_class"].(string)
		switch {
		case domain(e.ID) == "binary_sensor" && (dc == "occupancy" || dc == "presence"):
			if occupied[r] == "" {
				occupied[r] = e.ID
			}
		case domain(e.ID) == "binary_sensor" && dc == "motion":
			if moved[r] == "" {
				moved[r] = e.ID
			}
		case domain(e.ID) == "sensor" && dc == "temperature":
			t := m.Thermometers[r]
			if t.Temperature == "" {
				t.Temperature = e.ID
				m.Thermometers[r] = t
			}
		case domain(e.ID) == "sensor" && dc == "humidity":
			t := m.Thermometers[r]
			if t.Humidity == "" {
				t.Humidity = e.ID
				m.Thermometers[r] = t
			}
		}
	}
	for r, e := range moved {
		m.Radar[r] = e
	}
	for r, e := range occupied {
		m.Radar[r] = e
	}
	for r, t := range m.Thermometers {
		if t.Temperature == "" { // a hygrometer alone is no thermometer (the world reads the temperature)
			delete(m.Thermometers, r)
		}
	}
	if _, ok := states["sun.sun"]; ok {
		m.Sun = "sun.sun"
	}
	sort.Strings(rep.Skipped)
	return m, rep
}

// bind gives each item a slot of the section: its previous one when it had one (and it is free), else the lowest
// free one, in the items' order; what finds none is reported.
func bind(section string, items []item, prev map[string]string, rep *Report) map[string]string {
	pool := Slots[section]
	used := map[string]bool{}
	out := map[string]string{}
	for _, it := range items {
		if s, ok := prev[it.key]; ok && !used[s] && slotN(s, pool.Prefix) >= 1 && slotN(s, pool.Prefix) <= pool.N {
			out[it.key], used[s] = s, true
		}
	}
	for _, it := range items {
		if _, ok := out[it.key]; ok {
			continue
		}
		for i := 1; i <= pool.N; i++ {
			s := pool.Prefix + strconv.Itoa(i)
			if !used[s] {
				out[it.key], used[s] = s, true
				break
			}
		}
		if _, ok := out[it.key]; !ok {
			why := "the rules have " + strconv.Itoa(pool.N) + " slots"
			rep.Overflow = append(rep.Overflow, section+" "+it.key+": "+why)
			if section != "rooms" {
				rep.Candidates = append(rep.Candidates, candidate(section, it, "", "", "overflow", why))
			} else {
				rep.Candidates = append(rep.Candidates, Candidate{Entity: it.key, Kind: "room", Name: it.name, Status: "overflow", Reason: why})
			}
		}
	}
	return out
}

// prevKeys: the previous map's Home Assistant ids → their slots (a room by its area, or by its name's slug when the
// map was written by hand; a light or a TV by its entity; a unit by its prefix).
func prevKeys(prev *Map, section string) map[string]string {
	out := map[string]string{}
	if prev == nil {
		return out
	}
	switch section {
	case "rooms":
		for s, r := range prev.Rooms {
			if r.Area != "" {
				out[r.Area] = s
			} else if r.Name != "" {
				out[strings.ReplaceAll(r.Name, " ", "_")] = s
			}
		}
	case "lights":
		for s, d := range prev.Lights {
			if d.Entity != nil {
				out[*d.Entity] = s
			}
		}
	case "units":
		for s, u := range prev.Units {
			out[u.Prefix] = s
		}
	case "tvs":
		for s, d := range prev.TVs {
			if d.Entity != nil {
				out[*d.Entity] = s
			}
		}
	}
	return out
}

func slotN(s, prefix string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(s, prefix))
	if err != nil || !strings.HasPrefix(s, prefix) {
		return 0
	}
	return n
}

// friendly is an entity's name as a person says it: Home Assistant's friendly name, lower case.
func friendly(e Entity, d Device, st State) string {
	if f, ok := st.Attributes["friendly_name"].(string); ok && f != "" {
		return lower(f)
	}
	dn := d.NameByUser
	if dn == "" {
		dn = d.Name
	}
	en := e.Name
	if en == "" {
		en = e.Original
	}
	return lower(strings.TrimSpace(dn + " " + en))
}

func outside(s string) bool {
	s = strings.ToLower(s)
	for _, w := range []string{"outside", "outdoor", "exhaust", "intake", "supply", "extract"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func endsLikeALight(s string) bool {
	f := strings.Fields(s)
	if len(f) == 0 {
		return false
	}
	switch f[len(f)-1] {
	case "light", "lights", "lamp", "bulb", "spot", "strip", "chandelier", "lantern", "sconce":
		return true
	}
	return false
}

func isTV(id string, st State) bool {
	dc, _ := st.Attributes["device_class"].(string)
	return domain(id) == "media_player" && dc == "tv"
}

func domain(id string) string { d, _, _ := strings.Cut(id, "."); return d }

// wanted: a domain discovery binds or reads (a skipped one is reported; the rest is not the home's map)
func wanted(id string) bool {
	switch domain(id) {
	case "light", "fan", "media_player", "binary_sensor", "sensor":
		return true
	}
	return false
}

func firstOf(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func uniq(ws []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range ws {
		w = lower(w)
		if w != "" && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}
