package cfg

import (
	"fmt"
	"slices"
)

type ClassSpells struct {
	Metadata
	Spells []ClassSpell `json:"spells"`
	// ActivityChannels is independent of class inference: some holds are shared.
	ActivityChannels []int64 `json:"activity_channels,omitempty"`
}
type ClassSpell struct {
	ID     int64  `json:"id"`
	Class  string `json:"class"`
	Source string `json:"source"`
}

func (c *Config) validateClassSpells() error {
	if len(c.ClassSpells.Spells) == 0 {
		return fmt.Errorf("class-spells.json: empty spells")
	}
	seen := map[int64]bool{}
	for _, s := range c.ClassSpells.Spells {
		if s.ID <= 0 || seen[s.ID] || !knownClass(s.Class) || !nonblank(s.Source) {
			return fmt.Errorf("class-spells.json: invalid/duplicate id, unknown class or missing source")
		}
		seen[s.ID] = true
	}
	channels := map[int64]bool{}
	for _, id := range c.ClassSpells.ActivityChannels {
		if id <= 0 || channels[id] {
			return fmt.Errorf("class-spells.json: invalid/duplicate activity channel id")
		}
		channels[id] = true
	}
	return nil
}

// ClassSpellLookup returns an immutable index over this analysis's snapshot.
func (c *Config) ClassSpellLookup() func(int64) string {
	spells := map[int64]string{}
	for _, s := range c.readOnly().ClassSpells.Spells {
		spells[s.ID] = s.Class
	}
	return func(id int64) string { return spells[id] }
}
func (s ClassSpells) clone() ClassSpells {
	s.Spells = slices.Clone(s.Spells)
	s.ActivityChannels = slices.Clone(s.ActivityChannels)
	return s
}
