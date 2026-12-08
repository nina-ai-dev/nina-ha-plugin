// Package ha is the home-assistant plugin's Home Assistant side, with no Nina linked (no cgo): its config, its client,
// the home's discovery and what Nina's home is there (her lists and calendars, its player, a radar's sensor, the photo
// albums, the read tools' entities). The plugin's process (cmd/nina-ha) serves it to her over MCP; binding/ is the
// same in her own process (a deployment that links it).
package ha

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-ha-plugin/hass"
)

// Config is the plugin's config (her Settings' card: url and token; the rest what a home did before the plugin).
//
//	url: http://homeassistant.local:8123
//	token: …                              # the token itself (her Settings keep it as a secret), or TokenFile its file
//	persona_sensor: sensor.nina_persona   # her persona published there ("": not)
//	glow_script: alexa_quiet              # the Echo silenced for the glow ("": no glow)
//	radar: sensor.nina_viewer             # a radar's presence ("": none)
//	albums: true                          # Google Photos' albums through Home Assistant's media source
//	hush_players: [media_player.lg_tv]    # other players paused while the person and Nina talk (opt-in: none by
//	                                      # default; a list, or ids separated by commas); her own radio is hers
type Config struct {
	URL, Token, TokenFile            string
	PersonaSensor, GlowScript, Radar string
	Albums                           bool
	HushPlayers                      []string
}

// ReadConfig is the plugin's config from its map.
func ReadConfig(m map[string]any) Config {
	s := func(k string) string { v, _ := m[k].(string); return strings.TrimSpace(v) }
	c := Config{URL: s("url"), Token: s("token"), TokenFile: s("token_file"), PersonaSensor: s("persona_sensor"), GlowScript: s("glow_script"), Radar: s("radar"),
		HushPlayers: hushList(m["hush_players"])}
	switch v := m["albums"].(type) {
	case bool:
		c.Albums = v
	case string:
		c.Albums = v == "true" || v == "yes"
	}
	return c
}

// Client is Home Assistant's REST and websocket client with this config's address and token.
func (c Config) Client() (*hass.Client, error) {
	tok := c.Token
	if tok == "" && c.TokenFile != "" {
		f := c.TokenFile
		if strings.HasPrefix(f, "~/") {
			h, _ := os.UserHomeDir()
			f = filepath.Join(h, f[2:])
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("Home Assistant's token: %w", err)
		}
		tok = strings.TrimSpace(string(b))
	}
	if c.URL == "" || tok == "" {
		return nil, fmt.Errorf("Home Assistant's address and token are not set (her Settings: Home Assistant)")
	}
	return &hass.Client{URL: strings.TrimRight(c.URL, "/"), Token: tok, HTTP: &http.Client{Timeout: 6 * time.Second}}, nil
}

// Discover: the home's map from Home Assistant's areas, devices, entities and states (one websocket session), the
// slots kept from prev and the person's corrections (discover.Run).
func Discover(ctx context.Context, cl *hass.Client, prev, overrides []byte) (*discover.Result, error) {
	r, err := cl.Registries(ctx)
	if err != nil {
		return nil, fmt.Errorf("Home Assistant's registries: %w", err)
	}
	ov, err := OverridesJSON(overrides)
	if err != nil {
		return nil, err
	}
	return discover.Run(r, prev, ov)
}

// OverridesJSON: home.overrides as discover.Run reads them (JSON), from YAML as Nina gave them before (YAML is a
// superset of JSON: JSON comes back the same). nil: none.
func OverridesJSON(b []byte) ([]byte, error) {
	var ov discover.Overrides
	if err := yaml.Unmarshal(b, &ov); err != nil {
		return nil, fmt.Errorf("home.overrides: %w", err)
	}
	if ov.Words == nil && ov.Exclude == nil {
		return nil, nil
	}
	return json.Marshal(ov)
}

// Test: her Settings' Test: Home Assistant reached with this token, its home discovered (not applied), what was found
// in words.
func Test(ctx context.Context, cl *hass.Client) (string, error) {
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

// Named is an entity her read tools show: its id and its name.
type Named struct{ ID, Name string }

// Entities: Home Assistant's entities of a class the observer keeps (todo, calendar, weather).
func Entities(o *hass.Observer, class string) []Named {
	var out []Named
	for _, st := range o.Entities(class) {
		n, _ := st.Attributes["friendly_name"].(string)
		out = append(out, Named{ID: st.EntityID, Name: n})
	}
	return out
}
