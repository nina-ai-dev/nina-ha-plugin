package hamod

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/concl"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// Glow is the glow package's host (glow.Host, on her ticks): the bedroom's LED Geiling lights, in Alexa, driven
// through Home Assistant's script (glow_script: Alexa commands through the kitchen Echo, silenced while Alexa
// confirms). The colours are items of her taste (kind "colour", tagged; the taste facility); the person's kept and
// skipped are evidence for that colour at this time of day. It asserts favourite(O) or untasted, runner_up(O) or
// explore(O), last_here(O) from the taste, and acts when the rules engage.
type Glow struct {
	T     Tasting                   // her taste (the module's Host)
	Now   func() time.Time          // her clock
	Local func(time.Time) time.Time // her local time (the parts of the day)
	Say   func(commands []string)   // Alexa's commands, quietly (in the background)
	Light string                    // what Alexa calls the light (default "LED Geiling lights")

	KeepAfter  time.Duration // a colour left on this long is kept (default 30 min)
	SkipWithin time.Duration // changed within this, skipped (default 2 min)
	FadeStep   time.Duration // the sleep mood's sunset fade: between its stages (default 10 min)
	Mood       string
	Moods      map[string][]string // mood → the tags a colour of that mood carries (her character)

	registered bool
	asserted   map[string]bool
	fav, alt   string
	last       map[string]string
	cur        *current
	left       []*current // the colours left within SkipWithin, each until its own unlearn (takeLeft)
	pend       []string
	led        bool // the light on follows a mood (hers, or the home's), not the person's own choice
	bright     int
	lit        bool // the light is on by its own state (Lit: a reading of it), whoever turned it on
	fade       int  // a fade's generation: a newer change stops an older fade
	fading     *fade
}

// Tasting is the taste facility.
type Tasting interface {
	Taste(req, out []byte) (int, error)
}

type current struct {
	p       Preset
	at      time.Time
	counted bool
}

type fade struct {
	gen, stage int
	at         time.Time
}

// Preset is a colour the light can take: its offer (glow.llp's handle), what Alexa calls the colour, its brightness,
// its tags.
type Preset struct {
	Offer      string
	Colour     string
	Brightness int
	Tags       []string
}

// Presets are the bedroom light's colours.
var Presets = []Preset{
	{"warm", "warm white", 60, []string{"warm", "calm", "cozy", "cosy", "soft"}},
	{"amber", "amber", 35, []string{"warm", "amber", "dim", "calm", "cozy", "cosy", "golden"}},
	{"sunset", "orange", 40, []string{"sunset", "warm", "dim", "orange"}},
	{"ember", "dark orange", 15, []string{"sunset", "ember", "sleep", "dim", "night", "red"}},
	{"white", "white", 80, []string{"white", "bright", "wake", "neutral"}},
	{"daylight", "daylight white", 100, []string{"daylight", "bright", "focus", "reading"}},
	{"cool", "cool white", 70, []string{"cool", "focus", "bright"}},
}

func (p Preset) id() string { return "colour:bedroom:" + p.Offer }

func preset(offer string) (Preset, bool) {
	for _, p := range Presets {
		if p.Offer == offer {
			return p, true
		}
	}
	return Preset{}, false
}

func offerOf(id string) string { return strings.TrimPrefix(id, "colour:bedroom:") }

// Part is the part of the day her taste knows (taste.Part).
func Part(t time.Time) string {
	switch hr := t.Hour(); {
	case hr >= 5 && hr < 12:
		return "morning"
	case hr >= 12 && hr < 18:
		return "afternoon"
	case hr >= 18 && hr < 23:
		return "evening"
	}
	return "night"
}

func (h *Glow) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Glow) part() string {
	t := h.now()
	if h.Local != nil {
		t = h.Local(t)
	}
	return Part(t)
}

func (h *Glow) light() string {
	if h.Light != "" {
		return h.Light
	}
	return "LED Geiling lights"
}

func (h *Glow) init() {
	if h.asserted == nil {
		h.asserted, h.last = map[string]bool{}, map[string]string{}
	}
}

// ---- her taste through the facility

type choice struct {
	ID       string
	P        float64
	Explored bool
}

func (h *Glow) taste(verb string, arg map[string]any) ([]byte, error) {
	req := append([]byte(verb+" "), jx.Marshal(arg)...)
	n, err := h.T.Taste(req, smallBuf[:])
	if err != nil {
		return nil, err
	}
	return smallBuf[:n], nil
}

func (h *Glow) register(p Preset) {
	h.taste("register", obj("id", p.id(), "kind", "colour", "name", p.Colour+", "+strconv.Itoa(p.Brightness)+"%", "ref", p.Colour, "tags", p.Tags))
}

func (h *Glow) prefer(id string, mood string, delta float64) {
	h.taste("prefer", obj("id", id, "part", h.part(), "mood", mood, "delta", delta))
}

func (h *Glow) sel(tags []string, mood string, exclude []string) (choice, bool) {
	a := obj("kind", "colour", "part", h.part(), "mood", mood)
	if tags != nil {
		a["tags"] = tags
	}
	if exclude != nil {
		a["exclude"] = exclude
	}
	b, err := h.taste("select", a)
	if err != nil {
		return choice{}, false
	}
	m, err := jx.DecodeObject(b)
	if err != nil || str(m, "id") == "" {
		return choice{}, false
	}
	c := choice{ID: str(m, "id")}
	c.P, _ = jx.Num(m, "p")
	c.Explored, _ = jx.Bool(m, "explored")
	return c, true
}

// Tick is one beat's world lines: the taste now, as the lifted rules need it.
func (h *Glow) Tick() []string {
	h.init()
	if !h.registered {
		h.registered = true
		for _, p := range Presets {
			h.register(p)
		}
	}
	want := map[string]bool{}
	if fav, ok := h.sel(nil, h.Mood, nil); ok && !fav.Explored {
		h.fav = offerOf(fav.ID)
		want["favourite("+h.fav+")"] = true
	} else {
		want["untasted"] = true
	}
	var ex []string
	if h.cur != nil {
		ex = append(ex, h.cur.p.id())
	}
	if alt, ok := h.sel(nil, h.Mood, ex); ok {
		h.alt = offerOf(alt.ID)
		if alt.Explored {
			want["explore("+h.alt+")"] = true
		} else {
			want["runner_up("+h.alt+")"] = true
		}
	}
	for m, tags := range h.Moods { // the colour each mood would take now
		best, bestP := choice{}, -1.0
		for _, tag := range tags {
			if ch, ok := h.sel([]string{tag}, m, nil); ok && ch.P > bestP {
				best, bestP = ch, ch.P
			}
		}
		o := "warm"
		if bestP >= 0 {
			o = offerOf(best.ID)
		}
		want["mood_pick("+m+","+o+")"] = true
	}
	if h.cur != nil { // who the light on is following (her mood's rules)
		if h.led {
			want["follows"] = true
		} else {
			want["chosen"] = true
		}
	}
	l := h.last[h.part()]
	if l == "" {
		l = "warm"
	}
	want["last_here("+l+")"] = true
	// the light's own state (taste_domain.llp's closed pair): going while a colour of hers is on or the light is lit by
	// its own reading (a hand on its switch, another app), else still
	if h.cur != nil || h.lit {
		want[going] = true
	} else {
		want[still] = true
	}
	var out []string
	for a := range h.asserted {
		if !want[a] {
			out = append(out, "-"+a)
			delete(h.asserted, a)
		}
	}
	for a := range want {
		if !h.asserted[a] {
			out = append(out, "+"+a)
			h.asserted[a] = true
		}
	}
	sort.Strings(out)
	keep := h.KeepAfter
	if keep <= 0 {
		keep = 30 * time.Minute
	}
	if h.cur != nil && !h.cur.counted && h.now().Sub(h.cur.at) >= keep {
		h.cur.counted = true
		out = append(out, "+kept("+h.cur.p.Offer+")")
	}
	out = append(out, h.pend...)
	h.pend = nil
	return out
}

// OnEvent: a Nina that tells only the rule's name (concl.Was).
func (h *Glow) OnEvent(name string, args []string, payload map[string]any) {
	h.OnConcluded(name, concl.Was(name), payload)
}

// OnConcluded: what one of the glow's rules concluded (glow.llp, taste_domain.llp): engage(O, W) a colour begins, and
// why it is this one (moody(M) beside it: for that mood); release the light goes off; stepped(up | down) brighter or dimmer; learned(O),
// forgot(O) evidence for and against a colour.
func (h *Glow) OnConcluded(_ string, effects []string, payload map[string]any) {
	h.init()
	if e, ok := concl.Of(effects, "engage"); ok && len(e) == 2 {
		h.fade++ // a change of the light ends a fade under way
		h.fading = nil
		h.led = e[1] == "of_mood"
		if h.led {
			h.Mood, _ = concl.First(effects, "moody")
			if h.Mood == "sleep" { // the home's sunset: warm, then orange, then ember, a stage at a time
				h.leaving()
				p, _ := preset("ember")
				h.cur = &current{p: p, at: h.now()}
				h.last[h.part()] = "ember"
				h.fading = &fade{gen: h.fade, at: h.now()}
				h.fadeStep()
				return
			}
			h.show(e[0])
			return
		}
		h.show(h.placed(e[0], payload))
		return
	}
	if _, ok := concl.Of(effects, "release"); ok {
		h.fade++
		h.fading = nil
		h.led = false
		h.leaving()
		h.cur = nil
		h.lit = false // off now: still until a reading says otherwise
		h.say("turn off " + h.light())
	}
	if s, ok := concl.First(effects, "stepped"); ok { // a step of its output (output_domain.llp): up brighter, down dimmer
		switch s {
		case "up":
			h.bright = min(100, h.bright+20)
			h.say("set " + h.light() + " to " + strconv.Itoa(h.bright) + " percent")
		case "down":
			h.bright = max(5, h.bright-20)
			h.say("set " + h.light() + " to " + strconv.Itoa(h.bright) + " percent")
		}
	}
	if _, ok := concl.Of(effects, "learned"); ok && h.cur != nil {
		h.prefer(h.cur.p.id(), h.Mood, 1)
	}
	if o, ok := concl.First(effects, "forgot"); ok {
		if x := h.takeLeft(o); x != nil {
			h.prefer(x.p.id(), h.Mood, -1)
		}
	}
}

// placed: the colour an offer stands for; gx_colour is the person's own words: the taste's select over the colours'
// tags, its own choice for now when it cannot place them.
func (h *Glow) placed(o string, payload map[string]any) string {
	if o != "gx_colour" {
		return o
	}
	words, _ := payload["words"].(string)
	if words == "" {
		words, _ = payload["colour"].(string)
	}
	if c, ok := h.sel([]string{words}, h.Mood, nil); ok {
		return offerOf(c.ID)
	}
	if c, ok := h.sel(nil, h.Mood, nil); ok {
		return offerOf(c.ID)
	}
	return o
}

// takeLeft: the colour left that this unlearn is about, the oldest of its offer. Not simply the last one left: her rules
// fire in any order within a beat, so the next colour may be left before the unlearn of the one before has fired,
// and that unlearn would have scored the wrong colour and left the other unscored (the enumeration audit, 2026-12-12).
func (h *Glow) takeLeft(offer string) *current {
	for i, x := range h.left {
		if offer == "" || x.p.Offer == offer {
			h.left = append(h.left[:i:i], h.left[i+1:]...)
			return x
		}
	}
	return nil
}

// show: the light in the offer's colour.
func (h *Glow) show(o string) {
	p, ok := preset(o)
	if !ok {
		return
	}
	h.leaving()
	h.cur = &current{p: p, at: h.now()}
	h.last[h.part()] = p.Offer
	h.bright = p.Brightness
	h.say("turn on "+h.light(), "set "+h.light()+" to "+p.Colour, "set "+h.light()+" to "+strconv.Itoa(p.Brightness)+" percent")
}

// leaving: the colour on is left; within SkipWithin, skipped.
func (h *Glow) leaving() {
	skip := h.SkipWithin
	if skip <= 0 {
		skip = 2 * time.Minute
	}
	if h.cur != nil && h.now().Sub(h.cur.at) < skip {
		if h.left = append(h.left, h.cur); len(h.left) > 8 { // each goes with its unlearn; with no rules running few are kept
			h.left = h.left[1:]
		}
		h.pend = append(h.pend, "+skipped("+h.cur.p.Offer+")")
	}
}

func (h *Glow) say(cmds ...string) {
	if h.Say != nil {
		h.Say(cmds)
	}
}

// tick: the sunset's next stage when it is time.
func (h *Glow) tick(now time.Time) {
	if f := h.fading; f != nil && !now.Before(f.at) {
		h.fadeStep()
	}
}

// fadeStep is the sleep mood's fade at its stage: warm white, sunset orange, ember, FadeStep apart; a later change
// (a newer generation) ends it.
func (h *Glow) fadeStep() {
	f := h.fading
	if f == nil || f.gen != h.fade {
		h.fading = nil
		return
	}
	stages := []string{"warm", "sunset", "ember"}
	p, _ := preset(stages[f.stage])
	h.bright = p.Brightness
	cmds := []string{"set " + h.light() + " to " + p.Colour, "set " + h.light() + " to " + strconv.Itoa(p.Brightness) + " percent"}
	if f.stage == 0 {
		cmds = append([]string{"turn on " + h.light()}, cmds...)
	}
	h.say(cmds...)
	step := h.FadeStep
	if step <= 0 {
		step = 10 * time.Minute
	}
	if f.stage++; f.stage >= len(stages) {
		h.fading = nil
		return
	}
	f.at = f.at.Add(step)
}

// Name names a colour in the lines: "amber, 35%".
func (h *Glow) Name(handle string) (string, bool) {
	if p, ok := preset(handle); ok {
		return p.Colour + ", " + strconv.Itoa(p.Brightness) + "%", true
	}
	return "", false
}

// HerMood tells the rules Nina's own mood (one of the home's moods): her_mood, at the next beat.
func (h *Glow) HerMood(m string) { h.pend = append(h.pend, "+her_mood("+m+")") }

// Lit: a reading of the light's own state (on: lit), whoever changed it; none given, only her own colours count.
func (h *Glow) Lit(on bool) {
	h.lit = on
}

// the output's own state, as her rules read it (taste_domain.llp): exactly one asserted at every beat
const (
	going = "going"
	still = "still"
)
