package main

import "testing"

// 1.9.12 amendment to R2: COMBATANT_INFO never lists druid forms, so a druid
// already in Dire Bear at the pull is marked through the bear lookup's form
// timeline and its back-fill. Here his first form event is Removed 9634 at
// 15 s: [0, 15 s) is bear, so 30% of the add melee taken at 5 s is tank work.
// The same hits with the Removed event moved before them are not.
func TestOffTank_PrePullBearViaFirstRemoved(t *testing.T) {
	c := identityConfig(t)
	feral := tankSpecTalents(t, c, "1089", 0, 31, 0)
	hits := []offTankHit{{5000, 3000}}
	wantOffTank(t, offTankCase{talents: feral, addAll: 10000, hits: hits,
		auras: []offTankAura{{15000, direBearForm, false}}}, true)
	wantOffTank(t, offTankCase{talents: feral, addAll: 10000, hits: hits,
		auras: []offTankAura{{5, direBearForm, true}, {2000, direBearForm, false}}}, false)
}
