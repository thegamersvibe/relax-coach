package pipeline

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// EXPLAIN (1.9.8) is display only: it reads the engine's parts, evidence
// counts, death rows and rule-labelled avoidable hits and never scores. A part
// the engine did not measure says "not measured" and is never advised on.
// Lines that read L2's fields (avoidable counts, survival tools) say "not
// measured" until those fields are present.

// AvoidHits counts landed hits and effective damage of one rule-labelled
// avoidable ability (encounter mechanics with avoidable=true).
type AvoidHits struct{ Hits, Damage int64 }

// ExplainInput is one player's night as the engine scored it.
type ExplainInput struct {
	Night       model.NightScore
	Summary     score.NightSummary
	Fights      map[string]model.Fight
	Deaths      []DeathView          // this player's death rows
	Avoidable   map[string]AvoidHits // this player's avoidable hits by ability
	DamageTaken int64                // this player's effective damage taken, same fights
	// SurvivalReady counts deaths with a survival tool ready, by tool, from
	// L2's event-level death data (E1d). nil until that data exists: no
	// survival line and no survival advice without it.
	SurvivalReady map[string]int64
	Config        cfg.Config
}

// RaidSummaryView is the night's raid-wide summary.
type RaidSummaryView struct {
	WipeCauses, Avoidable, KillsDiffer, Usage []string
}

// RaidSummaryInput is what the raid summary reads.
type RaidSummaryInput struct {
	Wipes      []WipeView
	Deaths     []DeathView
	Avoid      map[string]AvoidHits // raid-wide labelled avoidable hits
	Labelled   bool                 // a boss of the night has a labelled avoidable ability
	Encounters []int64              // boss encounters pulled tonight, in run order
	Dropped    []model.DroppedPull  // boss wipes left out of the scores (E4)
}

//go:embed explain.json
var explainData []byte

// Display labels only (never scoring), from explain.json: avoidLabels marks
// abilities avoidable per encounter from log evidence; eventLevelOnly lists
// spells counted only on event-level evidence, so a flat tally skips them even
// when a rule lists them; killReference is the sample-based "what kills do
// differently" line per encounter, never tonight's data.
var avoidLabels, eventLevelOnly, killReference = func() (map[int64][]int64, map[int64]bool, map[int64]string) {
	var v struct {
		AvoidLabels []struct {
			Encounter int64   `json:"encounter"`
			Spells    []int64 `json:"spells"`
		} `json:"avoid_labels"`
		EventLevelOnly struct {
			Spells []int64 `json:"spells"`
		} `json:"event_level_only"`
		KillReference []struct {
			Encounter int64  `json:"encounter"`
			Text      string `json:"text"`
		} `json:"kill_reference"`
	}
	if err := json.Unmarshal(explainData, &v); err != nil {
		panic(err)
	}
	labels, only, ref := map[int64][]int64{}, map[int64]bool{}, map[int64]string{}
	for _, a := range v.AvoidLabels {
		labels[a.Encounter] = append(labels[a.Encounter], a.Spells...)
	}
	for _, id := range v.EventLevelOnly.Spells {
		only[id] = true
	}
	for _, k := range v.KillReference {
		ref[k.Encounter] = k.Text
	}
	return labels, only, ref
}()

// tenthsPerPoint and fullTenths bound a measure's points in tenths.
const (
	tenthsPerPoint = 10
	fullPoints     = 100
	fullTenths     = fullPoints * tenthsPerPoint
)

// AvoidTally counts labelled avoidable hits per player and raid-wide over the
// night's boss pulls, and each player's effective damage taken in them.
type AvoidTally struct {
	Player   map[string]map[string]AvoidHits
	Raid     map[string]AvoidHits
	Taken    map[string]int64
	Labelled bool
}

// Add tallies one fight; non-boss pulls are skipped.
func (t *AvoidTally) Add(f model.Fight, c cfg.Config) {
	if !f.Boss {
		return
	}
	spells := map[int64]bool{}
	if rule, ok := c.Encounter(f.EncounterID); ok {
		for _, m := range rule.Mechanics {
			if m.Avoidable && !eventLevelOnly[m.Spell.ID] {
				spells[m.Spell.ID] = true
			}
		}
	}
	for _, id := range avoidLabels[f.EncounterID] {
		spells[id] = true
	}
	t.Labelled = t.Labelled || len(spells) > 0
	if t.Player == nil {
		t.Player, t.Raid, t.Taken = map[string]map[string]AvoidHits{}, map[string]AvoidHits{}, map[string]int64{}
	}
	players := map[string]bool{}
	for _, p := range f.Players {
		players[p.ID] = true
	}
	for _, e := range f.Events {
		if e.Kind != model.Damage || e.Stream == model.SwingSource || !players[e.Dst.ID] {
			continue
		}
		n := max(int64(0), nonneg(e.Amount)-nonneg(e.Overkill))
		t.Taken[e.Dst.ID] += n
		if e.Src.ID == "" || !spells[e.SpellID] || e.Stream != model.StreamNone {
			continue
		}
		if t.Player[e.Dst.ID] == nil {
			t.Player[e.Dst.ID] = map[string]AvoidHits{}
		}
		h := t.Player[e.Dst.ID][e.SpellName]
		h.Hits, h.Damage = h.Hits+1, h.Damage+n
		t.Player[e.Dst.ID][e.SpellName] = h
		r := t.Raid[e.SpellName]
		r.Hits, r.Damage = r.Hits+1, r.Damage+n
		t.Raid[e.SpellName] = r
	}
}

func nonneg(o model.Opt) int64 {
	if !o.Present {
		return 0
	}
	return max(int64(0), o.V)
}

var explainParts = []string{"output", "activity", "mechanics", "utility", "preparation"}

func partTitle(name string) string { return strings.ToUpper(name[:1]) + name[1:] }

func pct(num, den int64) string {
	if den <= 0 {
		return "?"
	}
	return strconv.FormatInt((num*100+den/2)/den, 10) + "%"
}

func ratio(v *big.Rat) string { return v.FloatString(2) + "×" }

// ratPct formats a share held as an exact rational (no int64 overflow).
func ratPct(v *big.Rat) string {
	return new(big.Rat).Mul(v, big.NewRat(100, 1)).FloatString(0) + "%"
}

// minAdviceLoss is the smallest weighted loss (points) worth a next-raid line.
var minAdviceLoss = big.NewRat(1, 1)

func times(n int64) string { return strconv.FormatInt(n, 10) + "×" }

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.FormatInt(n, 10) + " " + many
}

// partEvidence is a part's evidence summed over the night's counted fights
// (the night role's fights where the part was measured).
type partEvidence struct {
	fights   int
	sum      map[string]int64
	ratios   []*big.Rat // per-fight own/median ratio
	medians  []*big.Rat // per-fight role median share (activity)
	peersMin int64
	peersMax int64
	external []string
	measured map[string]bool
	points   map[string][]int64
}

func gather(in ExplainInput, name string) partEvidence {
	e := partEvidence{sum: map[string]int64{}, measured: map[string]bool{}, points: map[string][]int64{}}
	for _, fs := range in.Night.Fights {
		if fs.Role != in.Summary.Role {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name != name || !p.Tenths.Present {
				continue
			}
			e.fights++
			c := p.Evidence.Counts
			for k, v := range c {
				e.sum[k] += v
				if strings.HasPrefix(k, "measured.") && v == 1 {
					m := strings.TrimPrefix(k, "measured.")
					e.measured[m] = true
					if pt, ok := c["points_tenths."+m]; ok {
						e.points[m] = append(e.points[m], pt)
					}
				}
			}
			if n := c["baseline_players"]; n > 0 {
				if e.peersMin == 0 || n < e.peersMin {
					e.peersMin = n
				}
				e.peersMax = max(e.peersMax, n)
			}
			f := in.Fights[fs.FightID]
			switch {
			case strings.HasPrefix(p.Baseline, "external:forever-logs:") && c["compared_ms"] > 0 && c["baseline_median_num"] > 0 && c["baseline_median_den"] > 0:
				rate := big.NewRat(c["compared_total"]*time.Second.Milliseconds(), c["compared_ms"])
				r := new(big.Rat).Quo(rate, big.NewRat(c["baseline_median_num"], c["baseline_median_den"]))
				e.ratios = append(e.ratios, r)
				line := ratio(r) + " the forever-logs median for " + f.Specs[fs.PlayerID] + " on " + f.Name
				entries := ""
				if p.BaselineEntries.Present {
					entries = "baseline n=" + strconv.FormatInt(p.BaselineEntries.V, 10) + ", "
				}
				e.external = append(e.external, line+" ("+entries+strings.TrimPrefix(p.Baseline, "external:forever-logs:")+")")
			case name == "output" && c["fight_ms"] > 0 && c["baseline_damage_num"] > 0 && c["baseline_damage_den"] > 0:
				own := big.NewRat(c["boss_damage"], c["fight_ms"])
				e.ratios = append(e.ratios, new(big.Rat).Quo(own, big.NewRat(c["baseline_damage_num"], c["baseline_damage_den"])))
			case name == "activity" && c["baseline_active_num"] > 0 && c["baseline_active_den"] > 0:
				e.medians = append(e.medians, big.NewRat(c["baseline_active_num"], c["baseline_active_den"]))
			}
		}
	}
	return e
}

func mean(v []*big.Rat) *big.Rat {
	if len(v) == 0 {
		return nil
	}
	s := new(big.Rat)
	for _, x := range v {
		s.Add(s, x)
	}
	return s.Quo(s, big.NewRat(int64(len(v)), 1))
}

func peers(e partEvidence, noun string) string {
	if e.peersMin == 0 {
		return ""
	}
	n := strconv.FormatInt(e.peersMin, 10)
	if e.peersMax != e.peersMin {
		n += "–" + strconv.FormatInt(e.peersMax, 10)
	}
	return ", " + n + " " + noun
}

// killers lists the player's killing abilities, most frequent first.
func killers(deaths []DeathView) string {
	n := map[string]int{}
	for _, d := range deaths {
		n[d.KilledBy]++
	}
	names := make([]string, 0, len(n))
	for k := range n {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if n[names[i]] != n[names[j]] {
			return n[names[i]] > n[names[j]]
		}
		return names[i] < names[j]
	})
	out := []string{}
	for _, k := range names {
		out = append(out, k+" ("+strconv.Itoa(n[k])+")")
	}
	return strings.Join(out, ", ")
}

func avoidOrder(a map[string]AvoidHits) []string {
	names := make([]string, 0, len(a))
	for k, v := range a {
		if v.Hits > 0 {
			names = append(names, k)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		x, y := a[names[i]], a[names[j]]
		if x.Damage != y.Damage {
			return x.Damage > y.Damage
		}
		if x.Hits != y.Hits {
			return x.Hits > y.Hits
		}
		return names[i] < names[j]
	})
	return names
}

type explained struct {
	name   string
	loss   *big.Rat
	driver string // the "why" text after the points
	fix    string // the concrete next-raid change; empty when none applies
}

// ExplainPlayer returns one plain line per score part plus a wipes line, and
// the top one or two next-raid fixes picked by the largest weighted loss.
func ExplainPlayer(in ExplainInput) (why []string, next []string) {
	s := in.Summary
	if s.Role == "" {
		if s.Split {
			return []string{"Role split evenly: no part comparison"}, nil
		}
		return []string{"No scored fights: no part comparison"}, nil
	}
	w := in.Config.Scoring.Weights.DPS
	if s.Role == "tank" {
		w = in.Config.Scoring.Weights.Tank
	} else if s.Role == "healer" {
		w = in.Config.Scoring.Weights.Healer
	}
	weights := map[string]float64{"output": w.Output, "activity": w.Activity, "mechanics": w.Mechanics, "utility": w.Utility, "preparation": w.Preparation}
	total := new(big.Rat)
	for _, name := range explainParts {
		if !slices.Contains(s.ExcludedParts, name) {
			total.Add(total, new(big.Rat).SetFloat64(weights[name]))
		}
	}
	var rows []explained
	for _, name := range explainParts {
		e := gather(in, name)
		if slices.Contains(s.ExcludedParts, name) {
			line := partTitle(name) + ": not built"
			if name == "utility" {
				var interrupts, dispels int64
				for _, fs := range in.Night.Fights {
					for _, p := range fs.Parts {
						if p.Name == "utility" && fs.Role == s.Role {
							interrupts += p.Evidence.Counts["interrupts"]
							dispels += p.Evidence.Counts["dispels"]
						}
					}
				}
				line += fmt.Sprintf(" (interrupts %d, dispels %d counted, not scored)", interrupts, dispels)
			}
			why = append(why, line)
			continue
		}
		points := s.Parts[name]
		if points == nil {
			why = append(why, partTitle(name)+": not measured (no counted fight measured it)")
			continue
		}
		r := explained{name: name, loss: new(big.Rat)}
		if total.Sign() > 0 {
			r.loss.Mul(new(big.Rat).Quo(new(big.Rat).SetFloat64(weights[name]), total), new(big.Rat).Sub(big.NewRat(100, 1), points))
		}
		r.driver, r.fix = drive(in, name, e)
		head := partTitle(name) + " " + Decimal(points)
		if l := r.loss.FloatString(1); r.loss.Sign() > 0 && l != "0.0" {
			head += " (−" + l + ")"
		}
		if r.driver != "" {
			head += ": " + r.driver
		}
		why = append(why, head)
		rows = append(rows, r)
	}
	why = append(why, wipesLine(in))
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].loss.Cmp(rows[j].loss) > 0 })
	for _, r := range rows {
		if len(next) == 2 || r.loss.Cmp(minAdviceLoss) < 0 {
			break
		}
		if r.fix != "" {
			next = append(next, r.fix)
		}
	}
	if len(next) == 0 {
		lost := false
		for _, r := range rows {
			lost = lost || r.loss.Cmp(minAdviceLoss) >= 0
		}
		if len(rows) > 0 && !lost {
			next = []string{"Nothing measured to fix: every measured part is within a point of 100"}
		} else if lost {
			next = []string{"No concrete fix in the measured evidence: the parts that lost points are at or above the role reference or name no single cause"}
		}
	}
	return why, next
}

func wipesLine(in ExplainInput) string {
	all := make([]model.Fight, 0, len(in.Fights))
	for _, f := range in.Fights {
		all = append(all, f)
	}
	farm := score.FarmWipes(all, in.Config)
	var bosses, wipes, farmed int64
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if fs.Role != in.Summary.Role || !fs.Tenths.Present || !f.Boss {
			continue
		}
		bosses++
		if f.Success == model.Some(0) {
			wipes++
			if farm[f.ID] {
				farmed++
			}
		}
	}
	line := fmt.Sprintf("Wipes: %d of %d counted boss fights were wipes", wipes, bosses)
	if wipes == 0 {
		return line
	}
	n := in.Config.Scoring.Night
	if n.ProgressRule != "tonight" {
		return line + " (each weighs " + strconv.FormatFloat(n.WipeWeight, 'f', -1, 64) + " of a kill)"
	}
	var kinds []string
	if progress := wipes - farmed; progress > 0 {
		kinds = append(kinds, fmt.Sprintf("%d progress (each weighs as a kill)", progress))
	}
	if farmed > 0 {
		kinds = append(kinds, fmt.Sprintf("%d farm after a kill tonight (each %s of a kill, together at most %s%% of the boss weight)", farmed, strconv.FormatFloat(n.FarmWipeWeight, 'f', -1, 64), strconv.FormatFloat(n.FarmWipeCap*100, 'f', -1, 64)))
	}
	return line + ": " + strings.Join(kinds, ", ")
}

// drive returns the part's driver text and its concrete fix, from evidence.
func drive(in ExplainInput, name string, e partEvidence) (string, string) {
	c := e.sum
	switch name {
	case "output":
		if len(e.external) > 0 {
			fix := "Raise boss damage: " + e.external[0]
			if m := mean(e.ratios); m != nil && m.Cmp(big.NewRat(1, 1)) >= 0 {
				fix = ""
			}
			return strings.Join(e.external, "; "), fix
		}
		if c["team_low_health_effective"] > 0 {
			share, equal := pct(c["low_health_effective"], c["team_low_health_effective"]), "?"
			if n := e.peersMax; n > 0 {
				equal = pct(1, n)
			}
			d := share + " of the healers' low-health healing (equal share " + equal + peers(e, "healers") + ")"
			if n := e.peersMax; n > 0 && c["low_health_effective"]*n >= c["team_low_health_effective"] {
				return d, "" // at or above an equal share
			}
			return d, "Heal more of the low-health damage: " + share + " of the healers' low-health healing against an equal share of " + equal
		}
		m := mean(e.ratios)
		if m == nil {
			return "", ""
		}
		d := ratio(m) + " the role median boss damage per second of the whole pull (" + plural(int64(e.fights), "fight", "fights") + peers(e, "same-role peers") + ")"
		alive := ""
		if c["fight_ms"] > 0 && c["alive_ms"] < c["fight_ms"] {
			alive = pct(c["alive_ms"], c["fight_ms"])
			d += "; alive " + alive + " of the pull, time dead counts as zero"
		}
		if m.Cmp(big.NewRat(1, 1)) >= 0 {
			return d, "" // at or above the role median: nothing concrete to raise
		}
		if alive != "" && c["alive_ms"]*10 < c["fight_ms"]*9 {
			return d, "Stay alive longer: you were alive for " + alive + " of the pull and dead time counts as zero (output " + ratio(m) + " the role median)"
		}
		return d, "Raise boss damage: " + ratio(m) + " the role median per second of the pull"
	case "activity":
		if c["fight_ms"] <= 0 {
			return "", ""
		}
		active := pct(c["active_ms"], c["fight_ms"])
		d := "active " + active + " of the pull"
		fix := "Keep casting through the pull: active " + active
		if m := mean(e.medians); m != nil {
			median := ratPct(m)
			d += " (role median " + median + ")"
			fix += " against a role median of " + median
			if big.NewRat(c["active_ms"], c["fight_ms"]).Cmp(m) >= 0 {
				fix = "" // at or above the role median
			}
		}
		return d, fix
	case "mechanics":
		return mechanicsDriver(in, e)
	case "preparation":
		var parts []string
		var fixes []string
		if _, ok := c["potion_count"]; ok {
			parts = append(parts, fmt.Sprintf("potions %d, food %d in bags", c["potion_count"], c["food_count"]))
			if c["potion_count"] == 0 {
				fixes = append(fixes, "bring potions")
			}
			if c["food_count"] == 0 {
				fixes = append(fixes, "bring food")
			}
		}
		var slots []string
		for k := range c {
			if strings.HasPrefix(k, "enchant_missing.") {
				slots = append(slots, strings.TrimPrefix(k, "enchant_missing."))
			}
		}
		sort.Strings(slots)
		if len(slots) > 0 {
			parts = append(parts, "missing enchants: "+strings.Join(slots, ", "))
			fixes = append(fixes, "enchant "+strings.Join(slots, ", "))
		}
		if n := c["better_gear_slots"]; n > 0 {
			parts = append(parts, plural(n, "slot", "slots")+" with a better item in bags")
			fixes = append(fixes, "equip the better items in your bags")
		}
		if n := c["prep_items_missing"]; n > 0 {
			var missing []string
			for k := range c {
				if strings.HasPrefix(k, "prep_missing.") {
					missing = append(missing, strings.TrimPrefix(k, "prep_missing."))
				}
			}
			sort.Strings(missing)
			parts = append(parts, "missing at the pull: "+strings.Join(missing, ", "))
			fixes = append(fixes, "use "+strings.Join(missing, ", ")+" before the pull")
		}
		fix := ""
		if len(fixes) > 0 {
			fix = "Prepare: " + strings.Join(fixes, "; ")
		}
		return strings.Join(parts, "; "), fix
	}
	return "", ""
}

func mechanicsDriver(in ExplainInput, e partEvidence) (string, string) {
	c := e.sum
	var parts []string
	type option struct {
		points int64
		fix    string
	}
	var options []option
	low := func(m string) int64 { // the measure's lowest points over the fights
		v := e.points[m]
		if len(v) == 0 {
			return fullTenths
		}
		return slices.Min(v)
	}
	deaths := c["owned_deaths"]
	if e.measured["deaths"] {
		if deaths > 0 {
			d := "died " + times(deaths) + " (charged deaths)"
			if k := killers(in.Deaths); k != "" {
				d += "; killed by " + k
			}
			parts = append(parts, d)
			options = append(options, option{low("deaths"), "Avoid dying: " + d})
		} else {
			parts = append(parts, "no charged deaths")
		}
	} else {
		parts = append(parts, "deaths: not measured")
	}
	if e.measured["avoidable"] {
		names := avoidOrder(in.Avoidable)
		var hits []string
		for _, n := range names {
			hits = append(hits, plural(in.Avoidable[n].Hits, "hit", "hits")+" of "+n)
		}
		d := "avoidable: "
		if len(hits) == 0 {
			d += "no hits"
		} else {
			d += strings.Join(hits, ", ")
		}
		if c["avoidable_max_health"] > 0 {
			d += " (" + pct(c["avoidable_damage"], c["avoidable_max_health"]) + " of max health taken)"
		}
		if n := c["carrier_splash_hits"]; n > 0 {
			d += "; " + plural(n, "carrier splash hit", "carrier splash hits")
		}
		parts = append(parts, d)
		if len(names) > 0 {
			top := in.Avoidable[names[0]]
			fix := "Move out of " + names[0] + ": " + plural(top.Hits, "hit", "hits")
			if in.DamageTaken > 0 {
				fix += ", " + pct(top.Damage, in.DamageTaken) + " of your damage taken"
			}
			options = append(options, option{low("avoidable"), fix})
		}
	} else {
		parts = append(parts, "avoidable: not measured")
	}
	if e.measured["boss_swings"] {
		if n := max(c["aggro_episodes"], c["boss_swings_taken"]); n > 0 {
			label := plural(c["boss_swings_taken"], "boss melee swing", "boss melee swings") + " taken"
			if c["aggro_episodes"] > 0 {
				label = plural(c["aggro_episodes"], "aggro episode", "aggro episodes")
			}
			parts = append(parts, label)
			options = append(options, option{low("boss_swings"), "Stay off the boss's threat and melee: " + label})
		}
	}
	// Survival tools (defensive or potion ready at death) are L2's
	// event-level data; without it there is no line number and no advice.
	if in.SurvivalReady == nil {
		parts = append(parts, "survival tools: not measured")
	} else {
		tools := make([]string, 0, len(in.SurvivalReady))
		for k, v := range in.SurvivalReady {
			if v > 0 {
				tools = append(tools, k)
			}
		}
		sort.Slice(tools, func(i, j int) bool {
			a, b := in.SurvivalReady[tools[i]], in.SurvivalReady[tools[j]]
			if a != b {
				return a > b
			}
			return tools[i] < tools[j]
		})
		if len(tools) == 0 {
			parts = append(parts, "survival tools: none ready at a death")
		} else {
			var ready []string
			for _, k := range tools {
				ready = append(ready, "died "+times(in.SurvivalReady[k])+" with "+k+" ready")
			}
			parts = append(parts, "survival tools: "+strings.Join(ready, ", "))
			n := in.SurvivalReady[tools[0]]
			count := map[int64]string{1: "once", 2: "twice"}[n]
			if count == "" {
				count = times(n)
			}
			// The concrete tool replaces the generic deaths fix.
			for i := range options {
				if strings.HasPrefix(options[i].fix, "Avoid dying: ") {
					options[i].fix = "Use " + tools[0] + ": you died " + count + " with it ready"
				}
			}
		}
	}
	sort.SliceStable(options, func(i, j int) bool { return options[i].points < options[j].points })
	fix := ""
	if len(options) > 0 {
		fix = options[0].fix
	}
	return strings.Join(parts, "; "), fix
}

// RaidSummary lists what wiped the raid (first death and its killing ability
// per wipe), the top rule-labelled avoidable abilities raid-wide, and usage
// counts the engine does not track. enabled reports whether any boss of the
// night has an avoidable mechanic in the rules.
func RaidSummary(in RaidSummaryInput) RaidSummaryView {
	var s RaidSummaryView
	wipes, deaths, avoid, enabled := in.Wipes, in.Deaths, in.Avoid, in.Labelled
	dropped := map[string]model.DroppedPull{}
	for _, d := range in.Dropped {
		dropped[d.FightID] = d
	}
	for _, w := range wipes {
		line := fmt.Sprintf("Wipe %d · %s · %s: ", w.Number, w.Fight, w.Duration)
		if d, ok := dropped[w.fightID]; ok && w.fightID != "" {
			line += fmt.Sprintf("not engaged (%d of %d players observed), left out of the scores", d.Observed, d.Present)
		} else if w.HasFirst {
			line += "first death " + w.First.Player + " at " + w.First.Time + ", killed by " + w.First.KilledBy + " (" + w.First.Cause + ")"
		} else {
			line += "no first death recorded"
		}
		s.WipeCauses = append(s.WipeCauses, line)
	}
	if len(s.WipeCauses) == 0 {
		s.WipeCauses = []string{"No wipes."}
	}
	if !enabled {
		s.Avoidable = []string{"Avoidable abilities: not measured (none enabled for these bosses in the rules)"}
	} else {
		names := avoidOrder(avoid)
		for i, n := range names {
			if i == 5 {
				break
			}
			s.Avoidable = append(s.Avoidable, fmt.Sprintf("%s: %s, %d damage", n, plural(avoid[n].Hits, "hit", "hits"), avoid[n].Damage))
		}
		if len(names) == 0 {
			s.Avoidable = []string{"Avoidable abilities: no hits"}
		}
	}
	var avoidable []DeathView
	for _, d := range deaths {
		if d.Filter == "avoidable" || d.Cause == model.CauseAvoidable {
			avoidable = append(avoidable, d)
		}
	}
	if len(avoidable) > 0 {
		s.Avoidable = append(s.Avoidable, "Deaths to avoidable abilities: "+killers(avoidable))
	}
	seen := map[int64]bool{}
	for _, id := range in.Encounters {
		if line, ok := killReference[id]; ok && !seen[id] {
			s.KillsDiffer = append(s.KillsDiffer, line)
		}
		seen[id] = true
	}
	s.Usage = []string{"Consumables used tonight in kills vs wipes: not tracked", "Defensives used tonight in kills vs wipes: not tracked"}
	return s
}
