package hamod

import (
	"errors"
	"strings"

	"github.com/nina-ai-dev/nina-ha-plugin/discover"
	"github.com/nina-ai-dev/nina-ha-plugin/internal/jx"
)

// The subject model's side of the module (nina-narratives methodology/HOME-MODEL.md, step 6): an order of the
// world's carried by its act on its entity, the states told in the world's units, and a rediscovery asked of her
// when Home Assistant is back after a loss (in practice, it restarted: its devices may have changed).

func hasName(e map[string]any) bool { b, _ := jx.Bool(e, "has_entity_name"); return b }

// carry: an order (act, entity, what, value) as Home Assistant's action. Its levels and modes are its last
// discovery's (a discovery run now when there was none since the module started).
func (p *P) carry(act, entity, what, value string) (any, error) {
	if entity == "" || !strings.Contains(entity, ".") {
		return nil, errors.New("an order names its entity")
	}
	t, ok := p.things[entity]
	if !ok && act == "set" {
		reg, err := p.registries(p.cfg)
		if err != nil {
			return nil, errors.New("Home Assistant's registries: " + err.Error())
		}
		p.things = discover.HomeOf(reg).Things
		if t, ok = p.things[entity]; !ok {
			return nil, errors.New(entity + " is not a device of the home's")
		}
	}
	var attrs map[string]any
	if t.Kind == "setting" {
		_, a, err := p.getState(entity)
		if err != nil {
			return nil, err
		}
		attrs = a
	}
	svc, data, why := discover.Carry(t, act, entity, what, value, attrs)
	if why != "" {
		return obj("ok", false, "why", why), nil
	}
	data["entity_id"] = entity
	dom, s, _ := strings.Cut(svc, ".")
	if err := p.callService(dom, s, data); err != nil {
		return obj("ok", false, "why", err.Error()), nil
	}
	return obj("ok", true), nil
}

// toldState: a state as it goes to her world: a light's brightness as a percentage too, a fan's truth values as the
// options its service takes (discover.Told); nil: the raw state goes as it is.
func toldState(raw []byte) []byte {
	id, ok := jx.Field(raw, "entity_id")
	if !ok || !(strings.HasPrefix(string(id), `"light.`) || strings.HasPrefix(string(id), `"fan.`)) {
		return nil
	}
	st, err := jx.DecodeObject(raw)
	if err != nil {
		return nil
	}
	if t := discover.Told(st); t != nil {
		return jx.Marshal(t)
	}
	return nil
}
