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
	_, err := ha{}.Test(context.Background(), plugin.Env{Config: map[string]any{}, ConfigDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "address and token") {
		t.Fatalf("%v", err)
	}
	if _, err := (ha{}).Discover(context.Background(), plugin.Env{}, nil, nil); err == nil {
		t.Fatal("a discovery without a token")
	}
}

// Wired over a map, it gives her the home's parts; the old section's extras only when its config names them, or the
// deployment's old hass: section is set (not via mcp).
func TestWireHome(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "token"), []byte("t"), 0o600)
	m := &semhome.Map{}
	var h plugin.HomeWiring
	if err := (ha{}).WireHome(context.Background(), plugin.Env{Config: map[string]any{"url": "http://127.0.0.1:1"}, ConfigDir: dir}, m, "", &h); err != nil {
		t.Fatal(err)
	}
	if h.Device == nil || h.Agenda == nil || h.AgendaHandles["shopping"] == "" || h.Music == nil || h.Reader == nil || h.Watch == nil || len(h.Has) != 1 {
		t.Fatalf("%+v", h)
	}
	if len(h.Hosts) != 0 || h.Publish != nil || h.Presence != nil || h.Albums != nil {
		t.Fatal("the old home's extras without their config")
	}
	cfg := map[string]any{"url": "http://127.0.0.1:1", "persona_sensor": "sensor.nina_persona", "glow_script": "alexa_quiet",
		"radar": "sensor.nina_viewer", "albums": true}
	old := map[string]any{"url": "http://127.0.0.1:1"}
	for name, env := range map[string]plugin.Env{
		"its config":      {Config: cfg, ConfigDir: dir},
		"the old section": {Config: map[string]any{}, ConfigDir: dir, Section: func(n string) map[string]any { return map[string]map[string]any{"hass": old}[n] }},
	} {
		var w plugin.HomeWiring
		if err := (ha{}).WireHome(context.Background(), env, m, "", &w); err != nil {
			t.Fatal(err)
		}
		if len(w.Hosts) != 1 || w.Hosts[0].Package != "glow" || w.Publish == nil || w.Presence == nil || w.Albums == nil {
			t.Fatalf("%s: the old home's extras lost", name)
		}
	}
	viaMCP := plugin.Env{Config: map[string]any{}, ConfigDir: dir, Section: func(string) map[string]any { return map[string]any{"url": "http://x", "via": "mcp"} }}
	if c := Of(viaMCP); c.GlowScript != "" || c.URL != "http://127.0.0.1:8123" {
		t.Fatalf("via mcp is the deployment's own: %+v", c)
	}
}

// Home Assistant's address: its settings', else the old section's, else the local socket; its token: its settings
// folder's file only, never nina.yaml's (moved from nina-live's TestHassConfig).
func TestItsAddressAndToken(t *testing.T) {
	dir := t.TempDir()
	sec := func(string) map[string]any {
		return map[string]any{"url": "http://homeassistant.local:8123", "token": "/old.token"}
	}
	if c := Of(plugin.Env{Config: map[string]any{}, ConfigDir: dir, Section: sec}); c.URL != "http://homeassistant.local:8123" || c.Token != "" || c.TokenFile != "" {
		t.Fatalf("the old section: %+v", c)
	}
	if c := Of(plugin.Env{Config: map[string]any{}}); c.URL != "http://127.0.0.1:8123" {
		t.Fatalf("no address anywhere: %+v", c)
	}
	os.WriteFile(filepath.Join(dir, "token"), []byte("t"), 0o600)
	if c := Of(plugin.Env{Config: map[string]any{"url": "http://typed", "token": "the token's value"}, ConfigDir: dir, Section: sec}); c.URL != "http://typed" || c.TokenFile != filepath.Join(dir, "token") {
		t.Fatalf("the settings': %+v", c)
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
