package cfg_test

import "testing"

func TestTalentLookupOwnership(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	lookup := c.TalentLookup()
	tree, class, spec, maxRanks, ok := lookup(105941)
	if !ok || maxRanks != 1 || tree != "1117" || class != "WARRIOR" || spec != "WARRIOR.arms" {
		t.Fatal("shipped talent mapping")
	}
	c.TalentNodes.Trees["1117"].Tabs[0].Nodes[0] = 1
	s := c.Snapshot()
	s.TalentNodes.Trees["1117"].Tabs[0].Nodes[0] = 2
	for _, fn := range []func(int64) (string, string, string, int64, bool){lookup, c.TalentLookup()} {
		_, cl, sp, rank, found := fn(105941)
		if !found || rank != maxRanks || cl != class || sp != spec {
			t.Fatal("lookup aliases caller edits")
		}
	}
	if _, _, _, _, ok := lookup(999999); ok {
		t.Fatal("unknown node accepted")
	}
	if c.Snapshot().TalentNodes.Trees["1117"].Tabs[0].Nodes[0] != 105941 {
		t.Fatal("snapshot aliases source")
	}
}
