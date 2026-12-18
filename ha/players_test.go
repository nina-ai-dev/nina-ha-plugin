package ha

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// fakePlayers: Home Assistant's media players (state, media) and what was called on them; media_pause and
// media_play move a player between playing and paused as Home Assistant does.
type fakePlayers struct {
	mu    sync.Mutex
	st    map[string][2]string // id → state, media_content_id
	calls []string
}

func (f *fakePlayers) set(id, state, media string) {
	f.mu.Lock()
	f.st[id] = [2]string{state, media}
	f.mu.Unlock()
}

func (f *fakePlayers) get(_ context.Context, id string) (string, map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.st[id]
	if !ok {
		return "unavailable", map[string]any{}, nil
	}
	return s[0], map[string]any{"media_content_id": s[1]}, nil
}

func (f *fakePlayers) call(_ context.Context, domain, service string, data map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := data["entity_id"].(string)
	f.calls = append(f.calls, service+" "+id)
	s := f.st[id]
	switch service {
	case "media_pause":
		if s[0] == "playing" {
			s[0] = "paused"
		}
	case "media_play":
		if s[0] == "paused" {
			s[0] = "playing"
		}
	}
	f.st[id] = s
	return nil
}

func (f *fakePlayers) did() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "|")
}

// The listed players: the one playing paused at Hush and played on at Continue; twice changes nothing.
// CONTROLS: a player not listed is never touched; one idle at Hush is not played at Continue; one the person
// stopped, or that plays something else, while she listened, is left be.
func TestHushPausesTheListedPlayersAndContinuePlaysThemOn(t *testing.T) {
	f := &fakePlayers{st: map[string][2]string{}}
	f.set("media_player.tv", "playing", "netflix:1")
	f.set("media_player.kitchen", "idle", "")
	f.set("media_player.bedroom", "playing", "radio:a")
	f.set("media_player.speaker", "playing", "song:1")
	f.set("media_player.other", "playing", "x") // not listed
	p := &Players{IDs: []string{"media_player.tv", "media_player.kitchen", "media_player.bedroom", "media_player.speaker"}, Get: f.get, Call: f.call}
	ctx := context.Background()
	if n := p.Hush(ctx); n != 3 {
		t.Fatalf("paused %d, want 3 (%s)", n, f.did())
	}
	if n := p.Hush(ctx); n != 0 {
		t.Fatalf("a second hush paused %d", n)
	}
	f.set("media_player.bedroom", "idle", "")         // the person stopped it
	f.set("media_player.speaker", "paused", "song:2") // something else put on, paused
	if n := p.Continue(ctx); n != 1 {
		t.Fatalf("played on %d, want 1 (%s)", n, f.did())
	}
	if n := p.Continue(ctx); n != 0 {
		t.Fatalf("a second continue played %d", n)
	}
	want := "media_pause media_player.tv|media_pause media_player.bedroom|media_pause media_player.speaker|media_play media_player.tv"
	if g := f.did(); g != want {
		t.Fatalf("Home Assistant got\n%s\nwant\n%s", g, want)
	}
	if strings.Contains(f.did(), "media_player.other") || strings.Contains(f.did(), "media_player.kitchen") {
		t.Fatalf("CONTROL: a player not listed, or idle, touched: %s", f.did())
	}
	if (&Players{Get: f.get, Call: f.call}).Hush(ctx) != 0 {
		t.Fatal("CONTROL: none listed (the default): nothing paused")
	}
}

// Her own player's state as her hush reads it: playing, paused, or idle for anything else, and what it plays.
func TestHerPlayersState(t *testing.T) {
	f := &fakePlayers{st: map[string][2]string{"media_player.music_player_daemon": {"playing", "http://jazz"}}}
	m := Music{Call: f.call}
	ctx := context.Background()
	if s, _ := m.State(ctx, f.get); s != (PlayerState{State: "playing", Media: "http://jazz"}) {
		t.Fatalf("%+v", s)
	}
	m.Pause(ctx)
	if s, _ := m.State(ctx, f.get); s.State != "paused" {
		t.Fatalf("paused: %+v", s)
	}
	m.Resume(ctx)
	f.set("media_player.music_player_daemon", "off", "")
	if s, _ := m.State(ctx, f.get); s.State != "idle" {
		t.Fatalf("CONTROL: off is idle: %+v", s)
	}
}

// hush_players from her Settings' text or a list; anything not a media player dropped.
func TestHushPlayersConfig(t *testing.T) {
	if g := ReadConfig(map[string]any{"hush_players": "media_player.tv, media_player.echo light.x"}).HushPlayers; strings.Join(g, " ") != "media_player.tv media_player.echo" {
		t.Fatalf("%v", g)
	}
	if g := ReadConfig(map[string]any{"hush_players": []any{"media_player.tv"}}).HushPlayers; len(g) != 1 {
		t.Fatalf("%v", g)
	}
	if g := ReadConfig(map[string]any{}).HushPlayers; len(g) != 0 {
		t.Fatalf("CONTROL: none by default: %v", g)
	}
}
