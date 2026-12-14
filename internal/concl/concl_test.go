package concl

import (
	"reflect"
	"testing"
)

// What a rule concluded is read by its atoms; a Nina that tells only the name gets the same atoms (Was). CONTROLS: an
// atom whose name only begins alike, and a rule that concludes nothing for the light, give none.
func TestWhatARuleConcluded(t *testing.T) {
	eff := []string{"active(amber)", "on", "engage(amber, of_mood)", "moody(calm)", "released(x)"}
	if a, ok := Of(eff, "engage"); !ok || !reflect.DeepEqual(a, []string{"amber", "of_mood"}) {
		t.Errorf("engage: %q %v", a, ok)
	}
	if m, ok := First(eff, "moody"); !ok || m != "calm" {
		t.Errorf("moody: %q %v", m, ok)
	}
	if _, ok := Of(eff, "on"); !ok {
		t.Error("an atom without arguments was not found")
	}
	if _, ok := Of(eff, "release"); ok {
		t.Error("CONTROL: released read as release")
	}
	if w := Was("her_glow[M=calm,O=amber]"); !reflect.DeepEqual(w, []string{"engage(amber,of_mood)", "moody(calm)"}) {
		t.Errorf("her_glow: %q", w)
	}
	if w := Was("her_yours[M=calm]"); w != nil {
		t.Errorf("CONTROL: her_yours: %q", w)
	}
}
