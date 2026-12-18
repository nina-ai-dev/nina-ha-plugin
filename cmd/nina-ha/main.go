// nina-ha is the home-assistant plugin as its own process (the user, 2026-12-04: "Home Assistant, its plugin and Nina
// are three separate parts of software; only the integration brings them together"). Nina starts it from her plugin
// store (plugin.yaml process: {exec: nina-ha, mcp: true, home: true}) before her, and her home is what it serves:
//
//   - her home's own calls, the nina_home_* MCP tools (nina-live app/remotehome.go): the home's map discovered from
//     Home Assistant's registries, her rules' commands to its devices, its player, her lists and calendars there, her
//     read tools' entities, her persona published to a sensor, the photo albums;
//   - her tasks' tools (its other MCP tools): Home Assistant's own MCP servers behind her three (hatools);
//   - and it posts to her panel what happens at home: each state change as a reading of her world (home_event), the
//     lines of Home Assistant's weather, lists, calendars, people and players (home_line, home_observed), a radar's
//     presence (home_presence).
//
// Its settings (NINA_PLUGIN_CONFIG, her Settings' card): url, token (the token itself); persona_sensor,
// radar, albums as a home had them; assist_mcp (Home Assistant's own MCP server, default <url>/api/mcp) and config_mcp
// (ha-mcp's, "" none) for her tasks' tools. Nothing of Nina is linked: no cgo, one static binary per platform.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-ha-plugin/ha"
	"github.com/nina-ai-dev/nina-ha-plugin/hass"
	"github.com/nina-ai-dev/nina-ha-plugin/hatools"
	"github.com/nina-ai-dev/nina-live/mcp"
)

func main() {
	log.SetFlags(log.Ltime)
	listen, data := env("NINA_PLUGIN_LISTEN", "127.0.0.1:8790"), env("NINA_PLUGIN_DATA", ".")
	var conf map[string]any
	json.Unmarshal([]byte(os.Getenv("NINA_PLUGIN_CONFIG")), &conf)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	p := &Plugin{conf: conf, cfg: ha.ReadConfig(conf), data: data, ctx: ctx,
		nina: &Nina{URL: os.Getenv("NINA_URL"), Token: os.Getenv("NINA_PLUGIN_TOKEN")}}
	if p.cfg.URL == "" {
		p.cfg.URL = "http://127.0.0.1:8123"
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", &MCP{Tools: append(p.homeTools(), p.taskTools(ctx)...)})
	srv := &http.Server{Addr: listen, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); srv.Close() }()
	log.Printf("nina-ha: MCP at http://%s/mcp; Home Assistant %s; her panel %s", listen, p.cfg.URL, p.nina.URL)
	if err := srv.ListenAndServe(); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// Plugin is the plugin's state: Home Assistant's client, and the home once Nina wired it.
type Plugin struct {
	conf map[string]any
	cfg  ha.Config
	data string
	ctx  context.Context
	nina *Nina

	mu     sync.Mutex
	cl     *hass.Client
	dev    *hass.Device
	obs    *hass.Observer
	hush   *ha.Players // hush_players, for nina_home_hush
	wired  bool
	cancel context.CancelFunc
}

func (p *Plugin) client() (*hass.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cl != nil {
		return p.cl, nil
	}
	cl, err := p.cfg.Client()
	if err == nil {
		p.cl = cl
	}
	return cl, err
}

// getState: an entity's state through Home Assistant's REST API.
func (p *Plugin) getState() (ha.GetState, error) {
	cl, err := p.client()
	if err != nil {
		return nil, err
	}
	return ha.RestState(cl.Call), nil
}

// players: the other players her hush pauses (hush_players; her own radio left to her music host), made once.
func (p *Plugin) players() (*ha.Players, error) {
	get, err := p.getState()
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hush == nil {
		var ids []string
		for _, id := range p.cfg.HushPlayers {
			if id != (ha.Music{}).Entity() {
				ids = append(ids, id)
			}
		}
		p.hush = &ha.Players{IDs: ids, Get: get, Call: p.call}
	}
	return p.hush, nil
}

func (p *Plugin) call(ctx context.Context, domain, service string, data map[string]any) error {
	cl, err := p.client()
	if err != nil {
		return err
	}
	_, err = cl.Service(ctx, domain, service, data, false)
	return err
}

// answer: a tool's JSON answer.
func answer(v any, err error) (string, bool) {
	if err != nil {
		return err.Error(), true
	}
	if v == nil {
		return "{}", false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err.Error(), true
	}
	return string(b), false
}

func str(a map[string]any, k string) string { s, _ := a[k].(string); return s }
func num(a map[string]any, k string) float64 {
	f, _ := a[k].(float64)
	return f
}

var obj = map[string]any{"type": "object"}

// homeTools: her home's own calls (nina-live app/remotehome.go's protocol).
func (p *Plugin) homeTools() []Tool {
	t := func(name, desc string, call func(ctx context.Context, a map[string]any) (any, error)) Tool {
		return Tool{Name: name, Description: desc, Schema: obj, Call: func(ctx context.Context, a map[string]any) (string, bool) {
			if a == nil {
				a = map[string]any{}
			}
			return answer(call(ctx, a))
		}}
	}
	return []Tool{
		t("nina_home_discover", "Nina's own: the home's map from Home Assistant's registries", func(ctx context.Context, a map[string]any) (any, error) {
			cl, err := p.client()
			if err != nil {
				return nil, err
			}
			bs := func(k string) []byte {
				if s := str(a, k); s != "" {
					return []byte(s)
				}
				return nil
			}
			d, err := ha.Discover(ctx, cl, bs("prev"), bs("overrides"))
			if err != nil {
				return nil, err
			}
			return map[string]any{"map": json.RawMessage(d.Map), "report": json.RawMessage(orNull(d.Report)), "summary": d.Summary, "notes": d.Notes}, nil
		}),
		t("nina_home_wire", "Nina's own: the home wired over its map", func(ctx context.Context, a map[string]any) (any, error) { return p.wire(a) }),
		t("nina_home_do", "Nina's own: a rule's command to a device", func(ctx context.Context, a map[string]any) (any, error) {
			p.mu.Lock()
			dev := p.dev
			p.mu.Unlock()
			if dev == nil {
				return nil, fmt.Errorf("the home is not wired")
			}
			return map[string]bool{"ok": dev.Do(str(a, "kind"), str(a, "role"), str(a, "op"), a["value"])}, nil
		}),
		t("nina_home_music", "Nina's own: the home's player", func(ctx context.Context, a map[string]any) (any, error) {
			m := ha.Music{Call: p.call}
			switch str(a, "op") {
			case "play":
				return nil, m.Play(ctx, str(a, "url"))
			case "stop":
				return nil, m.Stop(ctx)
			case "volume":
				return nil, m.Volume(ctx, num(a, "volume"))
			case "pause": // her hush (nina-live music/hush.go): paused, not stopped
				return nil, m.Pause(ctx)
			case "resume":
				return nil, m.Resume(ctx)
			case "state": // playing, paused or idle, and what it plays: her hush sees what changed while she listened
				get, err := p.getState()
				if err != nil {
					return nil, err
				}
				return m.State(ctx, get)
			}
			return nil, fmt.Errorf("music: no op %q", str(a, "op"))
		}),
		t("nina_home_hush", "Nina's own: the other players (hush_players) paused while the person and she talk, and played on after", func(ctx context.Context, a map[string]any) (any, error) {
			pl, err := p.players()
			if err != nil {
				return nil, err
			}
			switch str(a, "op") {
			case "hush":
				return map[string]int{"paused": pl.Hush(ctx)}, nil
			case "continue":
				return map[string]int{"played": pl.Continue(ctx)}, nil
			}
			return nil, fmt.Errorf("hush: no op %q", str(a, "op"))
		}),
		t("nina_home_agenda", "Nina's own: her lists and calendars in Home Assistant", func(ctx context.Context, a map[string]any) (any, error) {
			cl, err := p.client()
			if err != nil {
				return nil, err
			}
			ag := ha.Agenda{Call: p.call, Response: func(ctx context.Context, domain, service string, data map[string]any) (map[string]json.RawMessage, error) {
				return cl.Service(ctx, domain, service, data, true)
			}}
			id := str(a, "id")
			switch str(a, "op") {
			case "create_event":
				return nil, ag.CreateEvent(ctx, id, str(a, "summary"), str(a, "start"), str(a, "end"), str(a, "note"))
			case "add_item":
				return nil, ag.AddItem(ctx, id, str(a, "summary"), str(a, "due"), str(a, "note"))
			case "remove_item":
				return nil, ag.RemoveItem(ctx, id, str(a, "item"))
			case "items":
				it, err := ag.Items(ctx, id)
				return map[string]any{"items": it}, err
			}
			return nil, fmt.Errorf("agenda: no op %q", str(a, "op"))
		}),
		t("nina_home_read", "Nina's own: what her read tools show", func(ctx context.Context, a map[string]any) (any, error) {
			p.mu.Lock()
			obs := p.obs
			p.mu.Unlock()
			if obs == nil {
				return nil, fmt.Errorf("the home is not wired")
			}
			id := str(a, "id")
			switch str(a, "op") {
			case "named":
				return map[string]any{"Lists": ha.Entities(obs, "todo"), "Calendars": ha.Entities(obs, "calendar"), "Weathers": ha.Entities(obs, "weather")}, nil
			case "items":
				it, err := obs.Items(ctx, id, str(a, "status"))
				return map[string]any{"items": it}, err
			case "events":
				it, err := obs.Events(ctx, id, time.Duration(num(a, "window_s")*float64(time.Second)), int(num(a, "n")))
				return map[string]any{"items": it}, err
			case "forecast":
				s, err := obs.Forecast(ctx, id, str(a, "kind"), int(num(a, "n")))
				return map[string]any{"text": s}, err
			}
			return nil, fmt.Errorf("read: no op %q", str(a, "op"))
		}),
		t("nina_home_publish", "Nina's own: her persona on its sensor", func(ctx context.Context, a map[string]any) (any, error) {
			cl, err := p.client()
			if err != nil || p.cfg.PersonaSensor == "" {
				return nil, err
			}
			_, err = cl.Call("POST", "/api/states/"+p.cfg.PersonaSensor, map[string]any{"state": str(a, "state"), "attributes": a["attrs"]})
			return nil, err
		}),
		t("nina_home_albums", "Nina's own: the photo albums Home Assistant shows", func(ctx context.Context, a map[string]any) (any, error) {
			cl, err := p.client()
			if err != nil {
				return nil, err
			}
			al, err := ha.GoogleAlbums(ctx, cl)
			return map[string]any{"albums": al}, err
		}),
		t("nina_plugin_test", "Nina's own: her Settings' Test with the settings as saved now", func(ctx context.Context, a map[string]any) (any, error) {
			c, _ := a["config"].(map[string]any)
			cfg := ha.ReadConfig(c)
			if cfg.URL == "" {
				cfg.URL = p.cfg.URL
			}
			cl, err := cfg.Client()
			if err != nil {
				return nil, err
			}
			return ha.Test(ctx, cl)
		}),
	}
}

func orNull(b []byte) []byte {
	if len(b) == 0 {
		return []byte("null")
	}
	return b
}

// wire: the home over the map Nina keeps (its path, else its JSON), and what it brings; its readings start.
func (p *Plugin) wire(a map[string]any) (any, error) {
	cl, err := p.client()
	if err != nil {
		return nil, err
	}
	path := str(a, "map_path")
	if _, err := os.Stat(path); err != nil || path == "" {
		path = filepath.Join(p.data, "home.map.json")
		if err := os.WriteFile(path, []byte(str(a, "map")), 0o600); err != nil {
			return nil, err
		}
	}
	m, err := semhome.LoadMap(path)
	if err != nil {
		return nil, fmt.Errorf("the home's map: %w", err)
	}
	p.mu.Lock()
	if p.cancel != nil { // wired again (Nina started again): the old readings stop
		p.cancel()
	}
	ctx, cancel := context.WithCancel(p.ctx)
	p.cancel = cancel
	p.dev = hass.NewDevice(cl, m)
	obs := hass.NewObserver(cl)
	p.obs = obs
	p.wired = true
	p.mu.Unlock()
	go p.watch(ctx, cl, obs)
	if p.cfg.Radar != "" {
		go ha.Radar(ctx, ha.RestViewer(cl, p.cfg.Radar), func(pr ha.Presence) {
			p.nina.retry(ctx, "home_presence", map[string]any{"presence": pr})
		})
	}
	caps := map[string]any{"has": []string{"hass"}, "device": true, "music": true, "agenda": true, "handles": ha.AgendaHandles,
		"reader": true, "watch": true, "observed": true, "publish": p.cfg.PersonaSensor != "", "presence": p.cfg.Radar != "", "albums": p.cfg.Albums,
		"music_pause": true,                       // the music tool's pause, resume and state (her hush pauses her radio, nina-live music/hush.go)
		"hush":        len(p.cfg.HushPlayers) > 0} // nina_home_hush: the other players listed, paused while the person and she talk
	log.Printf("nina-ha: the home wired (%s)", path)
	return caps, nil
}

// watch: Home Assistant's state changes as readings of her world, its lines for her context, until ctx ends.
func (p *Plugin) watch(ctx context.Context, cl *hass.Client, obs *hass.Observer) {
	obs.OnLine = func(key, text string) { go p.nina.retry(ctx, "home_line", map[string]any{"key": key, "text": text}) }
	go obs.Run(ctx, 10*time.Minute)
	go func() { // her silent context: Home Assistant's lines, sent again when they change
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			ls := obs.Lines()
			if j, _ := json.Marshal(ls); string(j) != last {
				if p.nina.do("home_observed", map[string]any{"lines": ls}) == nil {
					last = string(j)
				}
			}
		}
	}()
	apply := func(ev semhome.Event) (semhome.Out, error) {
		return semhome.Out{}, p.nina.retry(ctx, "home_event", map[string]any{"event": ev})
	}
	now := func() float64 { return float64(time.Now().UnixNano()) / 1e9 }
	if err := cl.Follow(ctx, obs.Feed(apply), now); err != nil && ctx.Err() == nil {
		log.Printf("nina-ha: Home Assistant's changes: %v: her world gets no readings", err)
	}
}

// taskTools: her tasks' tools, her three over Home Assistant's own MCP servers (hatools), each as its MCP tool here.
func (p *Plugin) taskTools(ctx context.Context) []Tool {
	cl, err := p.client()
	if err != nil {
		log.Printf("nina-ha: %v: no tools for her tasks", err)
		return nil
	}
	tok := filepath.Join(p.data, "ha.token") // the MCP client reads its token from a file
	if err := os.WriteFile(tok, []byte(cl.Token), 0o600); err != nil {
		log.Printf("nina-ha: %v", err)
		return nil
	}
	assist := str(p.conf, "assist_mcp")
	if assist == "" {
		assist = strings.TrimRight(p.cfg.URL, "/") + "/api/mcp"
	}
	servers := []mcp.Server{{Name: "assist", Role: "assist", URL: assist, TokenFile: tok}}
	if c := str(p.conf, "config_mcp"); c != "" {
		servers = append(servers, mcp.Server{Name: "hacfg", Role: "config", URL: c, Bare: true})
	}
	dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out []Tool
	for _, t := range hatools.Dial(dctx, servers, log.Printf) {
		t := t
		out = append(out, Tool{Name: t.Name, Description: t.Description, Schema: t.Parameters, Call: func(ctx context.Context, a map[string]any) (string, bool) {
			status, text := t.Call(ctx, a)
			return text, status == "error"
		}})
	}
	return out
}
