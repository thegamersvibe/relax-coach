package main

import "testing"

// R2 with the bear lookup r2 fix (F1): a cat -> bear shift logs Applied 9634
// and then Removed 768 at the same millisecond. Removing the other form keeps
// him in bear, so the add melee he takes after the shift is tank work and the
// druid is an off-tank on the pull. Before that fix the Removed cat ended the
// bear span and the druid was not flagged.
func TestOffTank_SameMsCatToBearShift(t *testing.T) {
	c := identityConfig(t)
	feral := tankSpecTalents(t, c, "1089", 0, 31, 0)
	wantOffTank(t, offTankCase{talents: feral, addAll: 10000,
		auras: []offTankAura{{5, catForm, true}, {10000, direBearForm, true}, {10000, catForm, false}},
		hits:  []offTankHit{{15000, 3000}}}, true)
}
