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
	AvoidRoles  map[string][]string  // labelled spell -> roles its mechanic applies to (AvoidTally.Roles)
	Config      cfg.Config
	RunKind     model.RunKind // the run's label (fights.Run.Kind), as the night was scored with
	MeleeCells  bool          // the tank survival switch the night was scored with (Night.IncludeMeleeCells)
	// Swings is boss melee per boss pull and target, counted while each pull
	// held its events (AvoidTally.Swings): fight id -> unit id -> counts.
	Swings map[string]map[string]*swingFacts
	// dropped is the night's dropped pulls (not serialized): the card's pull
	// numbers count the night's boss pulls without them (COMPILED D32).
	dropped []model.DroppedPull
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
// when a rule lists them; killReference is the external "what kills do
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
	// Roles maps a labelled spell to the roles its mechanic applies to (nil:
	// every role).
	Roles map[string][]string
	// Swings is each boss pull's boss melee per target (pullSwings), counted
	// here because a streamed read drops the pull's events right after.
	Swings map[string]map[string]*swingFacts
	// perFight keeps each boss pull's own tally, so the counted-pulls tally
	// (Without) leaves out a pull dropped after the fact.
	perFight map[string]*AvoidTally
}

// Add tallies one fight; non-boss pulls are skipped.
func (t *AvoidTally) Add(f model.Fight, c cfg.Config) {
	if !f.Boss {
		return
	}
	one := &AvoidTally{}
	one.add(f, c)
	t.merge(one)
	if t.perFight == nil {
		t.perFight = map[string]*AvoidTally{}
	}
	t.perFight[f.ID] = one
}

func (t *AvoidTally) merge(o *AvoidTally) {
	t.Labelled = t.Labelled || o.Labelled
	for id, s := range o.Swings {
		if t.Swings == nil {
			t.Swings = map[string]map[string]*swingFacts{}
		}
		t.Swings[id] = s
	}
	if t.Player == nil {
		t.Player, t.Raid, t.Taken = map[string]map[string]AvoidHits{}, map[string]AvoidHits{}, map[string]int64{}
	}
	for n, r := range o.Roles {
		if t.Roles == nil {
			t.Roles = map[string][]string{}
		}
		t.Roles[n] = r
	}
	for id, hits := range o.Player {
		if t.Player[id] == nil {
			t.Player[id] = map[string]AvoidHits{}
		}
		for n, h := range hits {
			p := t.Player[id][n]
			p.Hits, p.Damage = p.Hits+h.Hits, p.Damage+h.Damage
			t.Player[id][n] = p
		}
	}
	for n, h := range o.Raid {
		r := t.Raid[n]
		r.Hits, r.Damage = r.Hits+h.Hits, r.Damage+h.Damage
		t.Raid[n] = r
	}
	for id, n := range o.Taken {
		t.Taken[id] += n
	}
}

// Without is the tally over the counted pulls only: a pull left out of the
// scores (dropped) adds nothing.
func (t AvoidTally) Without(dropped []model.DroppedPull) AvoidTally {
	skip := map[string]bool{}
	for _, d := range dropped {
		skip[d.FightID] = true
	}
	out := AvoidTally{Labelled: t.Labelled, Roles: t.Roles, Player: map[string]map[string]AvoidHits{}, Raid: map[string]AvoidHits{}, Taken: map[string]int64{}}
	for id, one := range t.perFight {
		if !skip[id] {
			out.merge(one)
		}
	}
	return out
}

// countedDeaths keeps the deaths of counted pulls (not a dropped pull).
func countedDeaths(deaths []DeathView, dropped []model.DroppedPull) []DeathView {
	skip := map[string]bool{}
	for _, d := range dropped {
		skip[d.FightID] = true
	}
	var out []DeathView
	for _, d := range deaths {
		if !skip[d.fightID] {
			out = append(out, d)
		}
	}
	return out
}

func (t *AvoidTally) add(f model.Fight, c cfg.Config) {
	// spells maps a labelled spell to the roles it applies to (nil: every
	// role), from the mechanic's role restriction.
	spells := map[int64][]string{}
	if rule, ok := c.Encounter(f.EncounterID); ok {
		for _, m := range rule.Mechanics {
			if m.Avoidable && !eventLevelOnly[m.Spell.ID] {
				spells[m.Spell.ID] = m.Roles
				if len(m.Roles) > 0 {
					if t.Roles == nil {
						t.Roles = map[string][]string{}
					}
					t.Roles[m.Spell.Name] = m.Roles
				}
			}
		}
	}
	for _, id := range avoidLabels[f.EncounterID] {
		spells[id] = nil
	}
	t.Labelled = t.Labelled || len(spells) > 0
	t.Swings = map[string]map[string]*swingFacts{f.ID: pullSwings(f)}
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
		roles, labelled := spells[e.SpellID]
		if e.Src.ID == "" || !labelled || e.Stream != model.StreamNone || (len(roles) > 0 && !slices.Contains(roles, f.Roles[e.Dst.ID])) {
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

var explainParts = []string{"output", "activity", "mechanics", "utility", "preparation", "mana"}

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

// ratPct1 is ratPct with one decimal, for two values that round equal.
func ratPct1(v *big.Rat) string {
	return new(big.Rat).Mul(v, big.NewRat(100, 1)).FloatString(1) + "%"
}

// lowHealth names the healer part's low-health threshold.
func lowHealth(in ExplainInput) string {
	if f := in.Config.Scoring.Healer.LowHealthFraction; f != nil {
		return strconv.FormatFloat(*f*100, 'f', -1, 64) + "%"
	}
	return "the low-health threshold"
}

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
	medianMs *big.Rat   // sum of median share × pull length (activity)
	medianW  int64      // sum of the pull lengths medianMs weighs
	whole    sharePool  // what whole-pull activity was compared with
	need     sharePool  // what need-aware healer activity was compared with
	equal    *big.Rat   // sum of each pull's team amount / its team size (healer)
	// equalAnswered is equal for answered healing (team_answered, 1.10.5).
	equalAnswered *big.Rat
	// Boss output, pooled over boss pulls only (factcheck rule 3): own boss
	// damage, the role median rate times each pull's length, alive and pull
	// time, and the peers behind those medians.
	bossN, bossOwn, bossMs, bossAlive int64
	bossRef                           *big.Rat
	bossPeersMin, bossPeersMax        int64

	peersMin int64
	peersMax int64
	external []string
	// formUnclear: the counted boss kills where a DRUID.feral player's form
	// was unclear, so his output was not scored there (1.9.12 bear lookup, N3).
	formUnclear []string
	measured    map[string]bool
	points      map[string][]int64
	// driver is the avoidable counts of the pulls where avoidable damage
	// cost points (points_tenths.avoidable below full): the only hits the
	// fix choice reads. A pull that lost no avoidable points drives no fix;
	// its hits stay in the factual tally (sum).
	driver map[string]int64
	// weighted is driver's hits and damage times the ability's officer weight
	// (cfg.AvoidableAdjustment; 1 built in) and the pull's share of the night
	// (pullShares), keyed as the counts (avoidable_spell_<id>_hits and
	// _damage, carrier_splash_hits): the fix choice weighs what each charge
	// cost.
	weighted map[string]*big.Rat
}

// avoidableKey names the avoidable part's evidence counts, read only from
// fights where avoidable damage was scored (measured.avoidable 1): a fight
// that left it unmeasured never feeds an avoidable line or fix.
func avoidableKey(k string) bool {
	return strings.HasPrefix(k, "avoidable_") || strings.HasPrefix(k, "carrier_")
}

// bagSnapshot names the counts that are a per-fight snapshot of the same
// bags: the night value is the largest snapshot.
var bagSnapshot = map[string]bool{"potion_count": true, "food_count": true, "better_gear_slots": true}

func gather(in ExplainInput, name string) partEvidence {
	e := partEvidence{sum: map[string]int64{}, measured: map[string]bool{}, points: map[string][]int64{}, driver: map[string]int64{}, weighted: map[string]*big.Rat{}, medianMs: new(big.Rat), equal: new(big.Rat), equalAnswered: new(big.Rat), bossRef: new(big.Rat)}
	counted, _ := countedFights(in)
	shares := pullShares(in, name, counted)
	for _, fs := range in.Night.Fights {
		if counted[fs.FightID] == nil {
			continue // not in the score: never in the explanation
		}
		for _, p := range fs.Parts {
			if p.Name == name && p.OutputNotApplicable() {
				c := p.Evidence.Counts
				e.formUnclear = append(e.formUnclear, in.Fights[fs.FightID].Name+": "+model.OutputFormUnclear+" (bear "+pct(c["druid_form_bear_ms"], druidFormMs(c))+", cat "+pct(c["druid_form_cat_ms"], druidFormMs(c))+")")
				continue
			}
			if p.Name != name || !p.Tenths.Present {
				continue
			}
			e.fights++
			c := p.Evidence.Counts
			f := in.Fights[fs.FightID]
			avoidMeasured := c["measured.avoidable"] == 1
			// a pull of weight 0 cost the night nothing: it never picks the advice
			avoidLost := avoidMeasured && c["points_tenths.avoidable"] < fullTenths && counted[fs.FightID].Sign() > 0
			if share := shares[fs.FightID]; avoidLost && share != nil {
				pull := map[string]*big.Rat{}
				weighAvoidable(in, f.EncounterID, c, pull)
				for k, w := range pull {
					if e.weighted[k] == nil {
						e.weighted[k] = new(big.Rat)
					}
					e.weighted[k].Add(e.weighted[k], w.Mul(w, share))
				}
			}
			for k, v := range c {
				if avoidableKey(k) && !avoidMeasured {
					continue
				}
				if avoidLost && avoidableKey(k) {
					e.driver[k] += v
				}
				if bagSnapshot[k] {
					e.sum[k] = max(e.sum[k], v) // the same bag each fight: never a sum
				} else {
					e.sum[k] += v
				}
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
			if n := c["baseline_players"]; n > 0 && c["team_low_health_effective"] > 0 {
				e.equal.Add(e.equal, big.NewRat(c["team_low_health_effective"], n))
			}
			if n := c["baseline_players"]; n > 0 && c["team_answered"] > 0 {
				e.equalAnswered.Add(e.equalAnswered, big.NewRat(c["team_answered"], n))
			}
			// "external:<source>:<date>" (score/forever.go); anything else is our own raid.
			source, date, _ := strings.Cut(strings.TrimPrefix(p.Baseline, "external:"), ":")
			switch {
			case strings.HasPrefix(p.Baseline, "external:") && c["compared_ms"] > 0 && c["baseline_median_num"] > 0 && c["baseline_median_den"] > 0:
				rate := big.NewRat(c["compared_total"]*time.Second.Milliseconds(), c["compared_ms"])
				r := new(big.Rat).Quo(rate, big.NewRat(c["baseline_median_num"], c["baseline_median_den"]))
				e.ratios = append(e.ratios, r)
				profile, bear := f.Specs[fs.PlayerID], druidBearPull(c)
				if bear {
					profile = "DRUID.bear"
				}
				line := ratio(r) + " the " + source + " median for " + profile + " on " + f.Name
				entries := ""
				if p.BaselineEntries.Present {
					entries = "baseline n=" + strconv.FormatInt(p.BaselineEntries.V, 10) + ", "
				}
				line += " (" + entries + date + ")"
				if bear {
					line += ". Compared with bear tanks (Guardian) on this boss: in bear form " + pct(c["druid_form_bear_ms"], druidFormMs(c)) + " of the pull"
				}
				e.external = append(e.external, line)
			case name == "output" && f.Boss && c["fight_ms"] > 0 && c["baseline_damage_num"] > 0 && c["baseline_damage_den"] > 0:
				e.bossN++
				e.bossOwn += c["boss_damage"]
				e.bossMs += c["fight_ms"]
				e.bossAlive += c["alive_ms"]
				e.bossRef.Add(e.bossRef, new(big.Rat).Mul(big.NewRat(c["baseline_damage_num"], c["baseline_damage_den"]), big.NewRat(c["fight_ms"], 1)))
				if n := c["baseline_players"]; n > 0 {
					if e.bossPeersMin == 0 || n < e.bossPeersMin {
						e.bossPeersMin = n
					}
					e.bossPeersMax = max(e.bossPeersMax, n)
				}
			case name == "activity" && c["baseline_active_num"] > 0 && c["baseline_active_den"] > 0:
				m := big.NewRat(c["baseline_active_num"], c["baseline_active_den"])
				e.medians = append(e.medians, m)
				if n := c["need_ms"] - c["forced_idle_ms"]; c["need_ms"] > 0 && n > 0 {
					e.need.add(m, n, c, f)
				} else if c["need_ms"] == 0 && c["fight_ms"] > 0 {
					e.whole.add(m, c["fight_ms"], c, f)
				}
				if c["fight_ms"] > 0 {
					e.medianMs.Add(e.medianMs, new(big.Rat).Mul(m, big.NewRat(c["fight_ms"], 1)))
					e.medianW += c["fight_ms"]
				}
			}
		}
	}
	return e
}

// weighAvoidable adds one measured fight's avoidable hits and damage times
// their officer weight: per ability its own weight, per carrier aura the weight
// of the carrier mechanic holding it (all carrier splash hits at 1 when the
// fight has no per-aura keys).
func weighAvoidable(in ExplainInput, encounter int64, c map[string]int64, out map[string]*big.Rat) {
	add := func(key string, n int64, weight float64) {
		if out[key] == nil {
			out[key] = new(big.Rat)
		}
		// The weight's decimal spelling, as the scorer reads it (score
		// decimal): 10 hits at 0.1 weigh exactly 1.
		w, _ := new(big.Rat).SetString(strconv.FormatFloat(weight, 'f', -1, 64))
		out[key].Add(out[key], w.Mul(w, big.NewRat(n, 1)))
	}
	rule, _ := in.Config.Encounter(encounter)
	aura := false
	for k, v := range c {
		if v <= 0 {
			continue
		}
		if rest, ok := strings.CutPrefix(k, "avoidable_spell_"); ok {
			if idText, ok := strings.CutSuffix(rest, "_hits"); ok {
				if id, err := strconv.ParseInt(idText, 10, 64); err == nil {
					w, _ := in.Config.AvoidableAdjustment(encounter, id)
					add(k, v, w)
					damage := "avoidable_spell_" + idText + "_damage"
					add(damage, c[damage], w)
				}
			}
			continue
		}
		rest, ok := strings.CutPrefix(k, "carrier_aura_")
		idText, isHits := strings.CutSuffix(rest, "_hits")
		auraID, err := strconv.ParseInt(idText, 10, 64)
		if !ok || !isHits || err != nil {
			continue
		}
		aura = true
		w := 1.0
		for _, m := range rule.Mechanics {
			if m.Charge == cfg.ChargeCarrier && m.CarrierAura == auraID {
				w, _ = in.Config.AvoidableAdjustment(encounter, m.Spell.ID)
				break
			}
		}
		add("carrier_splash_hits", v, w)
	}
	if n := c["carrier_splash_hits"]; !aura && n > 0 {
		add("carrier_splash_hits", n, 1)
	}
}

// weightedAvoidable is a name's weighted admitted hits ("_hits") or damage
// ("_damage") over its ability ids (partEvidence.weighted); nil when no weight
// was recorded (the flat tally).
func weightedAvoidable(in ExplainInput, e partEvidence, name, kind string) *big.Rat {
	var out *big.Rat
	for k, w := range e.weighted {
		rest, ok := strings.CutPrefix(k, "avoidable_spell_")
		idText, isKind := strings.CutSuffix(rest, kind)
		id, err := strconv.ParseInt(idText, 10, 64)
		if !ok || !isKind || err != nil || avoidName(in, id, idText) != name {
			continue
		}
		if out == nil {
			out = new(big.Rat)
		}
		out.Add(out, w)
	}
	return out
}

func peers(e partEvidence, noun string) string { return peerRange(e.peersMin, e.peersMax, noun) }

func peerRange(lo, hi int64, noun string) string {
	if lo == 0 {
		return ""
	}
	n := strconv.FormatInt(lo, 10)
	if hi != lo {
		n += "–" + strconv.FormatInt(hi, 10)
	}
	return ", " + n + " " + noun
}

// countedFights is the score's own selection of the night role's fights
// that carry the night score, with their weights as scored (farm cap
// included); capped reports whether the farm cap applied. A fight the score
// left out (its core part unmeasured while another fight measured it) is in
// no Why line and feeds no fix.
func countedFights(in ExplainInput) (map[string]*big.Rat, bool) {
	all := make([]model.Fight, 0, len(in.Fights))
	for _, f := range in.Fights {
		all = append(all, f)
	}
	return score.NightContributing(in.RunKind, all, in.Night, in.Summary.Role, in.Config)
}

// admittedRules reports scoring rules (1.8.0 and later) whose scorer writes
// the admitted avoidable evidence for every measured pull: no
// avoidable_spell_* key is then an authoritative zero (every hit exempt),
// never a reason to read the raw tally, which ignores the exemptions.
func admittedRules(c cfg.Config) bool {
	v := strings.Split(c.Scoring.Version, ".")
	if len(v) < 2 {
		return false
	}
	major, errMajor := strconv.Atoi(v[0])
	minor, errMinor := strconv.Atoi(v[1])
	return errMajor == nil && errMinor == nil && (major > 1 || major == 1 && minor >= 8)
}

// admittedAvoidable reads the avoidable PR's admitted hits per ability
// (avoidable_spell_<id>_hits and _damage, summed over the player's same-role
// pulls), named from the night's encounter rules. ok is false only when the
// keys are absent under rules before 1.8.0: the caller then uses the flat
// tally. Under 1.8.0 rules ok is always true (admittedRules).
func admittedAvoidable(in ExplainInput, sum map[string]int64) (map[string]AvoidHits, bool) {
	out, ok := map[string]AvoidHits{}, false
	for k, v := range sum {
		rest, isSpell := strings.CutPrefix(k, "avoidable_spell_")
		idText, isHits := strings.CutSuffix(rest, "_hits")
		if !isSpell || !isHits || v <= 0 {
			continue
		}
		if _, err := strconv.ParseInt(idText, 10, 64); err != nil {
			continue
		}
		ok = true
		id, _ := strconv.ParseInt(idText, 10, 64)
		n := avoidName(in, id, idText)
		h := out[n]
		h.Hits, h.Damage = h.Hits+v, h.Damage+sum["avoidable_spell_"+idText+"_damage"]
		out[n] = h
	}
	return out, ok || admittedRules(in.Config)
}

// avoidName is an ability's name from the night's encounter rules, or
// "spell <id>". One id has one name: when two encounters spell it differently,
// the lowest encounter id's.
func avoidName(in ExplainInput, id int64, idText string) string {
	name, from := "", int64(0)
	for _, f := range in.Fights {
		if name != "" && f.EncounterID >= from {
			continue
		}
		if rule, ok := in.Config.Encounter(f.EncounterID); ok {
			for _, m := range rule.Mechanics {
				if m.Spell.ID == id && m.Spell.Name != "" {
					name, from = m.Spell.Name, f.EncounterID
					break
				}
			}
		}
	}
	if name == "" {
		return "spell " + idText
	}
	return name
}

// carrierHits is the charged carrier splash total, or the sum of the
// avoidable PR's per-aura keys (carrier_aura_<id>_hits) when only those exist.
func carrierHits(sum map[string]int64) int64 {
	if n := sum["carrier_splash_hits"]; n > 0 {
		return n
	}
	var n int64
	for k, v := range sum {
		if strings.HasPrefix(k, "carrier_aura_") && strings.HasSuffix(k, "_hits") && v > 0 {
			n += v
		}
	}
	return n
}

// ownAvoidable drops hits on abilities whose mechanic does not apply to the
// player's night role: a tank never sees a tank-exempt ability, even for hits
// taken in a pull where he was classified otherwise.
func ownAvoidable(in ExplainInput) map[string]AvoidHits {
	out := map[string]AvoidHits{}
	for n, h := range in.Avoidable {
		if roles := in.AvoidRoles[n]; len(roles) > 0 && !slices.Contains(roles, in.Summary.Role) {
			continue
		}
		out[n] = h
	}
	return out
}

// measuredTotal is the summed weight of the measures a part row scored.
func measuredTotal(in ExplainInput, part string, c map[string]int64) *big.Rat {
	total := new(big.Rat)
	for m, w := range rowWeights(in, part, c) {
		if c["measured."+m] == 1 && w > 0 {
			total.Add(total, new(big.Rat).SetFloat64(w))
		}
	}
	return total
}

// pullShares is what each counted pull that scored the part weighs in it over
// the night, joined as in the night's part table: its weight as scored (farm
// cap included) within the bosses or the trash, and the two groups at the
// night's shares.
//
// Known limit: on a pull where fewer parts apply (an off-tank pull has no
// output or activity), mechanics is a larger share of the pull's score, so a
// mistake there costs the night more than this weight says. Multiplying by
// the pull's coverage would not fix that: the measured parts cancel out in the
// night's sum, and the advice can then name the cheaper mistake.
func pullShares(in ExplainInput, part string, counted map[string]*big.Rat) map[string]*big.Rat {
	shares := map[string]*big.Rat{}
	var boss, trash big.Rat // the groups' summed weights
	for _, fs := range in.Night.Fights {
		pull := counted[fs.FightID]
		if pull == nil {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name != part || !p.Tenths.Present || measuredTotal(in, part, p.Evidence.Counts).Sign() == 0 {
				continue
			}
			shares[fs.FightID] = new(big.Rat).Set(pull)
			if in.Fights[fs.FightID].Boss {
				boss.Add(&boss, pull)
			} else {
				trash.Add(&trash, pull)
			}
		}
	}
	bossShare, trashShare := groupShares(boss.Sign() > 0, trash.Sign() > 0, in.Config)
	for id, w := range shares {
		group, share := &trash, trashShare
		if in.Fights[id].Boss {
			group, share = &boss, bossShare
		}
		if group.Sign() > 0 { // else every pull of the group weighs 0
			w.Mul(w, share).Quo(w, group)
		}
	}
	return shares
}

// causeShare is one measure's share of a part's lost points over the night
// role's counted fights: per fight, each measured measure loses its weight
// times its missing tenths, over the fight's measured weight (the score's
// makePart rule), each fight at its share of the night (pullShares). nil when
// the part lost nothing.
func causeShare(in ExplainInput, part, measure string) *big.Rat {
	num, den := new(big.Rat), new(big.Rat)
	counted, _ := countedFights(in)
	shares := pullShares(in, part, counted)
	for _, fs := range in.Night.Fights {
		share := shares[fs.FightID]
		if share == nil {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name != part || !p.Tenths.Present {
				continue
			}
			c := p.Evidence.Counts
			total := measuredTotal(in, part, c)
			for m, w := range rowWeights(in, part, c) {
				if c["measured."+m] != 1 || w <= 0 {
					continue
				}
				l := new(big.Rat).SetFloat64(w)
				l.Mul(l, big.NewRat(max(int64(0), fullTenths-c["points_tenths."+m]), 1))
				l.Quo(l, total).Mul(l, share)
				den.Add(den, l)
				if m == measure {
					num.Add(num, l)
				}
			}
		}
	}
	if den.Sign() == 0 {
		return nil
	}
	return num.Quo(num, den)
}

// rowWeights is the split the scorer combined this part row with. A W3 tank
// row (score/tank_survival.go: a scored boss_avoided or boss_crit_crush
// measure) uses scoring.tank_survival's mechanics weights; the measures the
// row did not score drop out in causeShare, which spreads their weight as
// survivalWeights does. Every other row uses measure_weights.
func rowWeights(in ExplainInput, part string, c map[string]int64) map[string]float64 {
	ts := in.Config.Scoring.TankSurvival
	if part == "mechanics" && ts != nil && (c["measured.boss_avoided"] == 1 || c["measured.boss_crit_crush"] == 1) {
		return ts.MechanicsWeights
	}
	return in.Config.Scoring.MeasureWeights[part]
}

// killers lists the player's killing abilities, most frequent first.
func killers(deaths []DeathView) string {
	n := map[string]int{}
	for _, d := range deaths {
		if d.KilledBy != "" && d.KilledBy != "unknown" {
			n[d.KilledBy]++
		}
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

// fixOption is a concrete next-raid change and the measure whose lost
// points it addresses ("" when the whole part's loss is player-controllable,
// as for preparation).
type fixOption struct {
	measure, text string
	// charged: a counted, player-caused event (a charged carrier splash) is
	// advised whenever it lost points, even under the one-point floor.
	charged bool
}

type explained struct {
	name   string
	loss   *big.Rat
	driver string      // the "why" text after the points
	fixes  []fixOption // concrete next-raid changes; none when none applies
}

// ExplainPlayer returns one plain line per score part plus a wipes line, and
// the top one or two next-raid fixes picked by the largest weighted loss.
// ExplainPlayer renders a player's Why lines and Next-raid fixes. A part's
// pooled night comparison is not an explanation of its points (the points
// come from per-pull scores), so no part line is rendered: the part's number
// stays in the night parts table, and its measured, player-controllable
// causes still rank the Next-raid fixes.
func ExplainPlayer(in ExplainInput) (why []string, next []string) {
	why, next, _ = explainPlayer(in)
	return why, next
}

// explainPlayer also returns the parts' night diagnostics (not rendered),
// which the fix ranking and the tests read.
func explainPlayer(in ExplainInput) (why, next, diag []string) {
	s := in.Summary
	if s.Role == "" {
		// A tied election leaves no role to explain, but does not make
		// an unconfirmed outcome a kill.
		if s.Split {
			if line := killsOnlyLine(in); line != "" {
				return []string{line}, nil, nil
			}
		}
		return nil, nil, nil // no scored role: the unranked reason says why
	}
	losses := healerLosses(in)
	weights := explainWeights(in.Config, s.Role)
	total := new(big.Rat)
	if losses == nil {
		// No published tenths: the nominal estimate (COMPILED D27).
		for _, name := range explainParts {
			if !slices.Contains(s.ExcludedParts, name) && s.Parts[name] != nil {
				total.Add(total, new(big.Rat).SetFloat64(weights[name]))
			}
		}
	}
	var rows []explained
	for _, name := range explainParts {
		points := s.Parts[name]
		if slices.Contains(s.ExcludedParts, name) || points == nil {
			continue // not built or not measured: no fact to show
		}
		r := explained{name: name, loss: new(big.Rat)}
		if losses != nil {
			r.loss = losses[name]
		} else if total.Sign() > 0 {
			r.loss.Mul(new(big.Rat).Quo(new(big.Rat).SetFloat64(weights[name]), total), new(big.Rat).Sub(big.NewRat(100, 1), points))
		}
		l := r.loss.FloatString(1)
		if r.loss.Sign() <= 0 || l == "0.0" {
			continue // no points lost: a full score restated is not a fact
		}
		e := gather(in, name)
		r.driver, r.fixes = drive(in, name, e)
		if len(e.formUnclear) > 0 {
			r.driver = strings.TrimPrefix(strings.Join(append([]string{r.driver}, e.formUnclear...), "; "), "; ")
		}
		if r.driver == "" {
			continue // points lost but no log fact names why
		}
		diag = append(diag, partTitle(name)+" "+Decimal(points)+" (−"+l+"): "+r.driver)
		if healerDriverShown(in, name, e) {
			why = append(why, diag[len(diag)-1])
		}
		rows = append(rows, r)
	}
	if line := wipesLine(in); line != "" {
		why = append(why, line)
	}
	if line := killsOnlyLine(in); line != "" {
		why = append(why, line)
	}
	if line := manaLine(in); line != "" {
		why = append(why, line)
	}
	why = append(why, switchLines(in)...)
	why = append(why, noPeerLines(in)...)
	if line := tankUnscoredLine(in); line != "" {
		why = append(why, line)
	}
	why = append(why, tankSwingLines(in)...)
	// Next raid: only measured, player-controllable causes, ranked by the
	// points their own cause lost (a measure's share of its part's loss).
	type candidate struct {
		loss *big.Rat
		text string
	}
	var cands []candidate
	for _, r := range rows {
		l := r.loss.FloatString(1)
		for _, f := range r.fixes {
			c := candidate{loss: r.loss, text: f.text + " (−" + l + " points on " + partTitle(r.name) + ")"}
			if f.measure != "" {
				share := causeShare(in, r.name, f.measure)
				if share == nil {
					continue
				}
				c.loss = new(big.Rat).Mul(r.loss, share)
				if share.Cmp(big.NewRat(1, 1)) < 0 {
					// No per-cause figure: the share ranks the causes, it is
					// not a published split of the part's loss.
					c.text = f.text + " (a cause of the −" + l + " points on " + partTitle(r.name) + ")"
				}
			}
			if c.loss.Cmp(minAdviceLoss) >= 0 || f.charged && c.loss.FloatString(1) != "0.0" {
				cands = append(cands, c)
			}
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].loss.Cmp(cands[j].loss) > 0 })
	for _, c := range cands {
		if len(next) == 2 {
			break
		}
		next = append(next, c.text)
	}
	return why, next, diag // no fact, no line: there is no "nothing to explain" placeholder
}

// noPeerLines is the 1.9.11 C2 card fact: one line per counted pull where a
// role-relative part was not applicable because no other player of the role
// was on the pull, naming only the parts that were not applicable. A tank's
// pulls are in tankUnscoredLine.
func noPeerLines(in ExplainInput) []string {
	counted, _ := countedFights(in)
	var lines []string
	for _, fs := range in.Night.Fights {
		if counted[fs.FightID] == nil || fs.Role == "tank" {
			continue
		}
		var names []string
		for _, p := range fs.Parts {
			if (p.Name == "output" || p.Name == "activity") && p.Evidence.Counts[score.NoRolePeer] == 1 {
				names = append(names, p.Name)
			}
		}
		parts := ""
		switch len(names) {
		case 0:
			continue
		case 1:
			parts = partTitle(names[0])
		default:
			parts = "Output and activity"
		}
		lines = append(lines, parts+" not scored: no other "+fs.Role+" on this pull to compare with")
	}
	return lines
}

// tankUnscoredLine is one line for the counted boss pulls whose Output or
// Activity had no fair tank number (scoring 1.12.0): the only tank on the
// pull, or a damage dealer who off-tanked adds. "" without such a pull.
func tankUnscoredLine(in ExplainInput) string {
	counted, _ := countedFights(in)
	var output, activity, both int
	for _, fs := range in.Night.Fights {
		if counted[fs.FightID] == nil || !in.Fights[fs.FightID].Boss {
			continue
		}
		offTank := slices.Contains(fs.Flags, model.FlagOffTank)
		noOutput, noActivity := offTank, offTank
		for _, p := range fs.Parts {
			if fs.Role == "tank" && p.Evidence.Counts[score.NoRolePeer] == 1 {
				noOutput = noOutput || p.Name == "output"
				noActivity = noActivity || p.Name == "activity"
			}
		}
		if noOutput {
			output++
		}
		if noActivity {
			activity++
		}
		if noOutput && noActivity {
			both++
		}
	}
	pulls := func(n int) string {
		if n == 1 {
			return "1 boss pull"
		}
		return strconv.Itoa(n) + " boss pulls"
	}
	text := ""
	switch {
	case output == 0 && activity == 0:
		return ""
	case output == both && activity == both:
		text = "Output and Activity not scored on " + pulls(both)
	case activity == 0:
		text = "Output not scored on " + pulls(output)
	case output == 0:
		text = "Activity not scored on " + pulls(activity)
	default:
		text = "Output not scored on " + pulls(output) + ", Activity on " + strconv.Itoa(activity)
	}
	return text + ": no fair tank number to compare with"
}

// killsOnlyLine names the officers' Kills only rule (scoring 1.10.5 section
// 12.5) and the boss kills the night score counted; "" with the rule off.
func killsOnlyLine(in ExplainInput) string {
	if !in.Config.Scoring.Night.KillsOnly || in.RunKind != model.RunRaid {
		return ""
	}
	counted, _ := countedFights(in)
	var kills, unknown int64
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if counted[fs.FightID] != nil && f.Boss {
			kills++
		}
		if f.Boss && !f.Success.Present {
			unknown++ // not a confirmed kill: not counted
		}
	}
	// No fight contributes to a tied role. Don't imply a kill tally or
	// a night score; only disclose the unknown pulls, when present.
	line := "Kills only (officer rule):"
	if in.Summary.Split {
		if unknown == 0 {
			return ""
		}
	} else {
		line += " " + plural(kills, "boss kill", "boss kills") + " counted; wipes and trash are not in this score."
	}
	if unknown > 0 {
		line += " " + plural(unknown, "boss pull with an unknown outcome was", "boss pulls with an unknown outcome were") + " not counted."
	}
	return line
}

func wipesLine(in ExplainInput) string {
	all := make([]model.Fight, 0, len(in.Fights))
	for _, f := range in.Fights {
		all = append(all, f)
	}
	farm := score.FarmWipes(in.RunKind, all, in.Config)
	counted, capped := countedFights(in)
	var bosses, wipes int64
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if counted[fs.FightID] == nil || !f.Boss {
			continue
		}
		bosses++
		if f.Success == model.Some(0) {
			wipes++
		}
	}
	if wipes == 0 {
		return "" // no wipe weighed on the score
	}
	n := in.Config.Scoring.Night
	kind := func(model.Fight) string { return "" }
	note := ""
	// Progress and farm wipes are a raid's (E3, #186); a dungeon's wipes
	// weigh the flat wipe_weight, as its score.
	if score.ProgressWeights(in.RunKind, in.Config) {
		kind = func(f model.Fight) string {
			if farm[f.ID] {
				return "farm"
			}
			return "progress"
		}
		// The cap is named only when it scaled the farm wipes down.
		if capped {
			note = "; farm wipes after a kill tonight, capped together at " + strconv.FormatFloat(n.FarmWipeCap*100, 'f', -1, 64) + "% of the boss weight"
		}
	}
	return fmt.Sprintf("Wipes: %d of %d counted boss fights were wipes (", wipes, bosses) + wipeWeights(in, counted, kind) + note + "; before the coverage factor)"
}

// weightText shows a weight exactly: an integer, a decimal of up to three
// places, else a fraction (a capped farm wipe of 1/12). A nil weight (a fight
// the score did not count) reads "?" instead of dereferencing it.
func weightText(r *big.Rat) string {
	if r == nil {
		return "?"
	}
	if r.IsInt() {
		return r.Num().String()
	}
	for places := 1; places <= 3; places++ {
		d := r.FloatString(places)
		if back, ok := new(big.Rat).SetString(d); ok && back.Cmp(r) == 0 {
			return d
		}
	}
	return r.String()
}

// wipeWeights lists the counted boss wipes by the weight the score gave
// them (score.NightContributing: the kind's wipe weight, times
// confidence.short_fight_weight for a low-confidence (short) pull, a farm
// wipe after the cap). kind names a wipe's group ("" for a single wipe
// weight).
func wipeWeights(in ExplainInput, counted map[string]*big.Rat, kind func(model.Fight) string) string {
	type group struct {
		kind  string
		short bool
	}
	n := map[group]int64{}
	w := map[group]*big.Rat{}
	var order []group
	for _, fs := range in.Night.Fights {
		f := in.Fights[fs.FightID]
		if counted[fs.FightID] == nil || !f.Boss || f.Success != model.Some(0) {
			continue
		}
		g := group{kind(f), slices.Contains(fs.Flags, "lowConfidenceFight")}
		if _, ok := n[g]; !ok {
			order = append(order, g)
			w[g] = counted[fs.FightID]
		}
		n[g]++
	}
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].kind != order[j].kind {
			return order[i].kind < order[j].kind
		}
		return !order[i].short && order[j].short
	})
	var parts []string
	for i, g := range order {
		label := strconv.FormatInt(n[g], 10)
		if g.kind != "" {
			label += " " + g.kind
		}
		if g.short {
			label += " short"
		}
		label += " at " + weightText(w[g])
		if i == 0 {
			label += " of a kill"
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, ", ")
}

// druidFormMs is the pull length behind a DRUID.feral player's form counts.
func druidFormMs(c map[string]int64) int64 {
	return c["druid_form_bear_ms"] + c["druid_form_cat_ms"] + c["druid_form_unknown_ms"]
}

// druidBearPull: the counts are a DRUID.feral player's on a pull judged bear,
// so the outside cell used was DRUID.bear (1.9.12). Only a decided pull uses a
// cell, and a decided pull's dominant form is the larger one.
func druidBearPull(c map[string]int64) bool {
	_, ok := c["druid_form_bear_ms"]
	return ok && c["druid_form_unclear"] == 0 && c["druid_form_bear_ms"] > c["druid_form_cat_ms"]
}

// drive returns the part's driver text and its concrete fixes, from evidence.
func drive(in ExplainInput, name string, e partEvidence) (string, []fixOption) {
	c := e.sum
	switch name {
	case "output":
		// A gap to an output reference is an outcome, not a fix: no advice.
		if len(e.external) > 0 {
			return strings.Join(e.external, "; "), nil
		}
		// Scoring 1.10.5: the measure officers set (healer.output_method)
		// names the line; answered healing includes consumed absorbs.
		if in.Config.Scoring.Healer.OutputMethod == cfg.OutputAnswered && c["team_answered"] > 0 {
			d := ratPct1(big.NewRat(c["answered_effective"]+c["answered_absorb"], c["team_answered"])) + " of the healers' answered healing (heals that answered damage the player had taken this pull, absorbs included)"
			if e.equalAnswered.Sign() > 0 {
				d += ", against an equal share of " + ratPct1(new(big.Rat).Quo(e.equalAnswered, big.NewRat(c["team_answered"], 1))) + " matched per pull" + strings.Replace(peers(e, "healers"), ", ", " (", 1) + ")"
			}
			return d, nil
		}
		if c["team_low_health_effective"] > 0 {
			d := ratPct1(big.NewRat(c["low_health_effective"], c["team_low_health_effective"])) + " of the healers' healing on players at or below " + lowHealth(in) + " health (absorbs included)"
			if e.equal.Sign() > 0 {
				d += ", against an equal share of " + ratPct1(new(big.Rat).Quo(e.equal, big.NewRat(c["team_low_health_effective"], 1))) + " matched per pull" + strings.Replace(peers(e, "healers"), ", ", " (", 1) + ")"
			}
			return d, nil
		}
		// Boss pulls only, pooled (factcheck rule 3): trash and the equal
		// weighting of per-pull ratios are not in this comparison.
		if e.bossN == 0 || e.bossRef.Sign() <= 0 {
			return "", nil
		}
		r := new(big.Rat).Quo(big.NewRat(e.bossOwn, 1), e.bossRef)
		d := ratio(r) + " the same-role median boss damage, pooled over " + plural(e.bossN, "boss pull", "boss pulls") + " (own boss damage ÷ role median rate × pull length; trash excluded" + strings.Replace(peerRange(e.bossPeersMin, e.bossPeersMax, "same-role peers"), ", ", "; ", 1) + ")"
		if e.bossMs > 0 && e.bossAlive < e.bossMs {
			d += "; alive " + pct(e.bossAlive, e.bossMs) + " of those pulls, time dead counts as zero"
		}
		return d, nil
	case "activity":
		// Scoring 1.10.5 section 13.2: a healer's Activity is need-aware.
		if c["need_ms"] > 0 && c["need_ms"]-c["forced_idle_ms"] > 0 {
			d := "active " + ratPct1(big.NewRat(c["need_active_ms"], c["need_ms"]-c["forced_idle_ms"])) + " of the time someone needed healing"
			if c["forced_idle_ms"] > 0 {
				why := " with every mana recovery on cooldown"
				if e.need.wipes > 0 || e.need.kinds() > 1 {
					why = "" // with a long comparison the full note passes the line limit
				}
				d += fmt.Sprintf(" (%d s dry%s left out)", c["forced_idle_ms"]/msPerSecond, why)
			}
			if e.need.weight > 0 {
				d += " against " + e.need.text()
			}
			return d, nil
		}
		if c["fight_ms"] <= 0 {
			return "", nil
		}
		own := big.NewRat(c["active_ms"], c["fight_ms"])
		d := "active " + ratPct1(own) + " of the pull (casts, global cooldowns and melee)"
		if e.medianW > 0 {
			m := new(big.Rat).Quo(e.medianMs, big.NewRat(e.medianW, 1))
			o, r := ratPct1(own), ratPct1(m)
			if o == r {
				return "", nil // pooled time equals the median: no fact explains the per-pull loss
			}
			if e.whole.boss+e.whole.pooled > 0 {
				return d + " against " + e.whole.text(), nil
			}
			d = "active " + o + " of the pull (casts, global cooldowns and melee) against a role median of " + r + " weighted by pull length"
		}
		return d, nil // downtime is not shown to be voluntary: no advice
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
		var fix []fixOption
		if len(fixes) > 0 {
			fix = []fixOption{{"", "Prepare: " + strings.Join(fixes, "; "), false}}
		}
		return strings.Join(parts, "; "), fix
	}
	return "", nil
}

func mechanicsDriver(in ExplainInput, e partEvidence) (string, []fixOption) {
	c := e.sum
	var parts []string
	var options []fixOption
	deaths := c["owned_deaths"]
	if e.measured["deaths"] {
		if deaths > 0 {
			// Deaths charged to the player include others' deaths he owns (a
			// tank owns a lost boss's deaths): named apart from his own.
			d := plural(deaths, "death charged to you", "deaths charged to you")
			own := int64(len(in.Deaths))
			d += " (your own deaths in counted boss pulls: " + strconv.FormatInt(own, 10)
			if k := killers(in.Deaths); own > 0 && k != "" {
				d += "; killing blows: " + k
			}
			d += ")"
			parts = append(parts, d)
		}
	}
	if e.measured["avoidable"] {
		mine, admitted := admittedAvoidable(in, e.sum)
		if !admitted {
			mine = ownAvoidable(in)
		}
		names := avoidOrder(mine)
		var hits []string
		for _, n := range names {
			hits = append(hits, plural(mine[n].Hits, "hit", "hits")+" of "+n)
		}
		if len(hits) > 0 {
			d := "avoidable: " + strings.Join(hits, ", ")
			if c["avoidable_max_health"] > 0 {
				d += " (" + pct(c["avoidable_damage"], c["avoidable_max_health"]) + " of max health taken)"
			}
			parts = append(parts, d)
		}
		splash := carrierHits(e.sum)
		if splash > 0 {
			parts = append(parts, plural(splash, "carrier splash hit", "carrier splash hits"))
		}
		// One avoidable fix, as on the release base: the labelled ability
		// that did the most damage (then most hits, then name) against the
		// charged carrier splash, whichever has more hits (both draw on the
		// same measure). An ability that did no damage never drives it.
		// Damage and hits count at the pull's share of the night and the
		// ability's officer weight (1 built in): hits on capped farm wipes
		// or trash weigh what they cost.
		// Only pulls that lost avoidable points drive it (e.driver); the
		// line names the night's factual hits. The flat tally (rules before
		// 1.8.0) has no per-pull split and drives as before.
		drv, dsplash := mine, carrierHits(e.driver)
		if admitted {
			drv, _ = admittedAvoidable(in, e.driver)
		}
		splashW, pick, topW, topD, weighted := big.NewRat(dsplash, 1), "", (*big.Rat)(nil), (*big.Rat)(nil), false
		for _, n := range avoidOrder(drv) {
			if drv[n].Damage <= 0 {
				continue
			}
			w, d, ok := big.NewRat(drv[n].Hits, 1), big.NewRat(drv[n].Damage, 1), false
			if wh := weightedAvoidable(in, e, n, "_hits"); admitted && wh != nil {
				d = weightedAvoidable(in, e, n, "_damage")
				w, ok = wh, true
			}
			// most weighted damage, then most weighted hits, then name
			better := pick == ""
			if !better {
				c := d.Cmp(topD)
				if c == 0 {
					c = w.Cmp(topW)
				}
				better = c > 0 || c == 0 && n < pick
			}
			if better {
				pick, topW, topD, weighted = n, w, d, ok
			}
		}
		if weighted {
			if sw := e.weighted["carrier_splash_hits"]; sw != nil {
				splashW = sw
			}
		}
		if dsplash > 0 && (pick == "" || splashW.Cmp(topW) >= 0) {
			options = append(options, fixOption{"avoidable", "Keep carrier splash off the raid: " + plural(splash, "carrier splash hit", "carrier splash hits"), true})
		} else if pick != "" {
			top := mine[pick]
			fix := "Move out of " + pick + ": " + plural(top.Hits, "hit", "hits")
			if in.DamageTaken > 0 && !admitted { // the tally's damage taken spans the same pulls as its hits
				fix += ", " + pct(top.Damage, in.DamageTaken) + " of your damage taken"
			}
			options = append(options, fixOption{"avoidable", fix, false})
		}
	}
	// A bare count of boss melee swings taken has no consequence of its own
	// (factcheck rule 1); an aggro episode is a player-controllable event.
	if e.measured["boss_swings"] && c["aggro_episodes"] > 0 {
		label := plural(c["aggro_episodes"], "aggro episode", "aggro episodes")
		parts = append(parts, label)
		options = append(options, fixOption{"boss_swings", "Stay off the boss's threat: " + label, false})
	}
	return strings.Join(parts, "; "), options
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
			line += fmt.Sprintf("not engaged: %d of %d players took an active action in the pull (a cast, an attack, a direct heal, an interrupt or a dispel), under half; left out of the scores", d.Observed, d.Present)
		} else if w.HasFirst {
			line += "first death " + w.First.Player + " at " + w.First.Time + killedBy(w.First)
		} else {
			continue // no first death recorded: no fact to show
		}
		s.WipeCauses = append(s.WipeCauses, line)
	}
	if enabled {
		names := avoidOrder(avoid)
		for i, n := range names {
			if i == 5 {
				break
			}
			s.Avoidable = append(s.Avoidable, fmt.Sprintf("%s: %s, %d damage", n, plural(avoid[n].Hits, "hit", "hits"), avoid[n].Damage))
		}
	}
	var avoidable []DeathView
	for _, d := range deaths {
		if d.Filter == "avoidable" || d.Cause == model.CauseAvoidable {
			avoidable = append(avoidable, d)
		}
	}
	// Killing blows by each labelled ability over the boss-pull deaths, and
	// how many of those the classifier charged as avoidable: two sets, named.
	for _, n := range avoidOrder(avoid) {
		var all, charged int64
		for _, d := range deaths {
			if d.KilledBy == n && d.Fight != "trash" {
				all++
				if d.Filter == "avoidable" || d.Cause == model.CauseAvoidable {
					charged++
				}
			}
		}
		if all > 0 {
			s.Avoidable = append(s.Avoidable, fmt.Sprintf("%s was the killing blow in %s; %d of them classified avoidable and charged", n, plural(all, "boss-pull death", "boss-pull deaths"), charged))
		}
	}
	// The external kill reference (killReference) does not render: a homepage
	// link cannot certify an external rate, and the specific sample reports
	// and their uncertainty are not in the app (factcheck2). No line is
	// better than an unsupported one.
	// Consumable and defensive use in kills vs wipes is not tracked yet:
	// nothing is shown for it.
	return s
}

// killedBy names a death's killing ability and its cause. An unknown killer
// or cause is not shown; "unavoidable or one-shot" only with its evidence,
// the killing hit against the player's max health.
func killedBy(d DeathView) string {
	if d.KilledBy == "" || d.KilledBy == "unknown" {
		return ""
	}
	out := ", killing blow " + d.KilledBy
	if d.killAmount > 0 && d.killMaxHP > 0 {
		out += fmt.Sprintf(" for %d damage, %s of max health", d.killAmount, pct(d.killAmount, d.killMaxHP))
		if d.Cause == model.CauseUnavoidable && d.killAmount >= d.killMaxHP {
			out += " (" + d.Cause + ")"
		}
	}
	return out
}

// AdmittedRaidAvoidable sums the avoidable PR's admitted per-ability hits over
// every player's pulls for the raid summary; ok is false when no such key
// exists (the summary then uses the flat tally).
func AdmittedRaidAvoidable(scores []model.NightScore, fights map[string]model.Fight, c cfg.Config) (map[string]AvoidHits, bool) {
	sum := map[string]int64{}
	for _, s := range scores {
		for _, fs := range s.Fights {
			for _, p := range fs.Parts {
				if p.Name != "mechanics" {
					continue
				}
				// The raid summary states classification facts, not the
				// officers' scoring: an ability the policy touched is read
				// from its own classification count (officer_avoidable_hits.<id>
				// and _damage.<id>, every admitted hit before the wipe call),
				// since its scoring counts are weighted out or absent.
				officer := map[string]bool{}
				for k, v := range p.Evidence.Counts {
					if id, ok := strings.CutPrefix(k, "officer_avoidable_hits."); ok {
						officer[id] = true
						sum["avoidable_spell_"+id+"_hits"] += v
						sum["avoidable_spell_"+id+"_damage"] += p.Evidence.Counts["officer_avoidable_damage."+id]
					}
				}
				for k, v := range p.Evidence.Counts {
					rest, ok := strings.CutPrefix(k, "avoidable_spell_")
					if !ok {
						continue
					}
					id, _, _ := strings.Cut(rest, "_")
					if !officer[id] {
						sum[k] += v
					}
				}
			}
		}
	}
	return admittedAvoidable(ExplainInput{Fights: fights, Config: c}, sum)
}

// RaidAvoidable is the raid-wide avoidable list from the per-player tally,
// each player's hits filtered by his night role as on his own line.
func RaidAvoidable(t AvoidTally, nightRoles map[string]string) map[string]AvoidHits {
	out := map[string]AvoidHits{}
	for id, hits := range t.Player {
		for n, h := range ownAvoidable(ExplainInput{Avoidable: hits, AvoidRoles: t.Roles, Summary: score.NightSummary{Role: nightRoles[id]}}) {
			r := out[n]
			r.Hits, r.Damage = r.Hits+h.Hits, r.Damage+h.Damage
			out[n] = r
		}
	}
	return out
}
