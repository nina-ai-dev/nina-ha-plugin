package hamod

// A fake host (Nina's facilities as wasmplug gives them) over a fake Home Assistant (its REST API and its websocket):
// no real Home Assistant, no network beyond the loopback's test servers, no tokens.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-live/taste"
)

// ---- the fake Home Assistant

type fakeHA struct {
	t     *testing.T
	srv   *httptest.Server
	mu    sync.Mutex
	token string
	calls []string // REST: "METHOD path body"
	ws    []string // websocket requests' types
	fail  int      // the next service calls answer 500, as the Prana's server does
	down  int      // not answering: 1 the connection closed without a word (the network), else that status (503: a proxy before it)
	deny  string   // a path answered 401 though the token is taken (an entity this user may not use)
	// alarm panels that ask for a code: an alarm_control_panel service on one with no code is refused (400), as Home
	// Assistant's ServiceValidationError is
	needCode map[string]bool

	states     []map[string]any
	config     map[string]any
	registries map[string]any // a websocket command's type → its result
	responses  map[string]any // a service's (domain/service) service_response
	pushes     []any          // after state_changed is subscribed: these, then (drop) the connection closed
	drop       bool
	media      map[string]any // media_source/browse_media: media_content_id → its node
}

func newFakeHA(t *testing.T) *fakeHA {
	f := &fakeHA{t: t, token: "t0k", registries: map[string]any{}, responses: map[string]any{}, media: map[string]any{},
		config: map[string]any{"location_name": "Home", "latitude": 45.77, "longitude": 21.21, "elevation": 0.0, "time_zone": "Europe/Bucharest",
			"country": "RO", "language": "en", "currency": "RON", "radius": 100.0, "version": "2026.12.1",
			"unit_system": map[string]any{"temperature": "°C", "length": "km"}}}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeHA) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls
	f.calls = nil
	return c
}

func (f *fakeHA) write(w http.ResponseWriter, v any) {
	b, _ := json.Marshal(v)
	w.Write(b)
}

func (f *fakeHA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	if down == 1 {
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				c.Close()
			}
		}
		return
	}
	if down != 0 {
		http.Error(w, "Bad Gateway", down)
		return
	}
	if r.URL.Path == "/api/websocket" {
		f.socket(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		http.Error(w, "401: Unauthorized", 401)
		return
	}
	path := r.URL.Path
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	if f.deny != "" && path == f.deny {
		http.Error(w, "401: Unauthorized", 401)
		return
	}
	switch {
	case r.Method == "GET" && path == "/api/": // the API's root: the module's plain question (health.go)
		f.write(w, map[string]string{"message": "API running."})
		return
	case r.Method == "GET" && path == "/api/states":
		f.write(w, f.states)
		return
	case r.Method == "GET" && path == "/api/config":
		f.write(w, f.config)
		return
	case r.Method == "GET" && strings.HasPrefix(path, "/api/states/"):
		f.calls = append(f.calls, "GET "+path)
		id := strings.TrimPrefix(path, "/api/states/")
		for _, s := range f.states {
			if s["entity_id"] == id {
				f.write(w, s)
				return
			}
		}
		http.Error(w, `{"message":"Entity not found."}`, 404)
		return
	}
	f.calls = append(f.calls, r.Method+" "+path+" "+strings.TrimSpace(string(body)))
	if strings.HasPrefix(path, "/api/services/alarm_control_panel/") {
		var b map[string]any
		json.Unmarshal(body, &b)
		if id, _ := b["entity_id"].(string); f.needCode[id] && b["code"] == nil {
			http.Error(w, `{"message":"Arming requires a code but none was given for `+id+`"}`, 400)
			return
		}
	}
	if strings.HasPrefix(path, "/api/services/") && f.fail > 0 {
		f.fail--
		http.Error(w, "Server disconnected", 500)
		return
	}
	if svc, ok := strings.CutSuffix(strings.TrimPrefix(path, "/api/services/"), "?return_response"); ok {
		var a map[string]any
		json.Unmarshal(body, &a)
		id, _ := a["entity_id"].(string)
		resp, ok := f.responses[svc+" "+id]
		if !ok {
			http.Error(w, `{"message":"no response"}`, 400)
			return
		}
		f.write(w, map[string]any{"changed_states": []any{}, "service_response": map[string]any{id: resp}})
		return
	}
	if strings.HasPrefix(path, "/api/services/todo/add_item") && strings.Contains(string(body), `"entity_id":"todo.shopping_list"`) &&
		strings.Contains(string(body), `"description"`) {
		http.Error(w, `{"message":"Entity does not support setting field: description"}`, 400)
		return
	}
	w.Write([]byte("[]"))
}

var upgrader = websocket.Upgrader{}

func (f *fakeHA) socket(w http.ResponseWriter, r *http.Request) {
	c, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	c.WriteJSON(map[string]string{"type": "auth_required", "ha_version": "2026.12.1"})
	// as Home Assistant: text frames only; a binary one, and it closes (1000) without a word (Pascal, 2026-12-09)
	readJSON := func(v any) error {
		kind, b, err := c.ReadMessage()
		if err != nil {
			return err
		}
		if kind != websocket.TextMessage {
			c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1000, ""), time.Now().Add(time.Second))
			return errors.New("a binary frame")
		}
		return json.Unmarshal(b, v)
	}
	var auth map[string]string
	if readJSON(&auth) != nil {
		return
	}
	f.mu.Lock()
	tok := f.token
	f.mu.Unlock()
	if auth["type"] != "auth" || auth["access_token"] != tok {
		c.WriteJSON(map[string]string{"type": "auth_invalid", "message": "Invalid access token or password"})
		return
	}
	c.WriteJSON(map[string]string{"type": "auth_ok", "ha_version": "2026.12.1"})
	for {
		var q map[string]any
		if readJSON(&q) != nil {
			return
		}
		typ, _ := q["type"].(string)
		f.mu.Lock()
		f.ws = append(f.ws, typ)
		res, reg := f.registries[typ]
		pushes, drop := f.pushes, f.drop
		node, browse := f.media[func() string { s, _ := q["media_content_id"].(string); return s }()]
		f.mu.Unlock()
		switch {
		case typ == "subscribe_events":
			c.WriteJSON(map[string]any{"id": q["id"], "type": "result", "success": true, "result": nil})
			for _, m := range pushes {
				c.WriteJSON(m)
			}
			if drop {
				return
			}
		case reg:
			c.WriteJSON(map[string]any{"id": q["id"], "type": "result", "success": true, "result": res})
		case typ == "media_source/browse_media" && browse:
			c.WriteJSON(map[string]any{"id": q["id"], "type": "result", "success": true, "result": node})
		default:
			c.WriteJSON(map[string]any{"id": q["id"], "type": "result", "success": false, "error": map[string]any{"code": "unknown_command", "message": "Unknown command."}})
		}
	}
}

// ---- the fake host

type event struct {
	id   uint32
	kind int
	b    []byte
}

type fakeSock struct {
	c      *websocket.Conn
	pull   chan event
	closed bool
	text   bool // Text: yes (else binary frames, as Nina's sockets send)
}

type fakeHost struct {
	t   *testing.T
	env map[string]string
	now *time.Time

	mu      sync.Mutex
	next    uint32
	socks   map[uint32]*fakeSock
	pushed  []event // pushed sockets' events, for pump
	started []startReq
	told    []string // "action arg"
	refuse  bool     // she is starting: her posts refused
	logs    []string
	mcp     []string // "URL TOOL\nheaders\n\nargs"
	mcpText string
	taste   *taste.Memory
}

type startReq struct {
	id  uint32
	req []byte
}

func newHost(t *testing.T, f *fakeHA, conf map[string]any, now *time.Time) *fakeHost {
	if conf == nil {
		conf = map[string]any{}
	}
	if f != nil {
		if _, ok := conf["url"]; !ok {
			conf["url"] = f.srv.URL
		}
		if _, ok := conf["token"]; !ok {
			conf["token"] = f.token
		}
	}
	b, _ := json.Marshal(conf)
	h := &fakeHost{t: t, env: map[string]string{"NINA_PLUGIN_CONFIG": string(b)}, now: now, socks: map[uint32]*fakeSock{},
		mcpText: `{"ok":true}`, taste: taste.NewMemory()}
	h.taste.Now = func() float64 { return float64(now.UnixNano()) / 1e9 }
	t.Cleanup(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, s := range h.socks {
			s.closed = true
			s.c.Close()
		}
	})
	return h
}

// plugin: the module's plugin over the fake host, its clock h's.
func plugin(h *fakeHost) *P {
	p := New(h)
	p.Now = func() time.Time { return *h.now }
	return p
}

func request(req []byte) (*http.Request, error) {
	head, body, _ := bytes.Cut(req, []byte("\n\n"))
	lines := strings.Split(string(head), "\n")
	method, url, _ := strings.Cut(lines[0], " ")
	r, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for _, l := range lines[1:] {
		if k, v, ok := strings.Cut(l, ":"); ok && !strings.EqualFold(k, "Nina-Timeout") {
			r.Header.Set(strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}
	return r, nil
}

func (h *fakeHost) HTTP(req, out []byte) (int, int, error) {
	r, err := request(req)
	if err != nil {
		return 0, 0, err
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if len(b) > len(out) {
		return 0, 0, errors.New("http: the answer is larger than its buffer")
	}
	return resp.StatusCode, copy(out, b), nil
}

func (h *fakeHost) HTTPStart(req []byte) (uint32, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	h.started = append(h.started, startReq{h.next, append([]byte(nil), req...)})
	return h.next, nil
}

// drain: the requests under way answered, each to Recv (as Nina's async facility, in the plugin's own turn).
func (h *fakeHost) drain(p *P) {
	for i := 0; i < 20; i++ {
		h.mu.Lock()
		reqs := h.started
		h.started = nil
		h.mu.Unlock()
		if len(reqs) == 0 {
			return
		}
		for _, q := range reqs {
			status, n, err := h.HTTP(q.req, ansBuf2[:])
			if err != nil {
				p.Recv(q.id, KindFailed, []byte(err.Error()))
				continue
			}
			p.Recv(q.id, KindAnswer, append([]byte(strconv.Itoa(status)+"\n"), ansBuf2[:n]...))
		}
	}
}

var ansBuf2 [4 << 20]byte

func (h *fakeHost) MCP(req, out []byte) (int, error) {
	h.mu.Lock()
	h.mcp = append(h.mcp, string(req))
	text := h.mcpText
	h.mu.Unlock()
	return copy(out, text), nil
}

func (h *fakeHost) SockOpen(spec []byte) (uint32, error) {
	head, opts, _ := strings.Cut(string(spec), "\n\n")
	url, _, _ := strings.Cut(head, "\n")
	pull := strings.Contains(opts, "Pull: yes")
	text := strings.Contains(opts, "Text: yes")
	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		return 0, err
	}
	h.mu.Lock()
	h.next++
	id := h.next
	s := &fakeSock{c: c, text: text}
	if pull {
		s.pull = make(chan event, 64)
	}
	h.socks[id] = s
	h.mu.Unlock()
	put := func(e event) {
		h.mu.Lock()
		closed := s.closed
		if !closed && !pull {
			h.pushed = append(h.pushed, e)
		}
		h.mu.Unlock()
		if !closed && pull {
			s.pull <- e
		}
	}
	put(event{id, KindOpen, nil})
	go func() {
		for {
			_, b, err := c.ReadMessage()
			if err != nil {
				put(event{id, KindClosed, []byte(err.Error())})
				return
			}
			if len(b) > 256<<10 { // wire/sock's MaxIn
				put(event{id, KindRefused, []byte("needs " + strconv.Itoa(len(b)) + " bytes")})
				continue
			}
			put(event{id, KindFrame, b})
		}
	}()
	return id, nil
}

func (h *fakeHost) SockSend(id uint32, frame []byte) error {
	h.mu.Lock()
	s := h.socks[id]
	h.mu.Unlock()
	if s == nil || s.closed {
		return errors.New("the socket is closed")
	}
	if s.text {
		return s.c.WriteMessage(websocket.TextMessage, frame)
	}
	return s.c.WriteMessage(websocket.BinaryMessage, frame)
}

func (h *fakeHost) SockClose(id uint32) {
	h.mu.Lock()
	s := h.socks[id]
	delete(h.socks, id)
	if s != nil {
		s.closed = true
	}
	h.mu.Unlock()
	if s != nil {
		s.c.Close()
	}
}

func (h *fakeHost) SockRecv(id uint32, waitMS int, out []byte) (int, int, error) {
	h.mu.Lock()
	s := h.socks[id]
	h.mu.Unlock()
	if s == nil || s.pull == nil {
		return 0, 0, errors.New("no such pulled socket")
	}
	select {
	case e := <-s.pull:
		if len(e.b) > len(out) {
			return 0, 0, errors.New("needs " + strconv.Itoa(len(e.b)) + " bytes")
		}
		return e.kind, copy(out, e.b), nil
	case <-time.After(time.Duration(waitMS) * time.Millisecond):
		return 0, 0, errors.New("timeout")
	}
}

// pump: the pushed sockets' events to Recv, until none came for wait.
func (h *fakeHost) pump(p *P, wait time.Duration) {
	idle := time.Now()
	for time.Since(idle) < wait {
		h.mu.Lock()
		evs := h.pushed
		h.pushed = nil
		h.mu.Unlock()
		if len(evs) == 0 {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		for _, e := range evs {
			p.Recv(e.id, e.kind, e.b)
		}
		idle = time.Now()
	}
}

func (h *fakeHost) Taste(req, out []byte) (int, error) {
	verb, arg, _ := strings.Cut(string(req), " ")
	var a struct {
		ID, Kind, Name, Ref, Part, Mood string
		Tags, Exclude                   []string
		Delta                           float64
	}
	if err := json.Unmarshal([]byte(arg), &a); err != nil {
		return 0, err
	}
	switch verb {
	case "register":
		h.taste.Register(sw.Item{ID: a.ID, Kind: a.Kind, Name: a.Name, Ref: a.Ref, Tags: a.Tags})
		return 0, nil
	case "prefer":
		h.mu.Lock()
		h.told = append(h.told, "prefer "+a.ID+" "+strconv.FormatFloat(a.Delta, 'g', -1, 64))
		h.mu.Unlock()
		h.taste.Prefer(a.ID, sw.Context{Part: a.Part, Mood: a.Mood}, a.Delta)
		return 0, nil
	case "select":
		c, ok := h.taste.Select(a.Kind, a.Tags, sw.Context{Part: a.Part, Mood: a.Mood}, a.Exclude)
		if !ok {
			return 0, errors.New("none")
		}
		b, _ := json.Marshal(c)
		return copy(out, b), nil
	}
	return 0, errors.New("taste: no " + verb)
}

func (h *fakeHost) Tell(action string, arg []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.refuse && action == "plugin_health" { // as nina-live's errNotYet (app/processes.go)
		return errors.New("plugin_health: she is not taking it yet (she is starting): tell again")
	}
	if h.refuse {
		return errors.New("her home is not taking it yet (she is starting)")
	}
	h.told = append(h.told, action+" "+string(arg))
	return nil
}

// tells: what she was told, and forgets it.
func (h *fakeHost) tells() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	t := h.told
	h.told = nil
	return t
}

func (h *fakeHost) Clock(out []byte) (int, error) {
	return copy(out, h.now.In(time.FixedZone("EET", 2*3600)).Format(time.RFC3339)+" Europe/Bucharest"), nil
}

func (h *fakeHost) Log(line string) {
	h.mu.Lock()
	h.logs = append(h.logs, line)
	h.mu.Unlock()
}

func (h *fakeHost) Env(key string) string { return h.env[key] }

// tool: one of its tools, its text and whether it failed.
func tool(p *P, name string, args any) (string, bool) {
	b, _ := json.Marshal(args)
	s, err := p.Tool(name, b)
	if err != nil {
		return err.Error(), true
	}
	return s, false
}

// readings: what home_event told, as "kind entity=state".
func readings(told []string) []string {
	var out []string
	for _, t := range told {
		a, ok := strings.CutPrefix(t, "home_event ")
		if !ok {
			continue
		}
		var e struct {
			Event struct {
				Kind string
				HA   *struct {
					EntityID string `json:"entity_id"`
					State    string
				}
			}
		}
		json.Unmarshal([]byte(a), &e)
		s := e.Event.Kind
		if e.Event.HA != nil {
			s += " " + e.Event.HA.EntityID + "=" + e.Event.HA.State
		}
		out = append(out, s)
	}
	return out
}
