package hass

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nina-ai-dev/nina-ha-plugin/discover"
)

// Registries are Home Assistant's registries and states, for Nina's home discovery (nina-live discover/): one
// websocket session, its areas, devices, entities and states listed, closed. Read only.
func (c *Client) Registries(ctx context.Context) (discover.Registries, error) {
	var reg discover.Registries
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, c.wsURL(), nil)
	if err != nil {
		return reg, err
	}
	defer conn.Close()
	go func() { <-ctx.Done(); conn.Close() }()
	conn.SetReadLimit(1 << 26)
	var m msg
	if err := conn.ReadJSON(&m); err != nil || m.Type != "auth_required" {
		return reg, fmt.Errorf("unexpected greeting: %v %s", err, m.Type)
	}
	if err := conn.WriteJSON(map[string]string{"type": "auth", "access_token": c.Token}); err != nil {
		return reg, err
	}
	if err := conn.ReadJSON(&m); err != nil {
		return reg, err
	}
	if m.Type != "auth_ok" {
		return reg, fmt.Errorf("%w: %s", ErrAuth, m.Message)
	}
	asks := []struct {
		kind string
		into any
	}{{"config/area_registry/list", &reg.Areas}, {"config/device_registry/list", &reg.Devices},
		{"config/entity_registry/list", &reg.Entities}, {"get_states", &reg.States}}
	for i, a := range asks {
		if err := conn.WriteJSON(map[string]any{"id": i + 1, "type": a.kind}); err != nil {
			return reg, err
		}
	}
	for got := 0; got < len(asks); {
		var r struct {
			ID      int             `json:"id"`
			Type    string          `json:"type"`
			Success bool            `json:"success"`
			Result  json.RawMessage `json:"result"`
			Error   struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := conn.ReadJSON(&r); err != nil {
			return reg, err
		}
		if r.Type != "result" || r.ID < 1 || r.ID > len(asks) {
			continue
		}
		if !r.Success {
			return reg, fmt.Errorf("%s: %s", asks[r.ID-1].kind, r.Error.Message)
		}
		if err := json.Unmarshal(r.Result, asks[r.ID-1].into); err != nil {
			return reg, fmt.Errorf("%s: %w", asks[r.ID-1].kind, err)
		}
		got++
	}
	return reg, nil
}
