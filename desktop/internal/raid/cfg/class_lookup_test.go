package cfg_test

import "testing"

func TestClassLookupOwnership(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	fn := c.ClassSpellLookup()
	c.ClassSpells.Spells[0].Class = "MAGE"
	s := c.Snapshot()
	s.ClassSpells.Spells[0].Class = "MAGE"
	if fn(75) != "HUNTER" || c.ClassSpellLookup()(75) != "HUNTER" || c.Snapshot().ClassSpells.Spells[0].Class != "HUNTER" {
		t.Fatal("class lookup aliases caller state")
	}
	if fn(999999) != "" {
		t.Fatal("unknown spell resolved")
	}
}
