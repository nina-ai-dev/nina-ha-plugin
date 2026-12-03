package discover

import "testing"

// Every room and device discovery saw is a candidate: bound ones with their slot, an excluded one with its reason,
// a ventilation unit by its supply fan and its device.
func TestCandidates(t *testing.T) {
	reg := apartment(t)
	m, rep := Discover(reg, nil, Overrides{})
	if len(m.Lights) == 0 || len(m.Units) == 0 {
		t.Fatalf("the apartment: %d lights, %d units", len(m.Lights), len(m.Units))
	}
	count := map[string]int{}
	var unit Candidate
	for _, c := range rep.Candidates {
		if c.Status == "bound" {
			count[c.Kind]++
			if c.Slot == "" {
				t.Fatalf("bound without a slot: %+v", c)
			}
		}
		if c.Kind == "ventilation" && c.Status == "bound" {
			unit = c
		}
	}
	if count["room"] != len(m.Rooms) || count["light"] != len(m.Lights) || count["ventilation"] != len(m.Units) || count["tv"] != len(m.TVs) {
		t.Fatalf("bound %v; map rooms %d lights %d units %d tvs %d", count, len(m.Rooms), len(m.Lights), len(m.Units), len(m.TVs))
	}
	if len(m.Units) > 0 && (unit.Device == "" || unit.Entity == "" || unit.Entity[:4] != "fan.") {
		t.Fatalf("unit: %+v", unit)
	}
	var light string
	for s, d := range m.Lights {
		if d.Entity != nil {
			light = *d.Entity
			_ = s
			break
		}
	}
	_, rep = Discover(reg, nil, Overrides{Exclude: []string{light}})
	for _, c := range rep.Candidates {
		if c.Entity == light {
			if c.Status != "excluded" || c.Slot != "" {
				t.Fatalf("excluded light: %+v", c)
			}
			return
		}
	}
	t.Fatalf("%s excluded: not a candidate", light)
}
