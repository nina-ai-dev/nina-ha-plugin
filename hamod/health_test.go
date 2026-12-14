package hamod

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type said struct{ Link, Why, Fix string }

// healthTold: every plugin_health it told her since last asked (her other posts dropped).
func healthTold(h *fakeHost) (hs []said) {
	for _, t := range h.tells() {
		if arg, ok := strings.CutPrefix(t, "plugin_health "); ok {
			var s said
			json.Unmarshal([]byte(arg), &s)
			hs = append(hs, s)
		}
	}
	return
}

func wantHealth(t *testing.T, h *fakeHost, what string, links ...string) []said {
	t.Helper()
	hs := healthTold(h)
	var got []string
	for _, s := range hs {
		got = append(got, s.Link)
		if strings.Contains(s.Why+s.Fix, "t0k") {
			t.Errorf("%s: its words carry the token: %+v", what, s)
		}
	}
	if strings.Join(got, ",") != strings.Join(links, ",") {
		t.Fatalf("%s: told %v, want %v", what, got, links)
	}
	return hs
}

// later: her clock d on, a tick, and its requests in the background answered.
func later(p *P, h *fakeHost, now *time.Time, d time.Duration) {
	*now = now.Add(d)
	p.Tick(*now)
	h.drain(p)
}

func (f *fakeHA) set(fn func(f *fakeHA)) { f.mu.Lock(); fn(f); f.mu.Unlock() }

// A token Home Assistant refuses is told as refused, with what the person does about it, once; when Home Assistant
// takes the token again, well, once. Its plain question (GET /api/) says so at its start, without a home wired.
// CONTROLS: well is told once and not at each question; a 401 to one call alone (an entity this user may not use),
// with a token Home Assistant takes, changes nothing; the same refusal is not told again.
func TestARefusedTokenIsToldRefusedAndBackWell(t *testing.T) {
	f := newFakeHA(t)
	now := clock()
	h := newHost(t, f, nil, now)
	p := plugin(h)
	wantHealth(t, h, "CONTROL: before its first question its link is not known")
	later(p, h, now, time.Second)
	wantHealth(t, h, "its first question", "well")
	later(p, h, now, checkEvery+time.Second)
	wantHealth(t, h, "CONTROL: well again at the next question")

	f.set(func(f *fakeHA) { f.deny = "/api/states/light.the_neighbours" })
	if _, _, err := p.getState("light.the_neighbours"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("CONTROL: the fake denies that entity: %v", err)
	}
	h.drain(p)
	wantHealth(t, h, "CONTROL: a 401 to one call alone")

	f.set(func(f *fakeHA) { f.token = "another" }) // the token deleted in Home Assistant
	if _, _, err := p.getState("light.any"); err == nil {
		t.Fatal("CONTROL: the fake took a token it should refuse")
	}
	h.drain(p)
	hs := wantHealth(t, h, "a refused token", "refused")
	if hs[0].Why != "Home Assistant refused her token" || hs[0].Fix != fixToken {
		t.Errorf("its words: %+v", hs[0])
	}
	later(p, h, now, checkUnwell+time.Second)
	wantHealth(t, h, "CONTROL: the same refusal at the next question")

	f.set(func(f *fakeHA) { f.token = "t0k" })
	later(p, h, now, checkUnwell+time.Second)
	wantHealth(t, h, "Home Assistant takes the token again", "well")
}

// Its readings' websocket refused (auth_invalid) is refused too, and when Home Assistant takes the token again its
// readings come back: the socket a refused token stopped is opened again. CONTROL: while refused it is not opened.
func TestARefusedSocketComesBackWithTheToken(t *testing.T) {
	f := newFakeHA(t)
	f.states = []map[string]any{{"entity_id": "sun.sun", "state": "above_horizon", "attributes": map[string]any{}}}
	p, h, now := wired(t, f, nil)
	h.pump(p, 200*time.Millisecond)
	wantHealth(t, h, "its readings' socket connected", "well")

	f.set(func(f *fakeHA) { f.token = "another" })
	p.f.stop(p)
	p.f.open(p)
	h.pump(p, 200*time.Millisecond)
	wantHealth(t, h, "auth_invalid", "refused")
	if !p.f.stopped {
		t.Fatal("its readings' socket not stopped by a refused token")
	}
	later(p, h, now, checkUnwell+time.Second)
	h.pump(p, 100*time.Millisecond)
	if wantHealth(t, h, "CONTROL: still refused"); !p.f.stopped {
		t.Fatal("CONTROL: its socket opened again while the token is refused")
	}

	f.set(func(f *fakeHA) { f.token = "t0k" })
	later(p, h, now, checkUnwell+time.Second)
	wantHealth(t, h, "the token taken again", "well")
	later(p, h, now, time.Second)
	h.pump(p, 200*time.Millisecond)
	if got := readings(h.tells()); len(got) == 0 || got[0] != "ha_state sun.sun=above_horizon" {
		t.Errorf("its readings did not come back: %q", got)
	}
}

// Home Assistant not answering for half a minute is told as unreachable, with its address and what the person can
// do, once; when it answers again, well. CONTROLS: one question without an answer, answered half a minute on, tells
// nothing; before the half minute is over nothing is told; a 503 (a proxy before it) is no answer, a 500 (a service
// that failed) is Home Assistant answering.
func TestNoAnswerForHalfAMinuteIsToldUnreachableAndBackWell(t *testing.T) {
	f := newFakeHA(t)
	now := clock()
	h := newHost(t, f, nil, now)
	p := plugin(h)
	later(p, h, now, time.Second)
	wantHealth(t, h, "its first question", "well")

	f.set(func(f *fakeHA) { f.down = 1 })
	later(p, h, now, checkEvery+time.Second)
	f.set(func(f *fakeHA) { f.down = 0 })
	later(p, h, now, lostAfter+time.Second)
	wantHealth(t, h, "CONTROL: one question without an answer")
	if !p.lostSince.IsZero() {
		t.Fatal("CONTROL: an answer did not end its doubt")
	}

	f.set(func(f *fakeHA) { f.down = 1 })
	later(p, h, now, checkEvery+time.Second)
	later(p, h, now, lostAfter-5*time.Second)
	if _, _, err := p.getState("light.any"); err == nil { // another call without an answer, inside the half minute
		t.Fatal("CONTROL: the fake answered while down")
	}
	wantHealth(t, h, "CONTROL: before the half minute is over")
	later(p, h, now, 6*time.Second)
	hs := wantHealth(t, h, "no answer for half a minute", "unreachable")
	if hs[0].Why != "Home Assistant at "+f.srv.URL+" does not answer" || hs[0].Fix != fixReach {
		t.Errorf("its words: %+v", hs[0])
	}
	later(p, h, now, checkUnwell+time.Second)
	wantHealth(t, h, "CONTROL: still no answer")

	f.set(func(f *fakeHA) { f.down = 0; f.fail = 1 })
	if err := p.call("light", "turn_on", obj("entity_id", "light.any")); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("CONTROL: the fake's failing service: %v", err)
	}
	wantHealth(t, h, "a 500 is Home Assistant answering", "well")

	f.set(func(f *fakeHA) { f.down = 503 })
	later(p, h, now, checkEvery+time.Second)
	later(p, h, now, lostAfter+time.Second)
	wantHealth(t, h, "a 503 is no answer", "unreachable")
}

// A home wired whose websocket drops and is back at once (Home Assistant restarted, a slow reader dropped) tells
// nothing: its readings stop (feed_down, as before) and come back, and the person hears no news of it.
func TestASocketDroppedAndBackAtOnceIsNoNews(t *testing.T) {
	f := newFakeHA(t)
	f.states = []map[string]any{{"entity_id": "sun.sun", "state": "above_horizon", "attributes": map[string]any{}}}
	f.drop = true
	p, h, now := wired(t, f, nil)
	h.pump(p, 200*time.Millisecond)
	told := h.tells()
	if got := readings(told); len(got) == 0 || got[len(got)-1] != "feed_down" {
		t.Fatalf("CONTROL: the socket did not drop: %q", got)
	}
	if p.lostSince.IsZero() {
		t.Fatal("a dropped socket did not start its doubt (its plain question half a minute on)")
	}
	f.set(func(f *fakeHA) { f.drop = false })
	*now = now.Add(time.Second)
	p.Tick(*now)
	h.pump(p, 200*time.Millisecond)
	h.drain(p)
	later(p, h, now, lostAfter+time.Second)
	h.told = append(told, h.tells()...)
	wantHealth(t, h, "a socket dropped and back", "well")
}

// Its token not set on her Settings is unset (not set up: no news to the person), with where to give it. A Nina who
// is starting refuses its word ("tell again"): told at its next ticks until she takes it, once.
func TestNotSetIsToldUnsetAndAgainUntilSheTakesIt(t *testing.T) {
	now := clock()
	h := newHost(t, nil, map[string]any{"url": "http://ha:8123"}, now)
	h.refuse = true
	p := plugin(h)
	for i := 0; i < 3; i++ {
		later(p, h, now, time.Second)
	}
	wantHealth(t, h, "CONTROL: she took what she refused")
	h.refuse = false
	later(p, h, now, time.Second)
	later(p, h, now, time.Second)
	hs := wantHealth(t, h, "its address and token not set", "unset")
	if hs[0].Why != "Home Assistant's address and token are not set" || hs[0].Fix != fixSet {
		t.Errorf("its words: %+v", hs[0])
	}
	later(p, h, now, 10*time.Minute)
	wantHealth(t, h, "CONTROL: unset told again")
}

// A Nina from before the link value unset refuses it (400), and one from before plugin_health refuses the action:
// she is told nothing of a plugin not set up, asked once and not again, her log gets one line, and "unsigned" is
// never told in its place (she would tell the person the plugin is no longer signed in, of one never set up).
// CONTROLS: a refusal of another value (a token Home Assistant refuses, to a Nina from before plugin_health) is
// asked again a minute on, not every second, with one line in her log; a Nina from before the value takes the others.
func TestAnOlderNinaIsNotToldUnsetAndNeverUnsignedInItsPlace(t *testing.T) {
	now := clock()
	for _, beforeHealth := range []bool{false, true} {
		old := &olderNina{fakeHost: newHost(t, nil, map[string]any{"url": "http://ha:8123"}, now), unsetOnly: !beforeHealth}
		q := New(old)
		q.Now = func() time.Time { return *now }
		for i := 0; i < 600; i++ { // ten minutes of her ticks
			*now = now.Add(time.Second)
			q.Tick(*now)
		}
		if strings.Join(old.links, ",") != "unset" || len(old.logs) != 1 {
			t.Errorf("an older Nina (before plugin_health: %v) was asked %v in ten minutes, her log %q", beforeHealth, old.links, old.logs)
		}
		if hs := healthTold(old.fakeHost); len(hs) != 0 {
			t.Errorf("an older Nina took %+v", hs)
		}
	}

	f := newFakeHA(t)
	old := &olderNina{fakeHost: newHost(t, f, nil, now)}
	f.set(func(f *fakeHA) { f.token = "another" }) // a token Home Assistant refuses
	q := New(old)
	q.Now = func() time.Time { return *now }
	tick := func(d time.Duration) {
		*now = now.Add(d)
		q.Tick(*now)
		old.drain(q)
	}
	for i := 0; i < 50; i++ {
		tick(time.Second)
	}
	notTold := 0
	for _, l := range old.logs {
		if strings.Contains(l, "its state not told") {
			notTold++
		}
	}
	if strings.Join(old.links, ",") != "refused" || notTold != 1 {
		t.Fatalf("CONTROL: a Nina from before plugin_health was asked %v in 50 s, her log %q", old.links, old.logs)
	}
	tick(15 * time.Second)
	if strings.Join(old.links, ",") != "refused,refused" {
		t.Errorf("CONTROL: a minute on she was asked %v", old.links)
	}

	g := newFakeHA(t)
	mid := &olderNina{fakeHost: newHost(t, g, nil, now), unsetOnly: true}
	r := New(mid)
	r.Now = func() time.Time { return *now }
	*now = now.Add(time.Second)
	r.Tick(*now)
	mid.drain(r)
	wantHealth(t, mid.fakeHost, "CONTROL: a Nina from before the value unset takes well", "well")
}

// olderNina has no plugin_health among her actions; with unsetOnly she has it but not its link value unset (her
// main's words at 44a9279).
type olderNina struct {
	*fakeHost
	unsetOnly bool
	links     []string // the link of every plugin_health she was asked to take
}

func (o *olderNina) Tell(action string, arg []byte) error {
	if action == "plugin_health" {
		var a said
		json.Unmarshal(arg, &a)
		o.links = append(o.links, a.Link)
		if !o.unsetOnly {
			return errNoAction
		}
		if a.Link == "unset" {
			return errors.New(`plugin_health: link "unset": well, unsigned, unreachable or refused`)
		}
	}
	return o.fakeHost.Tell(action, arg)
}

var errNoAction = errors.New("no action plugin_health") // a refusal that does not say "tell again"

// With no token nothing is dialled, not even the default address: her start asks for the home at once after it loads,
// and waited there for an answer of a Home Assistant nobody set up.
func TestNotSetDialsNothing(t *testing.T) {
	now := clock()
	h := &countingDials{fakeHost: newHost(t, nil, map[string]any{"url": "http://homeassistant.local:8123"}, now)}
	p := New(h)
	for _, tool := range []string{"nina_home_discover", "nina_home_wire", "nina_home_albums"} {
		if _, err := p.Tool(tool, []byte(`{"map": "{}"}`)); err == nil || !strings.Contains(err.Error(), "not set") {
			t.Errorf("%s with no token: %v", tool, err)
		}
	}
	if h.dials != 0 {
		t.Fatalf("%d sockets opened with no token", h.dials)
	}
}

type countingDials struct {
	*fakeHost
	dials int
}

func (c *countingDials) SockOpen(req []byte) (uint32, error) {
	c.dials++
	return 0, errors.New("no socket here")
}
