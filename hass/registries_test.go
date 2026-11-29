package hass

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/websocket"
)

// The registries and the states, listed in one session (answers in any order), for the home's discovery.
func TestTheRegistriesAreListed(t *testing.T) {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		c.WriteJSON(map[string]string{"type": "auth_required"})
		var auth map[string]string
		c.ReadJSON(&auth)
		c.WriteJSON(map[string]string{"type": "auth_ok"})
		ids := map[string]float64{}
		for i := 0; i < 4; i++ {
			var req map[string]any
			c.ReadJSON(&req)
			ids[req["type"].(string)] = req["id"].(float64)
		}
		res := map[string]any{
			"get_states":                  []map[string]any{{"entity_id": "light.hall", "state": "off", "attributes": map[string]any{"friendly_name": "Hall"}}},
			"config/entity_registry/list": []map[string]any{{"entity_id": "light.hall", "device_id": "d1", "area_id": nil, "disabled_by": nil}},
			"config/device_registry/list": []map[string]any{{"id": "d1", "area_id": "hall", "name": "Hall light"}},
			"config/area_registry/list":   []map[string]any{{"area_id": "hall", "name": "Hall", "aliases": []string{"entrance"}}},
		}
		for _, k := range []string{"get_states", "config/entity_registry/list", "config/device_registry/list", "config/area_registry/list"} {
			c.WriteJSON(map[string]any{"id": ids[k], "type": "result", "success": true, "result": res[k]})
		}
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL, Token: "t", HTTP: srv.Client()}
	reg, err := c.Registries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Areas) != 1 || reg.Areas[0].Aliases[0] != "entrance" || reg.Devices[0].Area != "hall" ||
		reg.Entities[0].Device != "d1" || reg.States[0].Attributes["friendly_name"] != "Hall" {
		t.Fatalf("%+v", reg)
	}
}
