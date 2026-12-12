package hamod

import (
	"strconv"
	"strings"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// ha_device: Home Assistant's devices that her own domains do not cover, for her tasks (UNVALIDATED: written
// 2026-12-12 for HomeBench, the user: "map generic devices to Home Assistant's MCP and let it do the magic"; "check
// standard device and sensor ontologies; if one exists, extend it in the plugin"). Each action is a deed on a class:
// her ontology's where it has the word (ontology/classes, SAREF's device function; ontology/meaning/BRIDGES.md, Matter's
// clusters and Google Home's traits → a deed on a class), the plugin's own where it has not (ontology.yaml classes:
// humidifying, purifying, scenting, water_heating: "literally Home Assistant devices", the user), each under one of
// hers. ontology.yaml ties every action, so her rules judge it before this runs (nina-live app/adapter.go); a value
// not here is refused here, never called.
//
// What a device is, Home Assistant's own model tells (its developer docs: core/entities, core/integrations/
// device-registry, architecture/core/registries): the entity's domain, its device class, its modes, and its device's
// model in the device registry. So an action reaches only its own kind: a garage door is never "shading", a
// humidifier never "dehumidifying", an air purifier never a fan's "airing", a climate that cannot cool never
// "cooling", and one that can is the air conditioner, never a "heating". A device that is hers (her map's lights,
// units and TVs) is refused for what her own cards do, so nothing has two names (the user, 2026-12-11: no double
// aliasing): her lights card turns a light on and off; its brightness and colour are this tool's.
//
// Over Home Assistant's own MCP server (its token): search__search (the entity by its name),
// homeassistant__render_template (what it is) and homeassistant__call_action (the service on that one entity). Not on
// Pascal: Home Assistant brings no devices there (the home-providers decision, 2026-12-11); the HomeBench harness's.

// kind is what an action's entity must be, beside its domain: a device class among some, an HVAC mode it has or has
// not, a word its device's model has or has not.
type kind struct {
	classes        []string
	mode, noMode   string
	model, noModel []string
}

// devAct is one action: the domain it acts in, the service and data the arguments make, what the entity must be, the
// entity's name after the device's (a setting's entity: the diffuser's intensity), and whether her own cards do it
// on a device of hers.
type devAct struct {
	domain string
	call   func(a map[string]any) (service string, data map[string]any, why string)
	is     kind
	part   func(a map[string]any) string
	hers   bool
}

// svc: a service with no data.
func svc(name string) func(map[string]any) (string, map[string]any, string) {
	return func(map[string]any) (string, map[string]any, string) { return name, map[string]any{}, "" }
}

// num1: a service with one numeric argument, required (scaled: its value times it).
func num1(name, arg, key string, scale float64) func(map[string]any) (string, map[string]any, string) {
	return func(a map[string]any) (string, map[string]any, string) {
		v, ok := jx.Num(a, arg)
		if !ok {
			return "", nil, arg + ": a number"
		}
		return name, obj(key, v*scale), ""
	}
}

// oneOf: the first of several arguments given picks the service ({arg, service, key}; a numeric argument's key is
// marked with a leading #).
func oneOf(choices ...[3]string) func(map[string]any) (string, map[string]any, string) {
	return func(a map[string]any) (string, map[string]any, string) {
		var names []string
		for _, c := range choices {
			names = append(names, c[0])
			if key, isNum := strings.CutPrefix(c[2], "#"); isNum {
				if v, ok := jx.Num(a, c[0]); ok {
					return c[1], obj(key, v), ""
				}
			} else if s := strArg(a, c[0]); s != "" {
				return c[1], obj(c[2], s), ""
			}
		}
		return "", nil, "one of " + strings.Join(names, ", ")
	}
}

var (
	shades     = kind{classes: []string{"curtain", "blind", "shade", "shutter", "awning"}}
	doors      = kind{classes: []string{"garage", "door", "gate"}}
	cools      = kind{mode: "cool"}                  // an air conditioner: it can cool
	heats      = kind{mode: "heat", noMode: "cool"}  // a heater: it heats, and cannot cool
	fans       = kind{noModel: []string{"purifier"}} // a fan, not an air purifier
	purifiers  = kind{model: []string{"purifier"}}   // a fan whose device is an air purifier
	diffusers  = kind{model: []string{"diffuser", "aroma"}}
	humidifies = kind{classes: []string{"humidifier"}}
	dries      = kind{classes: []string{"dehumidifier"}}
)

var devActs = map[string]devAct{
	"light_on":  {domain: "light", call: svc("turn_on"), hers: true},
	"light_off": {domain: "light", call: svc("turn_off"), hers: true},
	"light_set": {domain: "light", call: func(a map[string]any) (string, map[string]any, string) {
		d := map[string]any{}
		if v, ok := jx.Num(a, "brightness"); ok {
			d["brightness_pct"] = v
		}
		if c := strArg(a, "color"); c != "" {
			d["color_name"] = c
		}
		if len(d) == 0 {
			return "", nil, "light_set: brightness (0-100) or color"
		}
		return "turn_on", d, ""
	}},
	"cooling_on":      {domain: "climate", call: svc("turn_on"), is: cools},
	"cooling_off":     {domain: "climate", call: svc("turn_off"), is: cools},
	"cooling_set":     {domain: "climate", call: climateSet, is: cools},
	"heating_on":      {domain: "climate", call: svc("turn_on"), is: heats},
	"heating_off":     {domain: "climate", call: svc("turn_off"), is: heats},
	"heating_set":     {domain: "climate", call: climateSet, is: heats},
	"temperature_set": {domain: "climate", call: num1("set_temperature", "temperature", "temperature", 1)},
	"fan_on":          {domain: "fan", call: svc("turn_on"), is: fans, hers: true},
	"fan_off":         {domain: "fan", call: svc("turn_off"), is: fans, hers: true},
	"fan_set":         {domain: "fan", call: num1("set_percentage", "speed", "percentage", 1), is: fans, hers: true},
	"purifier_on":     {domain: "fan", call: svc("turn_on"), is: purifiers},
	"purifier_off":    {domain: "fan", call: svc("turn_off"), is: purifiers},
	"purifier_set": {domain: "fan", is: purifiers,
		call: oneOf([3]string{"speed", "set_percentage", "#percentage"}, [3]string{"mode", "set_preset_mode", "preset_mode"})},
	"dehumidifier_on":  {domain: "humidifier", call: svc("turn_on"), is: dries},
	"dehumidifier_off": {domain: "humidifier", call: svc("turn_off"), is: dries},
	"dehumidifier_set": {domain: "humidifier", call: oneOf([3]string{"mode", "set_mode", "mode"}), is: dries},
	"humidifier_on":    {domain: "humidifier", call: svc("turn_on"), is: humidifies},
	"humidifier_off":   {domain: "humidifier", call: svc("turn_off"), is: humidifies},
	"humidifier_set":   {domain: "humidifier", call: oneOf([3]string{"mode", "set_mode", "mode"}), is: humidifies},
	"humidity_set":     {domain: "humidifier", call: num1("set_humidity", "humidity", "humidity", 1)},
	"shade_open":       {domain: "cover", call: svc("open_cover"), is: shades},
	"shade_close":      {domain: "cover", call: svc("close_cover"), is: shades},
	"shade_set":        {domain: "cover", call: num1("set_cover_position", "position", "position", 1), is: shades},
	"door_open":        {domain: "cover", call: svc("open_cover"), is: doors},
	"door_shut":        {domain: "cover", call: svc("close_cover"), is: doors},
	"water_on":         {domain: "water_heater", call: svc("turn_on")},
	"water_off":        {domain: "water_heater", call: svc("turn_off")},
	"water_set": {domain: "water_heater",
		call: oneOf([3]string{"temperature", "set_temperature", "#temperature"}, [3]string{"mode", "set_operation_mode", "operation_mode"})},
	"scent_on":  {domain: "switch", call: svc("turn_on"), is: diffusers},
	"scent_off": {domain: "switch", call: svc("turn_off"), is: diffusers},
	"scent_set": {domain: "number", is: diffusers, // a diffuser's setting is its own entity: "<device> Intensity"
		call: func(a map[string]any) (string, map[string]any, string) {
			for _, k := range []string{"intensity", "interval"} {
				if v, ok := jx.Num(a, k); ok {
					return "set_value", obj("value", v), ""
				}
			}
			return "", nil, "scent_set: intensity or interval"
		},
		part: func(a map[string]any) string {
			if _, ok := jx.Num(a, "intensity"); ok {
				return "intensity"
			}
			return "interval"
		}},
	"media_play":   {domain: "media_player", call: svc("media_play"), hers: true},
	"media_pause":  {domain: "media_player", call: svc("media_pause"), hers: true},
	"media_resume": {domain: "media_player", call: svc("media_play"), hers: true},
	"media_stop":   {domain: "media_player", call: svc("media_stop"), hers: true},
	"volume_set":   {domain: "media_player", call: num1("volume_set", "volume", "volume_level", 0.01), hers: true},
}

// climateSet: cooling_set and heating_set, one of mode, fan_speed, swing per call.
var climateSet = oneOf([3]string{"mode", "set_hvac_mode", "hvac_mode"}, [3]string{"fan_speed", "set_fan_mode", "fan_mode"},
	[3]string{"swing", "set_swing_mode", "swing_mode"})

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

// what: an entity's device class, its HVAC modes and its device's model, as Home Assistant has them.
type what struct {
	class string
	modes []string
	model string
}

func (p *P) whatIs(id string) (what, string) {
	st, text := p.mcpCall("assist", "homeassistant__render_template", obj("template",
		"{{ {'c': state_attr('"+id+"', 'device_class') or '', 'h': state_attr('"+id+"', 'hvac_modes') or [], "+
			"'m': device_attr(device_id('"+id+"'), 'model') or ''} | tojson }}"))
	if st != "done" {
		return what{}, text
	}
	v, err := jx.Decode([]byte(text))
	if err != nil {
		return what{}, "Home Assistant's template: " + err.Error()
	}
	inner := jx.Obj(v)
	if r, ok := inner["result"].(string); ok { // the server's answer wraps the rendered text
		if w, err := jx.Decode([]byte(r)); err == nil {
			inner = jx.Obj(w)
		}
	}
	w := what{class: jx.Str(inner, "c"), model: jx.Str(inner, "m")}
	for _, m := range jx.Arr(inner["h"]) {
		if s, ok := m.(string); ok {
			w.modes = append(w.modes, s)
		}
	}
	return w, ""
}

// fits: whether w is of kind k, and if not, the words why.
func (k kind) fits(w what) (bool, string) {
	has := func(l []string, s string) bool {
		for _, x := range l {
			if x == s {
				return true
			}
		}
		return false
	}
	words := func(l []string) bool {
		m := strings.ToLower(w.model)
		for _, x := range l {
			if strings.Contains(m, x) {
				return true
			}
		}
		return false
	}
	switch {
	case k.classes != nil && !has(k.classes, w.class):
		c := w.class
		if c == "" {
			c = "none"
		}
		return false, "its device class is " + c + ", not " + strings.Join(k.classes, " or ")
	case k.mode != "" && !has(w.modes, k.mode):
		return false, "it has no " + k.mode + " mode"
	case k.noMode != "" && has(w.modes, k.noMode):
		return false, "it has a " + k.noMode + " mode: it is the other kind"
	case k.model != nil && !words(k.model):
		return false, "its device (" + w.model + ") is not a " + strings.Join(k.model, " or ")
	case k.noModel != nil && words(k.noModel):
		return false, "its device is a " + w.model
	}
	return true, ""
}

// hersHas: entity id is one of her map's (a light, a unit or a TV her own cards act on).
func (p *P) hersHas(id string) bool {
	if p.dev == nil {
		return false
	}
	for _, m := range []map[string]string{p.dev.lights, p.dev.tvs} {
		for _, e := range m {
			if e == id {
				return true
			}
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
	service, data, why := act.call(a)
	if why != "" {
		return "error", action + ": " + why
	}
	if act.part != nil {
		name += " " + act.part(a)
	}
	id, why := p.findEntity(act.domain, name)
	if why != "" {
		return "error", why
	}
	if act.hers && p.hersHas(id) {
		return "error", name + " is one of hers: her own home card does " + action + " on it, not this tool"
	}
	if act.is.classes != nil || act.is.mode != "" || act.is.noMode != "" || act.is.model != nil || act.is.noModel != nil {
		w, why := p.whatIs(id)
		if why != "" {
			return "error", why
		}
		if ok, why := act.is.fits(w); !ok {
			return "error", name + " is not one " + action + " is for: " + why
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
