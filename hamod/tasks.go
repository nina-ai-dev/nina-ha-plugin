package hamod

import (
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// Her tasks' Home Assistant tools (hatools: the user, 2026-11-25, two MCP servers combined into three short tools of
// hers, each for a need her own domains do not cover), over her MCP client (the mcp facility):
//
//	ha_find        what exists: entities, automations, scripts, scenes, by words
//	ha_automation  routines: list, get an automation, and its last runs; writing one is refused until a rule gates it
//	ha_diagnose    diagnostics: the system log, an entity's history
//	ha_device      Home Assistant's devices her own domains do not cover, each change judged by her rules
//	               (devices.go; UNVALIDATED, 2026-12-12, for HomeBench)
//
// Their backends: Home Assistant's own MCP server (assist: assist_mcp, default <url>/api/mcp, with its token) and
// ha-mcp (config: config_mcp, no token; none: ha_find and ha_automation say so).

// maxResult is a result's length at most (a model's context is not a log).
const maxResult = 6000

// mcpCall: a tool on one of the two servers → its status (done | error) and text.
func (p *P) mcpCall(role, tool string, args map[string]any) (string, string) {
	url, auth := p.cfg.AssistMCP, true
	if role == "config" {
		url, auth = p.cfg.ConfigMCP, false
		if url == "" {
			return "error", "Home Assistant's configuration server (ha-mcp) is not set: its settings' config_mcp"
		}
	} else if url == "" {
		url = strings.TrimRight(p.cfg.URL, "/") + "/api/mcp"
	}
	req := url + " " + tool + "\n"
	if auth {
		req += "Authorization: Bearer " + p.cfg.Token + "\n"
	}
	b := append([]byte(req+"\n"), jx.Marshal(args)...)
	n, err := p.H.MCP(b, ansBuf[:])
	if err != nil {
		return "error", err.Error()
	}
	text := string(ansBuf[:n])
	if len(text) > maxResult {
		text = text[:maxResult] + "\n…(cut)"
	}
	return "done", text
}

func strArg(a map[string]any, k string) string { return strings.TrimSpace(str(a, k)) }

// taskTool: one of her tasks' three → its text, and whether it is an error.
func (p *P) taskTool(name string, a map[string]any) (string, bool) {
	st, text := p.taskCall(name, a)
	return text, st == "error"
}

func (p *P) taskCall(name string, a map[string]any) (string, string) {
	switch name {
	case "ha_find":
		args := obj("query", strArg(a, "words"), "exact_match", false, "limit", 10,
			"result_fields", []string{"entity_id", "friendly_name", "state", "area"})
		switch k := strArg(a, "kind"); k {
		case "entity":
			args["fields"] = []string{"entities"}
			args["search_types"] = []string{}
		case "automation", "script", "scene":
			args["search_types"] = []string{k}
			args["fields"] = []string{k + "s"}
		}
		return p.mcpCall("config", "ha_search", args)
	case "ha_automation":
		id := strArg(a, "id")
		switch strArg(a, "action") {
		case "list":
			return p.mcpCall("config", "ha_search", obj("query", strArg(a, "words"), "exact_match", false,
				"search_types", []string{"automation"}, "fields", []string{"automations"}, "limit", 25))
		case "get":
			if id == "" {
				return "error", "get: the automation's id"
			}
			return p.mcpCall("config", "ha_config_get_automation", obj("entity_id", id))
		case "set", "remove":
			// an automation acts on devices later, outside her rules (the user's policy, 2026-11-29: anything physical
			// goes through her rules): no writes until a rule gates them
			return "refused", "Writing Home Assistant's automations is not mine yet: anything that switches a device goes through my rules, and automations have no rule of mine. You can make or change it in Home Assistant itself."
		case "runs":
			if id == "" {
				return "error", "runs: the automation's id"
			}
			return p.mcpCall("config", "ha_get_automation_traces", obj("automation_id", id, "limit", 3))
		}
		return "error", "action: list, get, set, remove or runs"
	case "ha_diagnose":
		switch strArg(a, "what") {
		case "log":
			args := obj("limit", 20)
			if w, _ := jx.Bool(a, "warnings"); !w {
				args["level"] = "error"
			}
			if l := strArg(a, "about"); l != "" {
				args["logger"] = l
			}
			return p.mcpCall("assist", "system_log__get_entries", args)
		case "history":
			var ids []string
			for _, s := range strings.Split(strArg(a, "about"), ",") {
				if s = strings.TrimSpace(s); s != "" {
					ids = append(ids, s)
				}
			}
			if len(ids) == 0 {
				return "error", "history: entity_ids in about"
			}
			h := num(a, "hours")
			if h <= 0 {
				h = 6
			}
			start := p.now().Add(-time.Duration(h * float64(time.Hour))).Format(time.RFC3339)
			return p.mcpCall("assist", "history__get_history", obj("entity_ids", ids, "start_time", start))
		}
		return "error", "what: log or history"
	case "ha_device":
		return p.deviceCall(a)
	}
	return "error", "no tool " + name
}
