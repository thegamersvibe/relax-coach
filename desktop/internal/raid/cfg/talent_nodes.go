package cfg

import (
	"fmt"
	"strconv"
)

// TalentNodes contains only client IDs and their verified class/tab membership.
type TalentNodes struct {
	Metadata
	Build         string                `json:"build"`
	Derived       string                `json:"derived"`
	MinimumPoints int64                 `json:"minimum_points"`
	Trees         map[string]TalentTree `json:"trees"`
	MaxRanks      map[int64]int64       `json:"maxRanks"`
}
type TalentTree struct {
	Class       string      `json:"class"`
	SkillLineID int64       `json:"skillLineId"`
	Tabs        []TalentTab `json:"tabs"`
}
type TalentTab struct {
	Tab     string  `json:"tab"`
	GroupID int64   `json:"groupId"`
	Nodes   []int64 `json:"nodes"`
}

func knownClass(class string) bool {
	return oneOf(class, "WARRIOR", "PALADIN", "HUNTER", "ROGUE", "PRIEST", "SHAMAN", "MAGE", "WARLOCK", "DRUID")
}
func (c *Config) validateTalentNodes(specs map[string]bool) error {
	t := c.TalentNodes
	if !nonblank(t.Build) || !nonblank(t.Derived) || t.MinimumPoints <= 0 || len(t.Trees) == 0 {
		return fmt.Errorf("talent-nodes.json: invalid build, derivation or minimum_points")
	}
	seen, classes, groups := map[int64]bool{}, map[string]bool{}, map[int64]bool{}
	for key, tree := range t.Trees {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != key || !knownClass(tree.Class) || classes[tree.Class] || tree.SkillLineID <= 0 || len(tree.Tabs) != 3 {
			return fmt.Errorf("talent-nodes.json: invalid/duplicate tree or class")
		}
		classes[tree.Class] = true
		tabs := map[string]bool{}
		for _, tab := range tree.Tabs {
			if !specs[tree.Class+"."+tab.Tab] || tabs[tab.Tab] || tab.GroupID <= 0 || groups[tab.GroupID] || len(tab.Nodes) == 0 {
				return fmt.Errorf("talent-nodes.json: invalid/duplicate tab")
			}
			tabs[tab.Tab], groups[tab.GroupID] = true, true
			for _, node := range tab.Nodes {
				if node <= 0 || seen[node] || t.MaxRanks[node] < 1 {
					return fmt.Errorf("talent-nodes.json: invalid/duplicate node")
				}
				seen[node] = true
			}
		}
	}
	return nil
}

// TalentLookup builds a detached, immutable index once per analysis. No caller
// edits to a Load view or Snapshot can change a lookup already in flight.
func (c *Config) TalentLookup() func(int64) (tree, class, spec string, maxRanks int64, ok bool) {
	type entry struct {
		tree, class, spec string
		maxRanks          int64
	}
	nodes := map[int64]entry{}
	for tree, t := range c.readOnly().TalentNodes.Trees {
		for _, tab := range t.Tabs {
			for _, id := range tab.Nodes {
				nodes[id] = entry{tree, t.Class, t.Class + "." + tab.Tab, c.readOnly().TalentNodes.MaxRanks[id]}
			}
		}
	}
	return func(id int64) (string, string, string, int64, bool) {
		e, ok := nodes[id]
		return e.tree, e.class, e.spec, e.maxRanks, ok
	}
}
