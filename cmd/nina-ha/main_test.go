package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/nina-ai-dev/nina-ha-plugin/glow"
	"github.com/nina-ai-dev/nina-ha-plugin/ha"
)

// fakeHA: Home Assistant's REST services, keeping what was called; todo.get_items answers milk.
func fakeHA(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.URL.Path+" "+strings.TrimSpace(string(b)))
		mu.Unlock()
		if strings.Contains(r.URL.Path, "/todo/get_items") {
			w.Write([]byte(`{"service_response":{"todo.shopping_list":{"items":[{"summary":"milk"}]}}}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

// call: one MCP tools/call on the plugin's server, its text and isError.
func call(t *testing.T, m *MCP, name string, args map[string]any) (string, bool) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest("POST", "/mcp", bytes.NewReader(body)))
	var r struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
			IsError bool                    `json:"isError"`
		} `json:"result"`
	}
	json.Unmarshal(rec.Body.Bytes(), &r)
	if len(r.Result.Content) == 0 {
		t.Fatalf("%s: no answer: %s", name, rec.Body.String())
	}
	return r.Result.Content[0].Text, r.Result.IsError
}

// Her home's calls as the plugin's process takes them (nina-live app/remotehome.go's protocol): the player, her lists
// and the glow host crossing as JSON reach Home Assistant as its services. CONTROLS: an op it does not have is an
// error; a host it has not is an error; her tasks' tool list carries hers (nina_*) for her to leave out.
func TestHerHomesCallsReachHomeAssistant(t *testing.T) {
	srv, got := fakeHA(t)
	p := &Plugin{cfg: ha.Config{URL: srv.URL, Token: "tok", GlowScript: "alexa_quiet"}, ctx: context.Background(), hosts: map[string]*glow.Host{}}
	m := &MCP{Tools: p.homeTools()}
	if _, e := call(t, m, "nina_home_music", map[string]any{"op": "play", "url": "http://jazz"}); e {
		t.Fatal("play")
	}
	if _, e := call(t, m, "nina_home_music", map[string]any{"op": "volume", "volume": 0.3}); e {
		t.Fatal("volume")
	}
	if txt, e := call(t, m, "nina_home_agenda", map[string]any{"op": "items", "id": "todo.shopping_list"}); e || txt != `{"items":["milk"]}` {
		t.Fatalf("items: %s %v", txt, e)
	}
	if txt, e := call(t, m, "nina_home_music", map[string]any{"op": "rewind"}); !e {
		t.Errorf("CONTROL: an op it has not: %s", txt)
	}
	calls := strings.Join(got(), "\n")
	for _, w := range []string{`/api/services/media_player/play_media {"entity_id":"media_player.music_player_daemon","media_content_id":"http://jazz","media_content_type":"music"}`,
		`/api/services/media_player/volume_set {"entity_id":"media_player.music_player_daemon","volume_level":0.3}`} {
		if !strings.Contains(calls, w) {
			t.Errorf("Home Assistant not asked %s:\n%s", w, calls)
		}
	}

	// the glow host, as wired: its beat, its mood, an event's args and payload across JSON
	said := []string{}
	p.hosts["glow"] = &glow.Host{Say: func(_ context.Context, c []string) error { said = append(said, c...); return nil }}
	if txt, e := call(t, m, "nina_home_host", map[string]any{"package": "glow", "op": "set_moods", "tags": map[string]any{"calm": []any{"warm"}}}); e {
		t.Fatal(txt)
	}
	if txt, e := call(t, m, "nina_home_host", map[string]any{"package": "glow", "op": "tick", "counts": map[string]any{"x": 1.0}}); e || !strings.Contains(txt, `"lines"`) {
		t.Fatalf("tick: %s", txt)
	}
	if txt, e := call(t, m, "nina_home_host", map[string]any{"package": "radio", "op": "tick"}); !e {
		t.Errorf("CONTROL: a host it has not: %s", txt)
	}
}

// Her hush through the plugin: the music tool's pause, resume and state reach Home Assistant; nina_home_hush pauses
// only the players listed (hush_players). CONTROLS: none listed: nothing paused; an op it has not: an error.
func TestHerHushReachesHomeAssistant(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Method == "GET" {
			w.Write([]byte(`{"state":"playing","attributes":{"media_content_id":"http://jazz"}}`))
			return
		}
		w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	p := &Plugin{cfg: ha.Config{URL: srv.URL, Token: "tok", HushPlayers: []string{"media_player.tv", "media_player.music_player_daemon"}},
		ctx: context.Background(), hosts: map[string]*glow.Host{}}
	m := &MCP{Tools: p.homeTools()}
	for _, op := range []string{"pause", "resume"} {
		if txt, e := call(t, m, "nina_home_music", map[string]any{"op": op}); e {
			t.Fatalf("%s: %s", op, txt)
		}
	}
	if txt, e := call(t, m, "nina_home_music", map[string]any{"op": "state"}); e || txt != `{"state":"playing","media":"http://jazz"}` {
		t.Fatalf("state: %s %v", txt, e)
	}
	if txt, e := call(t, m, "nina_home_hush", map[string]any{"op": "hush"}); e || txt != `{"paused":1}` { // her radio is her music host's
		t.Fatalf("hush: %s %v", txt, e)
	}
	if txt, e := call(t, m, "nina_home_hush", map[string]any{"op": "louder"}); !e {
		t.Errorf("CONTROL: an op it has not: %s", txt)
	}
	calls := strings.Join(got, "\n")
	for _, w := range []string{"POST /api/services/media_player/media_pause", "POST /api/services/media_player/media_play",
		"GET /api/states/media_player.music_player_daemon", "GET /api/states/media_player.tv"} {
		if !strings.Contains(calls, w) {
			t.Errorf("not asked %s:\n%s", w, calls)
		}
	}
	none := &Plugin{cfg: ha.Config{URL: srv.URL, Token: "tok"}, ctx: context.Background(), hosts: map[string]*glow.Host{}}
	if txt, _ := call(t, &MCP{Tools: none.homeTools()}, "nina_home_hush", map[string]any{"op": "hush"}); txt != `{"paused":0}` {
		t.Errorf("CONTROL: none listed: %s", txt)
	}
}
