package score

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// W3 tank scoring (B+3, B+4, B+7 of the 15 Dec tank-judging plan), the
// counting and ratio layer. Synthetic units only.

var (
	w3Tank  = model.Actor{ID: "Player-1-00000001", Name: "Tank-Synthetic"}
	w3Other = model.Actor{ID: "Player-1-00000002", Name: "Other-Synthetic"}
	w3Boss  = model.Actor{ID: "Creature-0-0-0-0-42-0000000001", Name: "Synthetic Boss"}
	w3Add   = model.Actor{ID: "Creature-0-0-0-0-77-0000000002", Name: "Synthetic Add"}
)

func w3Miss(src, dst model.Actor, word string) model.Event {
	return model.Event{Kind: model.Missed, Sub: model.SubSwingMissed, Src: src, Dst: dst, MissType: word}
}

func w3Hit(src, dst model.Actor, crit, crushing bool, blocked uint32) model.Event {
	return model.Event{Kind: model.Damage, Sub: model.SubSwingDamageLanded, Stream: model.SwingLanded, Src: src, Dst: dst, Amount: model.Some(100), Crit: crit, Crushing: crushing, Blocked: blocked}
}

func w3Fight(events ...model.Event) model.Fight {
	return model.Fight{ID: "pull", Boss: true, BossUnits: []string{w3Boss.ID}, Events: events}
}

func w3Rat(t *testing.T, s string) *big.Rat {
	t.Helper()
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		t.Fatalf("bad rat %q", s)
	}
	return r
}

// TW3-5: every boss swing is one roll. 10 dodges, 5 partial blocks, 2
// crushing, 1 crit, 1 hit with both flags and 10 plain hits: avoided 10 of
// 29 swings, crit + crushing 4 of 19 landed hits (the both-flags hit once).
func TestW3_NoDoubleCount(t *testing.T) {
	var ev []model.Event
	for range 10 {
		ev = append(ev, w3Miss(w3Boss, w3Tank, "DODGE"))
	}
	for range 5 {
		ev = append(ev, w3Hit(w3Boss, w3Tank, false, false, 40))
	}
	ev = append(ev, w3Hit(w3Boss, w3Tank, false, true, 0), w3Hit(w3Boss, w3Tank, false, true, 0), w3Hit(w3Boss, w3Tank, true, false, 0), w3Hit(w3Boss, w3Tank, true, true, 0))
	for range 10 {
		ev = append(ev, w3Hit(w3Boss, w3Tank, false, false, 0))
	}
	got := bossMelee(w3Fight(ev...), w3Tank.ID)
	if got != (meleeTally{swings: 29, avoided: 10, landed: 19, critCrush: 4}) {
		t.Fatalf("tally %+v, want swings 29 avoided 10 landed 19 critCrush 4", got)
	}
}

// TW3-6 and TB2/TB3: add melee, boss melee at another player, the SWING_DAMAGE
// source copy and spell misses change nothing. MISS, DODGE, PARRY and BLOCK
// are avoided; ABSORB (and any other miss word) is a swing that was not.
func TestW3_OnlyBossMeleeAtHim(t *testing.T) {
	base := []model.Event{w3Miss(w3Boss, w3Tank, "PARRY"), w3Hit(w3Boss, w3Tank, false, true, 0)}
	want := bossMelee(w3Fight(base...), w3Tank.ID)
	if want != (meleeTally{swings: 2, avoided: 1, landed: 1, critCrush: 1}) {
		t.Fatalf("base tally %+v", want)
	}
	source := w3Hit(w3Boss, w3Tank, true, true, 0)
	source.Stream, source.Sub = model.SwingSource, model.SubSwingDamage
	spellMiss := w3Miss(w3Boss, w3Tank, "DODGE")
	spellMiss.Sub = model.SubSpellMissed
	for name, extra := range map[string]model.Event{
		"add miss":         w3Miss(w3Add, w3Tank, "DODGE"),
		"add crushing hit": w3Hit(w3Add, w3Tank, true, true, 0),
		"boss at other":    w3Hit(w3Boss, w3Other, true, true, 0),
		"boss miss other":  w3Miss(w3Boss, w3Other, "PARRY"),
		"source copy":      source,
		"spell miss":       spellMiss,
	} {
		if got := bossMelee(w3Fight(append(append([]model.Event(nil), base...), extra)...), w3Tank.ID); got != want {
			t.Errorf("%s changed the tally: %+v, want %+v", name, got, want)
		}
	}
	for word, avoided := range map[string]bool{"MISS": true, "DODGE": true, "PARRY": true, "BLOCK": true, "ABSORB": false, "IMMUNE": false, "RESIST": false} {
		got := bossMelee(w3Fight(w3Miss(w3Boss, w3Tank, word)), w3Tank.ID)
		if got.swings != 1 || got.landed != 0 || (got.avoided == 1) != avoided {
			t.Errorf("%s: %+v, avoided want %v", word, got, avoided)
		}
	}
	// A non-boss pull has no boss units: nothing counts.
	f := w3Fight(base...)
	f.BossUnits = nil
	if got := bossMelee(f, w3Tank.ID); got != (meleeTally{}) {
		t.Errorf("no boss units: %+v", got)
	}
}

// TW3-10: two bosses with crit + crushing medians 5% and 15%; a tank exactly
// at the median on each has O/E = 1 (the raw pooled share would be 10%).
func TestW3_TwoBossesAtMedian(t *testing.T) {
	var p survivalPool
	p.add(meleeTally{landed: 100, critCrush: 5}, nil, w3Rat(t, "5/100"))
	p.add(meleeTally{landed: 100, critCrush: 15}, nil, w3Rat(t, "15/100"))
	raw, ok := p.critCrush.ratio()
	if !ok || raw.Cmp(integer(1)) != 0 {
		t.Fatalf("raw O/E %v %v, want 1", raw, ok)
	}
	v, ok := p.critCrush.shrunk(w3Rat(t, "1/5"))
	if !ok || v.Cmp(integer(1)) != 0 {
		t.Fatalf("shrunk %v %v, want 1", v, ok)
	}
}

// TW3-11: the same per-boss rates with landed hits split 80/20 vs 20/80 give
// the same O/E (raw pooled 7% vs 13% at the median; here twice the median).
func TestW3_BossMixInvariance(t *testing.T) {
	x, y := w3Rat(t, "5/100"), w3Rat(t, "15/100")
	var a, b survivalPool
	a.add(meleeTally{landed: 80, critCrush: 8}, nil, x)
	a.add(meleeTally{landed: 20, critCrush: 6}, nil, y)
	b.add(meleeTally{landed: 20, critCrush: 2}, nil, x)
	b.add(meleeTally{landed: 80, critCrush: 24}, nil, y)
	ra, okA := a.critCrush.ratio()
	rb, okB := b.critCrush.ratio()
	if !okA || !okB || ra.Cmp(rb) != 0 || ra.Cmp(integer(2)) != 0 {
		t.Fatalf("O/E %v vs %v, want both 2", ra, rb)
	}
}

// TW3-12: a pull whose boss has no cell leaves both O and E; the other
// boss's pulls still count. E = 0 for the night is N/A, never 0 or 1.
func TestW3_MissingCellLeavesPull(t *testing.T) {
	var p survivalPool
	p.add(meleeTally{swings: 50, avoided: 40, landed: 10, critCrush: 9}, nil, nil)
	if _, ok := p.avoided.ratio(); ok {
		t.Fatal("avoided: E = 0 must be N/A")
	}
	if _, ok := p.critCrush.shrunk(w3Rat(t, "1/5")); ok {
		t.Fatal("crit+crush: E = 0 must be N/A")
	}
	p.add(meleeTally{swings: 100, avoided: 30, landed: 70, critCrush: 7}, w3Rat(t, "3/10"), w3Rat(t, "1/10"))
	if p.avoided.o != 30 || p.avoided.d != 100 || p.avoided.e.Cmp(integer(30)) != 0 {
		t.Fatalf("avoided pool %+v: the cell-less pull leaked in", p.avoided)
	}
	if p.critCrush.o != 7 || p.critCrush.d != 70 || p.critCrush.e.Cmp(integer(7)) != 0 {
		t.Fatalf("crit+crush pool %+v", p.critCrush)
	}
	// One measure's cell can be missing while the other's exists.
	var q survivalPool
	q.add(meleeTally{swings: 100, avoided: 30, landed: 70, critCrush: 7}, w3Rat(t, "3/10"), nil)
	if _, ok := q.avoided.ratio(); !ok {
		t.Fatal("avoided lost with its cell present")
	}
	if _, ok := q.critCrush.ratio(); ok {
		t.Fatal("crit+crush scored without a cell")
	}
}

// TW3-13: the shrink is in expected units: value = (O + k) / (E + k) with
// k = (1 - E/D) / X^2. E -> 0 gives 1; E = 10k gives a value within 10% of
// the raw O/E; k is never 0 (that would be the raw share) and never negative.
func TestW3_ShrinkInExpectedUnits(t *testing.T) {
	x := w3Rat(t, "1/5")
	// p = E/D = 3/10, k = 0.7 / 0.04 = 35/2.
	pool := measurePool{o: 45, e: integer(30), d: 100}
	k, ok := pool.k(x)
	if !ok || k.Cmp(w3Rat(t, "35/2")) != 0 {
		t.Fatalf("k = %v %v, want 35/2", k, ok)
	}
	v, _ := pool.shrunk(x)
	if want := w3Rat(t, "125/95"); v.Cmp(want) != 0 { // (45 + 17.5) / (30 + 17.5)
		t.Fatalf("shrunk %v, want %v", v, want)
	}
	// E -> 0 with nothing observed: 1 within 0.1%.
	tiny := measurePool{o: 0, e: w3Rat(t, "1/1000"), d: 1}
	if v, ok := tiny.shrunk(x); !ok || sub(integer(1), v).Cmp(w3Rat(t, "1/1000")) > 0 {
		t.Fatalf("E -> 0: %v %v, want about 1", v, ok)
	}
	// E = 10k: p = 1/10 gives k = 22.5; E = 225 over D = 2250, raw O/E = 1.4.
	big10 := measurePool{o: 315, e: integer(225), d: 2250}
	v, ok = big10.shrunk(x)
	raw, _ := big10.ratio()
	if !ok || raw.Cmp(w3Rat(t, "7/5")) != 0 {
		t.Fatalf("raw %v", raw)
	}
	diff := new(big.Rat).Abs(sub(v, raw))
	if diff.Cmp(mul(raw, w3Rat(t, "1/10"))) > 0 {
		t.Fatalf("E = 10k: %v not within 10%% of raw %v", v, raw)
	}
	// p = 1 gives k = 0 (raw): refused. X = 0 or negative: refused.
	if _, ok := (measurePool{o: 5, e: integer(10), d: 10}).shrunk(x); ok {
		t.Fatal("k = 0 admitted")
	}
	for _, bad := range []*big.Rat{integer(0), w3Rat(t, "-1/5")} {
		if _, ok := pool.shrunk(bad); ok {
			t.Fatalf("X = %v admitted", bad)
		}
	}
}

// TW3-1: night pooling. Two pulls with 30 and 70 landed hits and 3 and 7
// crushing pool to one value, the same for both pulls (10% at a 10% median).
func TestW3_NightPooling(t *testing.T) {
	var p survivalPool
	p.add(meleeTally{landed: 30, critCrush: 3}, nil, w3Rat(t, "1/10"))
	p.add(meleeTally{landed: 70, critCrush: 7}, nil, w3Rat(t, "1/10"))
	if p.critCrush.o != 10 || p.critCrush.d != 100 || p.critCrush.e.Cmp(integer(10)) != 0 {
		t.Fatalf("pooled %+v", p.critCrush)
	}
}

// RESULT-T2 item 1 = (a), hermes 16 Dec: the melee cell follows the role he
// got from holding boss melee, not his spec label or form. A DRUID.feral tank
// row uses the bear cell whatever his form time; a DRUID.feral row that did
// not hold boss melee (not tank) has no survival cell at all. Other tanks use
// their own spec; no tank role, no cell.
func TestW3_SurvivalProfileFollowsHeldMelee(t *testing.T) {
	f := model.Fight{Specs: map[string]string{
		"feral": "DRUID.feral", "bear": "DRUID.bear", "war": "WARRIOR.protection", "unknown": "",
	}}
	for _, tc := range []struct{ id, role, want string }{
		{"feral", "tank", "DRUID.bear"},
		{"feral", "dps", ""},
		{"feral", "", ""},
		{"bear", "tank", "DRUID.bear"},
		{"bear", "dps", ""},
		{"war", "tank", "WARRIOR.protection"},
		{"war", "dps", ""},
		{"unknown", "tank", ""},
		{"absent", "tank", ""},
	} {
		if got := survivalProfile(f, tc.id, tc.role); got != tc.want {
			t.Errorf("%s as %q: profile %q, want %q", tc.id, tc.role, got, tc.want)
		}
	}
}
