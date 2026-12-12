package hamod

import (
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// Its own self-check (nina-live wasmplug/ABI.md tell("plugin_health"), docs/design/plugin-health.md; the user,
// 2026-12-11: "the person, the director, everybody knows the state of the plugin"). Its link is what Home Assistant
// answers: its readings' websocket (auth_ok, auth_invalid, a lost connection), each REST call of its settings'
// address and token, and a plain question of its own (GET /api/, the API's root) at its start, every five minutes,
// and every minute while it is not well.
//
//   - well: Home Assistant answered and took the token;
//   - refused: Home Assistant refuses the token (its websocket's auth_invalid; 401 or 403 to its plain question). A
//     401 to one call alone may be that call's (an entity this user may not use): the plain question decides;
//   - unreachable: no answer (the network, or 502, 503, 504 from what stands before it) for half a minute: the first
//     failure is not said, the question is asked again thirty seconds on, and only a failure then is. A restart of
//     Home Assistant that is back within half a minute is not news to the person. A 500 is Home Assistant answering
//     (a service that failed): reached;
//   - unset: its token is not set on her Settings: not set up. Nothing failed: no news to the person, its devices
//     away, her world's line "not set up yet" (nina-controller, 2026-12-12: "a plugin never set up is not 'no longer
//     signed in'"; nina-live core/pluginhealth.go). It has no unsigned: a token is given, not signed in with, and
//     one Home Assistant no longer takes is refused.
//
// Nina is told when it changes, and once after its start when it is known. Her world then puts its devices down and
// says why, her rules get plugin(home-assistant, K), the person is told once each way (of unset, nothing).
type health struct{ link, why, fix string }

const (
	lostAfter   = 30 * time.Second // no answer this long, and still none: unreachable
	checkEvery  = 5 * time.Minute  // its plain question while well
	checkUnwell = time.Minute      // and while not
	fixToken    = "make a new long-lived access token in Home Assistant (your profile, Security) and give it on her Settings, Home Assistant"
	fixReach    = "check that Home Assistant is running and on the network; its address is on her Settings, Home Assistant"
	fixSet      = "give Home Assistant's address and a long-lived access token on her Settings, Home Assistant"
)

// saw: what one answer of Home Assistant says of its link (status 0 with err: no answer).
func (p *P) saw(status int, err error) {
	switch {
	case status == 401 || status == 403:
		p.check() // the token, or this call alone: asked plainly
	case status == 0 && err != nil, status == 502, status == 503, status == 504:
		p.noAnswer()
	case status != 0:
		p.reached()
	}
}

// reached: Home Assistant answered and took the token. Its readings' socket, stopped by a refused token, opens again.
func (p *P) reached() {
	p.lostSince = time.Time{}
	if p.f.on && p.f.stopped {
		p.f.stopped, p.f.wait, p.f.next = false, 0, p.now()
	}
	p.setLink(health{link: "well"})
}

// refusedToken: Home Assistant refuses the token.
func (p *P) refusedToken() {
	p.lostSince = time.Time{}
	p.setLink(health{"refused", "Home Assistant refused her token", fixToken})
}

// noAnswer: Home Assistant did not answer. The first time, its plain question is asked half a minute on; no answer
// then either is unreachable.
func (p *P) noAnswer() {
	now := p.now()
	if p.lostSince.IsZero() {
		p.lostSince, p.checkAt = now, now.Add(lostAfter)
		return
	}
	if now.Sub(p.lostSince) >= lostAfter {
		p.setLink(health{"unreachable", "Home Assistant at " + p.cfg.URL + " does not answer", fixReach})
	}
}

func (p *P) setLink(h health) {
	p.link = h
	every := checkEvery
	if h.link != "well" {
		every = checkUnwell
	}
	p.checkAt = p.now().Add(every)
	p.tellHealth()
}

// check asks Home Assistant plainly (GET /api/: "API running." to a token it takes, 401 to one it refuses), in the
// background; its answer is its link (saw, and here the refusal).
func (p *P) check() {
	if p.checking || p.cfg.URL == "" || p.cfg.Token == "" {
		return
	}
	p.checking = true
	p.restStart("GET", "/api/", nil, func(status int, _ []byte, _ error) {
		p.checking = false
		if now := p.now(); !p.checkAt.After(now) {
			p.checkAt = now.Add(checkUnwell)
		}
		if status == 401 || status == 403 {
			p.refusedToken()
		}
	})
}

// healthTick: its plain question when due, and what she did not take yet.
func (p *P) healthTick(now time.Time) {
	if p.cfg.Token == "" {
		if p.link.link == "" {
			p.link = health{"unset", "Home Assistant's address and token are not set", fixSet}
		}
	} else if !p.checking && !now.Before(p.checkAt) {
		p.check()
	}
	p.tellHealth()
}

// tellHealth tells Nina its link when it is not what she was last told. A call before she runs (her home's plugin is
// started before her) is refused with "tell again": asked at the next tick. Any other refusal (a Nina from before
// plugin_health) is logged once and asked again a minute on; of unset, not asked again at all (unsetRefused).
func (p *P) tellHealth() {
	now := p.now()
	if p.link.link == "" || p.link == p.toldLink || now.Before(p.tellAfter) || p.link.link == "unset" && p.unsetRefused {
		return
	}
	if err := p.H.Tell("plugin_health", jx.Marshal(obj("link", p.link.link, "why", p.link.why, "fix", p.link.fix))); err != nil {
		if strings.Contains(err.Error(), "tell again") {
			return
		}
		if p.link.link == "unset" {
			// a Nina from before the value (she answers: link "unset": well, unsigned, unreachable or refused), or
			// from before plugin_health: she is told nothing of it, as before this plugin told its state, and never
			// "unsigned" in its place (nothing was refused, nothing ended: she would tell the person it is "no
			// longer signed in"). She is the same Nina until this module starts again with her: not asked again.
			p.unsetRefused = true
			p.logf("nina-ha: not set up, and she does not take that word yet (an older Nina): not told (", err.Error(), ")")
			return
		}
		if p.tellAfter.IsZero() {
			p.logf("nina-ha: its state not told (", p.link.link, "): ", err.Error())
		}
		p.tellAfter = now.Add(time.Minute)
		return
	}
	p.toldLink, p.tellAfter = p.link, time.Time{}
}
