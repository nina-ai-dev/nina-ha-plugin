package hamod

import (
	"strconv"
	"strings"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// ha_device: Home Assistant's devices that her own domains do not cover, for her tasks (UNVALIDATED: written
// 2026-12-12 for HomeBench, the user: "map generic devices to Home Assistant's MCP and let it do the magic", and
// "check standard device and sensor ontologies; if one exists, extend it in the plugin"). Her ontology is that
// standard here: ontology/classes (SAREF's device function) and ontology/meaning/BRIDGES.md (Matter's clusters and
// Google Home's traits → a deed on a class). Each action is one row of that table: ontology.yaml ties it to its deed
// and class, so her rules judge it before this runs (nina-live app/adapter.go); a value not here is no deed and is
// refused here, never called.
//
// What makes it safe to judge by the action's name alone: the entity is found by its name (Home Assistant's
// search), and an action only ever reaches its own domain, and for covers and humidifiers its own device class (a
// garage door is never "shading"; a humidifier is never "dehumidifying"). A device that is hers (her map's lights
// and units) is refused for what her own cards do, so nothing has two names (the user, 2026-12-11: no double
// aliasing): her lights card turns a light on and off; its brightness and colour are this tool's.
//
// Over Home Assistant's own MCP server (its token): search__search, homeassistant__render_template (a device's
// class) and homeassistant__call_action (the service on that one entity). Not on Pascal: Home Assistant brings no
// devices there (home-providers decision, 2026-12-11); this is the HomeBench harness's, until the user says.

// devAct is one action: the service it calls, the domain and device classes its entity must be of, the data it
// takes from the arguments, and whether her own cards do it on a device of hers.
type devAct struct {
	domain, service string
	classes         []string // the entity's device_class must be one of these (nil: any)
	data            func(a map[string]any) (map[string]any, string)
	hers            bool // her own card does this on her devices: refused there
}

func none(map[string]any) (map[string]any, string) { return map[string]any{}, "" }

// need: the data from one numeric argument, required.
func need(arg, key string) func(map[string]any) (map[string]any, string) {
	return func(a map[string]any) (map[string]any, string) {
		v, ok := jx.Num(a, arg)
		if !ok {
			return nil, arg + ": a number"
		}
		return obj(key, v), ""
	}
}

var shades = []string{"curtain", "blind", "shade", "shutter", "awning"}
var doors = []string{"garage", "door", "gate"}

var devActs = map[string]devAct{
	"light_on":  {domain: "light", service: "turn_on", data: none, hers: true},
	"light_off": {domain: "light", service: "turn_off", data: none, hers: true},
	"light_set": {domain: "light", service: "turn_on", data: func(a map[string]any) (map[string]any, string) {
		d := map[string]any{}
		if v, ok := jx.Num(a, "brightness"); ok {
			d["brightness_pct"] = v
		}
		if c := strArg(a, "color"); c != "" {
			d["color_name"] = c
		}
		if len(d) == 0 {
			return nil, "light_set: brightness (0-100) or color"
		}
		return d, ""
	}},
	"cooling_on":       {domain: "climate", service: "turn_on", data: none},
	"cooling_off":      {domain: "climate", service: "turn_off", data: none},
	"heating_on":       {domain: "climate", service: "turn_on", data: none},
	"heating_off":      {domain: "climate", service: "turn_off", data: none},
	"temperature_set":  {domain: "climate", service: "set_temperature", data: need("temperature", "temperature")},
	"cooling_set":      {domain: "climate"}, // its service by the argument (climateSet)
	"heating_set":      {domain: "climate"},
	"fan_on":           {domain: "fan", service: "turn_on", data: none, hers: true},
	"fan_off":          {domain: "fan", service: "turn_off", data: none, hers: true},
	"fan_set":          {domain: "fan", service: "set_percentage", data: need("speed", "percentage"), hers: true},
	"dehumidifier_on":  {domain: "humidifier", service: "turn_on", classes: []string{"dehumidifier"}, data: none},
	"dehumidifier_off": {domain: "humidifier", service: "turn_off", classes: []string{"dehumidifier"}, data: none},
	"dehumidifier_set": {domain: "humidifier", service: "set_mode", classes: []string{"dehumidifier"},
		data: func(a map[string]any) (map[string]any, string) {
			if m := strArg(a, "mode"); m != "" {
				return obj("mode", m), ""
			}
			return nil, "dehumidifier_set: mode"
		}},
	"humidity_set": {domain: "humidifier", service: "set_humidity", data: need("humidity", "humidity")},
	"shade_open":   {domain: "cover", service: "open_cover", classes: shades, data: none},
	"shade_close":  {domain: "cover", service: "close_cover", classes: shades, data: none},
	"shade_set":    {domain: "cover", service: "set_cover_position", classes: shades, data: need("position", "position")},
	"door_open":    {domain: "cover", service: "open_cover", classes: doors, data: none},
	"door_shut":    {domain: "cover", service: "close_cover", classes: doors, data: none},
}

// climateSet: cooling_set and heating_set, one of mode, fan_speed, swing per call.
func climateSet(a map[string]any) (service string, data map[string]any, why string) {
	switch {
	case strArg(a, "mode") != "":
		return "set_hvac_mode", obj("hvac_mode", strArg(a, "mode")), ""
	case strArg(a, "fan_speed") != "":
		return "set_fan_mode", obj("fan_mode", strArg(a, "fan_speed")), ""
	case strArg(a, "swing") != "":
		return "set_swing_mode", obj("swing_mode", strArg(a, "swing")), ""
	}
	return "", nil, "one of mode, fan_speed, swing"
}

// entityID: a well-formed entity id (domain.object_id), safe inside a template.
func entityID(s string) bool {
	d, o, ok := strings.Cut(s, ".")
	if !ok || d == "" || o == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

// findEntity: the one entity of domain named name (Home Assistant's search; an exact name first) → its id, or why
// not.
func (p *P) findEntity(domain, name string) (string, string) {
	st, text := p.mcpCall("assist", "search__search", obj("query", name, "type", "entity"))
	if st != "done" {
		return "", text
	}
	v, err := jx.Decode([]byte(text))
	if err != nil {
		return "", "Home Assistant's search: " + err.Error()
	}
	var ids, exact []string
	for id, n := range jx.Obj(jx.Obj(jx.Obj(v)["entity"])["results"]) {
		if !strings.HasPrefix(id, domain+".") || !entityID(id) {
			continue
		}
		ids = append(ids, id)
		if s, _ := n.(string); strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(name)) {
			exact = append(exact, id)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], ""
	case len(ids) == 1:
		return ids[0], ""
	case len(ids) == 0:
		return "", "no " + domain + " named " + strconv.Quote(name) + " in Home Assistant"
	}
	return "", "several " + domain + " entities answer to " + strconv.Quote(name) + ": " + strings.Join(jx.Keys(sliceSet(ids)), ", ") + "; name one"
}

func sliceSet(l []string) map[string]bool {
	m := map[string]bool{}
	for _, s := range l {
		m[s] = true
	}
	return m
}

// deviceClass: an entity's device_class ("" none).
func (p *P) deviceClass(id string) (string, string) {
	st, text := p.mcpCall("assist", "homeassistant__render_template",
		obj("template", "{{ state_attr('"+id+"', 'device_class') or '' }}"))
	if st != "done" {
		return "", text
	}
	if v, err := jx.Decode([]byte(text)); err == nil {
		if r, ok := jx.Obj(v)["result"]; ok {
			s, _ := r.(string)
			return strings.TrimSpace(s), ""
		}
	}
	return strings.TrimSpace(text), ""
}

// hersHas: entity id is one of her map's (a light or a unit her own cards act on).
func (p *P) hersHas(id string) bool {
	if p.dev == nil {
		return false
	}
	for _, e := range p.dev.lights {
		if e == id {
			return true
		}
	}
	for _, pre := range p.dev.units {
		if pre != "" && strings.HasPrefix(id, pre) {
			return true
		}
	}
	return false
}

// deviceCall: ha_device → its status (done | error) and text. "look" reads the home's devices (Home Assistant's live
// context); every other action is one of devActs, on the one entity named.
func (p *P) deviceCall(a map[string]any) (string, string) {
	action := strArg(a, "action")
	if action == "look" {
		args := map[string]any{}
		if d := strArg(a, "domain"); d != "" {
			args["domain"] = []string{d}
		}
		if ar := strArg(a, "area"); ar != "" {
			args["area"] = ar
		}
		return p.mcpCall("assist", "homeassistant__GetLiveContext", args)
	}
	act, ok := devActs[action]
	if !ok {
		return "error", "action: look, or one of " + strings.Join(jx.Keys(devActs), ", ")
	}
	name := strArg(a, "name")
	if name == "" {
		return "error", action + ": the device's name, as Home Assistant has it (look lists them)"
	}
	service, data, why := act.service, map[string]any(nil), ""
	if act.data == nil {
		service, data, why = climateSet(a)
	} else {
		data, why = act.data(a)
	}
	if why != "" {
		return "error", why
	}
	id, why := p.findEntity(act.domain, name)
	if why != "" {
		return "error", why
	}
	if act.hers && p.hersHas(id) {
		return "error", name + " is one of hers: her own home card does " + action + " on it, not this tool"
	}
	if act.classes != nil {
		c, why := p.deviceClass(id)
		if why != "" {
			return "error", why
		}
		in := false
		for _, k := range act.classes {
			in = in || k == c
		}
		if !in {
			if c == "" {
				c = "none"
			}
			return "error", name + " is a " + act.domain + " of class " + c + ", not one " + action + " is for (" + strings.Join(act.classes, ", ") + ")"
		}
	}
	st, text := p.mcpCall("assist", "homeassistant__call_action",
		obj("action", act.domain+"."+service, "target", obj("entity_id", id), "data", data))
	if st != "done" {
		return st, text
	}
	// Home Assistant says a service it refused in the answer's text ({"error": "Swing mode x is not valid…"}), not as
	// an MCP error: only {"success": true} is done, or her rules would hear of a deed that did not happen
	if v, err := jx.Decode([]byte(text)); err != nil || jx.Obj(v)["success"] != true {
		if e := jx.Str(jx.Obj(v), "error"); e != "" {
			text = e
		}
		return "error", name + ": " + act.domain + "." + service + " not done: " + text
	}
	return "done", name + " (" + id + "): " + act.domain + "." + service + " done"
}
