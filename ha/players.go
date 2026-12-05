package ha

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
)

// The home's players while the person and Nina talk (the maintainer, 2026-12-05: "When we detect the wake word, we
// just stop output sound from any source. Then we can call continue playing, and it will continue if needed").
// Her own player (Music, her radio) is paused and resumed by her music host through the music tool's pause, resume
// and state; the other players a person chose (Config.HushPlayers: TVs, speakers) by Players, through nina_home_hush.

// GetState is one entity's state and attributes (hass.Client: GET /api/states/<id>).
type GetState func(ctx context.Context, id string) (state string, attrs map[string]any, err error)

// RestState is GetState on Home Assistant's REST API (call: hass.Client.Call).
func RestState(call func(method, path string, body any) (json.RawMessage, error)) GetState {
	return func(_ context.Context, id string) (string, map[string]any, error) {
		raw, err := call("GET", "/api/states/"+id, nil)
		if err != nil {
			return "", nil, err
		}
		var s struct {
			State      string         `json:"state"`
			Attributes map[string]any `json:"attributes"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", nil, err
		}
		return s.State, s.Attributes, nil
	}
}

// PlayerState is a media player's state as Nina's hush reads it: playing, paused or idle (anything else: off,
// standby, unavailable…), and what it plays (media_content_id; its title when it has no id).
type PlayerState struct {
	State string `json:"state"`
	Media string `json:"media,omitempty"`
}

// ReadPlayer is a player's PlayerState.
func ReadPlayer(ctx context.Context, get GetState, id string) (PlayerState, error) {
	st, attrs, err := get(ctx, id)
	if err != nil {
		return PlayerState{}, err
	}
	p := PlayerState{State: "idle"}
	if st == "playing" || st == "paused" {
		p.State = st
	}
	for _, k := range []string{"media_content_id", "media_title"} {
		if v, _ := attrs[k].(string); v != "" {
			p.Media = v
			break
		}
	}
	return p, nil
}

// Pause pauses her player (media_pause).
func (a Music) Pause(ctx context.Context) error {
	return a.Call(ctx, "media_player", "media_pause", map[string]any{"entity_id": a.entity()})
}

// Resume plays her player again where it paused (media_play).
func (a Music) Resume(ctx context.Context) error {
	return a.Call(ctx, "media_player", "media_play", map[string]any{"entity_id": a.entity()})
}

// State is her player's PlayerState.
func (a Music) State(ctx context.Context, get GetState) (PlayerState, error) {
	return ReadPlayer(ctx, get, a.entity())
}

// Players are the other players hushed while the person and Nina talk: those listed (opt-in; none by default).
// Hush pauses each one playing and remembers what it played; Continue plays each again only if it is still paused
// on the same media (the person stopped it, turned it off or put on something else: left be). Idempotent.
type Players struct {
	IDs  []string
	Get  GetState
	Call func(ctx context.Context, domain, service string, data map[string]any) error

	mu   sync.Mutex
	held map[string]string // entity → the media it played at Hush
	on   bool              // between Hush and Continue
}

// Hush pauses the listed players that play; how many.
func (p *Players) Hush(ctx context.Context) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.on {
		return 0
	}
	p.on, p.held = true, map[string]string{}
	for _, id := range p.IDs {
		st, err := ReadPlayer(ctx, p.Get, id)
		if err != nil || st.State != "playing" {
			continue
		}
		if p.Call(ctx, "media_player", "media_pause", map[string]any{"entity_id": id}) == nil {
			p.held[id] = st.Media
		}
	}
	return len(p.held)
}

// Continue plays again those Hush paused that are still paused on the same media; how many.
func (p *Players) Continue(ctx context.Context) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	held := p.held
	p.on, p.held = false, nil
	n := 0
	for id, media := range held {
		st, err := ReadPlayer(ctx, p.Get, id)
		if err != nil || st.State != "paused" || st.Media != media {
			continue
		}
		if p.Call(ctx, "media_player", "media_play", map[string]any{"entity_id": id}) == nil {
			n++
		}
	}
	return n
}

// hushList reads Config.HushPlayers: a list, or one string of ids separated by commas or spaces (her Settings' text).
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
