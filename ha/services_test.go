package ha

import (
	"context"
	"fmt"
	"testing"
)

// Home Assistant's own shopping list has no description: the item is added again without it (Pascal, 2026-11-26;
// moved from nina-live's core test with the vocabulary).
func TestTheShoppingListTakesNoDescription(t *testing.T) {
	var got []map[string]any
	a := Agenda{Call: func(_ context.Context, domain, service string, data map[string]any) error {
		if data["entity_id"] == "todo.shopping_list" && data["description"] != nil {
			return fmt.Errorf("HTTP 400 /api/services/todo/add_item: {\"message\":\"Entity does not support setting field: description\"}")
		}
		got = append(got, data)
		return nil
	}}
	if err := a.AddItem(context.Background(), "todo.shopping_list", "Milk", "", "Nina's"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["item"] != "Milk" || got[0]["description"] != nil {
		t.Fatalf("%v", got)
	}
}

// The process still takes home.overrides as YAML (as Nina gave them before): they reach the discovery as JSON, and
// JSON comes through the same. CONTROL: what does not read is an error; none is none.
func TestOverridesFromYAML(t *testing.T) {
	for in, want := range map[string]string{"words: {kitchen: [galley]}\nexclude: [light.x]\n": `{"words":{"kitchen":["galley"]},"exclude":["light.x"]}`,
		`{"words": {"kitchen": ["galley"]}}`: `{"words":{"kitchen":["galley"]},"exclude":null}`, "": ""} {
		got, err := OverridesJSON([]byte(in))
		if err != nil || string(got) != want {
			t.Errorf("%q: %s %v, want %s", in, got, err, want)
		}
	}
	if _, err := OverridesJSON([]byte("words: [")); err == nil {
		t.Error("CONTROL: overrides that do not read")
	}
}
