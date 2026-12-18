// Package concl reads what a fired rule of the glow concluded: the atoms it put down, ground, its constants among them
// (metis-runtime metishome.Concluder; over nina_home_host the event's "effects"). Both glow hosts act on these, so
// neither knows a rule by its name (adhoc-to-rules U4).
package concl

import "strings"

// Of: the arguments of the first atom of pred among effects. An atom without arguments: none, true.
func Of(effects []string, pred string) ([]string, bool) {
	for _, e := range effects {
		name, rest, has := strings.Cut(e, "(")
		if name != pred {
			continue
		}
		if !has {
			return nil, true
		}
		args := strings.Split(strings.TrimSuffix(rest, ")"), ",")
		for i := range args {
			args[i] = strings.TrimSpace(args[i])
		}
		return args, true
	}
	return nil, false
}

// First: the first argument of pred among effects ("" none), and whether the atom is there.
func First(effects []string, pred string) (string, bool) {
	args, ok := Of(effects, pred)
	if !ok || len(args) == 0 {
		return "", ok
	}
	return args[0], true
}

// Was: what the rule named (rule[O=…,M=…]) concluded, for a Nina that tells only its name (nina-live before 2026-12-15).
// To be removed once no such Nina is released.
func Was(name string) []string {
	rule, rest, _ := strings.Cut(name, "[")
	arg := func(key string) string {
		for _, kv := range strings.Split(strings.TrimSuffix(rest, "]"), ",") {
			if k, v, ok := strings.Cut(kv, "="); ok && strings.TrimSpace(k) == key {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	engage := func(why string) []string { return []string{"engage(" + arg("O") + "," + why + ")"} }
	switch rule {
	case "take", "retake", "glow", "reglow": // glow, reglow: its names before the output's lift (2026-12-16)
		return engage("asked")
	case "something":
		return engage("favoured")
	case "something_else", "something_new_one":
		return engage("another")
	case "something_new", "again":
		return engage("last_time")
	case "something_first", "again_first":
		return engage("to_begin")
	case "mood_on", "mood_change", "mood_glow_on", "mood_glow_change", "her_glow":
		return append(engage("of_mood"), "moody("+arg("M")+")")
	case "off", "off_outside": // off_outside: what was started outside her (taste_domain.llp, 2026-12-18)
		return []string{"release"}
	case "up":
		return []string{"stepped(up)"}
	case "down":
		return []string{"stepped(down)"}
	case "learn":
		return []string{"learned(" + arg("O") + ")"}
	case "unlearn":
		return []string{"forgot(" + arg("O") + ")"}
	}
	return nil
}
