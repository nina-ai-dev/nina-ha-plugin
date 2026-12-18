package hamod

import (
	"errors"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// device carries the home's rules' commands to Home Assistant's services (hass.Device): the lights and the TV by
// their entities, the Prana units by their prefixes (the home's map). The Prana units, learnt on Pascal (2026-11-22):
//   - one fan per call, never both in one; a dropped call is tried once more (at once: a module does not sleep; the
//     process waited a second);
//   - a preset (night, boost) is the unit's switch: set once, through the supply fan;
//   - normal: Home Assistant can set a preset but not clear one; a stop clears it, so off, on;
//   - a boost goes back to normal after BoostMax (her ticks): boost air is cold air. Its end is on her clock (the
//     ticks'), and only while the unit still boosts: a person who has set it otherwise since (its remote, its own
//     app) owns it, and it is left as they set it.
type device struct {
	lights, tvs map[string]string // role → entity ("" none)
	units       map[string]string // role → prefix
	boostMax    time.Duration
	boost       map[string]time.Time // a unit's boost's end
	at          time.Time            // her clock at the last tick (zero before one): the boost's end is counted on it
}

func newDevice(m map[string]any, boostMax time.Duration) *device {
	d := &device{lights: map[string]string{}, tvs: map[string]string{}, units: map[string]string{}, boostMax: boostMax,
		boost: map[string]time.Time{}}
	for role, v := range jx.Obj(m["lights"]) {
		d.lights[role] = str(jx.Obj(v), "entity")
	}
	for role, v := range jx.Obj(m["tvs"]) {
		d.tvs[role] = str(jx.Obj(v), "entity")
	}
	for role, v := range jx.Obj(m["units"]) {
		d.units[role] = str(jx.Obj(v), "prefix")
	}
	return d
}

var errNoEntity = errors.New("no entity")

// Do is one command: kind light | tv | unit, the role (l1, t1, u2), the op and its value → whether Home Assistant
// took it.
func (d *device) Do(p *P, kind, role, op string, value any) bool {
	err := d.do(p, kind, role, op, value)
	if err != nil {
		if err != errNoEntity {
			p.logf("[hass] ", kind, " ", role, " ", op, ": ", err.Error())
		}
		return false
	}
	return true
}

func (d *device) do(p *P, kind, role, op string, value any) error {
	switch kind {
	case "light", "tv":
		e := d.lights[role]
		if kind == "tv" {
			e = d.tvs[role]
		}
		if e == "" {
			return errNoEntity
		}
		svc := map[string]string{"on": "turn_on", "off": "turn_off", "louder": "volume_up", "quieter": "volume_down"}[op]
		if svc == "" {
			return errors.New("no " + kind + " op " + quote(op))
		}
		dom, _, _ := strings.Cut(e, ".")
		return p.callService(dom, svc, obj("entity_id", e))
	case "unit":
		prefix := d.units[role]
		if prefix == "" {
			return errNoEntity
		}
		sup, ext := "fan."+prefix+"_supply_fan", "fan."+prefix+"_extract_fan"
		fan := func(svc, e string, extra map[string]any) error {
			body := obj("entity_id", e)
			for k, v := range extra {
				body[k] = v
			}
			err := p.callService("fan", svc, body)
			if err != nil {
				p.logf("[hass] ", svc, " ", e, ": ", err.Error(), "; once more")
				err = p.callService("fan", svc, body)
			}
			return err
		}
		both := func(svc string) error {
			if err := fan(svc, sup, nil); err != nil {
				return err
			}
			return fan(svc, ext, nil)
		}
		switch op {
		case "on", "off":
			delete(d.boost, role)
			return both("turn_" + op)
		case "preset":
			if v, _ := value.(string); v == "night" || v == "boost" {
				if err := fan("set_preset_mode", sup, obj("preset_mode", v)); err != nil {
					return err
				}
				if v == "boost" && d.boostMax > 0 {
					at := d.at
					if at.IsZero() {
						at = p.now()
					}
					d.boost[role] = at.Add(d.boostMax)
				} else {
					delete(d.boost, role)
				}
				return nil
			}
			delete(d.boost, role)
			if err := both("turn_off"); err != nil {
				return err
			}
			return both("turn_on")
		case "heater", "winter":
			on, _ := value.(bool)
			svc := "turn_off"
			if on {
				svc = "turn_on"
			}
			return p.callService("switch", svc, obj("entity_id", "switch."+prefix+"_"+op))
		}
		return errors.New("no unit op " + quote(op))
	}
	return errors.New("no device kind " + quote(kind))
}

// tick: a boost at its end goes back to normal, if the unit still boosts. A unit that cannot be read is set back as
// before (boost air is cold air).
func (d *device) tick(p *P, now time.Time) {
	d.at = now
	for _, role := range jx.Keys(d.boost) {
		if !now.Before(d.boost[role]) {
			delete(d.boost, role)
			if st, a, err := p.getState("fan." + d.units[role] + "_supply_fan"); err == nil && (st != "on" || str(a, "preset_mode") != "boost") {
				p.logf("[hass] ", role, ": boost for ", d.boostMax.String(), ": set otherwise since (", st, ", ", str(a, "preset_mode"), "), left as it is")
				continue
			}
			p.logf("[hass] ", role, ": boost for ", d.boostMax.String(), ": back to normal")
			d.Do(p, "unit", role, "preset", "normal")
		}
	}
}

// radar: a radar's sensor (sensor.nina_viewer: the Pi's LD2410C), presence and distance, every 2 s (ha.Radar), in the
// background.
type radar struct {
	at     time.Time
	asking bool
	last   string
	stale  bool
}

func (r *radar) tick(p *P, now time.Time) {
	if p.cfg.Radar == "" || r.asking || now.Sub(r.at) < 2*time.Second {
		return
	}
	r.at, r.asking = now, true
	gen := p.gen
	p.restStart("GET", "/api/states/"+p.cfg.Radar, nil, func(_ int, b []byte, err error) {
		if gen != p.gen {
			return
		}
		r.asking = false
		if err != nil {
			return // no radar yet
		}
		st, err := jx.DecodeObject(b)
		if err != nil {
			return
		}
		// a reading that has not changed in 10 min is a radar gone (its Pi off): nobody, not a person held at its last
		// distance (2026-11-26: 0.54 m from the day before capped her bubble)
		updated := str(st, "last_updated")
		if t, err := time.Parse(time.RFC3339Nano, updated); err == nil && p.now().Sub(t) > 10*time.Minute {
			if !r.stale {
				r.stale = true
				p.tell("home_presence", obj("presence", presence{}))
			}
			return
		}
		if updated == r.last {
			return
		}
		r.last, r.stale = updated, false
		a := jx.Obj(st["attributes"])
		pr := presence{Present: str(st, "state") == "present"}
		pr.Distance, _ = jx.Num(a, "distance")
		pr.Near, _ = jx.Bool(a, "near")
		pr.InReach, _ = jx.Bool(a, "in_reach")
		pr.Trend = str(a, "trend")
		p.tell("home_presence", obj("presence", pr))
	})
}

// presence is someone in front of the screen as a radar's sensor says (her core.Presence's fields; ha.Presence's JSON).
type presence struct {
	Present, Near, InReach bool
	Distance               float64
	Trend                  string
}

func (pr presence) AppendJSON(b []byte, html bool) []byte {
	bl := func(b []byte, k string, v bool) []byte { return jx.Append(append(b, k...), v, html) }
	b = bl(b, `{"Present":`, pr.Present)
	b = bl(b, `,"Near":`, pr.Near)
	b = bl(b, `,"InReach":`, pr.InReach)
	b = jx.AppendFloat(append(b, `,"Distance":`...), pr.Distance, 64)
	return append(jx.AppendString(append(b, `,"Trend":`...), pr.Trend, html), '}')
}
