package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"sort"
	"strings"
)

func fight(in Input, doc document, p publishedFight, f model.Fight, roster []model.Actor, index map[string]int) (object, object, error) {
	slice, summary, _, err := fightParts(in, doc, p, f, roster, index)
	return slice, summary, err
}

// absorbView carries the opted-in shield-absorb fields beside the base slice,
// so the strict base mirror validates exactly the unchanged reader fields.
// rows align with the slice's players; nil when the gate is off.
type absorbView struct {
	lines        int
	unattributed int64
	// skipped counts SPELL_ABSORBED lines outside the usable fight clock or
	// without a logged amount; they are never credited and never refuse the
	// fight.
	skipped int64
	rows    []absorbTotals
}

func fightParts(in Input, doc document, p publishedFight, f model.Fight, roster []model.Actor, index map[string]int) (object, object, *absorbView, error) {
	duration := max(int64(0), f.EndMs-f.StartMs)
	if p.DurationMs != nil {
		duration = *p.DurationMs
	}
	// Retained events own the span; encounter duration and scoring stay unchanged.
	// Use the latest timestamp even if the local clock moved backwards later.
	var span int64
	for _, e := range f.Events {
		if err := schemaNumber("event.offsetMs", e.TimeMs-f.StartMs, -maxSafe, maxSafe); err != nil {
			return nil, nil, nil, err
		}
		span = max(span, e.TimeMs-f.StartMs)
	}
	if p.DurationMs != nil && span-*p.DurationMs > limits.MaxTailMs {
		return nil, nil, nil, fmt.Errorf("browse: fight span exceeds tail limit")
	}
	raidMs, playerMs := resolution(duration, limits.BucketMs, 300), resolution(duration, limits.PlayerBucketMs, 120)
	buckets, playerBuckets := bucketCount(duration, raidMs), bucketCount(duration, playerMs)
	raid := [3][]int64{make([]int64, buckets), make([]int64, buckets), make([]int64, buckets)}
	rows := map[string]*playerTotals{}
	outsiders := map[string]bool{}
	for _, a := range in.Result.Roster {
		outsiders[a.ID] = true
	}
	for _, a := range in.Result.NightRoster() {
		delete(outsiders, a.ID)
	}
	for _, a := range f.Players {
		i, ok := index[a.ID]
		if !ok {
			// Only a known run player outside the night roster (never in a boss
			// fight) has no night index. A night member or an unknown player
			// missing here is corrupt input.
			if !outsiders[a.ID] {
				return nil, nil, nil, fmt.Errorf("browse: fight player absent from roster")
			}
			continue
		}
		rows[a.ID] = newPlayer(i, playerBuckets)
	}
	unowned := map[string]bool{}
	for _, id := range f.Unowned {
		unowned[id] = true
	}
	// One side decision per unit (rules.go friendlySide) feeds the totals, the
	// enemy rows and the credit alike.
	friendly, owner := friendlySide(f)
	credit := creditFunc(f, rows, unowned, friendly, owner, func() *playerTotals { return newPlayer(nil, playerBuckets) })
	enemy := func(a model.Actor) bool {
		return !friendly(a) && (strings.HasPrefix(a.ID, "Creature-") || strings.HasPrefix(a.ID, "Vehicle-"))
	}
	enemies := map[string]*enemyTotals{}
	getEnemy := func(a model.Actor) *enemyTotals {
		name := a.Name
		if name == "" {
			name = "Unknown"
		}
		v := enemies[name]
		if v == nil {
			v = &enemyTotals{name: name}
			enemies[name] = v
		}
		return v
	}
	// Shield absorbs credit the shield's caster (Caster), never the attacker
	// (Src) or the shielded unit (Dst). Pets fold into owners as heals do; a
	// caster outside the fight's rows is unattributed. SWING/SPELL_MISSED
	// ABSORB lines are the target's view of the same shield and carry no
	// caster, so they are never credited. Only gated format-2 output computes
	// the absorb totals. Known limit: absorb lines feed the side decision
	// (rules.go friendlySide) whatever the switch, so with it off a caster's
	// flags or owner field on a SPELL_ABSORBED line can still change a unit's
	// side, and with it that unit's credit and enemy row.
	var absorbs *absorbView
	var shieldNames map[int64]string
	if in.IncludeAbsorbs && in.FormatVersion != 1 {
		absorbs = &absorbView{}
		shieldNames = map[int64]string{}
		// First retained primary SpellName per id that passes the reader's text
		// rule: names from kinds validateInput never checks (casts, auras) must
		// not refuse the pack, so a bad name falls back to "Spell <id>".
		for _, e := range f.Events {
			if e.SpellID != 0 && shieldNames[e.SpellID] == "" && validText(e.SpellName) {
				shieldNames[e.SpellID] = e.SpellName
			}
		}
	}
	// Damage totals stop at the boss death line on a kill (rules.go); healing
	// and absorbs stop when combat ends (score.HealingCreditEndMs), the same
	// end the score credits. The retained tail after them still feeds deaths
	// and the span.
	end, healEnd := measuredEnd(f), score.HealingCreditEndMs(f)
	for i, e := range f.Events {
		if e.Kind == model.Absorb {
			if absorbs != nil && e.TimeMs <= healEnd {
				// An absorb outside the usable fight clock (e.g. an opening
				// line logged just before the encounter start) is skipped:
				// counted, never credited, never a refusal of the fight.
				if e.TimeMs-f.StartMs < 0 || buckets == 0 || playerBuckets == 0 {
					absorbs.skipped++
					continue
				}
				// No logged amount: nothing to credit. Skipped and counted the
				// same way, never a 0 hit and never a refusal. An explicit 0 is
				// a logged amount and is credited as a 0 hit.
				if !e.Amount.Present {
					absorbs.skipped++
					continue
				}
				absorbs.lines++
				amount := max(int64(0), e.Amount.V)
				if row := credit(e.Caster); row != nil {
					addAbsorb(row, e, amount, shieldNames)
				} else {
					absorbs.unattributed += amount
				}
			}
			continue
		}
		k := 0
		if e.Kind == model.Heal {
			if e.TimeMs > healEnd {
				continue
			}
			k = 1
		} else if e.Kind != model.Damage || e.Stream == model.SwingSource || i > end {
			continue
		}
		amount := effective(e)
		at := e.TimeMs - f.StartMs
		if at == 0 && duration == 0 {
			continue // the start of a pull with no length: no clock to place the event on; absorbs skip there too
		}
		if at < 0 || buckets == 0 || playerBuckets == 0 {
			return nil, nil, nil, fmt.Errorf("browse: measured event outside usable fight clock")
		}
		done, taken := credits(e, credit, friendly)
		if done != nil {
			add(done, k, e, amount, at, raidMs, playerMs, raid)
		}
		if k == 0 {
			if taken != nil {
				add(taken, 2, e, amount, at, raidMs, playerMs, raid)
			}
			if enemy(e.Dst) {
				getEnemy(e.Dst).taken += amount
			}
			if enemy(e.Src) {
				getEnemy(e.Src).done += amount
			}
		}
	}
	active, err := in.Activity.measure(f, in.Config, score.ActiveTimes)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("browse: %w", err)
	}
	for id, value := range active {
		// A run player outside the night roster has no row in this fight.
		if row := rows[id]; row != nil && value.Present {
			row.active = value.V
		}
	}
	deaths, err := deathRows(in, doc, f, roster, index, rows, span)
	if err != nil {
		return nil, nil, nil, err
	}
	players := []any{}
	ordered := []*playerTotals{}
	for _, a := range roster {
		if row := rows[a.ID]; row != nil {
			players = append(players, playerObject(row))
			ordered = append(ordered, row)
		}
	}
	playerCount := len(players)
	if row := rows[""]; row != nil {
		players = append(players, playerObject(row))
		ordered = append(ordered, row)
	}
	if absorbs != nil {
		for _, row := range ordered {
			absorbs.rows = append(absorbs.rows, row.absorbs)
		}
	}
	raidObj := object{}
	summary := object{"id": p.ID, "type": p.Type, "name": p.Name, "encounterId": ptr(p.EncounterID), "startMs": p.Start.TimeMs - doc.Start.TimeMs, "durationMs": ptr(p.DurationMs), "spanMs": span, "outcome": ptr(p.Outcome), "partial": p.Partial, "players": playerCount, "deaths": len(deaths), "hasSlice": true}
	for k, name := range metricNames {
		raidObj[name] = ints(raid[k])
		var total int64
		for _, n := range raid[k] {
			total += n
		}
		summary[name] = total
	}
	return object{"formatVersion": 2, "spanMs": span, "kind": "browseFight", "nightId": doc.NightID, "revision": doc.ContentHash, "fightId": p.ID, "bucketMs": raidMs, "buckets": buckets, "playerBucketMs": playerMs, "raid": raidObj, "players": players, "enemies": enemyRows(enemies), "deaths": deaths}, summary, absorbs, nil
}
func bucketCount(duration, step int64) int {
	if duration <= 0 {
		return 0
	}
	return int((duration-1)/step + 1)
}
func resolution(duration, step int64, limit int) int64 {
	for bucketCount(duration, step) > limit {
		step *= 2
	}
	return step
}
func effective(e model.Event) int64 {
	over := e.Overkill
	if e.Kind == model.Heal {
		over = e.Overheal
	}
	n := max(int64(0), e.Amount.V)
	if over.Present {
		n = max(int64(0), n-max(int64(0), over.V))
	}
	return n
}

type enemyTotals struct {
	name        string
	taken, done int64
}

func enemyRows(m map[string]*enemyTotals) []any {
	ordered := []*enemyTotals{}
	for _, v := range m {
		ordered = append(ordered, v)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].taken != ordered[j].taken {
			return ordered[i].taken > ordered[j].taken
		}
		return ordered[i].name < ordered[j].name
	})
	out := []any{}
	for i, v := range ordered {
		if i == 30 {
			break
		}
		out = append(out, object{"name": v.name, "damageTaken": v.taken, "damageDone": v.done})
	}
	return out
}

var (
	absorbAmountRule  = wireRule{Ref: "integer", Nullable: true}
	absorbCountRule   = wireRule{Ref: "integer"}
	absorbAbilityRule = wireRule{Kind: "object", Fields: map[string]wireRule{
		"spellId": {Ref: "integer", Nullable: true}, "name": {Ref: "text"}, "total": {Ref: "integer"},
		"hits": {Ref: "integer"}, "crits": {Ref: "integer"}, "max": {Ref: "integer"},
		"kind": {Kind: "string", Enum: []string{"absorb"}},
	}}
	absorbListRule = wireRule{Kind: "array", Items: &absorbAbilityRule, Max: func() *int64 { n := int64(21); return &n }()}
)

// appendFightAbsorbs writes the opted-in absorb fields after the unchanged base
// mirror has validated the slice. absorbs and unattributedAbsorbs are null on a
// fight without any credited SPELL_ABSORBED line, integers (possibly 0)
// otherwise. skippedAbsorbs is always an integer: the count of lines skipped
// outside the usable fight clock or without a logged amount.
func appendFightAbsorbs(slice object, v *absorbView) error {
	rows := slice["players"].([]any)
	if v == nil || len(v.rows) != len(rows) {
		return fmt.Errorf("browse: absorb rows do not match fight players")
	}
	var unattributed any
	if v.lines > 0 {
		unattributed = v.unattributed
	}
	if err := validateRule(absorbAmountRule, unattributed, "fight.unattributedAbsorbs"); err != nil {
		return err
	}
	if err := validateRule(absorbCountRule, v.skipped, "fight.skippedAbsorbs"); err != nil {
		return err
	}
	for i, value := range rows {
		row := value.(object)
		var total any
		if v.lines > 0 {
			total = v.rows[i].total
		}
		list := absorbAbilityRows(v.rows[i])
		if err := validateRule(absorbAmountRule, total, "fight.players.absorbs"); err != nil {
			return err
		}
		if err := validateRule(absorbListRule, list, "fight.players.abilities.absorbs"); err != nil {
			return err
		}
		row["absorbs"] = total
		row["abilities"].(object)["absorbs"] = list
	}
	slice["unattributedAbsorbs"] = unattributed
	slice["skippedAbsorbs"] = v.skipped
	return nil
}
