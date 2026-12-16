package cfg

import (
	"slices"
	"strconv"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Matches compares an observed NPC id. Name is only a label, including on localized logs.
func (s CreatureSelector) Matches(npcID int64) bool { return s.ID > 0 && s.ID == npcID }

// InstanceKind uses the listed kind first, then the caller's admission group
// size (max reported and observed members within any one fight). listed=false
// MUST be reported, including for inferred raids; a five-player group does not
// establish an unknown instance as dungeon.
//
// Listing never makes a small group a raid: a listed raid with a group of 1 to
// raid_group_size_above answers as the unlisted map would (unknown, not
// listed), so a small farm of a listed raid stays what it was before the
// listing. A group size of 0 carries no size evidence and keeps the listed
// kind: a fight's run context asks that way, and so does a fight read outside
// any run. A fight inside a run the guard left unlisted never takes this
// answer for itself (model.Fight.AdmissionKind).
func (c *Config) InstanceKind(instanceID, groupSize int64) (kind model.RunKind, listed bool) {
	c = c.readOnly()
	for _, i := range c.Instances.Instances {
		if i.ID == instanceID {
			if i.Kind != "raid" {
				return model.RunDungeon, true
			}
			if groupSize <= 0 || groupSize > c.Instances.RaidGroupSizeAbove {
				return model.RunRaid, true
			}
			break
		}
	}
	if groupSize > c.Instances.RaidGroupSizeAbove {
		return model.RunRaid, false
	}
	return model.RunUnknown, false
}

// Profile looks up a canonical CLASS.spec id. Unknown/ambiguous ids stay unknown.
func (c *Config) Profile(id string) (Profile, bool) {
	c = c.readOnly()
	for _, p := range c.Specs.Profiles {
		if p.ID == id {
			return copyProfile(p), true
		}
	}
	return Profile{}, false
}

// PrimaryTankSpecs returns profiles whose FIRST configured role is tank.
// specs.json has no primary-role field: role order defines primary here.
// The returned list is detached from the validated snapshot.
func (c *Config) PrimaryTankSpecs() []string {
	c = c.readOnly()
	var ids []string
	for _, p := range c.Specs.Profiles {
		if len(p.Roles) > 0 && p.Roles[0] == "tank" {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// TankCapableSpecs returns the specs.json tank_capable profile ids: the specs
// that can ever tank. The returned list is detached from the validated snapshot.
func (c *Config) TankCapableSpecs() []string {
	return slices.Clone(c.readOnly().Specs.TankCapable)
}

// TankCapableClasses returns the classes that have at least one tank_capable
// spec (each profile's class_name, in tank_capable order). On raid runs a
// player whose spec is unknown becomes a measured tank only when his class is
// one of them. Derived from specs.json, so the class list stays data.
func (c *Config) TankCapableClasses() []string {
	c = c.readOnly()
	var classes []string
	for _, id := range c.Specs.TankCapable {
		if p, ok := c.Profile(id); ok && !slices.Contains(classes, p.ClassName) {
			classes = append(classes, p.ClassName)
		}
	}
	return classes
}

// Encounter consults enabled rules only, never research candidates.
func (c *Config) Encounter(id int64) (EncounterRule, bool) {
	c = c.readOnly()
	for _, e := range c.Encounters.Encounters {
		if e.ID == id {
			return copyEncounter(e), true
		}
	}
	return EncounterRule{}, false
}

// OutputTargets defaults to encounter boss units, even for an unknown boss.
// This policy is independent of BossUnits, which identifies tanking exposure.
func (c *Config) OutputTargets(encounterID int64) TargetRule {
	c = c.readOnly()
	if e, ok := c.Encounter(encounterID); ok && e.TargetRule != nil {
		return *e.TargetRule
	}
	return TargetRule{Mode: c.Encounters.DefaultTargetRule, Units: []CreatureSelector{}}
}

// ItemLabel is the no-database fallback. itemdata does not exist yet; item
// names/slots/levels must come through that shared provider when it is added,
// never from a duplicate raid loot/item catalogue. No item-dependent measure
// can be computed from this label alone.
func ItemLabel(id int64) string { return strconv.FormatInt(id, 10) }
