package cfg

import (
	"encoding/json"
	"slices"
)

// The night score mode (scoring 1.10.5 section 12).
const NightKillsOnly = "killsOnly"

// HostedNight is the officers' optional "night" section: {"killsOnly":
// bool}. Omitted or false is off; a bad entry is dropped with a refusal,
// never the document.
type HostedNight struct{ KillsOnly bool }

func readHostedNight(n *hostedNode) (*HostedNight, []HostedRefusal) {
	const at = "$.night"
	if n.kind != 'o' {
		reason := "wrong_type"
		if n.kind == 'z' {
			reason = "null_value"
		}
		return nil, append(hostedBad(n), HostedRefusal{reason, at})
	}
	h := &HostedNight{}
	dropped := slices.Clone(n.bad)
	for k, key := range n.keys {
		v, path := n.vals[k], at+"."+key
		if key != "killsOnly" {
			dropped = append(dropped, HostedRefusal{"unknown_key", clipHostedPath(path)})
			continue
		}
		bad := append(hostedBad(v), collectHostedRefusals(func(no func(string, string)) { hostedShape(v, hostedBool, path, no) })...)
		if len(bad) > 0 {
			dropped = append(dropped, bad...)
			continue
		}
		h.KillsOnly = v.b
	}
	if len(dropped) > HostedRulesMaxRefusals {
		dropped = append(dropped[:HostedRulesMaxRefusals:HostedRulesMaxRefusals], HostedRefusal{"too_many_refusals", at})
	}
	return h, dropped
}

// hostedNightScoring writes kills only into scoring.json's night block: the
// mode and the four values it implies (trash share 0, progress rule off,
// wipe and farm-wipe weights 0), so the recorded config states it.
func hostedNightScoring(raw []byte, h *HostedNight) ([]byte, error) {
	if h == nil || !h.KillsOnly {
		return raw, nil
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	var night map[string]json.RawMessage
	if err := json.Unmarshal(root["night"], &night); err != nil {
		return nil, err
	}
	night["kills_only"] = json.RawMessage("true")
	night["trash_share"] = json.RawMessage("0")
	night["wipe_weight"] = json.RawMessage("0")
	night["farm_wipe_weight"] = json.RawMessage("0")
	night["progress_rule"] = json.RawMessage(`"off"`)
	var err error
	if root["night"], err = json.Marshal(night); err != nil {
		return nil, err
	}
	return json.Marshal(root)
}

// NightMode is "killsOnly" when the night score counts boss kills only,
// else "" (the built-in mix).
func (c *Config) NightMode() string {
	if c.readOnly().Scoring.Night.KillsOnly {
		return NightKillsOnly
	}
	return ""
}

// HostedNightDropped lists the officer night-section entries not applied.
func (c *Config) HostedNightDropped() []HostedRefusal {
	return slices.Clone(c.readOnly().nightDropped)
}
