package discover

// The home as the semantic world takes it (nina-narratives methodology/HOME-MODEL.md §3, step 6; metis-worlds
// libs/semantic-world/go/home found.go: the `discovered` event). Home Assistant's registries told in its own
// vocabulary: what each thing is (its kind: the entity's domain, refined by its device class) and can do (from its
// supported features), its levels and modes with their own bounds and options, how its state is read. No name is
// given and no pool bound: the world names the home and holds it. What her model has no kind for is listed, never
// dropped silently.
//
// The reference is nina-narratives sitl/homeloop/discover.py and kinds.py (the closed loop's stand-in for this
// plugin); a test here holds the two to the same answer on the loop's reference house.

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// Floor is a floor of Home Assistant's floor registry.
type Floor struct {
	ID      string   `json:"floor_id"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
}

// The world's closed vocabularies: the kinds, the capabilities.
// siren and alarm (an alarm_control_panel): sounded and silenced, armed and disarmed, as their power (metis-worlds home.Kinds)
var homeKinds = []string{"light", "climate", "fan", "humidifier", "dehumidifier", "shade", "door", "water_heater", "player", "switch",
	"siren", "alarm"}
var capabilities = []string{"power", "level", "mode", "motion", "halt", "playback"}

// presenceClasses: a binary sensor of these classes in an area is the room's presence; airClasses: a sensor's class →
// the room's reading.
var presenceClasses = []string{"occupancy", "presence", "motion"}
var airClasses = map[string]string{"temperature": "temperature", "humidity": "humidity"}

// roomMeasures: what an entity measures of the area it is in, by Home Assistant's own entity model (a room variable
// → the state attribute): a climate's current_temperature and current_humidity, a humidifier's current_humidity are
// measured in the room it keeps. Its target of the same quantity (temperature, humidity) is a level, its setting,
// never this. A water heater's current_temperature is its water's, not the room's: none. Declared only where its
// state reports it (a thermostat with no sensor of its own has none); the world reads it as the room's where the
// room has no sensor of its own (metis-worlds home: DDevice.Measures).
var roomMeasures = map[string]map[string]string{
	"climate":    {"temperature": "current_temperature", "humidity": "current_humidity"},
	"humidifier": {"humidity": "current_humidity"},
}

// settingDomains: an entity of these domains, of the config category, is a setting of its device.
var settingDomains = []string{"number", "select", "switch"}

// doors: a cover that lets someone in is a door (a lasting deed); the others a shade.
var doors = []string{"garage", "door", "gate"}

// few: a level of more values than this takes any value within its bounds, as far as the world goes.
const few = 64

// Level is a level of a device: the service and field that set it, its bounds, the few values it takes.
type Level struct {
	Service string
	Field   string
	Min     *float64
	Max     *float64
	Takes   []float64
}

// Mode is a mode of a device: the service and field that set it, its options (nil: Home Assistant checks the value).
type Mode struct {
	Service string
	Field   string
	Options []string
}

// Thing is what carrying an order for an entity needs: its domain, kind, levels and modes.
type Thing struct {
	Domain string
	Kind   string // a device's kind, or "setting"
	Levels map[string]Level
	Modes  map[string]Mode
}

// Unmodelled is an entity the world was not told, and why.
type Unmodelled struct {
	Entity string
	Why    string
}

// Home is what a discovery tells: the event's home (its source is the provider's name, hers to give), what carrying
// needs, what was left out.
type Home struct {
	Home       map[string]any
	Things     map[string]Thing
	Unmodelled []Unmodelled
}

func worldKind(dom, class string) string {
	switch dom {
	case "cover":
		if has(doors, class) {
			return "door"
		}
		return "shade"
	case "humidifier":
		if class == "dehumidifier" {
			return "dehumidifier"
		}
		return "humidifier"
	case "media_player":
		return "player"
	case "alarm_control_panel":
		return "alarm"
	case "binary_sensor":
		if class == "window" { // a window's contact: read, never carried (its reading: window_open)
			return "sensor"
		}
		return ""
	}
	if has(homeKinds, dom) {
		return dom
	}
	return ""
}

func has(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func fnum(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

func ptr(v any) *float64 {
	if f, ok := fnum(v); ok {
		return &f
	}
	return nil
}

func round6(f float64) float64 { return math.Round(f*1e6) / 1e6 }

// grid: the values of a level that moves in steps from lo to hi, when they are few; else nil.
func grid(lo, hi, step any) []float64 {
	l, ok1 := fnum(lo)
	h, ok2 := fnum(hi)
	s, ok3 := fnum(step)
	if !ok1 || !ok2 || !ok3 || s <= 0 || (h-l)/s > few {
		return nil
	}
	var out []float64
	for i := 0; i <= int((h-l)/s+1e-9); i++ {
		out = append(out, round6(l+float64(i)*s))
	}
	return out
}

// speeds: a fan's percentages as Home Assistant says them (33, 66, 100 for three), when its speeds are few.
func speeds(step any) []float64 {
	s, ok := fnum(step)
	if !ok || s == 0 {
		return nil
	}
	n := int(math.RoundToEven(100 / s))
	if n <= 0 || n > few {
		return nil
	}
	out := []float64{0}
	for i := 1; i <= n; i++ {
		out = append(out, float64((i*100)/n))
	}
	return out
}

func opts(a map[string]any, k string) []string {
	l, _ := a[k].([]any)
	out := []string{}
	for _, x := range l {
		out = append(out, pyStr(x))
	}
	return out
}

// pyStr: a value as text, as the reference says it.
func pyStr(x any) string {
	switch v := x.(type) {
	case string:
		return v
	case bool:
		if v {
			return "True"
		}
		return "False"
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1e15 {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case nil:
		return "None"
	}
	return ""
}

// features: an entity's capabilities, levels and modes, from its domain and its state's attributes.
func features(dom string, a map[string]any) ([]string, map[string]Level, map[string]Mode) {
	f := 0
	if x, ok := fnum(a["supported_features"]); ok {
		f = int(x)
	}
	caps := map[string]bool{}
	levels, modes := map[string]Level{}, map[string]Mode{}
	level := func(name, service, field string, lo, hi any, takes []float64) {
		levels[name] = Level{Service: service, Field: field, Min: ptr(lo), Max: ptr(hi), Takes: takes}
	}
	mode := func(name, service, field string, options []string) {
		if options == nil || len(options) > 0 {
			modes[name] = Mode{Service: service, Field: field, Options: options}
		}
	}
	switch dom {
	case "light":
		caps["power"] = true
		cm := map[string]bool{}
		for _, m := range opts(a, "supported_color_modes") {
			cm[m] = true
		}
		delete(cm, "onoff")
		if len(cm) > 0 {
			level("brightness", "light.turn_on", "brightness_pct", 0.0, 100.0, nil)
		}
		if cm["rgb"] || cm["rgbw"] || cm["rgbww"] || cm["hs"] || cm["xy"] {
			mode("rgb_color", "light.turn_on", "rgb_color", nil)
		}
		if f&4 != 0 {
			mode("effect", "light.turn_on", "effect", opts(a, "effect_list"))
		}
	case "switch":
		caps["power"] = true
	case "climate":
		if f&(128|256) != 0 {
			caps["power"] = true
		}
		if f&1 != 0 {
			level("temperature", "climate.set_temperature", "temperature", a["min_temp"], a["max_temp"], grid(a["min_temp"], a["max_temp"], a["target_temp_step"]))
		}
		if f&4 != 0 {
			level("humidity", "climate.set_humidity", "humidity", a["min_humidity"], a["max_humidity"], nil)
		}
		mode("hvac_mode", "climate.set_hvac_mode", "hvac_mode", opts(a, "hvac_modes"))
		if f&16 != 0 {
			mode("preset_mode", "climate.set_preset_mode", "preset_mode", opts(a, "preset_modes"))
		}
		if f&8 != 0 {
			mode("fan_mode", "climate.set_fan_mode", "fan_mode", opts(a, "fan_modes"))
		}
		if f&32 != 0 {
			mode("swing_mode", "climate.set_swing_mode", "swing_mode", opts(a, "swing_modes"))
		}
	case "fan":
		caps["power"] = true
		if f&1 != 0 {
			level("percentage", "fan.set_percentage", "percentage", 0.0, 100.0, speeds(a["percentage_step"]))
		}
		if f&8 != 0 {
			mode("preset_mode", "fan.set_preset_mode", "preset_mode", opts(a, "preset_modes"))
		}
		if f&2 != 0 {
			mode("oscillating", "fan.oscillate", "oscillating", []string{"True", "False"})
		}
		if f&4 != 0 {
			mode("direction", "fan.set_direction", "direction", []string{"forward", "reverse"})
		}
	case "humidifier":
		caps["power"] = true
		lo, hi := a["min_humidity"], a["max_humidity"]
		if lo == nil {
			lo = 0.0
		}
		if hi == nil {
			hi = 100.0
		}
		level("humidity", "humidifier.set_humidity", "humidity", lo, hi, nil)
		if f&1 != 0 {
			mode("mode", "humidifier.set_mode", "mode", opts(a, "available_modes"))
		}
	case "cover":
		if f&(1|2) != 0 {
			caps["motion"] = true
		}
		if f&8 != 0 {
			caps["halt"] = true
		}
		if f&4 != 0 {
			level("position", "cover.set_cover_position", "position", 0.0, 100.0, nil)
		}
	case "siren": // SirenEntityFeature: TURN_ON 1, TURN_OFF 2
		if f&3 != 0 {
			caps["power"] = true
		}
	case "alarm_control_panel": // AlarmControlPanelEntityFeature ARM_AWAY 2: on is armed away; disarming every panel has
		if f&2 != 0 {
			caps["power"] = true
		}
	case "water_heater":
		if f&8 != 0 {
			caps["power"] = true
		}
		if f&1 != 0 {
			level("temperature", "water_heater.set_temperature", "temperature", a["min_temp"], a["max_temp"], nil)
		}
		if f&2 != 0 {
			mode("operation_mode", "water_heater.set_operation_mode", "operation_mode", opts(a, "operation_list"))
		}
	case "media_player":
		if f&(128|256) != 0 {
			caps["power"] = true
		}
		if f&(1|16384) != 0 {
			caps["playback"] = true
		}
		if f&4096 != 0 {
			caps["halt"] = true
		}
		if f&4 != 0 {
			level("volume_level", "media_player.volume_set", "volume_level", 0.0, 1.0, nil)
		}
		if f&2048 != 0 {
			mode("source", "media_player.select_source", "source", opts(a, "source_list"))
		}
		if f&65536 != 0 {
			mode("sound_mode", "media_player.select_sound_mode", "sound_mode", opts(a, "sound_mode_list"))
		}
	}
	if len(levels) > 0 {
		caps["level"] = true
	}
	if len(modes) > 0 {
		caps["mode"] = true
	}
	var out []string
	for _, c := range capabilities {
		if caps[c] {
			out = append(out, c)
		}
	}
	return out, levels, modes
}

// an alarm is on in any way armed (arming, pending, triggered too), off disarmed
var offStates = map[string][]string{"climate": {"off"}, "water_heater": {"off"}, "media_player": {"off", "standby"},
	"alarm_control_panel": {"disarmed"}}

// read: how the entity's state is read (the world's DDevice.Read): variable → Home Assistant's state → the value. A
// window's contact reads window_open, the sensor her devices port names (signs(window_open, airing)): on while open.
func read(dom, class string, caps []string) map[string]any {
	out := map[string]any{}
	if dom == "binary_sensor" && class == "window" {
		out["window_open"] = map[string]any{"on": "on", "off": "off"}
	}
	if has(caps, "power") {
		p := map[string]any{"*": "on"}
		offs := offStates[dom]
		if offs == nil {
			offs = []string{"off"}
		}
		for _, s := range offs {
			p[s] = "off"
		}
		out["power"] = p
	}
	if has(caps, "motion") {
		out["motion"] = map[string]any{"open": "open", "opening": "open", "*": "shut"}
	}
	if has(caps, "playback") {
		out["playback"] = map[string]any{"playing": "playing", "paused": "paused", "*": "idle"}
	}
	return out
}

// fromAttr: a level or a mode → the state's attribute it is read from ("": the state). brightness_pct is the
// provider's own (Home Assistant keeps 0..255 and takes a percentage: the plugin tells the percentage, Told).
var fromAttr = map[string]string{"brightness": "brightness_pct", "position": "current_position", "hvac_mode": "", "operation_mode": ""}

func from(name string) string {
	if f, ok := fromAttr[name]; ok {
		return f
	}
	return name
}

// Told: a state as the plugin hands it to the world: a light's brightness also as a percentage (brightness_pct, the
// level's own unit), a truth value as the option Home Assistant's service takes ("True"). nil: as it is.
func Told(st map[string]any) map[string]any {
	a, _ := st["attributes"].(map[string]any)
	if a == nil {
		return nil
	}
	changed := false
	if b, ok := fnum(a["brightness"]); ok && a["brightness"] != nil {
		if _, has := a["brightness_pct"]; !has {
			changed = true
		}
		_ = b
	}
	for _, v := range a {
		if _, ok := v.(bool); ok {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	na := make(map[string]any, len(a)+1)
	for k, v := range a {
		if b, ok := v.(bool); ok {
			v = pyStr(b)
		}
		na[k] = v
	}
	if b, ok := fnum(a["brightness"]); ok {
		if _, has := a["brightness_pct"]; !has {
			na["brightness_pct"] = math.RoundToEven(100 * b / 255)
		}
	}
	out := make(map[string]any, len(st))
	for k, v := range st {
		out[k] = v
	}
	out["attributes"] = na
	return out
}

func domainOf(id string) string { d, _, _ := strings.Cut(id, "."); return d }

// HomeOf: Home Assistant's registries as the world's discovered home.
func HomeOf(reg Registries) Home {
	h := Home{Things: map[string]Thing{}}
	floors := []any{}
	for _, f := range reg.Floors {
		floors = append(floors, map[string]any{"uid": f.ID, "name": f.Name, "words": strs(f.Aliases)})
	}
	rooms := map[string]map[string]any{}
	roomList := []any{}
	for _, a := range reg.Areas {
		r := map[string]any{"uid": a.ID, "name": a.Name, "words": strs(a.Aliases)}
		if a.Floor != "" {
			r["floor"] = a.Floor
		}
		rooms[a.ID] = r
		roomList = append(roomList, r)
	}
	states := map[string]State{}
	for _, s := range reg.States {
		states[s.ID] = s
	}
	devices := map[string]Device{}
	for _, d := range reg.Devices {
		if d.Disabled == "" {
			devices[d.ID] = d
		}
	}
	byDevice := map[string][]Entity{}
	var order []string // the devices in the order their first entity came
	var alone []Entity
	for _, e := range reg.Entities {
		if e.Disabled != "" || e.Hidden != "" {
			continue
		}
		if _, ok := states[e.ID]; !ok {
			h.Unmodelled = append(h.Unmodelled, Unmodelled{e.ID, "no state"})
			continue
		}
		if _, ok := devices[e.Device]; ok {
			if _, seen := byDevice[e.Device]; !seen {
				order = append(order, e.Device)
			}
			byDevice[e.Device] = append(byDevice[e.Device], e)
		} else if e.Device != "" {
			continue // its device is disabled
		} else {
			alone = append(alone, e)
		}
	}
	attrs := func(e Entity) map[string]any {
		a := states[e.ID].Attributes
		if a == nil {
			a = map[string]any{}
		}
		return a
	}
	class := func(e Entity) string { s, _ := attrs(e)["device_class"].(string); return s }
	kind := func(e Entity) string {
		if e.Category != "" {
			return ""
		}
		return worldKind(domainOf(e.ID), class(e))
	}
	ownName := func(e Entity, words string) (string, bool) {
		n, ok := e.Name, e.Name != ""
		if !ok && e.Original != "" {
			n, ok = e.Original, true
		}
		if !ok && !e.HasEntityName {
			if fn, _ := attrs(e)["friendly_name"].(string); fn != "" {
				n, ok = fn, true
			}
		}
		if ok && words != "" && strings.HasPrefix(strings.ToLower(n), strings.ToLower(words)) {
			n = strings.TrimSpace(n[len(words):])
			ok = n != ""
		}
		return n, ok
	}
	reading := func(e Entity, area string) bool {
		r := rooms[area]
		if r == nil {
			return false
		}
		dom, c := domainOf(e.ID), class(e)
		if dom == "binary_sensor" && has(presenceClasses, c) {
			if _, set := r["presence"]; !set {
				r["presence"] = e.ID
			}
			return true
		}
		if dom == "sensor" && airClasses[c] != "" {
			if _, set := r[airClasses[c]]; !set {
				r[airClasses[c]] = e.ID
			}
			return true
		}
		return false
	}
	devList := []any{}
	addDevice := func(e Entity, said, area string) map[string]any {
		k, dom := kind(e), domainOf(e.ID)
		caps, levels, modes := features(dom, attrs(e))
		lv := map[string]any{}
		for n, l := range levels {
			b := map[string]any{"from": from(n)}
			if l.Min != nil {
				b["min"] = *l.Min
			}
			if l.Max != nil {
				b["max"] = *l.Max
			}
			if len(l.Takes) > 0 {
				b["takes"] = floats(l.Takes)
			}
			lv[n] = b
		}
		md := map[string]any{}
		for n, m := range modes {
			o := m.Options
			if o == nil {
				o = []string{}
			}
			md[n] = map[string]any{"options": strs(o), "from": from(n)}
		}
		d := map[string]any{"uid": e.UID, "name": said, "kind": k, "entity": e.ID, "can": strs(caps), "read": read(dom, class(e), caps),
			"levels": lv, "modes": md, "words": []any{}, "settings": []any{}}
		if fn, _ := attrs(e)["friendly_name"].(string); fn != "" {
			d["words"] = []any{fn}
		}
		ms := map[string]any{}
		for q, attr := range roomMeasures[dom] {
			if _, ok := fnum(attrs(e)[attr]); ok {
				ms[q] = attr
			}
		}
		if len(ms) > 0 {
			d["measures"] = ms
		}
		if c := class(e); c != "" { // its device class: with its domain, the label of its kind in her ontology (ha.llp known_as)
			d["device_class"] = c
		}
		if rooms[area] != nil {
			d["room"] = area
		}
		devList = append(devList, d)
		h.Things[e.ID] = Thing{Domain: dom, Kind: k, Levels: levels, Modes: modes}
		return d
	}
	addSetting := func(e Entity, dev map[string]any, label string) {
		dom, a := domainOf(e.ID), attrs(e)
		s := map[string]any{"uid": e.UID, "name": label, "entity": e.ID}
		switch dom {
		case "number":
			if p := ptr(a["min"]); p != nil {
				s["min"] = *p
			}
			if p := ptr(a["max"]); p != nil {
				s["max"] = *p
			}
			if g := grid(a["min"], a["max"], a["step"]); len(g) > 0 {
				s["takes"] = floats(g)
			}
		case "select":
			s["options"] = strs(opts(a, "options"))
		default:
			s["options"] = []any{"on", "off"}
		}
		dev["settings"] = append(dev["settings"].([]any), s)
		h.Things[e.ID] = Thing{Domain: dom, Kind: "setting"}
	}
	for _, did := range order {
		d, es := devices[did], byDevice[did]
		said := d.NameByUser
		if said == "" {
			said = d.Name
		}
		var mains []Entity
		for _, e := range es {
			if kind(e) != "" {
				mains = append(mains, e)
			}
		}
		var first map[string]any
		for _, e := range mains {
			own, ok := ownName(e, said)
			if len(mains) > 1 && !ok && first != nil {
				own, ok = kind(e), true // two main features of one device: the second by its kind
			}
			name := said
			if ok && len(mains) > 1 {
				name = said + " " + own
			}
			area := e.Area
			if area == "" {
				area = d.Area
			}
			dev := addDevice(e, name, area)
			if first == nil {
				first = dev
			}
		}
		for _, e := range es {
			if kind(e) != "" {
				continue
			}
			area := e.Area
			if area == "" {
				area = d.Area
			}
			dom := domainOf(e.ID)
			switch {
			case first != nil && e.Category == "config" && has(settingDomains, dom):
				label, ok := ownName(e, said)
				if !ok {
					label = dom
				}
				addSetting(e, first, label)
			case reading(e, area):
			default:
				why := "no kind of mine for " + dom
				if e.Category != "" {
					why += " (" + e.Category + ")"
				}
				h.Unmodelled = append(h.Unmodelled, Unmodelled{e.ID, why})
			}
		}
	}
	for _, e := range alone {
		switch {
		case kind(e) != "":
			name := e.Name
			if name == "" {
				name = e.Original
			}
			if name == "" {
				name, _ = attrs(e)["friendly_name"].(string)
			}
			if name == "" {
				name = e.ID
			}
			addDevice(e, name, e.Area)
		case reading(e, e.Area):
		default:
			h.Unmodelled = append(h.Unmodelled, Unmodelled{e.ID, "no kind of mine for " + domainOf(e.ID)})
		}
	}
	h.Home = map[string]any{"floors": floors, "rooms": roomList, "devices": devList}
	return h
}

func strs(l []string) []any {
	out := make([]any, 0, len(l))
	for _, s := range l {
		out = append(out, s)
	}
	return out
}

func floats(l []float64) []any {
	out := make([]any, 0, len(l))
	for _, f := range l {
		out = append(out, f)
	}
	return out
}

// Reads: the entities whose states the world reads (each device's, each setting's, each room's readings), sorted.
func (h Home) Reads() []string {
	var out []string
	for e := range h.Things {
		out = append(out, e)
	}
	for _, r := range h.Home["rooms"].([]any) {
		m := r.(map[string]any)
		for _, k := range []string{"presence", "temperature", "humidity"} {
			if s, _ := m[k].(string); s != "" {
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}

// services: an order's act → the service of the entity's own domain that carries it.
var services = map[string]map[string]string{
	"turn_on": {"": "turn_on", "siren": "", "alarm_control_panel": ""}, "turn_off": {"": "turn_off", "siren": "", "alarm_control_panel": ""}, "open": {"": "open_cover"}, "shut": {"": "close_cover"},
	"stop": {"cover": "stop_cover", "media_player": "media_stop"}, "play": {"": "media_play"}, "pause": {"": "media_pause"},
	// a siren's and an alarm's acts are their own (metis-worlds home.Acts): no turn_on reaches either, and they reach
	// nothing else
	"sound": {"siren": "turn_on"}, "silence": {"siren": "turn_off"},
	"arm": {"alarm_control_panel": "alarm_arm_away"}, "disarm": {"alarm_control_panel": "alarm_disarm"},
}

// Carry: an order of the world's as Home Assistant's action: (service, data), or the reason it cannot be carried.
// A setting's or a device's level or mode is checked against its own bounds and options (attrs: the entity's state
// now, for a setting's).
func Carry(t Thing, act, entity, what, value string, attrs map[string]any) (string, map[string]any, string) {
	dom := domainOf(entity)
	if act != "set" {
		s := services[act]
		if s == nil {
			return "", nil, "no act " + act
		}
		v, ok := s[dom]
		if !ok {
			v, ok = s[""]
		}
		if !ok || v == "" { // "": the domain's acts are its own, and this is not one (a siren's, an alarm's)
			return "", nil, act + " is not " + dom + "'s"
		}
		return dom + "." + v, map[string]any{}, ""
	}
	if t.Kind == "setting" {
		switch dom {
		case "number":
			v, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return "", nil, "a number"
			}
			lo, okl := fnum(attrs["min"])
			hi, okh := fnum(attrs["max"])
			if (okl && v < lo) || (okh && v > hi) {
				return "", nil, "between " + pyStr(attrs["min"]) + " and " + pyStr(attrs["max"])
			}
			return "number.set_value", map[string]any{"value": v}, ""
		case "select":
			if !has(opts(attrs, "options"), value) {
				return "", nil, "one of " + strings.Join(opts(attrs, "options"), ", ")
			}
			return "select.select_option", map[string]any{"option": value}, ""
		case "switch":
			if value != "on" && value != "off" {
				return "", nil, "on or off"
			}
			return "switch.turn_" + value, map[string]any{}, ""
		}
		return "", nil, "no setting of mine"
	}
	if l, ok := t.Levels[what]; ok {
		v, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return "", nil, what + " is a number"
		}
		if (l.Min != nil && v < *l.Min) || (l.Max != nil && v > *l.Max) {
			return "", nil, what + " is between " + pyStr(fptr(l.Min)) + " and " + pyStr(fptr(l.Max))
		}
		return l.Service, map[string]any{l.Field: v}, ""
	}
	if m, ok := t.Modes[what]; ok {
		if m.Options != nil && !has(m.Options, value) {
			return "", nil, what + " is one of " + strings.Join(m.Options, ", ")
		}
		var v any = value
		if len(m.Options) == 2 && m.Options[0] == "True" && m.Options[1] == "False" {
			v = value == "True"
		}
		return m.Service, map[string]any{m.Field: v}, ""
	}
	return "", nil, entity + " has no " + what
}

func fptr(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
