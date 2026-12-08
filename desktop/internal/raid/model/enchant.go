package model

import "strings"

// MaxEnchantDigits is the longest enchant id a reader accepts. Every id of
// that length is within the item id bound of the site's wire schema, under
// which an enchant id travels (a browse test holds the two together), so the
// score never reads a value the gear page would have to drop.
const MaxEnchantDigits = 6

// Enchants reads the enchant tuple a COMBATANT_INFO line carries for one worn
// item: "()" when the item has none, or "(permanent,temporary,0)". The two ids
// are plain decimal numbers (no sign, no padding) of at most MaxEnchantDigits and the
// third value is the digit 0. ok is false for anything else, so a caller never
// reads an unknown layout as "no enchant". This is the one readability rule:
// the score (cfg.EnchantRules.Check) and the gear page both go through it. The
// values are the game's enchant ids, not spell or item ids.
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
	if len(parts) != 3 || parts[2] != "0" {
		return 0, 0, false
	}
	permanent, ok = enchantID(parts[0])
	if !ok {
		return 0, 0, false
	}
	temporary, ok = enchantID(parts[1])
	if !ok {
		return 0, 0, false
	}
	return permanent, temporary, true
}

// enchantID reads "0" or up to MaxEnchantDigits digits without a leading zero.
func enchantID(s string) (int64, bool) {
	if s == "" || len(s) > MaxEnchantDigits || len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	var n int64
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int64(s[i]-'0')
	}
	return n, true
}
