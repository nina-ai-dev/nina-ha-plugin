package hamod

import (
	"errors"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// AgendaHandles are Pascal's (2026-11-24, ha.AgendaHandles): Nina's Google calendar, the local test pair, the person's
// own Google calendar (read only, by the rules), Google Tasks' default list.
var AgendaHandles = map[string]string{
	"nina_cal": "calendar.nina", "nina_local": "calendar.nina_local", "person_cal": "calendar.aaosdeveloper_gmail_com",
	"my_tasks": "todo.my_tasks", "nina_todo": "todo.nina_local", "shopping": "todo.shopping_list",
}

// musicPlayer is her player (ha.Music's default).
const musicPlayer = "media_player.music_player_daemon"

var errNotWired = errors.New("the home is not wired")

// homeTool: her home's own calls (nina-live app/remotehome.go's protocol), as the process answered them.
func (p *P) homeTool(name string, a map[string]any) (any, error) {
	switch name {
	case "nina_home_discover":
		bs := func(k string) []byte {
			if s := str(a, k); s != "" {
				return []byte(s)
			}
			return nil
		}
		reg, err := p.registries(p.cfg)
		if err != nil {
			return nil, errors.New("Home Assistant's registries: " + err.Error())
		}
		d, err := discover.Run(reg, bs("prev"), bs("overrides"))
		if err != nil {
			return nil, err
		}
		// the home as the semantic world takes it (HOME-MODEL.md step 6): her `discovered` event, its source hers to
		// give; what her model has no kind for, said; what carrying its orders needs, kept
		h := discover.HomeOf(reg)
		p.things = h.Things
		left := []any{}
		for _, u := range h.Unmodelled {
			left = append(left, obj("entity", u.Entity, "why", u.Why))
		}
		// compacted, as the process's json.RawMessage was
		report := jx.Raw("null")
		if len(d.Report) > 0 {
			report = jx.Compact(nil, d.Report, true)
		}
		var notes any
		if d.Notes != nil {
			notes = d.Notes
		}
		return obj("map", jx.Raw(jx.Compact(nil, d.Map, true)), "report", report, "summary", d.Summary, "notes", notes,
			"home", h.Home, "unmodelled", left), nil
	case "nina_home_wire":
		return p.wire(a)
	case "nina_home_do":
		if act := str(a, "act"); act != "" { // an order of the world's (her subject packages): by act, on its entity
			return p.carry(act, str(a, "entity"), str(a, "what"), str(a, "value"))
		}
		if p.dev == nil {
			return nil, errNotWired
		}
		return obj("ok", p.dev.Do(p, str(a, "kind"), str(a, "role"), str(a, "op"), a["value"])), nil
	case "nina_home_music":
		m := music{p}
		switch str(a, "op") {
		case "play":
			return nil, m.play(str(a, "url"))
		case "stop":
			return nil, m.svc("media_stop", nil)
		case "volume":
			return nil, m.svc("volume_set", obj("volume_level", num(a, "volume")))
		case "pause": // her hush (nina-live music/hush.go): paused, not stopped
			return nil, m.svc("media_pause", nil)
		case "resume":
			return nil, m.svc("media_play", nil)
		case "state": // playing, paused or idle, and what it plays: her hush sees what changed while she listened
			if err := p.ready(); err != nil {
				return nil, err
			}
			st, err := p.readPlayer(musicPlayer)
			if err != nil {
				return nil, err
			}
			return st, nil
		}
		return nil, errors.New("music: no op " + quote(str(a, "op")))
	case "nina_home_hush":
		if err := p.ready(); err != nil {
			return nil, err
		}
		if p.hush == nil {
			var ids []string
			for _, id := range p.cfg.HushPlayers {
				if id != musicPlayer {
					ids = append(ids, id)
				}
			}
			p.hush = &players{ids: ids}
		}
		switch str(a, "op") {
		case "hush":
			return obj("paused", p.hush.Hush(p)), nil
		case "continue":
			return obj("played", p.hush.Continue(p)), nil
		}
		return nil, errors.New("hush: no op " + quote(str(a, "op")))
	case "nina_home_agenda":
		if err := p.ready(); err != nil {
			return nil, err
		}
		id := str(a, "id")
		switch str(a, "op") {
		case "create_event":
			return nil, p.call("calendar", "create_event", obj("entity_id", id, "summary", str(a, "summary"),
				"start_date_time", str(a, "start"), "end_date_time", str(a, "end"), "description", str(a, "note")))
		case "add_item":
			return nil, p.addItem(id, str(a, "summary"), str(a, "due"), str(a, "note"))
		case "remove_item":
			return nil, p.call("todo", "remove_item", obj("entity_id", id, "item", str(a, "item")))
		case "items":
			r, err := p.service("todo", "get_items", obj("entity_id", id), true)
			if err != nil {
				return obj("items", nil), err
			}
			var it []string
			for _, x := range jx.Arr(jx.Obj(r[id])["items"]) {
				it = append(it, str(jx.Obj(x), "summary"))
			}
			var items any
			if it != nil {
				items = it
			}
			return obj("items", items), nil
		}
		return nil, errors.New("agenda: no op " + quote(str(a, "op")))
	case "nina_home_read":
		if p.obs == nil {
			return nil, errNotWired
		}
		id := str(a, "id")
		switch str(a, "op") {
		case "named":
			return obj("Lists", p.obs.named("todo"), "Calendars", p.obs.named("calendar"), "Weathers", p.obs.named("weather")), nil
		case "items":
			it, err := p.items(id, str(a, "status"))
			return obj("items", strsOrNull(it)), err
		case "events":
			it, err := p.events(id, time.Duration(num(a, "window_s")*float64(time.Second)), int(num(a, "n")))
			return obj("items", strsOrNull(it)), err
		case "forecast":
			s, err := p.forecast(id, str(a, "kind"), int(num(a, "n")))
			return obj("text", s), err
		}
		return nil, errors.New("read: no op " + quote(str(a, "op")))
	case "nina_home_host":
		return p.host(a)
	case "nina_home_publish":
		if err := p.ready(); err != nil || p.cfg.PersonaSensor == "" {
			return nil, err
		}
		_, err := p.rest(p.cfg, "POST", "/api/states/"+p.cfg.PersonaSensor, obj("state", str(a, "state"), "attributes", a["attrs"]))
		return nil, err
	case "nina_home_albums":
		if err := p.ready(); err != nil {
			return nil, err
		}
		al, err := p.albums()
		var albums any
		if al != nil {
			albums = al
		}
		return obj("albums", albums), err
	case "nina_plugin_test":
		c := ReadConfig(jx.Obj(a["config"]))
		if c.URL == "" {
			c.URL = p.cfg.URL
		}
		if c.URL == "" || c.Token == "" {
			return nil, errNotSet
		}
		return p.test(c)
	}
	return nil, errors.New("no tool " + name)
}

// ready: Home Assistant's address and token are set (the process's client()).
func (p *P) ready() error {
	if p.cfg.URL == "" || p.cfg.Token == "" {
		return errNotSet
	}
	return nil
}

func strsOrNull(l []string) any {
	if l == nil {
		return nil
	}
	return l
}

// quote is s as fmt's %q gives a plain word.
func quote(s string) string { return string(jx.Text(s)) }

// addItem: todo.add_item, again without its description where the list takes none (Home Assistant's own shopping
// list, Pascal, 2026-11-26).
func (p *P) addItem(id, summary, due, note string) error {
	data := obj("entity_id", id, "item", summary, "description", note)
	if due != "" {
		data["due_date"] = due
	}
	err := p.call("todo", "add_item", data)
	if err != nil && contains(err.Error(), "does not support setting field: description") {
		delete(data, "description")
		err = p.call("todo", "add_item", data)
	}
	return err
}

// ---- her player and the players hushed (ha.Music, ha.Players)

type music struct{ p *P }

func (m music) svc(service string, extra map[string]any) error {
	if err := m.p.ready(); err != nil {
		return err
	}
	data := obj("entity_id", musicPlayer)
	for k, v := range extra {
		data[k] = v
	}
	return m.p.call("media_player", service, data)
}

func (m music) play(url string) error {
	return m.svc("play_media", obj("media_content_type", "music", "media_content_id", url))
}

// playerState is a media player's state as her hush reads it (ha.PlayerState).
type playerState struct{ State, Media string }

func (s playerState) AppendJSON(b []byte, html bool) []byte {
	b = jx.AppendString(append(b, `{"state":`...), s.State, html)
	if s.Media != "" {
		b = jx.AppendString(append(b, `,"media":`...), s.Media, html)
	}
	return append(b, '}')
}

func (p *P) readPlayer(id string) (playerState, error) {
	st, attrs, err := p.getState(id)
	if err != nil {
		return playerState{}, err
	}
	s := playerState{State: "idle"}
	if st == "playing" || st == "paused" {
		s.State = st
	}
	for _, k := range []string{"media_content_id", "media_title"} {
		if v := str(attrs, k); v != "" {
			s.Media = v
			break
		}
	}
	return s, nil
}

// players are the other players hushed while the person and Nina talk: Hush pauses each one playing and remembers
// what it played; Continue plays each again only if it is still paused on the same media. Idempotent.
type players struct {
	ids  []string
	held map[string]string
	on   bool
}

func (h *players) Hush(p *P) int {
	if h.on {
		return 0
	}
	h.on, h.held = true, map[string]string{}
	for _, id := range h.ids {
		st, err := p.readPlayer(id)
		if err != nil || st.State != "playing" {
			continue
		}
		if p.call("media_player", "media_pause", obj("entity_id", id)) == nil {
			h.held[id] = st.Media
		}
	}
	return len(h.held)
}

func (h *players) Continue(p *P) int {
	held := h.held
	h.on, h.held = false, nil
	n := 0
	for _, id := range jx.Keys(held) {
		st, err := p.readPlayer(id)
		if err != nil || st.State != "paused" || st.Media != held[id] {
			continue
		}
		if p.call("media_player", "media_play", obj("entity_id", id)) == nil {
			n++
		}
	}
	return n
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
