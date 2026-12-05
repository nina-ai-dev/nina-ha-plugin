package ha

// Home Assistant's service vocabularies for her agenda and her music, and the agenda's handles on Home Assistant's
// entities (moved from nina-live agenda/ and music/, 2026-12-03: Home Assistant's code out of the persona).

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/nina-ai-dev/nina-live/agenda"
)

// AgendaHandles are Pascal's (2026-11-24): Nina's Google calendar, the local test pair, the person's
// own Google calendar (read only, by the rules), Google Tasks' default list.
var AgendaHandles = map[string]string{
	"nina_cal": "calendar.nina", "nina_local": "calendar.nina_local", "person_cal": "calendar.aaosdeveloper_gmail_com",
	"my_tasks": "todo.my_tasks", "nina_todo": "todo.nina_local", "shopping": "todo.shopping_list",
}

// Agenda is the agenda in Home Assistant's service vocabulary (calendar.create_event, todo.add_item,
// todo.remove_item, todo.get_items): Call is its client's service call (hass.Client.Service), Response the
// same with return_response (nil: items not known).
type Agenda struct {
	Call     func(ctx context.Context, domain, service string, data map[string]any) error
	Response func(ctx context.Context, domain, service string, data map[string]any) (map[string]json.RawMessage, error)
}

func (a Agenda) CreateEvent(ctx context.Context, id, summary, start, end, note string) error {
	return a.Call(ctx, "calendar", "create_event", map[string]any{"entity_id": id, "summary": summary,
		"start_date_time": start, "end_date_time": end, "description": note})
}

func (a Agenda) AddItem(ctx context.Context, id, summary, due, note string) error {
	data := map[string]any{"entity_id": id, "item": summary, "description": note}
	if due != "" {
		data["due_date"] = due
	}
	err := a.Call(ctx, "todo", "add_item", data)
	if err != nil && strings.Contains(err.Error(), "does not support setting field: description") {
		delete(data, "description") // Home Assistant's own shopping list has no description (Pascal, 2026-11-26)
		err = a.Call(ctx, "todo", "add_item", data)
	}
	return err
}

func (a Agenda) RemoveItem(ctx context.Context, id, item string) error {
	return a.Call(ctx, "todo", "remove_item", map[string]any{"entity_id": id, "item": item})
}

func (a Agenda) Items(ctx context.Context, id string) ([]string, error) {
	if a.Response == nil {
		return nil, agenda.ErrNoItems
	}
	r, err := a.Response(ctx, "todo", "get_items", map[string]any{"entity_id": id})
	if err != nil {
		return nil, err
	}
	var l struct {
		Items []struct{ Summary string } `json:"items"`
	}
	if err := json.Unmarshal(r[id], &l); err != nil {
		return nil, err
	}
	var out []string
	for _, it := range l.Items {
		out = append(out, it.Summary)
	}
	return out, nil
}

// Music is a Home Assistant media player (media_player.play_media, media_stop, volume_set): Call is its
// client's service call (hass.Client.Service), Player the entity (default media_player.music_player_daemon).
type Music struct {
	Call   func(ctx context.Context, domain, service string, data map[string]any) error
	Player string
}

// Entity is the player's entity id.
func (a Music) Entity() string { return a.entity() }

func (a Music) entity() string {
	if a.Player != "" {
		return a.Player
	}
	return "media_player.music_player_daemon"
}

func (a Music) Play(ctx context.Context, url string) error {
	return a.Call(ctx, "media_player", "play_media", map[string]any{"entity_id": a.entity(), "media_content_type": "music", "media_content_id": url})
}

func (a Music) Stop(ctx context.Context) error {
	return a.Call(ctx, "media_player", "media_stop", map[string]any{"entity_id": a.entity()})
}

func (a Music) Volume(ctx context.Context, v float64) error {
	return a.Call(ctx, "media_player", "volume_set", map[string]any{"entity_id": a.entity(), "volume_level": v})
}
