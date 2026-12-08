package discover

import (
	"encoding/json"
	"strings"
	"testing"
)

// A discovery keeps the previous map's slots, a hand-written map's notes among its entries notwithstanding, and the
// person's words (moved from nina-live app/discover_test.go with the discovery, 2026-12-03).
func TestRunKeepsTheSlotsAndThePersonsWords(t *testing.T) {
	// the hand-written map put the kitchen light on l7 (with a hand-written map's notes, which a section of the map's
	// form cannot read: the slots read all the same)
	prev := []byte(`{"rooms": {"r4": {"name": "kitchen"}},
		"lights": {"l7": {"room": "r4", "entity": "light.kitchen", "words": ["kitchen light"]}, "l1": {"room": "r4", "entity": null}},
		"thermometers": {"r4": null, "_note": "not wired"}, "radar": {"r4": null}}`)
	reg := Registries{Areas: []Area{{ID: "hall", Name: "Hall"}, {ID: "kitchen", Name: "Kitchen"}},
		Entities: []Entity{{ID: "light.hall", Area: "hall"}, {ID: "light.kitchen", Area: "kitchen"}}}
	r, err := Run(reg, prev, []byte(`{"words": {"kitchen": ["galley"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	s := string(r.Map)
	for _, want := range []string{`"r4": {"name":"kitchen","words":["kitchen","galley"]`, `"l7": {"room":"r4"`, `"l1": {"room":"r1"`} {
		if !strings.Contains(s, want) {
			t.Errorf("the map lacks %s:\n%s", want, s)
		}
	}
	var rep struct {
		Candidates []Candidate `json:"candidates"`
	}
	if json.Unmarshal(r.Report, &rep) != nil || len(rep.Candidates) == 0 || !strings.Contains(r.Summary, "2 rooms, 2 lights") {
		t.Fatalf("report %s, summary %q", r.Report, r.Summary)
	}
	if _, err := Run(reg, nil, []byte(`{"words": [`)); err == nil {
		t.Fatal("overrides that do not read")
	}
}

// The report is what encoding/json wrote before (MarshalIndent, one space), and the overrides read as JSON.
func TestTheReportAsBefore(t *testing.T) {
	reg := apartment(t)
	r, err := Run(reg, nil, []byte(`{"exclude": ["light.counter_strip"], "words": {"office": ["den"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	_, rep := Discover(reg, nil, Overrides{Exclude: []string{"light.counter_strip"}, Words: map[string][]string{"office": {"den"}}})
	want, _ := json.MarshalIndent(rep, "", " ")
	if string(r.Report) != string(want)+"\n" {
		t.Fatalf("the report:\n%s\nwant\n%s", r.Report, want)
	}
	for _, bad := range []string{`[1]`, `{"words": {"a": "b"}}`, `{"exclude": "x"}`} {
		if _, err := Run(reg, nil, []byte(bad)); err == nil {
			t.Errorf("%s read", bad)
		}
	}
	for _, none := range []string{"", " \n", "null", "{}"} {
		if _, err := Run(reg, nil, []byte(none)); err != nil {
			t.Errorf("%q: %v", none, err)
		}
	}
}
