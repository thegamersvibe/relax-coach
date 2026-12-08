package model

import "testing"

func TestGearSlotEnchantsReadsTheLoggedTuple(t *testing.T) {
	for _, tc := range []struct {
		name       string
		extra      []string
		perm, temp int64
		ok         bool
	}{
		{"no enchant", []string{"()", "()", "()"}, 0, 0, true},
		{"permanent only", []string{"(1900,0,0)", "()", "()"}, 1900, 0, true},
		{"permanent and temporary", []string{"(803,2506,0)", "()", "()"}, 803, 2506, true},
		{"temporary only", []string{"(0,2506,0)", "()", "()"}, 0, 2506, true},
		{"zero tuple", []string{"(0,0,0)", "()", "()"}, 0, 0, true},
		{"no extras kept", nil, 0, 0, false},
		{"two fields", []string{"(1900,0)"}, 0, 0, false},
		{"four fields", []string{"(1900,0,0,0)"}, 0, 0, false},
		{"not a tuple", []string{"1900"}, 0, 0, false},
		{"square brackets", []string{"[1900,0,0]"}, 0, 0, false},
		{"negative id", []string{"(-1,0,0)"}, 0, 0, false},
		{"not a number", []string{"(a,0,0)"}, 0, 0, false},
		{"empty field", []string{"(,0,0)"}, 0, 0, false},
		{"leading zero", []string{"(01900,0,0)"}, 0, 0, false},
		{"plus sign", []string{"(+1900,0,0)"}, 0, 0, false},
		{"space", []string{"( 1900,0,0)"}, 0, 0, false},
		{"third value set, nothing else", []string{"(0,0,1)"}, 0, 0, false},
		{"third value set, enchanted", []string{"(1900,0,1)"}, 0, 0, false},
		{"three ids", []string{"(6101,6201,6301)"}, 0, 0, false},
		{"minus zero first", []string{"(-0,0,0)"}, 0, 0, false},
		{"minus zero second", []string{"(0,-0,0)"}, 0, 0, false},
		{"minus zero third", []string{"(1,2,-0)"}, 0, 0, false},
		{"third value zero-padded", []string{"(1,2,00)"}, 0, 0, false},
		{"trailing space", []string{"(1,2,0 )"}, 0, 0, false},
		{"longest id", []string{"(999999,999999,0)"}, 999999, 999999, true},
		{"permanent id too long", []string{"(1000000,0,0)"}, 0, 0, false},
		{"temporary id too long", []string{"(0,1000000,0)"}, 0, 0, false},
		{"id beyond 64 bits", []string{"(99999999999999999999,0,0)"}, 0, 0, false},
	} {
		perm, temp, ok := GearSlot{ItemID: 1, ItemLevel: 1, Extra: tc.extra}.Enchants()
		if perm != tc.perm || temp != tc.temp || ok != tc.ok {
			t.Errorf("%s: got (%d,%d,%v), want (%d,%d,%v)", tc.name, perm, temp, ok, tc.perm, tc.temp, tc.ok)
		}
	}
}
