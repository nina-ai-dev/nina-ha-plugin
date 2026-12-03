package discover

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write testdata/apartment.map.json from the discovery")

func apartment(t *testing.T) Registries {
	t.Helper()
	b, err := os.ReadFile("testdata/apartment.json")
	if err != nil {
		t.Fatal(err)
	}
	var ap struct {
		Registry struct {
			Areas    []Area   `json:"areas"`
			Devices  []Device `json:"devices"`
			Entities []Entity `json:"entities"`
		} `json:"registry"`
		States []State `json:"states"`
	}
	if err := json.Unmarshal(b, &ap); err != nil {
		t.Fatal(err)
	}
	return Registries{Areas: ap.Registry.Areas, Devices: ap.Registry.Devices, Entities: ap.Registry.Entities, States: ap.States}
}

// The five-room apartment (the SITL's, as Home Assistant's registries list it) maps as the golden says: every area a
// room, the lights, the recuperators and the TVs on their slots with their words, the sensors per room, the noise out.
func TestTheApartmentIsDiscoveredFromItsRegistries(t *testing.T) {
	m, rep := Discover(apartment(t), nil, Overrides{})
	got := m.JSON("")
	if *update {
		os.WriteFile("testdata/apartment.map.json", got, 0o644)
	}
	want, _ := os.ReadFile("testdata/apartment.map.json")
	if !bytes.Equal(got, want) {
		t.Errorf("the map (go test ./discover -update to accept):\n%s", got)
	}
	for _, s := range []string{"light.old_lamp: disabled", "light.all_lights: hidden", "sensor.pixel_9_battery_level: no area",
		"sensor.living_room_thermometer_battery: diagnostic"} {
		if !contains(rep.Skipped, s) {
			t.Errorf("skipped lacks %q: %v", s, rep.Skipped)
		}
	}
	if len(m.Rooms) != 8 || len(m.Lights) != 13 || len(m.Units) != 2 || len(m.TVs) != 2 || len(rep.Overflow) != 0 {
		t.Errorf("rooms %d lights %d units %d tvs %d overflow %v", len(m.Rooms), len(m.Lights), len(m.Units), len(m.TVs), rep.Overflow)
	}
	if e := m.Lights["l10"]; e.Room != "r8" || *e.Entity != "light.kitchen_ceiling_2" {
		t.Errorf("an entity's own area over its device's: %+v", e)
	}
	if m.Radar["r1"] != "binary_sensor.living_room_presence" || m.Radar["r8"] != "binary_sensor.hallway_motion" {
		t.Errorf("radar: %v", m.Radar)
	}
}

// A slot, once given, stays: a new light takes a free slot, a light gone frees its own, the others keep theirs.
func TestTheSlotsStayAcrossDiscoveries(t *testing.T) {
	reg := apartment(t)
	first, _ := Discover(reg, nil, Overrides{})
	var es []Entity
	for _, e := range reg.Entities {
		if e.ID != "light.floor_lamp" { // the floor lamp unplugged for good
			es = append(es, e)
		}
	}
	reg.Entities = append([]Entity{{ID: "light.reading_lamp", Device: "d_of_desk", Original: "Reading lamp", Platform: "yeelight"}}, es...)
	reg.Areas = append([]Area{{ID: "balcony", Name: "Balcony"}}, reg.Areas[:7]...) // the hallway gone, a balcony first
	second, rep := Discover(reg, first, Overrides{Words: map[string][]string{"living_room": {"lab"}}, Exclude: []string{"light.counter_strip"}})
	for s, d := range first.Lights {
		if *d.Entity == "light.floor_lamp" || *d.Entity == "light.counter_strip" {
			continue
		}
		if d2, ok := second.Lights[s]; !ok || *d2.Entity != *d.Entity {
			if d.Room != "r8" { // the hallway's lights went with it
				t.Errorf("%s moved: %v → %v", s, *d.Entity, second.Lights[s])
			}
		}
	}
	if d := second.Lights["l2"]; d.Entity == nil || *d.Entity != "light.reading_lamp" {
		t.Errorf("the new light takes the freed slot: %+v (%v)", second.Lights["l2"], rep.Bound)
	}
	if r := second.Rooms["r8"]; r.Area != "balcony" || second.Rooms["r1"].Area != "living_room" {
		t.Errorf("rooms: r1 %+v r8 %+v", second.Rooms["r1"], r)
	}
	if !contains(second.Rooms["r1"].Words, "lab") || !contains(rep.Skipped, "light.counter_strip: excluded") {
		t.Errorf("the overrides: %v %v", second.Rooms["r1"].Words, rep.Skipped)
	}
}

// What does not fit is reported, never silently dropped.
func TestWhatDoesNotFitIsReported(t *testing.T) {
	reg := Registries{Areas: []Area{{ID: "big", Name: "Hall"}}}
	for i := 0; i < 18; i++ {
		reg.Entities = append(reg.Entities, Entity{ID: "light.spot_" + string(rune('a'+i)), Area: "big", Platform: "x"})
	}
	m, rep := Discover(reg, nil, Overrides{})
	if len(m.Lights) != 16 || len(rep.Overflow) != 2 || !strings.Contains(rep.Overflow[0], "16 slots") {
		t.Errorf("lights %d overflow %v", len(m.Lights), rep.Overflow)
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// A ventilation unit's own sensors (the air it moves) and an outside one are not the room's thermometer (Pascal's
// recuperators report the outside air's temperature).
func TestARecuperatorsOutsideAirIsNotTheRoomsTemperature(t *testing.T) {
	temp := map[string]any{"device_class": "temperature"}
	reg := Registries{Areas: []Area{{ID: "bedroom", Name: "Bedroom"}}, Devices: []Device{{ID: "v", Area: "bedroom", Name: "badriom"}},
		Entities: []Entity{{ID: "fan.badriom_supply_fan", Device: "v"}, {ID: "fan.badriom_extract_fan", Device: "v"},
			{ID: "sensor.badriom_outside_temperature", Device: "v"}, {ID: "sensor.badriom_room_temperature", Device: "v"},
			{ID: "sensor.balcony_outdoor_temperature", Area: "bedroom"}},
		States: []State{{ID: "sensor.badriom_outside_temperature", Attributes: temp}, {ID: "sensor.badriom_room_temperature", Attributes: temp},
			{ID: "sensor.balcony_outdoor_temperature", Attributes: temp}}}
	m, _ := Discover(reg, nil, Overrides{})
	if len(m.Thermometers) != 0 || len(m.Units) != 1 || !contains(m.Units["u1"].Words, "bedroom fan") || !contains(m.Units["u1"].Words, "badriom ventilation") {
		t.Errorf("thermometers %v units %+v", m.Thermometers, m.Units)
	}
}
