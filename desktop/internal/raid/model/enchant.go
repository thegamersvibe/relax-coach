package model

import (
	"strconv"
	"strings"
)

// Enchants reads the enchant tuple a COMBATANT_INFO line carries for one worn
// item: "()" when the item has none, or "(permanent,temporary,0)". ok is false
// for any other shape, so a caller never reads an unknown layout as "no
// enchant". The values are the game's enchant ids, not spell or item ids.
func (g GearSlot) Enchants() (permanent, temporary int64, ok bool) {
	if len(g.Extra) == 0 {
		return 0, 0, false
	}
	s := g.Extra[0]
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return 0, 0, false
	}
	s = s[1 : len(s)-1]
	if s == "" {
		return 0, 0, true
	}
	parts := strings.Split(s, ",")
	if len(parts) != 3 {
		return 0, 0, false
	}
	var v [3]int64
	for i, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n < 0 || len(p) > 1 && p[0] == '0' || p[0] == '+' {
			return 0, 0, false
		}
		v[i] = n
	}
	return v[0], v[1], true
}
