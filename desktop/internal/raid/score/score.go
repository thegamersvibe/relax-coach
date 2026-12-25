package score

import (
	"math/big"
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Score judges the fights of ONE run, never a mixture of instances. It returns
// players in ID order; Rank is a separate competition rank among normal scores.
// The caller owns configVersion and lists unmatched reports through MatchPrep.
// Unknown runs and index-only fights are not judged; dungeon scores have no rank.
//
// Score has no segmented run, so it labels the run from the fights' own
// admission (see admittedKind); producers holding a fights.Run use
// NewNight with the kind segmentation assigned.
func Score(fights []model.Fight, deaths []model.Death, reports []model.PrepReport, c cfg.Config) []model.NightScore {
	n := NewNight(admittedKind(fights, c), fights, reports, c)
	for _, f := range fights {
		n.Fight(f, deaths)
	}
	return n.Result()
}

// Night scores one run a fight at a time, so a caller can drop each fight's
// events once it is judged. NewNight needs the run kind segmentation assigned
// (fights.Run.Kind) and the run's fight metadata (players and admission);
// Fight must then see every fight with its events, in run order.
type Night struct {
	c       cfg.Config
	kind    model.RunKind // ranking label, from fight admission (admittedKind)
	runKind model.RunKind // segmentation's run label (fights.Run.Kind)
	// counted: rows each player had in the night score; read only under
	// Kills only (scoring 1.10.5 section 12).
	counted map[int]int
	matched map[string][]model.PrepReport
	ids     []string
	index   map[string]int
	out     []model.NightScore
	sums    []nightTotals
	roles   []map[string]*nightTotals
	// bossTank holds each player's boss pulls with role tank on a raid run
	// (1.9.11 R1): Result adds them to a night role other than tank.
	bossTank []nightTotals
	// offTank holds each player's raid boss pulls flagged offTank (1.9.11
	// R2); Result merges them into a tank or healer night role.
	offTank []nightTotals
	// bossHealer holds each player's raid boss pulls with role healer
	// (1.10.4): they count in any night role.
	bossHealer []nightTotals
	boss       map[string]bool // judged boss fight IDs
	// counts marks the fights in the night score (Counts: Kills only).
	counts map[string]bool
	// tankSeen marks players who tanked (observed and alive) in a judged boss fight.
	tankSeen []bool
	// tankCell marks players whose output, on a boss kill they tanked, was
	// scored against an outside baseline cell (n >= min_entries): such a tank
	// was measured against someone, so "no second tank" no longer applies.
	tankCell []bool
	// dropped lists the boss wipes left out of the night (scoring 1.8.0 E4).
	dropped []model.DroppedPull
	// farm marks the night's farm wipes (scoring 1.8.0 E3).
	farm map[string]bool
	// absorbEvidence adds compared_absorbs_excluded to external hps outputs.
	// Off by default; see IncludeAbsorbEvidence.
	absorbEvidence bool
	// warcraftLogs applies snapshot cells attributed to warcraftlogs.
	// Off by default; see IncludeWarcraftLogsBaseline.
	warcraftLogs bool
	// melee turns on W3 tank survival (see IncludeMeleeCells); survival is
	// each player's night pool and w3 the pulls whose rows wait for it.
	melee     bool
	survival  []survivalPool
	w3        []w3Pull
	finalized bool
	// costRows is each player's pulls as scored, in the order of his Fights,
	// and published what Result gave him; Cost reads both.
	costRows  [][]costRow
	published []publishedNight
}

// IncludeAbsorbEvidence turns on the external-HPS evidence count
// compared_absorbs_excluded (the caster's shield absorbs left out of
// compared_total). Off by default: a Night that never calls it, and Score,
// write no such key, so night files keep main's bytes. Producers pass
// AbsorbsReaderReady. Call it before Fight.
func (n *Night) IncludeAbsorbEvidence(on bool) { n.absorbEvidence = on }

// IncludeWarcraftLogsBaseline lets output compare against snapshot cells whose
// boss is attributed to warcraftlogs, written as external:warcraft-logs:<date>.
// Off by default: a Night that never calls it, and Score, leave those cells
// unused (role method), so night files keep main's bytes. Producers pass
// WarcraftLogsReaderReady. Call it before Fight.
func (n *Night) IncludeWarcraftLogsBaseline(on bool) { n.warcraftLogs = on }

// NewNight starts a run's scores. runKind is the run's label from
// segmentation (fights.Run.Kind): only a raid run limits night scores to
// boss-proven players, so a dungeon whose boss reports a raid-sized unlisted
// instance keeps every participant, as fights.Build kept them, and only a raid
// run can give the lone-tank reason. Whether a single fight is judged still
// comes from that fight's own admission (see Fight).
func NewNight(runKind model.RunKind, fights []model.Fight, reports []model.PrepReport, c cfg.Config) *Night {
	c = c.Snapshot()
	names := []string{}
	players := map[string]model.Actor{}
	bossPlayers := map[string]bool{}
	for _, f := range fights {
		for _, p := range f.Players {
			names = append(names, p.Name)
			players[p.ID] = p
			if f.Boss {
				bossPlayers[p.ID] = true
			}
		}
	}
	kind := admittedKind(fights, c)
	matched, _ := MatchPrep(reports, names)
	ids := []string{}
	for id := range players {
		if runKind != model.RunRaid || bossPlayers[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	n := &Night{c: c, kind: kind, runKind: runKind, matched: matched, ids: ids, index: map[string]int{}, out: make([]model.NightScore, len(ids)), sums: make([]nightTotals, len(ids)), roles: make([]map[string]*nightTotals, len(ids)), bossTank: make([]nightTotals, len(ids)), offTank: make([]nightTotals, len(ids)), bossHealer: make([]nightTotals, len(ids)), boss: map[string]bool{}, tankSeen: make([]bool, len(ids)), tankCell: make([]bool, len(ids)), survival: make([]survivalPool, len(ids)), costRows: make([][]costRow, len(ids)), farm: FarmWipes(runKind, fights, c)}
	for i, id := range ids {
		n.index[id] = i
		n.out[i].PlayerID = id
		n.roles[i] = map[string]*nightTotals{}
	}
	return n
}

// Fight judges one fight. Deaths may be the run's or just this fight's: only
// deaths with this fight's ID count.
func (n *Night) Fight(f model.Fight, deaths []model.Death) {
	c, matched, index, out := n.c, n.matched, n.index, n.out
	// The run's label controls ranking, not another fight's admission.
	fightKind, _ := f.AdmissionKind(c.InstanceKind)
	if len(f.Events) == 0 || fightKind == model.RunUnknown {
		return
	}
	all := views(f, c)
	if d, drop := unengagedWipe(f, all, c); drop && n.runKind == model.RunRaid {
		n.dropped = append(n.dropped, d)
		return
	}
	n.boss[f.ID] = f.Boss
	if n.counts == nil {
		n.counts = map[string]bool{}
	}
	n.counts[f.ID] = Counts(n.runKind, f, c)
	manaViews(f, all, c)
	if n.runKind == model.RunRaid && f.Boss {
		for id, v := range all {
			v.offTank = v.role != "healer" && f.OffTanks[id]
		}
	}
	dispelEvents := roleDispelEvents(f, c)
	kept := f
	kept.Events = nil
	for _, id := range n.ids {
		v := all[id]
		if v == nil || (v.role != "tank" && v.role != "healer" && v.role != "dps") {
			continue
		}
		fs := model.FightScore{FightID: f.ID, PlayerID: id, Role: v.role}
		coverage := integer(0)
		d := duration(f)
		if d.Present && d.V < c.Scoring.Confidence.LowConfidenceFightMs {
			fs.Flags = append(fs.Flags, "lowConfidenceFight")
		}
		if f.Partial {
			fs.Flags = append(fs.Flags, "partialFight")
		}
		// R2 (1.9.11): a player who tanked adds on a raid boss pull has no
		// output or activity there; the pull's core part is mechanics.
		offTank := v.offTank
		if offTank {
			fs.Flags = append(fs.Flags, model.FlagOffTank)
		}
		specBaselineApplied := false
		var held *w3Pull
		row := costRow{f: &kept}
		if !f.Partial && d.Present && d.V > 0 && v.observed {
			mech := mechanicsInputs(f, v, deaths, c, n.runKind == model.RunRaid)
			parts := []partResult{output(f, v, all, deaths, c, n.absorbEvidence, n.warcraftLogs, n.runKind == model.RunRaid), activity(f, v, all, c, n.warcraftLogs, n.runKind == model.RunRaid), mech.part(c), roleUtility(f, v, c), preparation(f, id, v.role, matched[v.actor.Name], c)}
			for i := range parts {
				if slices.Contains(c.Scoring.CoreParts[v.role], parts[i].Name) {
					parts[i].NotBuilt = false
				}
				if offTank && (parts[i].Name == "output" || parts[i].Name == "activity") {
					parts[i] = partResult{Part: model.Part{Name: parts[i].Name, NotBuilt: true}}
				}
			}
			if v.role == "healer" {
				// D1: mana joins first, so Utility's can-only-add check
				// compares the complete part set that is published.
				if mana, ok := manaPart(f, v, all, matched[v.actor.Name], c); ok {
					parts = append(parts, mana)
				}
				parts = withHealerUtility(f, v, all, parts, 3, partWeights(v.role, c), c)
			} else {
				parts = withRoleUtility(f, dispelEvents, v, all, parts, 3, c)
			}
			specBaselineApplied = offTank // no output, so no spec baseline is used
			fs.Tenths, fs.Coverage, coverage = combine(parts, partWeights(v.role, c), c)
			for _, p := range parts {
				specBaselineApplied = specBaselineApplied || p.specBaselineApplied
				fs.Parts = append(fs.Parts, p.Part)
			}
			held = n.holdSurvival(f, id, v.role, parts, mech)
			row.parts, row.mech = parts, mech
		} else {
			for _, name := range []string{"output", "activity", "mechanics", "utility", "preparation"} {
				notBuilt := len(c.Scoring.MeasureWeights[name]) == 0 && !slices.Contains(c.Scoring.CoreParts[v.role], name) && !(v.role == "healer" && name == "output") ||
					offTank && (name == "output" || name == "activity")
				fs.Parts = append(fs.Parts, model.Part{Name: name, NotBuilt: notBuilt})
			}
			if v.role == "healer" && !manaAllOff(c) {
				fs.Parts = append(fs.Parts, model.Part{Name: "mana"})
			}
		}
		fs.UnrankedReason = coreReason(fs, c)
		if !specBaselineApplied {
			fs.Flags = append(fs.Flags, "uncalibratedSpec")
		}
		i := index[id]
		// The lone-tank guard is judged per night: only boss fights where this
		// player really tanked (acted and was alive) make him a second tank.
		// An add tank is compared with nobody, so he is none.
		if f.Boss && v.role == "tank" && !offTank && v.observed && v.aliveMs > 0 && Counts(n.runKind, f, c) {
			n.tankSeen[i] = true
		}
		// An outside cell scores output on boss kills only (foreverOutput).
		if fs.Role == "tank" {
			for _, p := range fs.Parts {
				if p.Name == "output" && p.Tenths.Present && model.IsExternalBaseline(p.Baseline) {
					n.tankCell[i] = true
				}
			}
		}
		out[i].Fights = append(out[i].Fights, fs)
		row.fs, row.coverage = fs, coverage
		n.costRows[i] = append(n.costRows[i], row)
		if held != nil {
			// W3: the row's totals wait for the night's survival value.
			held.i, held.row, held.f = i, len(out[i].Fights)-1, f
			held.f.Events = nil
			n.w3 = append(n.w3, *held)
		} else {
			n.includeRow(i, f, fs, coverage)
		}
		for _, p := range fs.Parts {
			if p.Tenths.Present && p.Baseline != "" && Counts(n.runKind, f, c) {
				out[i].Baseline = p.Baseline
			}
		}
	}
}

// unengagedWipe reports a boss wipe that fewer than
// scoring.night.drop_wipe_observed_below of the players present engaged in
// (an active own action inside the pull, not source presence), at any length. Such a pull leaves the
// night entirely: no fight rows, no weight, no coverage. Kills and unknown
// outcomes are never dropped; a threshold of 0 switches the rule off. Only a
// raid night drops (Night.Fight checks the run label); dungeon runs keep
// every pull.
func unengagedWipe(f model.Fight, all map[string]*playerView, c cfg.Config) (model.DroppedPull, bool) {
	if !f.Boss || f.Success != model.Some(0) || len(f.Players) == 0 {
		return model.DroppedPull{}, false
	}
	observed := 0
	for _, p := range f.Players {
		if v := all[p.ID]; v != nil && v.engaged {
			observed++
		}
	}
	if integer(int64(observed)).Cmp(mul(decimal(c.Scoring.Night.DropWipeObservedBelow), integer(int64(len(f.Players))))) >= 0 {
		return model.DroppedPull{}, false
	}
	return model.DroppedPull{FightID: f.ID, EncounterID: f.EncounterID, StartMs: f.StartMs, DurationMs: f.DurationMs, Observed: observed, Present: len(f.Players)}, true
}

// Dropped lists the boss wipes Fight left out of the night (scoring 1.8.0),
// in run order. The page lists each one as not engaged, so none is silently
// hidden; the night file does not record them.
func (n *Night) Dropped() []model.DroppedPull {
	return append([]model.DroppedPull(nil), n.dropped...)
}

// admittedKind is the ranking label from fight admission: raid when any boss
// is itself admitted as a raid fight (model.RaidAdmitted, the run's own rule;
// R11, 1.9.13: a mixed night whose last boss reports a dungeon still ranks its
// raid boss pulls); otherwise the last admitted fight's kind other than raid,
// so trash never supplies the raid label, and unknown without one.
func admittedKind(fights []model.Fight, c cfg.Config) model.RunKind {
	if model.RaidAdmitted(fights, c.InstanceKind) {
		return model.RunRaid
	}
	kind := model.RunUnknown
	for _, f := range fights {
		if k, _ := f.AdmissionKind(c.InstanceKind); k != model.RunUnknown && k != model.RunRaid {
			kind = k
		}
	}
	return kind
}

// includeRow adds player i's fight row to his night totals.
func (n *Night) includeRow(i int, f model.Fight, fs model.FightScore, coverage *big.Rat) {
	c := n.c
	if !Counts(n.runKind, f, c) {
		return // Kills only: the row stays, outside the night score
	}
	if n.counted == nil {
		n.counted = map[int]int{}
	}
	n.counted[i]++
	n.sums[i].include(f, fs, coverage, n.farm[f.ID], n.runKind, c)
	roles := n.roles[i]
	if roles[fs.Role] == nil {
		roles[fs.Role] = &nightTotals{}
	}
	roles[fs.Role].include(f, fs, coverage, n.farm[f.ID], n.runKind, c)
	if bossTankPull(n.runKind, f, fs) {
		n.bossTank[i].include(f, fs, coverage, n.farm[f.ID], n.runKind, c)
	}
	if offTankPull(n.runKind, f, fs) && !bossTankPull(n.runKind, f, fs) { // a tank-role row is in bossTank already
		n.offTank[i].include(f, fs, coverage, n.farm[f.ID], n.runKind, c)
	}
	if bossHealerPull(n.runKind, f, fs) {
		n.bossHealer[i].include(f, fs, coverage, n.farm[f.ID], n.runKind, c)
	}
}

func (n *Night) Result() []model.NightScore {
	n.finishSurvival()
	out := n.out
	coverage := make([]*big.Rat, len(out))
	roles, varies := make([]string, len(out)), make([]bool, len(out))
	nightTanks := 0
	for i := range out {
		roles[i], varies[i] = electNightRole(out[i].Fights, func(id string) bool { return n.boss[id] }, func(id string) bool { return n.counts[id] })
		// R3 (1.9.11): anyone who held a boss is a second tank, whatever
		// his night role; the ranking group stays the night role.
		if n.tankSeen[i] {
			nightTanks++
		}
	}
	for i := range out {
		totals := &n.sums[i]
		if roles[i] != "" {
			totals = n.roles[i][roles[i]]
			if totals == nil {
				// Kills only: his night role's rows were all outside the
				// night score (section 12).
				totals = &nightTotals{measured: map[string]bool{}}
			}
			// R1 (1.9.11): boss pulls he tanked count in any night role,
			// each at its own role's score, weights and core part.
			if roles[i] != "tank" {
				merged := totals.plus(&n.bossTank[i])
				totals = &merged
			}
			// R2: off-tank pulls are tank-family work and count in any
			// night role too (a dps night has them as its own rows).
			if roles[i] != "dps" {
				merged := totals.plus(&n.offTank[i])
				totals = &merged
			}
			// 1.10.4: boss pulls he switched to healer count in any night
			// role too, at the healer weights and core part.
			if roles[i] != "healer" {
				merged := totals.plus(&n.bossHealer[i])
				totals = &merged
			}
		}
		core := totals.rankReason(roles[i], n.c)
		n.setNightMetadata(&out[i], roles[i], core != "")
		out[i].Tenths, out[i].Coverage, coverage[i] = totals.result(n.c, core != "")
		out[i].Rank = model.Opt{}
		// Reason order: not enough measured data (no night score; set by
		// rank), then a core part missing all night, then not enough
		// measured data for a night whose boss pulls were all off-tanked
		// (1.9.12), then lone tank.
		out[i].UnrankedReason = ""
		if out[i].Tenths.Present {
			out[i].UnrankedReason = core
		}
		if varies[i] {
			out[i].UnrankedReason = model.ReasonRoleVaries
		} else if out[i].UnrankedReason == "" && out[i].Tenths.Present && totals.offTankOnly() {
			// 1.9.12: every boss pull off-tanked leaves no boss coverage.
			out[i].UnrankedReason = model.ReasonNotEnoughData
		} else if out[i].UnrankedReason == "" && out[i].Tenths.Present && roles[i] == "tank" && n.runKind == model.RunRaid {
			// A lone tank is one with no OTHER player who tanked a boss.
			// Dungeons and other non-raid runs have one tank by design.
			others := nightTanks
			if n.tankSeen[i] {
				others--
			}
			// Lone-tank rank (tank judging A): an outside cell that scored
			// his output on a boss kill he tanked lifts the label; the
			// coverage gate in rank then decides.
			if others == 0 && !n.tankCell[i] {
				out[i].UnrankedReason = model.ReasonLoneTank
			}
		}
	}
	if n.c.Scoring.Night.KillsOnly && n.runKind == model.RunRaid {
		for i := range out {
			if n.counted[i] == 0 {
				// No kill counted: no score, never 0 (section 12.3).
				out[i].Tenths, out[i].Coverage, coverage[i] = model.Opt{}, 0, integer(0)
				out[i].UnrankedReason = model.ReasonNoKills
			}
		}
	}
	if n.kind == model.RunRaid {
		rank(out, coverage, n.c)
	}
	// Invalid generated metadata is a programming error, never publishable output.
	if err := Validate(out); err != nil {
		panic(err)
	}
	n.published = make([]publishedNight, len(out))
	for i := range out {
		n.published[i] = publishedNight{roles[i], out[i].Tenths}
	}
	return out
}
