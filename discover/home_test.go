package discover

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// The reference houses (made up: nina-narratives sitl/homeloop/homes/{house,flat,thermostat}.yaml, through its fake Home
// Assistant): what this plugin tells the world is what the closed loop's stand-in (sitl/homeloop/discover.py) tells.
func TestTheHomeIsTheReferenceDiscoverys(t *testing.T) {
	for _, h := range []string{"house", "flat", "thermostat"} {
		t.Run(h, func(t *testing.T) {
			var raw struct {
				Floors   []Floor
				Areas    []Area
				Devices  []Device
				Entities []Entity
				States   []State
			}
			b, err := os.ReadFile("testdata/world/" + h + ".registries.json")
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(b, &raw); err != nil {
				t.Fatal(err)
			}
			got := HomeOf(Registries{Floors: raw.Floors, Areas: raw.Areas, Devices: raw.Devices, Entities: raw.Entities, States: raw.States})
			var want struct {
				Home       map[string]any
				Unmodelled []map[string]string
				Reads      []string
			}
			b, _ = os.ReadFile("testdata/world/" + h + ".home.json")
			if err := json.Unmarshal(b, &want); err != nil {
				t.Fatal(err)
			}
			delete(want.Home, "source") // hers to give: the provider's name in her configuration
			norm := func(v any) any {
				var out any
				b, _ := json.Marshal(v)
				json.Unmarshal(b, &out)
				return out
			}
			gh, wh := norm(got.Home).(map[string]any), norm(want.Home).(map[string]any)
			for _, k := range []string{"floors", "rooms"} {
				if !reflect.DeepEqual(gh[k], wh[k]) {
					t.Errorf("%s:\n got %v\nwant %v", k, gh[k], wh[k])
				}
			}
			gd, wd := gh["devices"].([]any), wh["devices"].([]any)
			if len(gd) != len(wd) {
				t.Fatalf("%d devices, want %d", len(gd), len(wd))
			}
			for i := range wd {
				if !reflect.DeepEqual(gd[i], wd[i]) {
					t.Errorf("device %d:\n got %v\nwant %v", i, gd[i], wd[i])
				}
			}
			gu := []map[string]string{}
			for _, u := range got.Unmodelled {
				gu = append(gu, map[string]string{"entity": u.Entity, "why": u.Why})
			}
			if want.Unmodelled == nil {
				want.Unmodelled = []map[string]string{}
			}
			if !reflect.DeepEqual(gu, want.Unmodelled) {
				t.Errorf("unmodelled %v, want %v", gu, want.Unmodelled)
			}
			if r := got.Reads(); !reflect.DeepEqual(r, want.Reads) {
				t.Errorf("reads %v, want %v", r, want.Reads)
			}
		})
	}
}

// An order carried as Home Assistant's action, each checked against the entity's own bounds and options.
func TestAnOrderIsCarriedByTheEntitysOwnService(t *testing.T) {
	lo, hi := 7.0, 35.0
	th := Thing{Domain: "climate", Kind: "climate", Levels: map[string]Level{"temperature": {Service: "climate.set_temperature", Field: "temperature", Min: &lo, Max: &hi}},
		Modes: map[string]Mode{"hvac_mode": {Service: "climate.set_hvac_mode", Field: "hvac_mode", Options: []string{"off", "heat"}}}}
	for _, c := range []struct {
		t                     Thing
		act, e, what, value   string
		attrs                 map[string]any
		service, field, error string
	}{
		{Thing{}, "turn_on", "light.k", "", "", nil, "light.turn_on", "", ""},
		{Thing{}, "stop", "cover.k", "", "", nil, "cover.stop_cover", "", ""},
		{Thing{}, "stop", "media_player.tv", "", "", nil, "media_player.media_stop", "", ""},
		{Thing{}, "stop", "light.k", "", "", nil, "", "", "stop is not light's"},
		{Thing{}, "shut", "cover.garage", "", "", nil, "cover.close_cover", "", ""},
		{th, "set", "climate.hall", "temperature", "21.5", nil, "climate.set_temperature", "temperature", ""},
		{th, "set", "climate.hall", "temperature", "40", nil, "", "", "temperature is between 7 and 35"},
		{th, "set", "climate.hall", "hvac_mode", "cool", nil, "", "", "hvac_mode is one of off, heat"},
		{th, "set", "climate.hall", "swing", "on", nil, "", "", "climate.hall has no swing"},
		{Thing{Kind: "setting"}, "set", "number.fan_speed", "value", "3", map[string]any{"min": 1.0, "max": 5.0}, "number.set_value", "value", ""},
		{Thing{Kind: "setting"}, "set", "select.mode", "value", "eco", map[string]any{"options": []any{"eco", "boost"}}, "select.select_option", "option", ""},
	} {
		s, data, why := Carry(c.t, c.act, c.e, c.what, c.value, c.attrs)
		if s != c.service || why != c.error || (c.field != "" && data[c.field] == nil) {
			t.Errorf("%s %s %s=%s: %q %v %q", c.act, c.e, c.what, c.value, s, data, why)
		}
	}
}

// A light's state goes to the world with its brightness as the level's own unit, a percentage.
func TestALightsBrightnessIsToldAsAPercentage(t *testing.T) {
	st := Told(map[string]any{"entity_id": "light.k", "state": "on", "attributes": map[string]any{"brightness": 128.0, "friendly_name": "K"}})
	if a := st["attributes"].(map[string]any); a["brightness_pct"] != 50.0 || a["brightness"] != 128.0 {
		t.Fatalf("%v", st)
	}
	if Told(map[string]any{"entity_id": "switch.k", "state": "on", "attributes": map[string]any{"friendly_name": "K"}}) != nil {
		t.Fatal("a state with nothing to tell otherwise is told as it is")
	}
}

// A window's contact (a binary_sensor of device class window) is a device of its room that reads window_open, the
// sensor her devices port names (signs(window_open, airing)): on while the window is open. It is read, never carried:
// no capability, no mode, nothing to order. CONTROL: a door's contact is no window (no nearest class): unmodelled.
func TestAWindowsContactReadsWindowOpen(t *testing.T) {
	window, door := map[string]any{"device_class": "window"}, map[string]any{"device_class": "door"}
	reg := Registries{Areas: []Area{{ID: "kitchen", Name: "Kitchen"}},
		Devices:  []Device{{ID: "w", Area: "kitchen", Name: "Kitchen window"}, {ID: "d", Area: "kitchen", Name: "Back door"}},
		Entities: []Entity{{ID: "binary_sensor.kitchen_window", Device: "w", UID: "e-w"}, {ID: "binary_sensor.back_door", Device: "d", UID: "e-d"}},
		States: []State{{ID: "binary_sensor.kitchen_window", State: "off", Attributes: window},
			{ID: "binary_sensor.back_door", State: "off", Attributes: door}}}
	h := HomeOf(reg)
	b, _ := json.Marshal(h.Home["devices"])
	var devs []map[string]any
	json.Unmarshal(b, &devs)
	if len(devs) != 1 {
		t.Fatalf("devices %v, want the window's contact alone", devs)
	}
	d := devs[0]
	want := map[string]any{"window_open": map[string]any{"on": "on", "off": "off"}}
	if d["entity"] != "binary_sensor.kitchen_window" || d["kind"] != "sensor" || d["device_class"] != "window" || d["room"] != "kitchen" ||
		!reflect.DeepEqual(d["read"], want) {
		t.Errorf("the window's contact: %v, want a sensor of the kitchen that reads %v", d, want)
	}
	if len(d["can"].([]any)) != 0 || len(d["modes"].(map[string]any)) != 0 || len(d["levels"].(map[string]any)) != 0 {
		t.Errorf("the window's contact can be ordered: can %v modes %v levels %v", d["can"], d["modes"], d["levels"])
	}
	found := false
	for _, u := range h.Unmodelled {
		found = found || u.Entity == "binary_sensor.back_door"
		if u.Entity == "binary_sensor.kitchen_window" {
			t.Errorf("the window's contact is unmodelled: %v", u)
		}
	}
	if !found {
		t.Errorf("CONTROL: the door's contact is not unmodelled: %v", h.Unmodelled)
	}
}

// A siren and an alarm panel are devices of their rooms of their own kinds (siren, alarm: metis-worlds home.Kinds),
// each with acts of its own: a siren sounded and silenced (siren.turn_on, turn_off), an alarm armed away and disarmed.
// An alarm reads on in any way armed, off disarmed. CONTROL: a panel that cannot arm away has no power (nothing her
// verbs could carry); no turn_on or turn_off reaches a siren or an alarm, and sound and arm no lamp.
func TestASirenAndAnAlarmPanelAreTheirOwnKinds(t *testing.T) {
	reg := Registries{Areas: []Area{{ID: "hall", Name: "Hall"}},
		Devices: []Device{{ID: "s", Area: "hall", Name: "Hall siren"}, {ID: "p", Area: "hall", Name: "House alarm"},
			{ID: "q", Area: "hall", Name: "Old panel"}},
		Entities: []Entity{{ID: "siren.hall", Device: "s", UID: "e-s"}, {ID: "alarm_control_panel.house", Device: "p", UID: "e-p"},
			{ID: "alarm_control_panel.old", Device: "q", UID: "e-q"}},
		States: []State{{ID: "siren.hall", State: "off", Attributes: map[string]any{"supported_features": 3.0}},
			{ID: "alarm_control_panel.house", State: "armed_home", Attributes: map[string]any{"supported_features": 3.0}},
			{ID: "alarm_control_panel.old", State: "disarmed", Attributes: map[string]any{"supported_features": 1.0}}}}
	h := HomeOf(reg)
	b, _ := json.Marshal(h.Home["devices"])
	var devs []map[string]any
	json.Unmarshal(b, &devs)
	by := map[string]map[string]any{}
	for _, d := range devs {
		by[d["entity"].(string)] = d
	}
	s, p, q := by["siren.hall"], by["alarm_control_panel.house"], by["alarm_control_panel.old"]
	if s == nil || s["kind"] != "siren" || !reflect.DeepEqual(s["can"], []any{"power"}) {
		t.Errorf("the siren: %v", s)
	}
	want := map[string]any{"power": map[string]any{"*": "on", "disarmed": "off"}}
	if p == nil || p["kind"] != "alarm" || !reflect.DeepEqual(p["can"], []any{"power"}) || !reflect.DeepEqual(p["read"], want) {
		t.Errorf("the alarm: %v, want an alarm with power that reads %v", p, want)
	}
	if q == nil || q["kind"] != "alarm" || len(q["can"].([]any)) != 0 {
		t.Errorf("CONTROL: a panel that cannot arm away can be ordered: %v", q)
	}
	for _, c := range [][3]string{{"arm", "alarm_control_panel.house", "alarm_control_panel.alarm_arm_away"},
		{"disarm", "alarm_control_panel.house", "alarm_control_panel.alarm_disarm"},
		{"sound", "siren.hall", "siren.turn_on"}, {"silence", "siren.hall", "siren.turn_off"},
		{"turn_on", "alarm_control_panel.house", ""}, {"turn_off", "alarm_control_panel.house", ""},
		{"turn_on", "siren.hall", ""}, {"turn_off", "siren.hall", ""}, {"sound", "light.hall", ""}, {"arm", "light.hall", ""}} {
		if got, _, why := Carry(Thing{}, c[0], c[1], "", "", nil); got != c[2] {
			t.Errorf("%s %s: %q (%s), want %s", c[0], c[1], got, why, c[2])
		}
	}
}

// A THERMOSTAT MEASURES ITS ROOM, AND ITS TARGET IS ITS SETTING (the Fire, 2026-12-16: a thermostat's target was read
// as the room's temperature, and the room had no thermometer). A climate whose state reports current_temperature and
// current_humidity declares them as what it measures of its room; its temperature attribute stays its level.
// CONTROLS: a thermostat whose state reports no current_temperature declares none; a water heater's
// current_temperature is its water's, never the room's.
func TestAThermostatMeasuresItsRoom(t *testing.T) {
	climate := map[string]any{"supported_features": 1.0, "min_temp": 7.0, "max_temp": 30.0, "temperature": 28.0,
		"current_temperature": 18.0, "current_humidity": 40.0, "hvac_modes": []any{"off", "heat"}}
	bare := map[string]any{"supported_features": 1.0, "min_temp": 7.0, "max_temp": 30.0, "temperature": 21.0, "hvac_modes": []any{"off", "heat"}}
	boiler := map[string]any{"supported_features": 1.0, "min_temp": 30.0, "max_temp": 75.0, "temperature": 60.0, "current_temperature": 55.0}
	reg := Registries{Areas: []Area{{ID: "living", Name: "Living room"}, {ID: "hall", Name: "Hall"}, {ID: "utility", Name: "Utility"}},
		Devices: []Device{{ID: "c", Area: "living", Name: "Heating"}, {ID: "b", Area: "hall", Name: "Hall heating"}, {ID: "w", Area: "utility", Name: "Boiler"}},
		Entities: []Entity{{ID: "climate.living", Device: "c", UID: "e-c"}, {ID: "climate.hall", Device: "b", UID: "e-b"},
			{ID: "water_heater.boiler", Device: "w", UID: "e-w"}},
		States: []State{{ID: "climate.living", State: "heat", Attributes: climate}, {ID: "climate.hall", State: "heat", Attributes: bare},
			{ID: "water_heater.boiler", State: "eco", Attributes: boiler}}}
	b, _ := json.Marshal(HomeOf(reg).Home["devices"])
	var devs []map[string]any
	json.Unmarshal(b, &devs)
	by := map[string]map[string]any{}
	for _, d := range devs {
		by[d["entity"].(string)] = d
	}
	want := map[string]any{"temperature": "current_temperature", "humidity": "current_humidity"}
	if d := by["climate.living"]; d == nil || !reflect.DeepEqual(d["measures"], want) {
		t.Fatalf("the thermostat's measures: %v, want %v", d, want)
	}
	if lv, _ := by["climate.living"]["levels"].(map[string]any)["temperature"].(map[string]any); lv == nil || lv["from"] != "temperature" {
		t.Errorf("the thermostat's setting: %v, want its level read from temperature", by["climate.living"]["levels"])
	}
	if d := by["climate.hall"]; d == nil || d["measures"] != nil {
		t.Errorf("CONTROL: a thermostat that reports no measure declares %v", d)
	}
	if d := by["water_heater.boiler"]; d == nil || d["measures"] != nil {
		t.Errorf("CONTROL: the boiler's water is its room's: %v", d)
	}
}
