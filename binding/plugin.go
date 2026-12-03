// Package binding is the home-assistant plugin's Go part (nina-live plugin/: it registers "home-assistant"): the
// home's integration (registry.Home). Discovery reads Home Assistant's registries before her start; then, over the
// home's map, it gives her the home's devices (her rules' commands, hass.NewDevice), its readings into her world, its
// lists and calendars, its media players and its lines. Moved from nina-ha-integration's cmd/nina (2026-11-29: the
// user, the HA binding for the tablet), so any Nina that installs the plugin has the home: the tablet included.
//
// Its config (her Settings' card: url and token; else nina.yaml's old hass: section, which also keeps what the home
// did before the plugin):
//
//	url: http://homeassistant.local:8123
//	token: ~/.config/fsttm/hass.token    # its file
//	persona_sensor: sensor.nina_persona   # her persona published there ("": not)
//	glow_script: alexa_quiet              # the Echo silenced for the glow ("": no glow)
//	radar: sensor.nina_viewer             # a radar's presence ("": none)
//	albums: true                          # Google Photos' albums through Home Assistant's media source
//
// What she may reach is the token's: Home Assistant's own users and permissions decide it (the user, 2026-11-29); a
// call it refuses is an error her rules say.
package binding

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"strings"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-ha-plugin/glow"
	"github.com/nina-ai-dev/nina-ha-plugin/hass"
	"github.com/nina-ai-dev/nina-ha-plugin/hatools"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/plugin"
)

func init() { plugin.Register(ha{}) }

type ha struct{}

func (ha) Name() string { return "home-assistant" }

// Config is the plugin's config.
type Config struct {
	URL, Token                       string
	PersonaSensor, GlowScript, Radar string
	Albums                           bool
}

// ReadConfig is the plugin's config from its map.
func ReadConfig(m map[string]any) Config {
	s := func(k string) string { v, _ := m[k].(string); return strings.TrimSpace(v) }
	c := Config{URL: s("url"), Token: s("token"), PersonaSensor: s("persona_sensor"), GlowScript: s("glow_script"), Radar: s("radar")}
	switch v := m["albums"].(type) {
	case bool:
		c.Albums = v
	case string:
		c.Albums = v == "true" || v == "yes"
	}
	return c
}

func (c Config) client() (*hass.Client, error) {
	if c.URL == "" || c.Token == "" {
		return nil, fmt.Errorf("Home Assistant's address and token are not set (her Settings: Home Assistant)")
	}
	return hass.New(c.URL, c.Token)
}

// Discover: the home's map from Home Assistant's areas, devices, entities and states (one websocket session), the
// slots kept from prev and the person's corrections (discover.Run).
func (ha) Discover(ctx context.Context, env plugin.Env, prev, overrides []byte) (*plugin.Discovery, error) {
	cl, err := ReadConfig(env.Config).client()
	if err != nil {
		return nil, err
	}
	r, err := cl.Registries(ctx)
	if err != nil {
		return nil, fmt.Errorf("Home Assistant's registries: %w", err)
	}
	d, err := discover.Run(r, prev, overrides)
	if err != nil {
		return nil, err
	}
	return &plugin.Discovery{Map: d.Map, Report: d.Report, Summary: d.Summary, Notes: d.Notes}, nil
}

func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// WireHome: Home Assistant's far ends over the home's map.
func (ha) WireHome(ctx context.Context, env plugin.Env, m *semhome.Map, _ string, h *plugin.HomeWiring) error {
	c := ReadConfig(env.Config)
	cl, err := c.client()
	if err != nil {
		return err
	}
	call := func(ctx context.Context, domain, service string, data map[string]any) error {
		_, err := cl.Service(ctx, domain, service, data, false)
		return err
	}
	obs := hass.NewObserver(cl) // Home Assistant's standard classes: weather, lists, calendars, timers, people, players
	h.Has = []string{"hass"}
	h.URL, h.TokenFile = c.URL, c.Token
	h.Device = hass.NewDevice(cl, m)
	h.Agenda, h.AgendaHandles = Agenda{Call: call, Response: func(ctx context.Context, domain, service string, data map[string]any) (map[string]json.RawMessage, error) {
		return cl.Service(ctx, domain, service, data, true)
	}}, AgendaHandles
	h.Music = Music{Call: call}
	h.Reader = reader{obs}
	h.TaskTools = hatools.Dial(ctx, env.MCP, env.Logf) // her own three over Home Assistant's MCP servers (the tasks')
	h.Observed = obs.Lines
	h.Watch = func(ctx context.Context, apply func(semhome.Event) (semhome.Out, error), line func(key, text string)) {
		obs.OnLine = line
		go obs.Run(ctx, 10*time.Minute)
		if err := cl.Follow(ctx, obs.Feed(apply), now); err != nil {
			stdlog.Printf("[hass] %v: the world gets no readings", err)
		}
	}
	if c.GlowScript != "" { // the bedroom light through Alexa, the Echo silenced: the glow package's host
		h.Hosts = append(h.Hosts, Glow(func(ctx context.Context, commands []string) error {
			return call(ctx, "script", c.GlowScript, map[string]any{"commands": commands})
		}))
	}
	if c.PersonaSensor != "" { // her persona, for the home's dashboards
		h.Publish = func(state string, attrs map[string]any) {
			if _, err := cl.Call("POST", "/api/states/"+c.PersonaSensor, map[string]any{"state": state, "attributes": attrs}); err != nil {
				stdlog.Printf("[persona] %v", err)
			}
		}
	}
	if c.Radar != "" {
		h.Presence = func(ctx context.Context, set func(core.Presence)) { Radar(ctx, restViewer(cl, c.Radar), set) }
	}
	if c.Albums {
		h.Albums = func(ctx context.Context) ([]string, error) { return googleAlbums(ctx, cl) }
	}
	return nil
}

// Glow is the glow package's host for her rules (core.PluginHost): the bedroom light's colours said to Alexa by say.
func Glow(say func(ctx context.Context, commands []string) error) core.PluginHost {
	return core.PluginHost{Package: "glow", Host: &glow.Host{Say: say}, Outcomes: glow.Outcomes}
}

// Test: her Settings' Test, with the address and token as saved now: Home Assistant reached, its home discovered (not
// applied), what was found in words.
func (ha) Test(ctx context.Context, env plugin.Env) (string, error) {
	cl, err := ReadConfig(env.Config).client()
	if err != nil {
		return "", err
	}
	raw, err := cl.Call("GET", "/api/config", nil)
	if err != nil {
		return "", fmt.Errorf("Home Assistant at %s did not answer with this token: %v", cl.URL, err)
	}
	var info struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(raw, &info)
	reg, err := cl.Registries(ctx)
	if err != nil {
		return "", fmt.Errorf("connected, but its registries could not be read: %v", err)
	}
	return Found(info.Version, reg), nil
}

// Found says what a discovery of reg finds: "connected to Home Assistant 2026.11.3: a 3-room home, 1 light, 2
// ventilation units, 11 switches seen".
func Found(version string, reg discover.Registries) string {
	m, rep := discover.Discover(reg, nil, discover.Overrides{})
	n := func(k int, one, many string) string {
		if k == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", k, many)
	}
	seen := 0
	for _, c := range rep.Candidates {
		if c.Status == "unsupported" {
			seen++
		}
	}
	art := "a"
	if r := fmt.Sprint(len(m.Rooms)); r[0] == '8' || r == "11" || r == "18" { // an 8-room, an 11-room
		art = "an"
	}
	parts := []string{fmt.Sprintf("%s %d-room home", art, len(m.Rooms)), n(len(m.Lights), "light", "lights"),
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

// reader: the read tools' lists, calendars and weather, Home Assistant's entities of each class.
type reader struct{ o *hass.Observer }

func (r reader) named(class string) []plugin.Named {
	var out []plugin.Named
	for _, st := range r.o.Entities(class) {
		n, _ := st.Attributes["friendly_name"].(string)
		out = append(out, plugin.Named{ID: st.EntityID, Name: n})
	}
	return out
}

func (r reader) Lists() []plugin.Named     { return r.named("todo") }
func (r reader) Calendars() []plugin.Named { return r.named("calendar") }
func (r reader) Weathers() []plugin.Named  { return r.named("weather") }
func (r reader) Items(ctx context.Context, id, status string) ([]string, error) {
	return r.o.Items(ctx, id, status)
}
func (r reader) Events(ctx context.Context, id string, window time.Duration, n int) ([]string, error) {
	return r.o.Events(ctx, id, window, n)
}
func (r reader) Forecast(ctx context.Context, id, kind string, n int) (string, error) {
	return r.o.Forecast(ctx, id, kind, n)
}
