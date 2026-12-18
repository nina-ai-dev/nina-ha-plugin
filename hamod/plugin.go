package hamod

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// Config is the plugin's settings (her Settings' card, NINA_PLUGIN_CONFIG), as the process's ha.Config:
//
//	url, token                         Home Assistant and its long-lived token (the token itself)
//	persona_sensor, glow_script, radar her persona's sensor, the Echo's script for the glow, a radar's sensor ("": none)
//	glow_light                         the glow's light in Home Assistant (light.…), read for its own state ("": none)
//	albums                             Google Photos' albums through Home Assistant's media source
//	hush_players                       other players paused while the person and Nina talk (a list, or ids in a text)
//	assist_mcp, config_mcp             Home Assistant's own MCP server (default <url>/api/mcp), ha-mcp's ("" none)
type Config struct {
	URL, Token                       string
	PersonaSensor, GlowScript, Radar string
	GlowLight                        string // the glow's light entity: its on/off is the glow's going or still
	Albums                           bool
	HushPlayers                      []string
	AssistMCP, ConfigMCP             string
}

// ReadConfig is the settings from their map.
func ReadConfig(m map[string]any) Config {
	s := func(k string) string { return strings.TrimSpace(str(m, k)) }
	c := Config{URL: strings.TrimRight(s("url"), "/"), Token: s("token"), PersonaSensor: s("persona_sensor"), GlowScript: s("glow_script"), GlowLight: s("glow_light"),
		Radar: s("radar"), HushPlayers: hushList(m["hush_players"]), AssistMCP: s("assist_mcp"), ConfigMCP: s("config_mcp")}
	switch v := m["albums"].(type) {
	case bool:
		c.Albums = v
	case string:
		c.Albums = v == "true" || v == "yes"
	}
	return c
}

// hushList reads hush_players: a list, or one string of ids separated by commas or spaces (her Settings' text).
func hushList(v any) []string {
	var out []string
	add := func(s string) {
		for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == ';' }) {
			if strings.HasPrefix(f, "media_player.") {
				out = append(out, f)
			}
		}
	}
	switch x := v.(type) {
	case string:
		add(x)
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok {
				add(s)
			}
		}
	}
	return out
}

// P is the plugin's state.
type P struct {
	H        Host
	Now      func() time.Time // tests' clock (nil: time.Now)
	BoostMax time.Duration    // a ventilation unit's boost, at most (METIS_HOME_BOOST_MAX; 10 minutes)

	cfg  Config
	conf map[string]any

	loc   *time.Location
	locAt time.Time

	reqs    map[uint32]func(int, []byte, error)
	waiting []pending

	// the home, once Nina wired it
	wired bool
	dev   *device
	obs   *observer
	glow  *Glow
	hush  *players
	f     follow
	// things: what carrying an order of the world's needs, each entity's (its last discovery's: discover.HomeOf)
	things map[string]discover.Thing
	radar  radar
	posts  []post // her posts not taken yet (she is starting)
	gen    int    // the wiring's generation: answers of an older one are dropped

	lastObserved     string
	observedAt, obAt time.Time

	// its own self-check (health.go): its link as Home Assistant's answers say, as Nina was last told, when to ask
	// her again; since when Home Assistant has not answered; its plain question (under way, next due)
	link, toldLink                health
	unsetRefused                  bool // she refused the link value unset (an older Nina): not told again (health.go)
	tellAfter, lostSince, checkAt time.Time
	checking                      bool
}

// New is the plugin with its settings read.
func New(h Host) *P {
	p := &P{H: h, BoostMax: 10 * time.Minute, reqs: map[uint32]func(int, []byte, error){}}
	var conf map[string]any
	if c := h.Env("NINA_PLUGIN_CONFIG"); c != "" && c != "null" {
		conf, _ = jx.DecodeObject([]byte(c))
	}
	if conf == nil {
		conf = map[string]any{}
	}
	p.conf, p.cfg = conf, ReadConfig(conf)
	if p.cfg.URL == "" {
		p.cfg.URL = "http://127.0.0.1:8123"
	}
	if str(conf, "token_file") != "" && p.cfg.Token == "" {
		h.Log("its token_file is not read by the module: its token in her Settings (token)")
	}
	if v := h.Env("METIS_HOME_BOOST_MAX"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			p.BoostMax = d
		}
	}
	return p
}

// Start: loaded.
func (p *P) Start() error {
	p.logf("nina-ha (module): Home Assistant ", p.cfg.URL)
	return nil
}

// Tick: each second. Its own self-check (health.go), its readings' socket again when it is time, her posts she did not take yet, the observed
// entities' lines, the radar, a boost's end, the glow's fade.
func (p *P) Tick(now time.Time) {
	p.healthTick(now)
	p.f.tick(p, now)
	p.flushPosts(now)
	if !p.wired {
		return
	}
	if now.Sub(p.obAt) >= 2*time.Second {
		p.obAt = now
		p.obs.run(p, now)
	}
	if now.Sub(p.observedAt) >= 3*time.Second {
		p.observedAt = now
		p.sendObserved()
	}
	p.radar.tick(p, now)
	if p.dev != nil {
		p.dev.tick(p, now)
	}
	if p.glow != nil {
		p.glow.tick(now)
	}
}

// Recv: an event of one of its sockets, or a request's end.
func (p *P) Recv(id uint32, kind int, b []byte) {
	_, req := p.reqs[id]
	if kind == KindAnswer || kind == KindFailed || kind == KindRefused && req { // refused: its answer past 256 KB
		if !p.answered(id, kind, b) {
			p.logf("an answer to no request of its (", strconv.Itoa(int(id)), ")")
		}
		return
	}
	if id != 0 && id == p.f.sock {
		p.f.recv(p, kind, b)
	}
}

// UI: no card endpoint of its own (its card is Nina's settings card, web/home-card.js).
func (p *P) UI(method, path string, body []byte) (int, []byte) {
	return 404, []byte("no card endpoint")
}

// Tool is one of its tools: her home's own calls (nina_home_*, her Settings' Test) and her tasks' three.
func (p *P) Tool(name string, args []byte) (string, error) {
	a := map[string]any{}
	if len(args) > 0 {
		v, err := jx.Decode(args)
		if err != nil {
			return "", errors.New("its arguments: " + err.Error())
		}
		if m := jx.Obj(v); m != nil {
			a = m
		}
	}
	if strings.HasPrefix(name, "ha_") {
		text, isErr := p.taskTool(name, a)
		if isErr {
			return "", errors.New(text)
		}
		return text, nil
	}
	v, err := p.homeTool(name, a)
	if err != nil {
		return "", err
	}
	return answer(v), nil
}

// ---- her posts (home_event, home_line, home_presence), kept while she does not take them yet

type post struct {
	action string
	arg    []byte
	first  time.Time
}

// maxPosts: her posts kept while she is starting (the oldest go first past it).
const maxPosts = 4096

// tell posts to her now, or keeps it for the next ticks (a minute at most, as the process's retry: she is starting)
// when she does not take it, or when earlier ones still wait (their order kept).
func (p *P) tell(action string, arg map[string]any) {
	b := jx.Marshal(arg)
	if len(p.posts) == 0 {
		if err := p.H.Tell(action, b); err == nil {
			return
		}
	}
	if len(p.posts) >= maxPosts {
		p.posts = p.posts[1:]
	}
	p.posts = append(p.posts, post{action, b, p.now()})
}

func (p *P) flushPosts(now time.Time) {
	dropped := 0
	for len(p.posts) > 0 {
		q := p.posts[0]
		err := p.H.Tell(q.action, q.arg)
		if err == nil {
			p.posts = p.posts[1:]
			continue
		}
		if now.Sub(q.first) < time.Minute {
			break
		}
		if dropped == 0 {
			p.logf("nina-ha: ", q.action, ": ", err.Error())
		}
		dropped++
		p.posts = p.posts[1:]
	}
}
