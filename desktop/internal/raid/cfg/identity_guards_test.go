package cfg_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"testing"
)

func TestUnknownTalentClassWithMatchingCatalogueRefused(t *testing.T) {
	t.Parallel()
	dir := copyData(t)
	change(t, dir, "talent-nodes.json", func(d map[string]any) { d["trees"].(map[string]any)["1117"].(map[string]any)["class"] = "UNKNOWN" })
	change(t, dir, "spec-ids.json", func(d map[string]any) {
		classes := d["classes"].(map[string]any)
		classes["UNKNOWN"] = classes["WARRIOR"]
		delete(classes, "WARRIOR")
	})
	change(t, dir, "specs.json", func(d map[string]any) {
		for _, v := range d["profiles"].([]any) {
			p := v.(map[string]any)
			if p["class_name"] == "WARRIOR" {
				p["class_name"] = "UNKNOWN"
				p["id"] = "UNKNOWN." + p["spec"].(string)
			}
		}
	})
	if c, err := cfg.Load(dir); err == nil || c != nil {
		t.Fatal("unknown talent class accepted with matching spec catalogue")
	}
}

func TestIdentityConfigGuards(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, file string
		edit       func(map[string]any)
	}{
		{"minimum_negative", "talent-nodes.json", func(d map[string]any) { d["minimum_points"] = -1 }},
		{"minimum_zero", "talent-nodes.json", func(d map[string]any) { d["minimum_points"] = 0 }},
		{"empty_trees", "talent-nodes.json", func(d map[string]any) { d["trees"] = map[string]any{} }},
		{"two_tabs", "talent-nodes.json", func(d map[string]any) {
			tr := d["trees"].(map[string]any)["1117"].(map[string]any)
			tr["tabs"] = tr["tabs"].([]any)[:2]
		}},
		{"duplicate_class", "talent-nodes.json", func(d map[string]any) {
			trees := d["trees"].(map[string]any)
			trees["9999"] = map[string]any{"class": "WARRIOR", "skillLineId": 26, "tabs": []any{
				map[string]any{"tab": "arms", "groupId": 9001, "nodes": []any{9001}}, map[string]any{"tab": "fury", "groupId": 9002, "nodes": []any{9002}}, map[string]any{"tab": "protection", "groupId": 9003, "nodes": []any{9003}},
			}}
			ranks := d["maxRanks"].(map[string]any)
			ranks["9001"] = 1
			ranks["9002"] = 1
			ranks["9003"] = 1
		}},
		{"duplicate_tab", "talent-nodes.json", func(d map[string]any) {
			tabs := d["trees"].(map[string]any)["1117"].(map[string]any)["tabs"].([]any)
			tabs[1].(map[string]any)["tab"] = tabs[0].(map[string]any)["tab"]
		}},
		{"duplicate_group", "talent-nodes.json", func(d map[string]any) {
			tabs := d["trees"].(map[string]any)["1117"].(map[string]any)["tabs"].([]any)
			tabs[1].(map[string]any)["groupId"] = tabs[0].(map[string]any)["groupId"]
		}},
		{"node_zero", "talent-nodes.json", func(d map[string]any) {
			tab := d["trees"].(map[string]any)["1117"].(map[string]any)["tabs"].([]any)[0].(map[string]any)
			tab["nodes"].([]any)[0] = 0
			d["maxRanks"].(map[string]any)["0"] = 1
		}},
		{"rank_missing", "talent-nodes.json", func(d map[string]any) { delete(d["maxRanks"].(map[string]any), "105941") }},
		{"rank_zero", "talent-nodes.json", func(d map[string]any) { d["maxRanks"].(map[string]any)["105941"] = 0 }},
		{"rank_negative", "talent-nodes.json", func(d map[string]any) { d["maxRanks"].(map[string]any)["105941"] = -1 }},
		{"empty_spells", "class-spells.json", func(d map[string]any) { d["spells"] = []any{} }},
		{"spell_zero", "class-spells.json", func(d map[string]any) { d["spells"].([]any)[0].(map[string]any)["id"] = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyValidationData(t)
			if _, err := cfg.Load(dir); err != nil {
				t.Fatalf("valid control: %v", err)
			}
			change(t, dir, tc.file, tc.edit)
			if c, err := cfg.Load(dir); err == nil || c != nil {
				t.Fatal("invalid identity table accepted")
			}
		})
	}
}
