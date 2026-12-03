package binding

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-live/plugin"
)

// Registered as the home's integration, its Settings' Test included.
func TestItIsTheHome(t *testing.T) {
	p, ok := plugin.Lookup("home-assistant")
	if !ok {
		t.Fatal("not registered")
	}
	if _, ok := p.(plugin.Home); !ok {
		t.Fatal("not a home")
	}
	if _, ok := p.(plugin.Tester); !ok {
		t.Fatal("no test")
	}
}

// Without an address and token it says what to set, in words.
func TestNoAddressNoToken(t *testing.T) {
	_, err := ha{}.Test(context.Background(), plugin.Env{Config: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "address and token") {
		t.Fatalf("%v", err)
	}
	if _, err := (ha{}).Discover(context.Background(), plugin.Env{}, nil, nil); err == nil {
		t.Fatal("a discovery without a token")
	}
}

// Wired over a map, it gives her the home's parts; the old section's extras only when its config names them.
func TestWireHome(t *testing.T) {
	tok := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tok, []byte("t"), 0o600)
	m := &semhome.Map{}
	var h plugin.HomeWiring
	if err := (ha{}).WireHome(context.Background(), plugin.Env{Config: map[string]any{"url": "http://127.0.0.1:1", "token": tok}}, m, "", &h); err != nil {
		t.Fatal(err)
	}
	if h.Device == nil || h.Agenda == nil || h.Music == nil || h.Reader == nil || h.Watch == nil || h.URL == "" || len(h.Has) != 1 {
		t.Fatalf("%+v", h)
	}
	if len(h.Hosts) != 0 || h.Publish != nil || h.Presence != nil || h.Albums != nil {
		t.Fatal("the old home's extras without their config")
	}
	var old plugin.HomeWiring
	cfg := map[string]any{"url": "http://127.0.0.1:1", "token": tok, "persona_sensor": "sensor.nina_persona", "glow_script": "alexa_quiet",
		"radar": "sensor.nina_viewer", "albums": true}
	if err := (ha{}).WireHome(context.Background(), plugin.Env{Config: cfg}, m, "", &old); err != nil {
		t.Fatal(err)
	}
	if len(old.Hosts) != 1 || old.Hosts[0].Package != "glow" || old.Publish == nil || old.Presence == nil || old.Albums == nil {
		t.Fatal("the old section's extras lost")
	}
}

// What a Test finds, in words.
func TestFound(t *testing.T) {
	reg := discover.Registries{
		Areas: []discover.Area{{ID: "kitchen", Name: "Kitchen"}, {ID: "bedroom", Name: "Bedroom"}},
		Entities: []discover.Entity{{ID: "light.kitchen", Area: "kitchen"}, {ID: "switch.kettle", Area: "kitchen"},
			{ID: "fan.lab_supply_fan", Area: "bedroom", Device: "u"}, {ID: "fan.lab_extract_fan", Area: "bedroom", Device: "u"}},
		Devices: []discover.Device{{ID: "u", Name: "Lab", Area: "bedroom"}},
	}
	got := Found("2026.11.3", reg)
	want := "connected to Home Assistant 2026.11.3: a 2-room home, 1 light, 1 ventilation unit; 1 more device seen that she cannot switch yet"
	if got != want {
		t.Fatalf("%s\nwant %s", got, want)
	}
}
