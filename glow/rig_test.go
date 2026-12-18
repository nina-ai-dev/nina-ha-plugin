package glow

// The glow's rules with its host, in her core (moved from nina-live core's tests with the host, 2026-12-03). The
// rig opens her core over nina-live's catalog (NINA_ROOT, else the checkout beside this one: ../../nina-live/catalog,
// its composition's image built by nina-live's ./build.sh) with METISC set; without them the tests skip.

import (
	"context"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/rigenv"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/music"
)

var (
	rigGlow  *Host
	rigMusic *music.Host
)

type voice struct {
	mu    sync.Mutex
	lines []string
}

func (v *voice) Context(_, line string) { v.mu.Lock(); v.lines = append(v.lines, line); v.mu.Unlock() }
func (v *voice) Note(level, text string) error {
	v.mu.Lock()
	v.lines = append(v.lines, level+": "+text)
	v.mu.Unlock()
	return nil
}
func (v *voice) heard(sub string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, l := range v.lines {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

// noDevice: no lights or units here (the glow speaks through its own host)
type noDevice struct{}

func (noDevice) Do(kind, role, op string, value any) bool { return false }

type rig struct {
	k *core.Core
	v *voice
}

func newRig(t *testing.T) *rig {
	rigenv.Metisc(t)
	root := os.Getenv("NINA_ROOT")
	if root == "" {
		root, _ = filepath.Abs("../../nina-live/catalog")
	}
	if _, err := os.Stat(filepath.Join(root, "domains", "build")); err != nil {
		rigenv.Missing(t, "nina-live's composition image is not built (its ./build.sh; NINA_ROOT)")
	}
	t.Setenv("METIS_HOME_HA", "")
	L, err := log.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { L.Close() })
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	cfg := core.Config{Log: L, Root: root, Metisc: os.Getenv("METISC"), Composed: true, Device: noDevice{}, Code: "test", CheckpointEvery: 5}
	if rigGlow != nil {
		cfg.Hosts = []core.PluginHost{{Package: "glow", Host: rigGlow, Outcomes: Outcomes}}
	}
	if rigMusic != nil {
		cfg.Music = rigMusic
	}
	k, err := core.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{k: k, v: &voice{}}
	k.SetVoice(r.v)
	go k.Run(ctx, 100*time.Millisecond)
	time.Sleep(400 * time.Millisecond)
	return r
}

func waitHeard(t *testing.T, v *voice, sub string) {
	for i := 0; i < 60 && !v.heard(sub); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if !v.heard(sub) {
		v.mu.Lock()
		defer v.mu.Unlock()
		t.Fatalf("never heard %q: %v", sub, v.lines)
	}
}

func homeCall(t *testing.T, k *core.Core, tool string, args map[string]any) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	o := k.Call(ctx, tool, args)
	if o.Status != "done" {
		t.Fatalf("%s %v: %s %s", tool, args, o.Status, o.Text)
	}
	return o.Text
}

// callMusic: a player's calls in a service vocabulary (the test reads them)
type callMusic struct {
	Call func(ctx context.Context, domain, service string, data map[string]any) error
}

func (a callMusic) Play(ctx context.Context, url string) error {
	return a.Call(ctx, "media_player", "play_media", map[string]any{"media_content_id": url})
}
func (a callMusic) Stop(ctx context.Context) error {
	return a.Call(ctx, "media_player", "media_stop", nil)
}
func (a callMusic) Volume(ctx context.Context, v float64) error {
	return a.Call(ctx, "media_player", "volume_set", map[string]any{"volume_level": v})
}

// TestTheBedroomLightOnTheSameRules: the glow, the taste's second instance: a colour by name sends
// its colour and brightness to Alexa; "something" chooses by the taste (the home's character first:
// warm after dark, bright in the morning), and a line names it; off turns it off; a quick change
// is a skip, evidence against that colour.
func TestTheBedroomLightOnTheSameRules(t *testing.T) {
	var mu sync.Mutex
	var said [][]string
	rigGlow = &Host{SkipWithin: time.Hour, Say: func(_ context.Context, cmds []string) error {
		mu.Lock()
		said = append(said, cmds)
		mu.Unlock()
		return nil
	}}
	defer func() { rigGlow = nil }()
	r := newRig(t)
	lastSaid := func() string {
		mu.Lock()
		defer mu.Unlock()
		if len(said) == 0 {
			return ""
		}
		return strings.Join(said[len(said)-1], "; ")
	}
	waitSaid := func(sub string) {
		for i := 0; i < 30 && !strings.Contains(lastSaid(), sub); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if !strings.Contains(lastSaid(), sub) {
			t.Fatalf("Alexa never told %q: %q", sub, lastSaid())
		}
	}
	homeCall(t, r.k, "home_glow", map[string]any{"intent": "COLOUR", "colour": "amber", "words": "amber"})
	waitSaid("set LED Geiling lights to amber; set LED Geiling lights to 35 percent")
	waitHeard(t, r.v, "On: amber, 35%") // the output's lifted rule (output_domain.llp) says it, the host adds its level
	homeCall(t, r.k, "home_glow", map[string]any{"intent": "COLOUR", "colour": "something cosy", "words": "something cosy"})
	waitSaid("set LED Geiling lights to")
	time.Sleep(300 * time.Millisecond)
	skips := 0
	r.k.Log.Read(context.Background(), 0, func(e log.Event) error {
		if e.Kind == "prefer" && strings.Contains(string(e.Data), "colour:bedroom:amber") {
			skips++
		}
		return nil
	}, "world")
	if skips != 1 {
		t.Fatalf("the quick change from amber: %d evidence events", skips)
	}
	homeCall(t, r.k, "home_glow", map[string]any{"intent": "OFF"})
	waitSaid("turn off LED Geiling lights")
	t.Logf("something: %s", homeCall(t, r.k, "home_glow", map[string]any{"intent": "SOMETHING"}))
	waitSaid("set LED Geiling lights to")
}

// TestAMoodReachesTheMusicAndTheLightTogether: one mood from the scenes (the planner), carried by
// the director to the music and the bedroom light; each picks its own expression by the mood's tags
// (the character) and the taste: calm music, a calm colour; sleep fades the light like a sunset and
// the music whispers.
func TestAMoodReachesTheMusicAndTheLightTogether(t *testing.T) {
	var mu sync.Mutex
	var played []string
	var vols []float64
	var said []string
	rigMusic = &music.Host{Backend: callMusic{Call: func(_ context.Context, domain, service string, data map[string]any) error {
		mu.Lock()
		defer mu.Unlock()
		switch service {
		case "play_media":
			played = append(played, data["media_content_id"].(string))
		case "volume_set":
			vols = append(vols, data["volume_level"].(float64))
		}
		return nil
	}}, Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
		return []music.Station{{Name: tag + " FM", URL: "http://radio/" + tag}}, nil
	}}
	rigGlow = &Host{FadeStep: 200 * time.Millisecond, Say: func(_ context.Context, cmds []string) error {
		mu.Lock()
		said = append(said, strings.Join(cmds, "; "))
		mu.Unlock()
		return nil
	}}
	defer func() { rigMusic, rigGlow = nil, nil }()
	r := newRig(t)
	r.k.Taste.Register(sw.Item{ID: "station:drone", Kind: "station", Name: "Drone Zone", Ref: "http://radio/drone", Tags: []string{"ambient", "calm"}})
	r.k.Taste.Register(sw.Item{ID: "station:pop", Kind: "station", Name: "Hits", Ref: "http://radio/pop", Tags: []string{"pop"}})
	time.Sleep(300 * time.Millisecond) // a beat: the moods' picks asserted
	snap := func() ([]string, []float64, []string) {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, played...), append([]float64{}, vols...), append([]string{}, said...)
	}
	waitFor := func(what string, ok func() bool) {
		for i := 0; i < 50 && !ok(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if !ok() {
			p, v, s := snap()
			t.Fatalf("never: %s (played %v, volumes %v, Alexa %v)", what, p, v, s)
		}
	}
	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "MOOD", "mood": "calm"})
	waitFor("calm music", func() bool { p, _, _ := snap(); return len(p) > 0 && p[len(p)-1] == "http://radio/drone" })
	waitFor("a calm colour", func() bool {
		_, _, s := snap()
		return len(s) > 0 && (strings.Contains(s[len(s)-1], "warm white") || strings.Contains(s[len(s)-1], "amber"))
	})
	waitHeard(t, r.v, "For a calm mood:")

	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "MOOD", "mood": "sleep"})
	waitFor("the sunset's three stages", func() bool {
		_, _, s := snap()
		all := strings.Join(s, " | ")
		return strings.Contains(all, "to warm white") && strings.Contains(all, "to orange") && strings.Contains(all, "to dark orange")
	})
	waitFor("the music whispering", func() bool { _, v, _ := snap(); return len(v) > 0 && v[len(v)-1] == 0.12 })
	waitHeard(t, r.v, "The mood turns sleep")
}

// Nina's own mood moves the light that follows a mood, never the person's own colour, never a light
// that is off (glow's her_glow; the user 2026-11-25: "mood is changed, the lighting has to change").
func TestHerMoodMovesTheLightItFollows(t *testing.T) {
	var mu sync.Mutex
	var said []string
	rigGlow = &Host{FadeStep: 200 * time.Millisecond, Say: func(_ context.Context, cmds []string) error {
		mu.Lock()
		said = append(said, strings.Join(cmds, "; "))
		mu.Unlock()
		return nil
	}}
	defer func() { rigGlow = nil }()
	r := newRig(t)
	time.Sleep(300 * time.Millisecond) // a beat: the moods' picks asserted
	n := func() int { mu.Lock(); defer mu.Unlock(); return len(said) }
	wait := func(what string, ok func() bool) {
		for i := 0; i < 50 && !ok(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if !ok() {
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("never: %s (Alexa %v)", what, said)
		}
	}
	still := func(what string, before int) {
		time.Sleep(800 * time.Millisecond)
		if n() != before {
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("%s: the light changed (Alexa %v)", what, said)
		}
	}

	// CONTROL: before the home has a mood no light follows one, and her own mood moves nothing: the rig tells a light
	// that moved from one that did not
	rigGlow.HerMood("lively")
	still("her mood before any light follows one", 0)

	homeCall(t, r.k, "home_scenes", map[string]any{"intent": "MOOD", "mood": "calm"}) // the home's mood: the light follows it
	wait("a calm colour", func() bool { return n() > 0 })
	before := n()
	rigGlow.HerMood("focus")
	wait("her focus on the light", func() bool { return n() > before })
	waitHeard(t, r.v, "My mood turns focus")

	homeCall(t, r.k, "home_glow", map[string]any{"intent": "COLOUR", "colour": "amber", "words": "amber"}) // the person's own
	wait("amber", func() bool { mu.Lock(); defer mu.Unlock(); return strings.Contains(said[len(said)-1], "amber") })
	before = n()
	rigGlow.HerMood("lively")
	still("her mood over the person's colour", before)

	homeCall(t, r.k, "home_glow", map[string]any{"intent": "OFF"})
	wait("off", func() bool { mu.Lock(); defer mu.Unlock(); return strings.Contains(said[len(said)-1], "turn off") })
	before = n()
	rigGlow.HerMood("cozy")
	still("her mood on a light that is off", before)
}

// ownPlayer: a player that says whether it plays, whoever started it (music.Goer, music.Sounder)
type ownPlayer struct {
	mu      sync.Mutex
	playing bool
}

func (p *ownPlayer) Play(context.Context, string) error    { p.set(true); return nil }
func (p *ownPlayer) Stop(context.Context) error            { p.set(false); return nil }
func (p *ownPlayer) Volume(context.Context, float64) error { return nil }
func (p *ownPlayer) Going(context.Context) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing, nil
}
func (p *ownPlayer) Sounding(c context.Context) (bool, string, error) {
	on, _ := p.Going(c)
	return on, "the player stopped", nil
}
func (p *ownPlayer) set(on bool) { p.mu.Lock(); p.playing = on; p.mu.Unlock() }

// TestWhatWasStartedOutsideHerIsStoppedByHer: two outputs of unrelated types under the same lifted rules (the taste's
// going | still, off_outside): the radio played by another app on her player, the bedroom light turned on by hand.
// Her rules have nothing on for either; asked to stop, she stops each ("I turn it off.": the player stopped, Alexa
// told to turn the light off). CONTROLs: each still (nothing plays, the light off), stop is refused, "Nothing is on."
func TestWhatWasStartedOutsideHerIsStoppedByHer(t *testing.T) {
	var mu sync.Mutex
	var said []string
	rigGlow = &Host{SkipWithin: time.Hour, Say: func(_ context.Context, cmds []string) error {
		mu.Lock()
		said = append(said, cmds...)
		mu.Unlock()
		return nil
	}}
	p := &ownPlayer{}
	rigMusic = &music.Host{Backend: p}
	defer func() { rigGlow, rigMusic = nil, nil }()
	r := newRig(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go r.k.Music.Watch(ctx, 100*time.Millisecond) // her own music host (her core rebuilds it from her log)
	stopIt := func(tool string, args map[string]any) (string, string) {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		o := r.k.Call(c, tool, args)
		return o.Status, o.Text
	}
	cases := []struct {
		what  string
		tool  string
		args  map[string]any
		start func(on bool)
		off   func() bool // stopped by her
	}{
		{"the radio", "home_music", map[string]any{"intent": "STOP"}, p.set, func() bool { on, _ := p.Going(ctx); return !on }},
		{"the light", "home_glow", map[string]any{"intent": "OFF"}, rigGlow.Lit, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(said) > 0 && said[len(said)-1] == "turn off LED Geiling lights"
		}},
	}
	for _, c := range cases {
		// CONTROL: still, nothing of hers nor by hand
		time.Sleep(500 * time.Millisecond)
		if st, text := stopIt(c.tool, c.args); st != "refused" || !strings.Contains(text, "Nothing is on") {
			t.Fatalf("%s still, stopped: %s %q", c.what, st, text)
		}
		c.start(true) // started outside her
		time.Sleep(500 * time.Millisecond)
		if st, text := stopIt(c.tool, c.args); st != "done" || !strings.Contains(text, "I turn it off") {
			t.Fatalf("%s started outside her, stopped: %s %q", c.what, st, text)
		}
		for i := 0; i < 30 && !c.off(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if !c.off() {
			t.Fatalf("%s: not stopped by her", c.what)
		}
		c.start(false) // its own state follows (the light's reading says off)
	}
}
