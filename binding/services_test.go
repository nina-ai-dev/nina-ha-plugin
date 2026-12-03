package binding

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
