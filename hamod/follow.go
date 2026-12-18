package hamod

import (
	"strconv"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// follow keeps her world fed from Home Assistant (hass.Client.Follow): its websocket, pushed to Recv; auth,
// state_changed subscribed, all its states once (its REST API) and the home's location, then each change as an
// ha_state reading; a lost connection is a feed_down reading, then a new one after a wait (1 s, doubling to 30 s; 1 s
// again after a minute up); a refused token stops it.
type follow struct {
	sock    uint32
	on      bool // wired: it should be connected
	stopped bool // the token refused
	authed  bool
	lost    bool      // it was connected and lost the connection: a rediscovery is asked when it is back
	up      time.Time // connected since
	wait    time.Duration
	next    time.Time // when to connect again
}

func (f *follow) open(p *P) {
	f.on = true
	id, err := p.H.SockOpen([]byte(wsURL(p.cfg.URL) + "\n\nText: yes\n")) // text frames only (wire.go's dial)
	if err != nil {
		f.down(p, err.Error())
		return
	}
	f.sock, f.authed, f.up = id, false, p.now()
}

// stop: its readings end (the home wired again).
func (f *follow) stop(p *P) {
	if f.sock != 0 {
		p.H.SockClose(f.sock)
	}
	*f = follow{}
}

func (f *follow) tick(p *P, now time.Time) {
	if f.on && !f.stopped && f.sock == 0 && !now.Before(f.next) {
		f.open(p)
	}
}

// down: the connection lost (why): a feed_down reading, and the next try after its wait.
func (f *follow) down(p *P, why string) {
	if f.sock != 0 {
		p.H.SockClose(f.sock)
	}
	f.sock = 0
	f.lost = f.lost || f.authed
	p.reading("feed_down", nil)
	if f.stopped {
		return
	}
	p.noAnswer() // its link (health.go)
	now := p.now()
	if f.wait == 0 || !f.up.IsZero() && now.Sub(f.up) > time.Minute {
		f.wait = time.Second
	}
	f.up = time.Time{}
	p.logf("[hass] ", why, "; again in ", strconv.Itoa(int(f.wait/time.Second)), " s")
	f.next = now.Add(f.wait)
	if f.wait *= 2; f.wait > 30*time.Second {
		f.wait = 30 * time.Second
	}
}

func (f *follow) recv(p *P, kind int, b []byte) {
	switch kind {
	case KindClosed:
		f.sock = 0
		f.down(p, "Home Assistant's websocket: "+string(b))
		return
	case KindRefused:
		p.logf("[hass] a message not taken: ", string(b))
		return
	case KindOpen:
		return
	}
	t, _ := jx.Field(b, "type")
	switch string(t) {
	case `"auth_required"`:
		p.H.SockSend(f.sock, jx.Marshal(obj("type", "auth", "access_token", p.cfg.Token)))
	case `"auth_ok"`:
		f.authed = true
		if f.lost { // back after a loss (Home Assistant restarted, as a rule): its devices may have changed
			f.lost = false
			p.tell("home_rediscover", obj("why", "Home Assistant is back"))
		}
		p.reached() // its link (health.go)
		ver := ""
		if v, ok := jx.Field(b, "ha_version"); ok {
			s, _ := jx.Decode(v)
			ver, _ = s.(string)
		}
		p.H.SockSend(f.sock, jx.Marshal(obj("id", 2, "type", "subscribe_events", "event_type", "state_changed")))
		p.logf("[hass] connected to ", p.cfg.URL, " (Home Assistant ", ver, ")")
		p.states()
	case `"auth_invalid"`:
		msg := ""
		if m, err := jx.DecodeObject(b); err == nil {
			msg = str(m, "message")
		}
		f.stopped = true
		f.down(p, "")
		p.refusedToken() // its link (health.go)
		p.logf("nina-ha: Home Assistant's changes: Home Assistant refused the token: ", msg, ": her world gets no readings")
	case `"event"`:
		if st, ok := jx.Field(b, "event", "data", "new_state"); ok && string(st) != "null" {
			p.stateChanged(st)
		}
	}
}

// states: all of Home Assistant's states, then where the home is, each a reading (the process's get_states).
func (p *P) states() {
	b, err := p.rest(p.cfg, "GET", "/api/states", nil)
	if err != nil {
		p.logf("[hass] its states: ", err.Error())
		return
	}
	v, err := jx.Decode(b)
	if err != nil {
		p.logf("[hass] its states: ", err.Error())
		return
	}
	for _, x := range jx.Arr(v) {
		st := jx.Obj(x)
		p.glowLit(str(st, "entity_id"), str(st, "state"))
		p.observe(st)
		if t := discover.Told(st); t != nil && (strings.HasPrefix(str(st, "entity_id"), "light.") || strings.HasPrefix(str(st, "entity_id"), "fan.")) {
			st = t
		}
		p.reading("ha_state", st)
	}
	if loc, err := p.location(); err == nil {
		p.observe(loc)
		p.reading("ha_state", loc)
	} else {
		p.logf("[hass] the location: ", err.Error())
	}
}

// stateChanged: a state_changed event's new state, as Home Assistant wrote it, to her world.
func (p *P) stateChanged(raw []byte) {
	if p.glow != nil && p.cfg.GlowLight != "" {
		if v, err := jx.DecodeObject(raw); err == nil {
			p.glowLit(str(v, "entity_id"), str(v, "state"))
		}
	}
	if p.obs != nil {
		if id, ok := jx.Field(raw, "entity_id"); ok {
			s, _ := jx.Decode(id)
			if e, _ := s.(string); e != "" {
				if _, ok := class(e); ok {
					if v, err := jx.DecodeObject(raw); err == nil {
						p.observe(v)
					}
				}
			}
		}
	}
	if t := toldState(raw); t != nil {
		raw = t
	}
	p.tell("home_event", obj("event", obj("at", p.at(), "kind", "ha_state", "ha", jx.Raw(append([]byte(nil), raw...)))))
}

// glowLit: the glow's light's own state (glow_light), whoever changed it: its going or still.
func (p *P) glowLit(entity, state string) {
	if p.glow != nil && p.cfg.GlowLight != "" && entity == p.cfg.GlowLight {
		p.glow.Lit(state == haOn)
	}
}

// haOn: Home Assistant's state of a light that is on.
const haOn = "on"

// reading: one reading of her world (semantic-world's home event): its kind, a state (nil: none).
func (p *P) reading(kind string, st map[string]any) {
	ev := obj("at", p.at(), "kind", kind)
	if st != nil {
		ev["ha"] = st
	}
	p.tell("home_event", obj("event", ev))
}

// at: now in seconds (a reading's time).
func (p *P) at() float64 { return float64(p.now().UnixNano()) / 1e9 }

// location is where the home is, as Home Assistant's configuration says, as the state of "location.home".
func (p *P) location() (map[string]any, error) {
	b, err := p.rest(p.cfg, "GET", "/api/config", nil)
	if err != nil {
		return nil, err
	}
	c, err := jx.DecodeObject(b)
	if err != nil {
		return nil, err
	}
	units := jx.Obj(c["unit_system"])
	return obj("entity_id", "location.home", "state", str(c, "location_name"), "attributes", obj(
		"friendly_name", "the home", "latitude", num(c, "latitude"), "longitude", num(c, "longitude"), "elevation", num(c, "elevation"),
		"time_zone", str(c, "time_zone"), "country", str(c, "country"), "language", str(c, "language"), "currency", str(c, "currency"),
		"radius", num(c, "radius"), "temperature_unit", str(units, "temperature"), "length_unit", str(units, "length"))), nil
}

// observe keeps an observed class's entity for its line (the observer's Feed).
func (p *P) observe(st map[string]any) {
	if p.obs == nil {
		return
	}
	id := str(st, "entity_id")
	if _, ok := class(id); !ok {
		return
	}
	p.obs.states[id] = st
	p.obs.dirty[id] = true
}
