package hamod

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// wire: the home over the map Nina keeps (its JSON: a module has no files), and what it brings; its readings start.
func (p *P) wire(a map[string]any) (any, error) {
	if err := p.ready(); err != nil {
		return nil, err
	}
	m, err := jx.DecodeObject([]byte(str(a, "map")))
	if err != nil {
		return nil, errors.New("the home's map: " + err.Error())
	}
	p.gen++
	p.f.stop(p) // wired again (Nina started again): the old readings stop
	p.dev = newDevice(m, p.BoostMax)
	p.obs = newObserver()
	p.radar = radar{}
	p.glow = nil
	if p.cfg.GlowScript != "" {
		script := p.cfg.GlowScript
		p.glow = &Glow{T: p.H, Now: p.now, Local: p.local, Say: func(commands []string) {
			gen := p.gen
			p.restStart("POST", "/api/services/script/"+pathEsc(script), obj("commands", commands), func(_ int, _ []byte, err error) {
				if err != nil && gen == p.gen {
					p.logf("nina-ha: the glow's script ", script, ": ", err.Error())
				}
			})
		}}
	}
	p.wired = true
	p.f = follow{}
	p.f.open(p)
	caps := obj("has", []string{"hass"}, "device", true, "music", true, "agenda", true, "handles", AgendaHandles,
		"reader", true, "watch", true, "observed", true, "publish", p.cfg.PersonaSensor != "", "presence", p.cfg.Radar != "",
		"albums", p.cfg.Albums,
		"music_pause", true, // the music tool's pause, resume and state (her hush pauses her radio, nina-live music/hush.go)
		"hush", len(p.cfg.HushPlayers) > 0) // nina_home_hush: the other players listed, paused while the person and she talk
	if p.glow != nil {
		caps["hosts"] = []any{obj("package", "glow", "outcomes", []string{"ok", "no"}, "mood_kind", "colour")}
	}
	p.logf("nina-ha: the home wired")
	return caps, nil
}

// host: a rule package's host here (the glow).
func (p *P) host(a map[string]any) (any, error) {
	h := p.glow
	if h == nil || str(a, "package") != "glow" {
		return nil, errors.New("no host " + quote(str(a, "package")) + " here")
	}
	switch str(a, "op") {
	case "tick":
		var lines any
		if l := h.Tick(); l != nil {
			lines = l
		}
		return obj("lines", lines, "mood_now", h.Mood), nil
	case "event":
		var args []string
		for _, x := range jx.Arr(a["args"]) {
			s, _ := x.(string)
			args = append(args, s)
		}
		if l, told := a["effects"]; told { // what the rule concluded (nina-live 2026-12-15 on)
			var effects []string
			for _, x := range jx.Arr(l) {
				s, _ := x.(string)
				effects = append(effects, s)
			}
			h.OnConcluded(str(a, "name"), effects, jx.Obj(a["payload"]))
			return nil, nil
		}
		h.OnEvent(str(a, "name"), args, jx.Obj(a["payload"]))
		return nil, nil
	case "name":
		n, ok := h.Name(str(a, "handle"))
		return obj("name", n, "ok", ok), nil
	case "her_mood":
		h.HerMood(str(a, "mood"))
		return nil, nil
	case "set_moods":
		tags := map[string][]string{}
		for k, v := range jx.Obj(a["tags"]) {
			for _, x := range jx.Arr(v) {
				s, _ := x.(string)
				tags[k] = append(tags[k], s)
			}
		}
		h.Moods = tags
		return nil, nil
	}
	return nil, errors.New("host: no op " + quote(str(a, "op")))
}

// ---- exchanges over a pulled socket: Home Assistant's websocket API asked and answered within one of her calls

// session is one websocket session with Home Assistant, authenticated, its events taken in the call (Pull: yes).
type session struct {
	p     *P
	id    uint32
	until time.Time
}

// dial opens a session (auth done) that ends by until.
func (p *P) dial(c Config, d time.Duration) (*session, error) {
	if c.URL == "" || c.Token == "" { // not set up: nothing is dialled (her start waited here on the default address)
		return nil, errNotSet
	}
	// Text: yes: Home Assistant takes text frames only (a binary one, and it closes, 1000, before answering the auth)
	id, err := p.H.SockOpen([]byte(wsURL(c.URL) + "\n\nPull: yes\nText: yes\n"))
	if err != nil {
		return nil, err
	}
	s := &session{p: p, id: id, until: p.now().Add(d)}
	m, err := s.recv()
	if err != nil {
		s.close()
		return nil, err
	}
	if str(m, "type") != "auth_required" {
		s.close()
		return nil, errors.New("unexpected greeting: " + str(m, "type"))
	}
	if err := s.send(obj("type", "auth", "access_token", c.Token)); err != nil {
		s.close()
		return nil, err
	}
	if m, err = s.recv(); err != nil {
		s.close()
		return nil, err
	}
	if str(m, "type") != "auth_ok" {
		s.close()
		return nil, errors.New("Home Assistant refused the token: " + str(m, "message"))
	}
	return s, nil
}

func (s *session) close() { s.p.H.SockClose(s.id) }

func (s *session) send(v any) error { return s.p.H.SockSend(s.id, jx.Marshal(v)) }

// recv is its next message (an open socket's first event skipped).
func (s *session) recv() (map[string]any, error) {
	for {
		left := s.until.Sub(s.p.now())
		if left <= 0 {
			return nil, errors.New("Home Assistant did not answer in time")
		}
		kind, n, err := s.p.H.SockRecv(s.id, int(min(left, 59*time.Second)/time.Millisecond)+1, sockBuf[:])
		if err != nil {
			if err.Error() == "timeout" {
				continue
			}
			return nil, err
		}
		switch kind {
		case KindOpen:
			continue
		case KindClosed:
			return nil, errors.New("Home Assistant closed the connection: " + string(sockBuf[:n]))
		case KindRefused:
			return nil, errors.New("an answer larger than Nina's sockets deliver (" + string(sockBuf[:n]) + "; at most 256 KB a message)")
		}
		v, err := jx.Decode(sockBuf[:n])
		if err != nil {
			return nil, err
		}
		if m := jx.Obj(v); m != nil {
			return m, nil
		}
	}
}

// ask sends each command (its id its index + 1) and gives each one's result, in order.
func (s *session) ask(kinds ...[]any) ([]any, error) {
	for i, kv := range kinds {
		m := obj("id", i+1)
		for k := 0; k+1 < len(kv); k += 2 {
			m[kv[k].(string)] = kv[k+1]
		}
		if err := s.send(m); err != nil {
			return nil, err
		}
	}
	out := make([]any, len(kinds))
	for got := 0; got < len(kinds); {
		m, err := s.recv()
		if err != nil {
			return nil, err
		}
		id, _ := jx.Num(m, "id")
		if str(m, "type") != "result" || id < 1 || int(id) > len(kinds) {
			continue
		}
		if ok, _ := jx.Bool(m, "success"); !ok {
			return nil, errors.New(kinds[int(id)-1][1].(string) + ": " + str(jx.Obj(m["error"]), "message"))
		}
		out[int(id)-1] = m["result"]
		got++
	}
	return out, nil
}

// registries are Home Assistant's areas, devices and entities (its websocket: one session) and its states (its REST
// API: all of them at once is larger than a socket's message), for her home's discovery. Read only.
func (p *P) registries(c Config) (discover.Registries, error) {
	var reg discover.Registries
	s, err := p.dial(c, 30*time.Second)
	if err != nil {
		return reg, err
	}
	res, err := s.ask([]any{"type", "config/area_registry/list"}, []any{"type", "config/device_registry/list"},
		[]any{"type", "config/entity_registry/list"})
	var fl []any
	if err == nil { // floors: none from a Home Assistant before 2024.4 (its refusal is no floors, not a failed discovery)
		if f, ferr := s.ask([]any{"type", "config/floor_registry/list"}); ferr == nil {
			fl = f
		}
	}
	s.close()
	if err != nil {
		return reg, err
	}
	if len(fl) == 1 {
		for _, x := range jx.Arr(fl[0]) {
			f := jx.Obj(x)
			reg.Floors = append(reg.Floors, discover.Floor{ID: str(f, "floor_id"), Name: str(f, "name"), Aliases: jx.StrList(f, "aliases")})
		}
	}
	for _, x := range jx.Arr(res[0]) {
		a := jx.Obj(x)
		reg.Areas = append(reg.Areas, discover.Area{ID: str(a, "area_id"), Name: str(a, "name"), Aliases: jx.StrList(a, "aliases"), Floor: str(a, "floor_id")})
	}
	for _, x := range jx.Arr(res[1]) {
		d := jx.Obj(x)
		reg.Devices = append(reg.Devices, discover.Device{ID: str(d, "id"), Area: str(d, "area_id"), Name: str(d, "name"),
			NameByUser: str(d, "name_by_user"), Disabled: str(d, "disabled_by")})
	}
	for _, x := range jx.Arr(res[2]) {
		e := jx.Obj(x)
		reg.Entities = append(reg.Entities, discover.Entity{ID: str(e, "entity_id"), Device: str(e, "device_id"), Area: str(e, "area_id"),
			Name: str(e, "name"), Original: str(e, "original_name"), Platform: str(e, "platform"), Disabled: str(e, "disabled_by"),
			Hidden: str(e, "hidden_by"), Category: str(e, "entity_category"), UID: str(e, "id"), HasEntityName: hasName(e)})
	}
	b, err := p.rest(c, "GET", "/api/states", nil)
	if err != nil {
		return reg, errors.New("get_states: " + err.Error())
	}
	v, err := jx.Decode(b)
	if err != nil {
		return reg, errors.New("get_states: " + err.Error())
	}
	for _, x := range jx.Arr(v) {
		st := jx.Obj(x)
		reg.States = append(reg.States, discover.State{ID: str(st, "entity_id"), State: str(st, "state"), Attributes: jx.Obj(st["attributes"])})
	}
	return reg, nil
}

// albums are the Google Photos albums Home Assistant can show (its media source: the albums the integration made).
func (p *P) albums() ([]string, error) {
	s, err := p.dial(p.cfg, 8*time.Second)
	if err != nil {
		return nil, err
	}
	defer s.close()
	id := 0
	browse := func(mid string) (map[string]any, error) {
		id++
		if err := s.send(obj("id", id, "type", "media_source/browse_media", "media_content_id", mid)); err != nil {
			return nil, err
		}
		for {
			m, err := s.recv()
			if err != nil {
				return nil, err
			}
			if n, _ := jx.Num(m, "id"); str(m, "type") == "result" && int(n) == id {
				if ok, _ := jx.Bool(m, "success"); !ok {
					return nil, errors.New("google photos: " + str(jx.Obj(m["error"]), "message"))
				}
				return jx.Obj(m["result"]), nil
			}
		}
	}
	root, err := browse("media-source://google_photos")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, acct := range jx.Arr(root["children"]) {
		al, err := browse(str(jx.Obj(acct), "media_content_id"))
		if err != nil {
			return nil, err
		}
		for _, a := range jx.Arr(al["children"]) {
			out = append(out, str(jx.Obj(a), "title"))
		}
	}
	return out, nil
}

// test: her Settings' Test: Home Assistant reached with this token, its home discovered (not applied), what was found
// in words.
func (p *P) test(c Config) (string, error) {
	b, err := p.rest(c, "GET", "/api/config", nil)
	if err != nil {
		return "", errors.New("Home Assistant at " + c.URL + " did not answer with this token: " + err.Error())
	}
	v, _ := jx.Decode(b)
	reg, err := p.registries(c)
	if err != nil {
		return "", errors.New("connected, but its registries could not be read: " + err.Error())
	}
	return Found(str(jx.Obj(v), "version"), reg), nil
}

// Found says what a discovery of reg finds (ha.Found): "connected to Home Assistant 2026.11.3: a 3-room home, 1
// light, 2 ventilation units, 11 switches seen".
func Found(version string, reg discover.Registries) string {
	m, rep := discover.Discover(reg, nil, discover.Overrides{})
	n := func(k int, one, many string) string {
		if k == 1 {
			return "1 " + one
		}
		return strconv.Itoa(k) + " " + many
	}
	seen := 0
	for _, c := range rep.Candidates {
		if c.Status == "unsupported" {
			seen++
		}
	}
	art := "a"
	if r := strconv.Itoa(len(m.Rooms)); r[0] == '8' || r == "11" || r == "18" { // an 8-room, an 11-room
		art = "an"
	}
	parts := []string{art + " " + strconv.Itoa(len(m.Rooms)) + "-room home", n(len(m.Lights), "light", "lights"),
		n(len(m.Units), "ventilation unit", "ventilation units")}
	if len(m.TVs) > 0 {
		parts = append(parts, n(len(m.TVs), "TV", "TVs"))
	}
	s := "connected to Home Assistant"
	if version != "" {
		s += " " + version
	}
	s += ": " + strings.Join(parts, ", ")
	if seen > 0 {
		s += "; " + n(seen, "more device", "more devices") + " seen that she cannot switch yet"
	}
	return s
}
