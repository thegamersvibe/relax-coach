package pipeline

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

const (
	typicalTenths   = 700 // the score at our typical player's damage
	minTypicalPeers = 5   // fewer others: a "typical" would point at one of them
)

// outputWorth is a pull's own damage as our own comparison counts it: the
// boss in full and listed adds at their stored weight (scoring 1.14.0).
func outputWorth(c map[string]int64) *big.Rat {
	own := big.NewRat(c["boss_damage"], 1)
	if c["add_weight_den"] > 0 {
		own.Add(own, new(big.Rat).Mul(big.NewRat(c["add_damage"], 1), big.NewRat(c["add_weight_num"], c["add_weight_den"])))
	}
	return own
}

// addsLine says what one pull's Output was made of when its encounter lists
// adds, "" otherwise. The site uses the same words. How far off he was comes
// from the pull's score: 70 is level, 0 is half, 100 is 30% more.
func addsLine(pull int, p model.Part, role string) string {
	c := p.Evidence.Counts
	if p.Name != "output" || c["add_weight_den"] <= 0 || c["fight_ms"] <= 0 || c["baseline_damage_den"] <= 0 {
		return ""
	}
	who := "damage dealer"
	if role == "tank" {
		who = "tank"
	}
	boss := "no"
	if c["boss_damage"] > 0 {
		boss = thousands(big.NewRat(c["boss_damage"], 1))
	}
	var l strings.Builder
	fmt.Fprintf(&l, "Pull %d: You did %s damage to the boss and ", pull, boss)
	if c["add_damage"] == 0 {
		l.WriteString("none to adds that had to die. That's ")
	} else {
		weight, worth := big.NewRat(c["add_weight_num"], c["add_weight_den"]), "half"
		if weight.Cmp(big.NewRat(1, 2)) != 0 {
			worth = percent(weight)
		}
		fmt.Fprintf(&l, "%s to adds that had to die. Adds count %s, so that's ", thousands(big.NewRat(c["add_damage"], 1)), worth)
	}
	l.WriteString(thousands(new(big.Rat).Mul(outputWorth(c), big.NewRat(msPerSecond, c["fight_ms"]))) + " a second")
	if c["alive_ms"] < c["fight_ms"] {
		l.WriteString(" over the full " + fightClock(c["fight_ms"]))
	}
	l.WriteString(". ")
	if c["baseline_players"]-1 < minTypicalPeers { // he is in the count himself
		fmt.Fprintf(&l, "Here you're compared with our other %ss.", who)
		return l.String()
	}
	typical := thousands(new(big.Rat).Mul(big.NewRat(c["baseline_damage_num"], c["baseline_damage_den"]), big.NewRat(msPerSecond, 1)))
	switch t := p.Tenths.V; {
	case t <= 0:
		fmt.Fprintf(&l, "That's half or less of what our typical %s did, which was %s.", who, typical)
	case t >= fullTenths:
		fmt.Fprintf(&l, "That's at least 30%% more than our typical %s, who did %s.", who, typical)
	case t < typicalTenths:
		fmt.Fprintf(&l, "That's %s our typical %s, who did %s.", percentOff(big.NewRat(typicalTenths-t, 2*typicalTenths), "less"), who, typical)
	default:
		fmt.Fprintf(&l, "That's %s our typical %s, who did %s.", percentOff(big.NewRat(3*(t-typicalTenths), 10*(fullTenths-typicalTenths)), "more"), who, typical)
	}
	return l.String()
}

func percent(x *big.Rat) string {
	return new(big.Rat).Mul(x, big.NewRat(100, 1)).FloatString(0) + "%"
}

func percentOff(x *big.Rat, word string) string {
	if p := percent(x); p != "0%" {
		return p + " " + word + " than"
	}
	return "level with"
}

// thousands is a whole number with a comma every three digits.
func thousands(x *big.Rat) string {
	s := x.FloatString(0)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
