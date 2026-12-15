package concl

import (
	"bufio"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/rigenv"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// acts: the atoms of a conclusion the glow's host acts on (glow.OnConcluded).
var acts = map[string]bool{"engage": true, "release": true, "brighter": true, "dimmer": true, "learned": true, "forgot": true, "moody": true}

// imageGround: the glow member's ground file in her built image (nina-live's catalog: NINA_ROOT, else the checkout
// beside this one; its composition's image built by nina-live's ./build.sh). "": none here.
func imageGround(t *testing.T) string {
	root := os.Getenv("NINA_ROOT")
	if root == "" {
		root = "../../../nina-live/catalog"
	}
	ms, _ := filepath.Glob(filepath.Join(root, "domains", "build", "home.image.v-*", "members", "glow", "ground.wire"))
	if len(ms) == 0 {
		return ""
	}
	if len(ms) > 1 {
		t.Fatalf("more than one built image, which is hers? %q", ms)
	}
	return ms[0]
}

// Was, the table for a Nina that tells only a rule's name, says what the image's own rules conclude: for every
// grounded rule of the glow, the atoms the host acts on are the ones Was gives for its name, and a rule that
// concludes none of them gets none (claudia, adhoc-to-rules step 2: the fallback cannot drift before it goes).
// CONTROL: the image has rules of each kind the table names, so a table that misses them all would not pass.
func TestWasIsWhatTheImageConcludes(t *testing.T) {
	g := imageGround(t)
	if g == "" {
		rigenv.Missing(t, "no built image of her catalog (NINA_ROOT, or ../nina-live with ./build.sh run)")
	}
	f, err := os.Open(g)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	for sc.Scan() {
		// E <stage> <..> <..> name ; c consumed n ... ; o produced n ... ; p kept n ...
		parts := strings.Split(sc.Text(), " ; ")
		head := strings.Fields(parts[0])
		if len(head) < 5 || head[0] != "E" {
			continue
		}
		name := head[4]
		var got []string
		for _, p := range parts[1:] {
			fs := strings.Fields(p)
			if len(fs) == 0 || fs[0] != "o" {
				continue
			}
			for i := 1; i+1 < len(fs); i += 2 {
				pred, _, _ := strings.Cut(fs[i], "(")
				if acts[pred] {
					got = append(got, fs[i])
					seen[pred] = true
				}
			}
		}
		want := append([]string(nil), Was(name)...)
		sort.Strings(got)
		sort.Strings(want)
		if len(got) == 0 && len(want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s concludes %q; Was says %q", name, got, want)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	for p := range acts {
		if !seen[p] {
			t.Errorf("CONTROL: no rule of the image concludes %s", p)
		}
	}
}
