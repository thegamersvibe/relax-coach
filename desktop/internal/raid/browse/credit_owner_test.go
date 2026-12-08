package browse

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Credit follows the side decision's owner (rules.go friendlySide, creditFunc).
// Invented names only.

// recharmFight: a hostile-flag ogre whose owner in THIS fight is Bram (by the
// given evidence) while the run-wide owner map names Alia, who charmed it
// earlier. The ogre deals 300 to the boss, heals Bram for 40 and takes 25 from
// the boss.
func recharmFight(evidence func(ogre model.Actor, bram model.Actor) model.Event) (model.Fight, model.Actor, model.Actor) {
	alia, bram := withFlags(mt.Player("Alia-Stone"), 0x511), withFlags(mt.Player("Bram-Oak"), 0x512)
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	ogre := withFlags(mt.Creature("Practice Ogre", 48), 0xa48)
	f := model.Fight{ID: strings.Repeat("f", 64), Boss: true, Name: boss.Name, EncounterID: 43, GroupSize: 10, StartMs: 10000, EndMs: 20000, DurationMs: model.Some(10000), Success: model.Some(0), Players: []model.Actor{alia, bram}, Owners: map[string]string{ogre.ID: alia.ID}}
	f.Events = []model.Event{
		evidence(ogre, bram),
		mt.At(11000).Src(ogre).Dst(boss).Damage(300, -1).Build(),
		mt.At(11100).Src(ogre).Dst(bram).Heal(40, 0).Build(),
		mt.At(11200).Src(boss).Dst(ogre).Damage(25, -1).Landed().Build(),
	}
	return f, alia, bram
}

// A creature re-charmed by another player: its side comes from this fight's
// owner (Bram), so its 300 damage, 40 healing and 25 damage taken are Bram's,
// never the earlier charmer Alia's from the run-wide owner map.
func TestRecharmedCreatureCreditsInFightOwner(t *testing.T) {
	for _, tc := range []struct {
		name     string
		evidence func(ogre, bram model.Actor) model.Event
	}{
		{"actor owner", func(ogre, bram model.Actor) model.Event {
			ogre.OwnerID = bram.ID
			return mt.At(10500).Src(ogre).Dst(bram).Heal(0, 0).Build()
		}},
		{"advanced owner", func(ogre, bram model.Actor) model.Event {
			e := mt.At(10500).Src(ogre).Dst(bram).Heal(0, 0).Owner(bram.ID).Build()
			e.InfoUnit = ogre.ID
			return e
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, alia, bram := recharmFight(tc.evidence)
			s := Segments(f)[0]
			if !equalTotals(s.Damage, map[string]int64{bram.ID: 300}) || !equalTotals(s.Healing, map[string]int64{bram.ID: 40}) || !equalTotals(s.Taken, map[string]int64{bram.ID: 25}) {
				t.Errorf("segments: damage %v healing %v taken %v (want all on bram, alia none)", s.Damage, s.Healing, s.Taken)
			}
			in := sideInput(f)
			slice := sliceFor(t, in, f.ID)
			a, b := playerRow(t, in, slice, alia.ID), playerRow(t, in, slice, bram.ID)
			if a["damage"] != float64(0) || a["healing"] != float64(0) || a["damageTaken"] != float64(0) {
				t.Errorf("alia row (want 0 / 0 / 0): %v / %v / %v", a["damage"], a["healing"], a["damageTaken"])
			}
			if b["damage"] != float64(300) || b["healing"] != float64(40) || b["damageTaken"] != float64(25) {
				t.Errorf("bram row (want 300 / 40 / 25): %v / %v / %v", b["damage"], b["healing"], b["damageTaken"])
			}
		})
	}
}

// Through the real builder (fights.Build): Alia charms the ogre in encounter 1
// and Bram in encounter 2 (advanced owner both times). The run-wide owner map
// keeps Alia; encounter 2's ogre damage is Bram's.
func TestRecharmedCreatureThroughBuild(t *testing.T) {
	alia, bram := withFlags(mt.Player("Alia-Stone"), 0x511), withFlags(mt.Player("Bram-Oak"), 0x512)
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	ogre := withFlags(mt.Creature("Practice Ogre", 48), 0x1148)
	charm := func(at int64, owner model.Actor, amount int64) model.Event {
		e := mt.At(at).Src(ogre).Dst(boss).Damage(amount, -1).Owner(owner.ID).Build()
		e.InfoUnit = ogre.ID
		return e
	}
	in := runInput(t, []model.Event{
		charm(11000, alia, 25),
		mt.At(11100).Src(bram).Dst(boss).Damage(5, -1).Build(),
	}, []model.Event{
		mt.At(10900).Src(alia).Dst(boss).Damage(70, -1).Build(),
		charm(11000, bram, 300),
		mt.At(11100).Src(withFlags(ogre, 0xa48)).Dst(bram).Heal(40, 0).Build(),
	})
	later := in.Result.Fights[1]
	if later.Owners[ogre.ID] != alia.ID {
		t.Fatalf("premise: run-wide owner %v", later.Owners)
	}
	s := Segments(later)[0]
	if !equalTotals(s.Damage, map[string]int64{alia.ID: 70, bram.ID: 300}) || !equalTotals(s.Healing, map[string]int64{bram.ID: 40}) {
		t.Fatalf("damage %v (want alia 70, bram 300) healing %v (want bram 40)", s.Damage, s.Healing)
	}
}
