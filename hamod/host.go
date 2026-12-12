// Package hamod is the home-assistant plugin as a WASM module in Nina's process (nina-live wasmplug/ABI.md): her home
// from Home Assistant, as its process (cmd/nina-ha) serves it, with the same tools and answers: the nina_home_* calls
// of her home (nina-live app/remotehome.go: the map discovered from Home Assistant's registries, her rules' commands to
// its devices, its player, her lists and calendars there, her read tools' entities, the glow's rule host, her persona
// on a sensor, the photo albums), her tasks' three Home Assistant tools, and what happens at home posted to her
// (home_event, home_line, home_observed, home_presence). Nina carries the frameworks: HTTP, websockets, MCP, her taste,
// her clock. It keeps to what TinyGo builds small: no encoding/json, fmt, net/http, net/url or os here (internal/jx is
// its JSON); no goroutines or sleeping (her ticks drive its schedule; what must not hold her lock goes by http_start).
package hamod

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// Host is Nina's facilities as the module uses them (the wasm imports; tests: a fake over a fake Home Assistant).
type Host interface {
	// HTTP: a request ("METHOD URL\n" + headers + "\n" + body), its status and its body in out
	HTTP(req, out []byte) (status, n int, err error)
	// HTTPStart: the same in the background; its end comes to Recv (kind 5 "STATUS\n"+body, 6 failed)
	HTTPStart(req []byte) (uint32, error)
	// MCP: a tool on another MCP server ("URL TOOL\n" + headers + "\n" + arguments), its result in out
	MCP(req, out []byte) (int, error)
	// SockOpen: a websocket (spec: "URL\n" + headers + "\n" + options); pushed to Recv unless its options say
	// "Pull: yes", then taken by SockRecv
	SockOpen(spec []byte) (uint32, error)
	SockSend(id uint32, frame []byte) error
	SockClose(id uint32)
	// SockRecv: a pulled socket's next event (kind 1 open, 2 a frame, 3 closed, 4 refused), waiting at most waitMS
	SockRecv(id uint32, waitMS int, out []byte) (kind, n int, err error)
	// Taste: her taste (register, prefer, select: "VERB JSON"), its answer in out
	Taste(req, out []byte) (int, error)
	Tell(action string, arg []byte) error
	// Clock: her local time and its zone's name ("2026-12-05T16:30:00+02:00 Europe/Bucharest")
	Clock(out []byte) (int, error)
	Log(line string)
	Env(key string) string
}

// Socket and request events (nina_recv's kinds).
const (
	KindOpen    = 1
	KindFrame   = 2
	KindClosed  = 3
	KindRefused = 4
	KindAnswer  = 5
	KindFailed  = 6
)

// buffers made once: Home Assistant's answers (all its states at once), a socket's frame, a facility's small answers
var (
	ansBuf   [4 << 20]byte
	sockBuf  [256 << 10]byte
	smallBuf [64 << 10]byte
)

// ---- JSON helpers

func obj(kv ...any) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func str(a map[string]any, k string) string { return jx.Str(a, k) }

func num(a map[string]any, k string) float64 { f, _ := jx.Num(a, k); return f }

// answer is a tool's JSON answer as the process gave it (encoding/json's Marshal; nil: {}).
func answer(v any) string {
	if v == nil {
		return "{}"
	}
	return string(jx.Marshal(v))
}

// cut200 is the first 200 characters of s (fmt's %.200s).
func cut200(s string) string {
	if utf8.RuneCountInString(s) <= 200 {
		return s
	}
	n := 0
	for i := range s {
		if n == 200 {
			return s[:i]
		}
		n++
	}
	return s
}

// pathEsc escapes a URL path segment (url.PathEscape for Home Assistant's domains and services, plain words).
func pathEsc(s string) string {
	const hex = "0123456789ABCDEF"
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("-._~!$&'()*+,;=:@", c) >= 0 {
			b = append(b, c)
		} else {
			b = append(b, '%', hex[c>>4], hex[c&15])
		}
	}
	return string(b)
}

// f0, f1, f2: a number with that many decimals (fmt's %.0f, %.1f, %.2f).
func fdec(f float64, n int) string { return strconv.FormatFloat(f, 'f', n, 64) }

// ---- her clock

// zone is her local zone as her clock gives it now (a fixed offset, named), asked again each minute.
func (p *P) zone() *time.Location {
	now := p.now()
	if p.loc != nil && now.Before(p.locAt) {
		return p.loc
	}
	p.locAt = now.Add(time.Minute)
	n, err := p.H.Clock(smallBuf[:])
	if err == nil {
		at, name, _ := strings.Cut(string(smallBuf[:n]), " ")
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			_, off := t.Zone()
			if name == "" {
				name = "local"
			}
			p.loc = time.FixedZone(name, off)
			return p.loc
		}
	}
	if p.loc == nil {
		p.loc = time.UTC
	}
	return p.loc
}

// local is t in her zone (the process's t.Local()).
func (p *P) local(t time.Time) time.Time { return t.In(p.zone()) }

func (p *P) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *P) logf(parts ...string) { p.H.Log(strings.Join(parts, "")) }

// ---- Home Assistant's REST API

var errNotSet = errors.New("Home Assistant's address and token are not set (her Settings: Home Assistant)")

// rest is one REST call on c (a non-2xx answer is an error, as the process's hass.Client.Call), its body a copy.
func (p *P) rest(c Config, method, path string, body any) ([]byte, error) {
	if c.URL == "" || c.Token == "" {
		return nil, errNotSet
	}
	req := []byte(method + " " + c.URL + path + "\nAuthorization: Bearer " + c.Token + "\nContent-Type: application/json\n\n")
	if body != nil {
		req = jx.Append(req, body, true)
	}
	status, n, err := p.H.HTTP(req, ansBuf[:])
	if c.URL == p.cfg.URL && c.Token == p.cfg.Token { // not her Settings' Test of another address or token
		p.saw(status, err)
	}
	if err != nil {
		return nil, err
	}
	if status/100 != 2 {
		return nil, errors.New("HTTP " + strconv.Itoa(status) + " " + path + ": " + cut200(string(ansBuf[:n])))
	}
	return append([]byte(nil), ansBuf[:n]...), nil
}

// restStart is the same request in the background (its answer to then, from Recv).
func (p *P) restStart(method, path string, body any, then func(status int, body []byte, err error)) {
	c := p.cfg
	if c.URL == "" || c.Token == "" {
		then(0, nil, errNotSet)
		return
	}
	req := []byte(method + " " + c.URL + path + "\nAuthorization: Bearer " + c.Token + "\nContent-Type: application/json\nNina-Timeout: 20\n\n")
	if body != nil {
		req = jx.Append(req, body, true)
	}
	p.start(req, then)
}

// service is one of Home Assistant's services (POST /api/services/<domain>/<service>); with response its
// service_response (entity → data).
func (p *P) service(domain, svc string, data map[string]any, response bool) (map[string]any, error) {
	path := "/api/services/" + pathEsc(domain) + "/" + pathEsc(svc)
	if response {
		path += "?return_response"
	}
	b, err := p.rest(p.cfg, "POST", path, data)
	if err != nil || !response {
		return nil, err
	}
	v, err := jx.Decode(b)
	if err != nil {
		return nil, err
	}
	return jx.Obj(jx.Obj(v)["service_response"]), nil
}

// call is a service call with no response wanted.
func (p *P) call(domain, svc string, data map[string]any) error {
	_, err := p.service(domain, svc, data, false)
	return err
}

// callService is the device's: POST /api/services/<domain>/<service> as hass.Client.CallService made it.
func (p *P) callService(domain, svc string, data map[string]any) error {
	_, err := p.rest(p.cfg, "POST", "/api/services/"+domain+"/"+svc, data)
	return err
}

// getState is one entity's state and attributes (GET /api/states/<id>).
func (p *P) getState(id string) (string, map[string]any, error) {
	b, err := p.rest(p.cfg, "GET", "/api/states/"+id, nil)
	if err != nil {
		return "", nil, err
	}
	v, err := jx.Decode(b)
	if err != nil {
		return "", nil, err
	}
	m := jx.Obj(v)
	return str(m, "state"), jx.Obj(m["attributes"]), nil
}

// wsURL is Home Assistant's websocket.
func wsURL(base string) string {
	u := strings.Replace(strings.Replace(base, "https://", "wss://", 1), "http://", "ws://", 1)
	return u + "/api/websocket"
}

// ---- requests in the background (http_start), at most four under way

type pending struct {
	req  []byte
	then func(int, []byte, error)
}

const maxUnderWay = 4

func (p *P) start(req []byte, then func(int, []byte, error)) {
	if len(p.reqs) >= maxUnderWay {
		if len(p.waiting) < 256 {
			p.waiting = append(p.waiting, pending{req, then})
		} else {
			then(0, nil, errors.New("too many requests waiting"))
		}
		return
	}
	id, err := p.H.HTTPStart(req)
	if err != nil {
		then(0, nil, err)
		return
	}
	p.reqs[id] = then
}

// next starts what waits, as far as there is room.
func (p *P) next() {
	for len(p.waiting) > 0 && len(p.reqs) < maxUnderWay {
		w := p.waiting[0]
		p.waiting = p.waiting[1:]
		p.start(w.req, w.then)
	}
}

// answered: a request's end (Recv kind 5 or 6).
func (p *P) answered(id uint32, kind int, b []byte) bool {
	then, ok := p.reqs[id]
	if !ok {
		return false
	}
	delete(p.reqs, id)
	if kind == KindAnswer {
		head, body, _ := strings.Cut(string(b), "\n")
		status, _ := strconv.Atoi(head)
		p.saw(status, nil) // every request in the background is Home Assistant's (restStart)
		if status/100 != 2 {
			then(status, []byte(body), errors.New("HTTP "+head+": "+cut200(body)))
		} else {
			then(status, []byte(body), nil)
		}
	} else {
		if kind == KindFailed {
			p.saw(0, errors.New(string(b)))
		}
		then(0, nil, errors.New(string(b)))
	}
	p.next()
	return true
}
