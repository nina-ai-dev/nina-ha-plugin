package hamod

import (
	"os"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestDeviceActionsAreTiedEachOne: ha_device's actions, its schema's enum and its ontology.yaml deeds are one list
// (look the only read): an action the module does that her rules are not asked about would be done unjudged, and a
// deed with no action would be a tie to nothing.
func TestDeviceActionsAreTiedEachOne(t *testing.T) {
	var onto struct {
		Tools map[string]any `yaml:"tools"`
	}
	var man struct {
		Module struct {
			Tools []struct {
				Name   string `yaml:"name"`
				Schema struct {
					Properties map[string]struct {
						Enum []string `yaml:"enum"`
					} `yaml:"properties"`
				} `yaml:"input_schema"`
			} `yaml:"tools"`
		} `yaml:"module"`
	}
	for f, v := range map[string]any{"../ontology.yaml": &onto, "../plugin.yaml": &man} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(b, v); err != nil {
			t.Fatal(f, err)
		}
	}
	list := func(m map[string]bool) string {
		var l []string
		for k := range m {
			l = append(l, k)
		}
		sort.Strings(l)
		return strings.Join(l, " ")
	}
	acts, deeds, enum := map[string]bool{"look": true}, map[string]bool{"look": true}, map[string]bool{}
	for a := range devActs {
		acts[a] = true
	}
	tie, _ := onto.Tools["ha_device"].(map[string]any)
	ds, _ := tie["deeds"].(map[string]any)
	for a := range ds {
		deeds[a] = true
	}
	for _, tl := range man.Module.Tools {
		if tl.Name == "ha_device" {
			for _, a := range tl.Schema.Properties["action"].Enum {
				enum[a] = true
			}
		}
	}
	if list(acts) != list(deeds) || list(acts) != list(enum) {
		t.Fatalf("ha_device's actions:\n code     %s\n ontology %s\n schema   %s", list(acts), list(deeds), list(enum))
	}
}
