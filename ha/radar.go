package ha

import (
	"context"
	"encoding/json"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/hass"
)

// Viewer is the radar's sensor now (sensor.nina_viewer): its state, its last update, its attributes.
type Viewer func(ctx context.Context) (state, updated string, attrs map[string]any, err error)

func RestViewer(ha *hass.Client, id string) Viewer {
	return func(context.Context) (string, string, map[string]any, error) {
		raw, err := ha.Call("GET", "/api/states/"+id, nil)
		if err != nil {
			return "", "", nil, err
		}
		var st struct {
			State      string         `json:"state"`
			Updated    string         `json:"last_updated"`
			Attributes map[string]any `json:"attributes"`
		}
		if err := json.Unmarshal(raw, &st); err != nil {
			return "", "", nil, err
		}
		return st.State, st.Updated, st.Attributes, nil
	}
}

// Radar: a radar's sensor (sensor.nina_viewer: the Pi's LD2410C): presence and distance, until ctx ends.
// Presence is someone in front of the screen as a radar's sensor says (her core.Presence's fields and JSON).
type Presence struct {
	Present, Near, InReach bool
	Distance               float64
	Trend                  string
}

func Radar(ctx context.Context, get Viewer, set func(Presence)) {
	last, stale := "", false
	tk := time.NewTicker(2 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
		var st struct {
			State      string
			Updated    string
			Attributes map[string]any
		}
		var err error
		if st.State, st.Updated, st.Attributes, err = get(ctx); err != nil {
			continue // no radar yet
		}
		// a reading that has not changed in 10 min is a radar gone (its Pi off): nobody, not a person
		// held at its last distance (2026-11-26: 0.54 m from the day before capped her bubble)
		if t, err := time.Parse(time.RFC3339Nano, st.Updated); err == nil && time.Since(t) > 10*time.Minute {
			if !stale {
				stale = true
				set(Presence{})
			}
			continue
		}
		if st.Updated == last {
			continue
		}
		last, stale = st.Updated, false
		p := Presence{Present: st.State == "present"}
		p.Distance, _ = st.Attributes["distance"].(float64)
		p.Near, _ = st.Attributes["near"].(bool)
		p.InReach, _ = st.Attributes["in_reach"].(bool)
		p.Trend, _ = st.Attributes["trend"].(string)
		set(p)
	}
}
