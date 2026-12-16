package hamod

import (
	"strings"
	"testing"
	"time"
)

// TestAnAlarmThatAsksForACodeIsNotTaken: her ARM and DISARM are carried as alarm_arm_away and alarm_disarm with no
// code (she never asks for one, carries or keeps one). A panel that asks for a code refuses (400): the order comes
// back not taken ({ok: false} and Home Assistant's why), which her host makes the rules' failed(ACT), said as not
// reached; one call each, never tried again. CONTROL: a panel that asks for none is armed and disarmed.
func TestAnAlarmThatAsksForACodeIsNotTaken(t *testing.T) {
	f := newFakeHA(t)
	f.needCode = map[string]bool{"alarm_control_panel.house": true}
	p, h, _ := wired(t, f, nil)
	h.pump(p, 100*time.Millisecond)
	f.took()
	for _, act := range []string{"turn_on", "turn_off"} {
		txt, e := tool(p, "nina_home_do", map[string]any{"act": act, "entity": "alarm_control_panel.house"})
		if e || !strings.Contains(txt, `"ok":false`) || !strings.Contains(txt, "requires a code") {
			t.Errorf("%s on a panel that asks for a code: %s (error %v), want not taken, with its why", act, txt, e)
		}
		if txt, e := tool(p, "nina_home_do", map[string]any{"act": act, "entity": "alarm_control_panel.garage"}); e || txt != `{"ok":true}` {
			t.Errorf("CONTROL: %s on a panel that asks for none: %s", act, txt)
		}
	}
	calls := f.took()
	want := []string{`POST /api/services/alarm_control_panel/alarm_arm_away {"entity_id":"alarm_control_panel.house"}`,
		`POST /api/services/alarm_control_panel/alarm_arm_away {"entity_id":"alarm_control_panel.garage"}`,
		`POST /api/services/alarm_control_panel/alarm_disarm {"entity_id":"alarm_control_panel.house"}`,
		`POST /api/services/alarm_control_panel/alarm_disarm {"entity_id":"alarm_control_panel.garage"}`}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("Home Assistant was asked\n%s\nwant each once, with no code\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
}
