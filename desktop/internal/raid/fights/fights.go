// Package fights splits decoded model events without knowing the log grammar.
// Callers supply all tuning and adapt their decoder/config at the application seam.
package fights

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"iter"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Params mirrors cfg.Scoring.Fights and Confidence without a dependency on cfg.
// No defaults are compiled into this package.
type Params struct {
	PullGapMs, TailMs, LowConfidenceFightMs int64
	ReentryGapMs                            int64
	// TankMinMeleeDamageShare is the raid runs' inclusive share of effective
	// hostile melee damage. Other runs keep the landed-swing rule below.
	TankMinMeleeDamageShare float64
	// TankMinUnitHoldSwings: on a raid pull with two or more boss or melee
	// units, a player one unit swung at this many straight times is a tank
	// whatever his share of the pull's melee.
	TankMinUnitHoldSwings int64
	// TankMinBossSwingShare and TankMinTopRatio are the non-raid runs' tank
	// rule: at least this share of the landed swings and this fraction of the
	// top taker's count.
	TankMinBossSwingShare, TankMinTopRatio float64
	// SpecFor returns a canonical spec id for this participant in this fight;
	// nil or an empty result means unknown. Production wires TalentSpecFor.
	SpecFor func(fight model.Fight, playerID string) string
	// TankCapableSpecs is specs.json tank_capable: a known fight spec outside it
	// is never a measured tank. Unknown spec leaves the melee share to decide.
	TankCapableSpecs []string
	// PrimaryTankSpecs comes from profiles whose first roles entry is tank; on
	// trash it lets a measured tank keep tank over a non-tank night role.
	PrimaryTankSpecs []string
	// TankCapableClasses (classes with a tank_capable spec): on raid runs an
	// unknown spec lets the melee share make a tank only for these classes; an
	// unknown class never.
	TankCapableClasses []string
	// TankStanceMarkers and BearSpans (1.9.11 R2) mark the add melee a player
	// takes as tank work: a stance aura seeded from COMBATANT_INFO and moved by
	// aura applied/removed, or his bear time from the druid form timeline
	// ([from, to) ms). Both empty: no player is ever an off-tank.
	TankStanceMarkers           []int64
	BearSpans                   func(f model.Fight, playerID string) [][2]int64
	HealerRequiresNotTank       bool
	HealerMinHealingDamageRatio float64
	HealerStrictlyGreater       bool
	BossUnitSelection           string
	InstanceKind                func(instanceID, groupSize int64) (model.RunKind, bool)
	DetailsFor                  func(model.Fight) bool // nil keeps index only; explicitly select fights for detail
	BossUnits                   func(encounterID int64) []CreatureSelector
	// MeleeUnits are the encounter's melee units (cfg melee_units): selected
	// into Fight.MeleeUnits, read by the tank-role rules only.
	MeleeUnits func(encounterID int64) []CreatureSelector
	// ListedAdds are the encounter's adds that have to die (cfg target_rule):
	// the health rule never picks one as the boss unit.
	ListedAdds      func(encounterID int64) []CreatureSelector
	TalentNode      func(int64) (tree, class, spec string, maxRanks int64, ok bool)
	TalentMinPoints int64
	ClassSpell      func(int64) string
	PrepClass       func(name string) string // pre-matched readable prep class; optional
	Profiles        []SpecProfile
	InferSpecs      func(casts []model.Event, profiles []SpecProfile) map[string]string
	// PrepClassFor, when set, replaces PrepClass with the run's own prep class,
	// asked once the run's fights (bounds, players, clock offsets) are final and
	// before its classes settle measured roles and the night vote. Stream's
	// detail pass reuses the index pass's answer. Optional.
	PrepClassFor func(run Run) func(name string) string
	// MaxFightBytes refuses a log when one fight spans more decoded log bytes;
	// zero means no limit. It bounds the events one fight holds in memory.
	MaxFightBytes int64

	// PrepAuraCategories maps consumable spell ids to flask, elixir or food.
	// Without a catalogue, no cross-pull evidence is collected.
	PrepAuraCategories map[int64]string

	stream *streamState // set only by Stream; nil keeps the one-pass behaviour
}

// Result retains per-file metadata beside runs; it never names a local path.
type Result struct {
	Runs                           []Run
	Source                         Source
	DuplicateEncounterEnds         int64
	PlayerDeathsOutsideRuns        int64 // Real Player- deaths outside every returned run's inclusive span.
	PlayerDeathsInRunsWithoutFight int64 // Segmentation diagnostic; expected zero, independent of detail selection.
	// Boss pulls read outside every run that name an instance (with a
	// difficulty) instances.json does not list: no run opens for them, so a
	// raid entered by boss pulls alone is not read until it is listed.
	// Diagnostic only; it changes no run.
	UnlistedInstancePulls int64
}

// Run is a segmentation result, not a night-score input. Conversion to the two
// model types is checked by kind. Unknown runs remain visible but unscored.
type Run struct {
	nightRoles             map[string]string // frozen measured votes; not published in index mode
	Kind                   model.RunKind
	InstanceID             int64
	InstanceName           string // runName: the last zone name for the run's instance id; empty when absent.
	Listed                 bool
	NightID                string
	StartMs, EndMs         int64
	OffsetH                int8
	Partial                bool
	Logger                 model.Actor
	Roster                 []model.Actor
	Fights                 []model.Fight
	Details                []Detail // same order as Fights; model intentionally unchanged
	Build                  string
	LogVersion             int64
	Advanced               bool
	Source                 model.Source
	DuplicateEncounterEnds int64
	// AmbiguousClock: a boss START off the chain that nothing trusted
	// vouches for has an END agreeing with it after the run's end. A quiet
	// stretch before a real pull and a clock spike read the same there, so
	// the night is not published (it could drop a death or count one twice).
	AmbiguousClock          bool
	ClassCasts              map[string][]string // complete run; distinct classes per Player GUID
	ClassAmbiguousPlayers   int                 // participants with at least two cast classes
	ClassDisagreements      int                 // local conflicts plus cross-fight talent contradictions
	TalentRejectedSnapshots int                 // member talent snapshots rejected by identity validation
	// LastOffset and LastLen locate the last line this run consumed: the
	// line before the event that ended it (a header, another instance's
	// zone-in, a re-entry after ReentryGapMs, or EOF). When the group left the
	// instance and no re-entry within ReentryGapMs cancelled it, that is the
	// zone-exit line; after a cancel, the re-entry and the run's later lines.
	// A trimmed copy that ends there reads the run's lines, and so its last
	// pull, as the source did. Never part of the night file, the pack or a
	// fight's identity.
	LastOffset, LastLen int64 `json:"-"`
	// PrepSeed locates, in line order, the lines of the preparation buffs
	// still open when this run read its first line. What an ending run leaves
	// open for the next one (see flush): nothing when a header or the end of
	// the file ends it; every open buff players put on themselves when another
	// map's pull ends it with no zone line between (dropGiven); otherwise,
	// after an instance with a nonzero id and difficulty, only such buffs read
	// outside since its exit (hand); after any other run, every open buff.
	// The worker's trimmed copy puts these lines before the run's own. Never
	// part of the night file, the pack or a fight's identity.
	// Only the lines of players in the run's pulls are kept (ofPulls). A
	// header before the run's first line drops the buffs read outside since
	// that exit too (dropHanded).
	PrepSeed [][2]int64 `json:"-"` // offset, length
}

// Build consumes decoded events in file order. Wall time is used for windows,
// never for complete boss identity or the server's duration.
func Build(events []model.Event, p Params) (Result, error) {
	r, err := collect(slices.Values(events), p)
	if buildObserver != nil {
		buildObserver(events, p, r, err)
	}
	return r, err
}

// buildObserver lets tests check every Build against Stream; nil in builds.
var buildObserver func(events []model.Event, p Params, r Result, err error)

// prepCarry retains only the last open catalogue buffs by player, never
// events or inferred durations. A death is not a removal. A new flask
// replaces the old one; elixirs can satisfy different groups together.
type prepCarry map[string]map[int64]prepLine // player -> spell -> line

// prepLine is the line that opened a buff: its clock and place in the log.
// given marks one whose caster is another unit or not named, handed one that
// an ended run handed to the next.
type prepLine struct {
	ms, offset, length int64
	given, handed      bool
}

// opensBuff reports whether e opens a catalogue buff on a player.
func opensBuff(e model.Event, categories map[int64]string) bool {
	return (e.Kind == model.AuraApplied || e.Kind == model.AuraRefresh) && e.AuraType == "BUFF" && categories[e.SpellID] != "" && player(e.Dst.ID)
}

func (open prepCarry) observe(e model.Event, categories map[int64]string) {
	if open == nil || e.AuraType != "BUFF" || categories[e.SpellID] == "" || !player(e.Dst.ID) {
		return
	}
	id, spell := e.Dst.ID, e.SpellID
	buffs := open[id]
	switch e.Kind {
	case model.AuraRemoved, model.AuraBroken:
		delete(buffs, spell)
		if len(buffs) == 0 {
			delete(open, id)
		}
	case model.AuraApplied, model.AuraRefresh:
		if buffs == nil {
			buffs = map[int64]prepLine{}
			open[id] = buffs
		}
		if categories[spell] == "flask" {
			for old := range buffs {
				if categories[old] == "flask" {
					delete(buffs, old)
				}
			}
		}
		buffs[spell] = prepLine{ms: e.TimeMs, offset: e.Offset, length: e.Len, given: e.Src.ID != e.Dst.ID}
	}
}

// lines locates the lines of every open buff, in line order.
func (open prepCarry) lines() [][2]int64 {
	var out [][2]int64
	for _, buffs := range open {
		for _, l := range buffs {
			out = append(out, [2]int64{l.offset, l.length})
		}
	}
	slices.SortFunc(out, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	return out
}

// owners names the player of each of those lines, by the line's offset.
func (open prepCarry) owners() map[int64]string {
	out := map[int64]string{}
	for id, buffs := range open {
		for _, l := range buffs {
			out[l.offset] = id
		}
	}
	return out
}

// dropGiven forgets the given buffs when a run ends: their lines would carry
// the caster into the worker's copy.
func (open prepCarry) dropGiven() {
	for _, buffs := range open {
		maps.DeleteFunc(buffs, func(_ int64, l prepLine) bool { return l.given })
	}
}

// hand marks every open buff as handed over by the run that ended. A given one
// is not.
func (open prepCarry) hand() {
	open.dropGiven()
	for _, buffs := range open {
		for spell, l := range buffs {
			l.handed = true
			buffs[spell] = l
		}
	}
}

// dropHanded forgets the buffs an ended run handed over and no line opened
// again since.
func (open prepCarry) dropHanded() {
	for id, buffs := range open {
		maps.DeleteFunc(buffs, func(_ int64, l prepLine) bool { return l.handed })
		if len(buffs) == 0 {
			delete(open, id)
		}
	}
}

// ofPulls keeps the lines of the players in the run's pulls. atPull reads no
// other player, and the worker's copy must not name one.
func ofPulls(lines [][2]int64, owner map[int64]string, pulls []model.Fight) [][2]int64 {
	in := map[string]bool{}
	for i := range pulls {
		for _, c := range pulls[i].Combatants {
			in[c.PlayerID] = true
		}
	}
	return slices.DeleteFunc(lines, func(l [2]int64) bool { return !in[owner[l[0]]] })
}

// Take a detached, deterministic snapshot only for combatants of this
// pull. Neither the role markers nor the browser sees synthetic events.
func (open prepCarry) atPull(f *model.Fight) {
	for _, c := range f.Combatants {
		var ids []int64
		for spell, l := range open[c.PlayerID] {
			if l.ms <= f.StartMs {
				ids = append(ids, spell)
			}
		}
		if len(ids) != 0 {
			if f.PrepAuras == nil {
				f.PrepAuras = map[string][]int64{}
			}
			slices.Sort(ids)
			f.PrepAuras[c.PlayerID] = ids
		}
	}
}

func collect(events iter.Seq[model.Event], p Params) (Result, error) {
	if err := validate(p); err != nil {
		return Result{}, err
	}
	var result Result
	// outside holds the buffs read since the pending exit. They are in prep
	// too, for a return to the run; flush hands them to the next run.
	var prep, outside prepCarry
	if p.DetailsFor != nil && len(p.PrepAuraCategories) > 0 {
		prep, outside = prepCarry{}, prepCarry{}
	}
	var seedOwner map[int64]string // the player of each line in r.PrepSeed
	var playerDeaths []playerDeathPosition
	repeats := map[string]int{}
	var header []string
	instance, difficulty := int64(0), int64(0)
	enabled, knownZone, inferred := true, false, false
	// pullEntry: a pull alone opened the run (after an open-world zone line
	// the gate below, else the first pull after a header); no zone line names
	// its map. keepPrep: this flush ends such a run at another map's pull, so
	// it clears no preparation but the given buffs.
	pullEntry, keepPrep := false, false
	pendingExit, headerPending := false, false // headerPending: see the header pause below
	var exitMs, lastMs, lastCombat, encounterEndMs int64
	// exitMap is the map id the pending zone exit named (0 for a legacy exit).
	var exitMap int64
	// latestMs is the latest clock among the run's fight lines, its player
	// deaths and its zone return (lastMs is the last line read, which can
	// be earlier). However the run ends (EOF, a header or a header's pause,
	// another instance, a zone exit) it never ends before latestMs, so an
	// earlier-stamped last line or exit drops none of the run's fights or
	// deaths.
	// Other lines (a combatant line, a repeated same-instance zone line) do
	// not raise it: one such line with a clock spike would stretch the run.
	// A fight line or death raises it only when stamped at most PullGapMs
	// after the run's clock, the later of its previous line and latestMs
	// (a boss's END also counts from its START plus the fight length it
	// carries): one such line with a clock spike stays outside the run, as
	// death.Review expects (TestRunEndClockSpike). PullGapMs, not TailMs: a
	// death after a boss's tail is still the run's (TailMs <= PullGapMs).
	// A fight line or death stamped more than PullGapMs before latestMs
	// means the clock came back: latestMs is reset to it, so a burst of
	// spiked lines (each within PullGapMs of the one before) no longer
	// counts once the run's lines resume (TestClockSpikedBurstKeepsRunEnd).
	// A zone exit ends the run at its clock, or at latestMs when the exit
	// carries an earlier one; a later clock spike outside stays outside.
	// Every ending line (an exit, a header, another instance, the last
	// line at EOF) stamped more than PullGapMs before latestMs also means
	// the clock came back: a burst of spiked lines just before it does not
	// count either. It never rolls back the corroborated clock, though:
	// trustedMs is the latest fight line or death within PullGapMs of a
	// line the run's start reaches in steps of at most PullGapMs (chainMs;
	// a zone or encounter return starts it again), or of a boss's START
	// plus the fight length its END carries, when that is at most
	// PullGapMs after the END's stamp and the START is trusted (see
	// startChained). A spiked line breaks that
	// chain; a session appended to the log with an earlier clock, or an
	// exit stamped early, ends no run before trustedMs
	// (TestEarlyStampedEndingKeepsCorroboratedClock).
	var latestMs, trustedMs, chainMs int64
	// A boss fight's START vouches for its END when it was on the chain
	// (startChained). One off it (a boss pulled after a quiet stretch
	// longer than PullGapMs, or a spiked START) vouches too when a later
	// line of its fight is stamped within PullGapMs of the trusted clock
	// before it (startSeen: the line agrees with the chain; a line near the
	// START only shares its clock error, TestSpikedNeighbourDoesNotVouch
	// ForStart in raidworker), and none more than PullGapMs before it
	// (startSpiked: the clock came
	// back past the START, so the START was spiked). An off-chain START
	// nothing vouches for, not shown spiked, whose END agrees with it, is
	// unvouchedMs: a run ending before it is AmbiguousClock (a quiet
	// stretch and a clock spike read the same there). See
	// TestQuietStretchBossClockIsAmbiguous, TestOffChainStartBoundaries and
	// TestSpikedStartEndPairCorroboratesNothing.
	startChained, startSeen, startSpiked := false, false, false
	var unvouchedMs int64
	// buffsOnly: the run read only lines that open a catalogue buff. The
	// worker's copy of a run that another map's pull ended starts with those
	// it was handed (Run.PrepSeed), and they put its first START off the
	// chain, though it is the first line of the source's run. For that boss
	// (afterBuffs) unvouchedMs is the latest stamp of its lines, at most
	// START plus the fight length (buffsBound): a run ending there leaves
	// none of them out, however far past it the length reaches. See
	// TestBuffLinesBeforeTheFirstBoss and, in raidworker,
	// TestR162FlaskBeforeSplitKeepsTheBossClock.
	buffsOnly, afterBuffs := false, false
	var buffsBound int64
	var r Run
	var f *model.Fight
	var facts []fightFacts
	actors := newActorIndex()
	initialized, ended := false, false
	seenEnds := map[int64]bool{}
	anchor, position := "start", 0
	runs := 0 // flushed runs, including empty ones; aligns the two Stream passes
	finish := func() {
		if f == nil {
			return
		}
		if f.Boss && !ended {
			f.Partial = true
		}
		if f.Boss && !f.Partial {
			text := bossText(*f)
			repeats[text]++
			if repeats[text] > 1 {
				text += "\nrepeat " + strconv.Itoa(repeats[text])
			}
			f.ID = digest(text)
			anchor, position = f.ID, 0
		} else {
			position++
			f.ID = anchor + ":" + strconv.Itoa(position)
		}
		f.ObservedGroupSize = observedGroupSize(*f)
		fact := collectFightFacts(*f)
		owners := p.stream.owners(runs, actors)
		owners.project(f, fact.touched, owners.resolved(), fact.members)
		if !f.Boss {
			f.Name = pullName(fact.names, f.Owners, f.Unowned)
		}
		selectBosses(f, p)
		d := indexDetail(*f, p)
		fact.selected = p.DetailsFor != nil && p.DetailsFor(*f)
		// Inside a fight, defer transitions until we know its combatants.
		// Snapshot first, then advance through this fight (including its
		// tail) for the next pull, even if this fight wasn't selected.
		if prep != nil {
			if fact.selected && f.Boss {
				prep.atPull(f)
			}
			for i := range f.Events {
				if f.Events[i].AuraType == "BUFF" {
					prep.observe(f.Events[i], p.PrepAuraCategories)
				}
			}
		}
		if fact.selected {
			d = makeDetail(*f, p)
		} else {
			fact.bossEvidence = bossEvidence(*f)
			f.Events = nil
			d.UnscoredReason = "detailNotSelected"
		}
		applyTalents(f, &d, p)
		ResolveClasses(f, owners.classCasts(), owners.prepParams(p))
		f.Offset, f.Len, f.Specs = d.Offset, d.Len, d.Specs
		if fact.selected && p.stream.streaming() {
			p.stream.emit(runs, len(r.Fights), *f, d, p)
			f.Events, d.Timelines = nil, nil // the caller consumed them
		}
		r.Fights = append(r.Fights, *f)
		r.Details = append(r.Details, d)
		facts = append(facts, fact)
		f, ended = nil, false
		afterBuffs, buffsBound = false, 0
	}
	// petOwners links a unit to its owner as the run's lines show it (an
	// advanced block's owner field, a summon's source), player or not, so
	// a chain resolves (owner, below). A committed run's links end with it,
	// as its actor index does (TestAClosedRunsDoNotLeakPetJoinEvidence).
	petOwners := map[string]string{}
	flush := func(end int64, cut bool) {
		// A split header starts a new session, unlike a confirmed reload.
		// A buff read inside a raid does not reach the next one either; one
		// read outside after the exit does, unless it is given (hand). Retain
		// the prelude before the first zone-in.
		newSession, resetPrep := cut, !keepPrep && (cut || instance != 0 && difficulty != 0)
		if pendingExit {
			// Later outside lines (including headers/EOF) cannot move the exit.
			end, cut = exitMs, false
			pendingExit = false
		}
		// Never before a fight line, player death or zone return the run
		// read, even when the exit (a zone line or a header's pause) carries
		// an earlier clock. Outside lines never raise latestMs, and a
		// clock-spiked line of the run does not either (see latestMs).
		// An ending line stamped more than PullGapMs before latestMs means
		// the clock came back, as for a fight line (TestTerminalClockSpiked
		// BurstThenEndingKeepsRunEnd), wherever it is stamped: a burst after
		// a quiet stretch reads like trash after one, so neither is kept past
		// the corroborated clock (TestEndingBeforeCorroboratedEndDropsSpiked
		// Burst; the trash is a known limit, TestQuietStretchAfterEarlier
		// EndingIsOutsideTheRun).
		if latestMs-end > p.PullGapMs {
			latestMs = end
		}
		end = max(end, latestMs, trustedMs)
		if !initialized {
			return
		}
		if f != nil && !f.Boss && cut && end-lastCombat <= p.PullGapMs {
			f.Partial = true
		}
		finish()
		if resetPrep {
			clear(prep)
			if !newSession {
				maps.Copy(prep, outside)
				prep.hand()
			}
		} else if keepPrep {
			prep.dropGiven()
		}
		clear(outside)
		r.PrepSeed = ofPulls(r.PrepSeed, seedOwner, r.Fights)
		r.InstanceID, r.EndMs = instance, max(r.StartMs, end)
		r.AmbiguousClock = r.EndMs < unvouchedMs
		var size int64
		// Only a boss admitted as a raid fight keeps a raid the run's size
		// inferred (model.RaidAdmitted). Asked on copies: the run's own fights
		// get their context from its final listing (actors.finish).
		fights := slices.Clone(r.Fights)
		for i := range fights {
			f := &fights[i]
			f.RunInstanceID = instance
			f.RunContext = true
			if f.AdmissionGroupSize() > size {
				size = f.AdmissionGroupSize()
			}
		}
		r.Kind, r.Listed = p.InstanceKind(instance, size)
		if r.Kind == model.RunRaid && !model.RaidAdmitted(fights, p.InstanceKind) {
			r.Kind = model.RunUnknown
		}
		r.NightID = nightID(r.Fights)
		readHeader(&r, header)
		actors.finish(&r, facts, p)
		result.DuplicateEncounterEnds += r.DuplicateEncounterEnds
		kept := -1
		if len(r.Fights) > 0 {
			kept = len(result.Runs)
			result.Runs = append(result.Runs, r)
		}
		p.stream.record(runs, kept, actors)
		runs++
		r, facts, actors = Run{}, nil, newActorIndex()
		petOwners = map[string]string{}
		initialized, ended = false, false
		seenEnds = map[int64]bool{}
		anchor, position = "start", 0
	}
	// A header inside an instance (a /reload or relog) is a pending exit at
	// the header. Its lines up to the next zone line are held: a return to
	// the same instance within ReentryGapMs drops them and continues the run;
	// anything else ends the run at the header (never before a line the run
	// read, see flush) and reads them as before.
	var held []heldEvent
	// The zone line back into the instance joins only the same raid: it is
	// held with the lines after it (rejoin) until one names a player the
	// run's lines named (roster, whoever logs: a relog to an alt keeps the
	// others). A line names the players it sources, takes or describes (a
	// combatant line, a death), and the owner of a pet it names (petOwners).
	// When the first pull_gap_ms of lines naming players names only others,
	// or the next zone line (other than one back into the same instance,
	// TestReloadRepeatedSameInstanceZoneLineKeepsWaiting), header or the
	// log's end comes first, nothing
	// confirmed the same raid: it is another session and the run ends at
	// the header (TestReloadWithOtherRosterSplits,
	// TestReloadWithPetOnlyStrangerSplits, TestReloadIdleDoubleReloadJoinsOnRoster,
	// TestReloadWithSharedRosterJoins, TestReloadConfirmedByRunPlayersPet).
	roster := map[string]bool{}
	rejoin, stranger := false, false
	var strangerMs int64
	// owner resolves a unit through petOwners to the player owning it, or
	// "" (cycle-safe).
	owner := func(id string) string {
		for seen := map[string]bool{}; id != "" && !player(id) && !seen[id]; {
			seen[id] = true
			id = petOwners[id]
		}
		if player(id) {
			return id
		}
		return ""
	}
	// names gives the players e names ("" where none).
	names := func(e model.Event) (ids [3]string) {
		for i, id := range [3]string{e.Src.ID, e.Dst.ID, infoPlayer(e)} {
			ids[i] = owner(id)
		}
		return ids
	}
	// Every join (a zone return, a header pause, an encounter entry) needs a
	// line at or after the one it continues: an earlier clock (concatenated
	// logs, a clock set back) is never within the gap. Held lines are not
	// bounded below: a client writes lines it buffered before a /reload
	// after the header, with their earlier clock.
	withinGap := func(from, at int64) bool { return at >= from && at-from < p.ReentryGapMs }
	var step func(e model.Event, death int) error
	splitAtHeader := func() error {
		flush(exitMs, true) // while headerPending: the header's end, see flush
		headerPending = false
		r.InstanceName = ""
		inferred, pullEntry = false, false
		instance, difficulty, enabled, knownZone = 0, 0, true, false
		replay := held
		held = nil
		for _, h := range replay {
			if err := step(h.e, h.death); err != nil {
				return err
			}
		}
		return nil
	}
	confirm := func(join bool) error {
		rejoin, stranger = false, false
		if !join {
			return splitAtHeader()
		}
		headerPending = false
		replay := held // the zone line first: it continues the run
		held = nil
		for _, h := range replay {
			if err := step(h.e, h.death); err != nil {
				return err
			}
		}
		return nil
	}
	step = func(e model.Event, death int) error {
		if e.InfoUnit != "" && !player(e.InfoUnit) {
			// The owner the block names replaces a stale one: the zero GUID
			// or an NPC resolves to nobody
			// (TestReloadPetOwnerClearedByNonPlayerOwner), a pet owned by a
			// player to that player (TestAProvenPetOwnersKeepSecondBoss).
			petOwners[e.InfoUnit] = e.InfoOwnerID
		}
		if e.Kind == model.Summon && e.Dst.ID != "" && !player(e.Dst.ID) {
			petOwners[e.Dst.ID] = e.Src.ID
		}
		if rejoin {
			var err error
			zone := e.Kind == model.ZoneChange && e.Zone != nil
			// A repeated zone line back into the same instance (an idle
			// /reload writes it twice) names nobody and decides nothing.
			again := zone && e.Zone.InstanceID == instance
			ids := names(e)
			switch {
			case roster[ids[0]] || roster[ids[1]] || roster[ids[2]]: // the same raid
				err = confirm(true)
			case zone && !again && e.Zone.InstanceID != 0 && e.Zone.Difficulty != 0 ||
				e.Kind == model.Header && !sameLogFormat(header, e.Raw) ||
				stranger && e.TimeMs-strangerMs > p.PullGapMs:
				// Another instance, a changed format or only strangers
				// fighting: another session. An idle header or a trip to
				// the open world keeps waiting; once confirmed, the held
				// lines replay under the usual header and re-entry rules
				// (TestAIdleBoundariesKeepEarlierTrashDeath,
				// TestReloadChangedFormatHeaderSplits).
				err = confirm(false)
			default:
				// Only combat starts the stranger window; a sighting
				// (a cast, a combatant line, a death) does not
				// (TestANonCombatSightingsKeepEarlierTrashDeath).
				if !stranger && combat(e) && ids != [3]string{} {
					stranger, strangerMs = true, e.TimeMs
				}
				held = append(held, heldEvent{e, death})
				return nil
			}
			if err != nil {
				return err
			}
		}
		if headerPending {
			zone := e.Kind == model.ZoneChange && e.Zone != nil
			switch {
			case zone && e.Zone.InstanceID == instance && e.Zone.Difficulty != 0 && withinGap(exitMs, e.TimeMs):
				rejoin, held = true, []heldEvent{{e, death}} // see roster
				return nil
			case zone, e.Kind == model.Header, e.Kind == model.EncounterStart, e.Kind == model.EncounterEnd, combat(e), e.TimeMs-exitMs >= p.ReentryGapMs:
				if err := splitAtHeader(); err != nil {
					return err
				}
			default:
				held = append(held, heldEvent{e, death})
				return nil
			}
		}
		if e.Kind == model.Header {
			// A header is a new session when it comes ReentryGapMs or more
			// after the run's last line, or before it: that never continues
			// the run. The last line is the last one the run read (lastMs),
			// a zone line back into or within the instance included; outside
			// and held lines are not the run's.
			if initialized && enabled && knownZone && instance != 0 && difficulty != 0 && withinGap(lastMs, e.TimeMs) && sameLogFormat(header, e.Raw) {
				if f != nil && !f.Boss && e.TimeMs-lastCombat <= p.PullGapMs {
					f.Partial = true // cut by the header, as a header flush marks it
				}
				finish() // a fight never spans a header
				pendingExit, exitMs, headerPending, enabled = true, e.TimeMs, true, false
				header = e.Raw
				return nil
			}
			if !initialized {
				// The next run read no line yet, so flush has no run to end
				// and clears nothing. (A run that did needs them for its last
				// pull; flush clears them after it.)
				prep.dropHanded()
			}
			flush(e.TimeMs, true)
			header = e.Raw
			r.InstanceName = ""
			inferred, pullEntry = false, false
			instance, difficulty, enabled, knownZone = 0, 0, true, false
			return nil
		}
		if e.Kind == model.ZoneChange && e.Zone != nil {
			next := e.Zone.InstanceID
			// The open world: instance 0 in older logs, its map id with
			// difficulty 0 in newer ones. Instances always have a difficulty.
			outdoor := next == 0 || e.Zone.Difficulty == 0
			if !enabled && knownZone && outdoor {
				return nil // repeated outside zones do not restart the re-entry clock
			}
			if pendingExit && next == instance && withinGap(exitMs, e.TimeMs) {
				pendingExit, enabled = false, true
				pullEntry = false // the return's zone line names the run's map
				clear(outside)
				r.InstanceName = runName(r.InstanceName, e.Zone.Name)
				r.LastOffset, r.LastLen = e.Offset, e.Len // the run goes on
				lastMs, latestMs = e.TimeMs, max(latestMs, e.TimeMs)
				chainMs = max(chainMs, e.TimeMs) // the return restarts the chain
				return nil
			}
			if enabled && knownZone && next == instance {
				pullEntry = false // this zone line names the run's map
				r.InstanceName = runName(r.InstanceName, e.Zone.Name)
				if initialized {
					r.LastOffset, r.LastLen = e.Offset, e.Len
					lastMs = e.TimeMs
				}
				return nil
			}
			// Leaving for outside: instance 0 from anywhere, or an open-world
			// map from an instance (one with a difficulty, or inferred). An
			// open-world map read from a header's unknown zone is collected
			// as its own instance, as before.
			leaving := next == 0 || outdoor && instance != 0 && !(knownZone && difficulty == 0)
			if enabled && instance != 0 && leaving && initialized {
				pendingExit, exitMs, exitMap = true, e.TimeMs, next
				r.LastOffset, r.LastLen = e.Offset, e.Len
				finish() // re-entry joins runs, never fights across an exit
			} else {
				flush(e.TimeMs, false)
				instance, difficulty = next, e.Zone.Difficulty
				r.InstanceName = runName("", e.Zone.Name)
				pullEntry = false // a zone line names this run's map
			}
			knownZone = true
			enabled = !leaving
			return nil
		}
		// Some logs write no zone line back into an instance: outside, a
		// boss pull naming an instance (one with a difficulty) enters it.
		// The instance just left, within ReentryGapMs, continues its run as
		// a zone return would, unless the exit named the run's own id as the
		// open world (difficulty 0): then the run was outdoors (a world boss
		// inferred it) and a pull there is no return. (A header's pause is
		// never pending here: any pull ends it first.) Any other instance's
		// pull opens a new run only when instances.json lists it: an outdoor
		// boss can name a map id with a difficulty, and no zone line need
		// show that map first. The listing is asked at size 0: a pull's
		// reported size is no group evidence (ten members acting on a pull
		// reporting 5 are a raid), so any listed pull opens the run and the
		// run guard in flush decides its kind from the largest admission group.
		// Lines before the pull stay outside.
		if enabled && pullEntry && e.Kind == model.EncounterStart && e.Enc != nil && e.Enc.InstanceID.Present && e.Enc.InstanceID.V != instance {
			// A run no zone line names has one map, its first pull's. A pull
			// on any other map (listed or not, map 0 included) ends it, and is
			// then read below as if the run were not in the log: outside after
			// an open-world zone line, else as the first pull after a header.
			// The run ends at its own last line, as the log would end there:
			// the worker's trimmed copy reads a trailing trash pull cut
			// (partial), and the source must too. No exit was read, so every
			// buff a player put on himself stays seen.
			keepPrep = true
			flush(lastMs, true)
			keepPrep = false
			r.InstanceName = ""
			instance, difficulty, inferred, pullEntry = 0, 0, false, false
			enabled = !knownZone
		}
		if !enabled && e.Kind == model.EncounterStart && e.Enc != nil && e.Enc.InstanceID.Present && e.Enc.InstanceID.V != 0 && e.Enc.Difficulty != 0 {
			_, listed := p.InstanceKind(e.Enc.InstanceID.V, 0)
			if pendingExit && e.Enc.InstanceID.V == instance && exitMap != instance && withinGap(exitMs, e.TimeMs) {
				clear(outside)
				chainMs = max(chainMs, e.TimeMs) // the return restarts the chain
				pendingExit, enabled = false, true
			} else if listed {
				flush(e.TimeMs, false)
				instance, difficulty = e.Enc.InstanceID.V, e.Enc.Difficulty
				r.InstanceName = "" // no zone line names it
				inferred, enabled = true, true
				pullEntry = true
			} else {
				result.UnlistedInstancePulls++
			}
		}
		if !enabled {
			prep.observe(e, p.PrepAuraCategories)
			if pendingExit {
				outside.observe(e, p.PrepAuraCategories)
			}
			return nil
		}
		if !knownZone && !inferred && e.Kind == model.EncounterStart && e.Enc != nil && e.Enc.InstanceID.Present {
			// The encounter's difficulty too, as its zone line would give:
			// with difficulty 0 a later open-world exit reads as the
			// outdoor-map run above and splits the run.
			instance, difficulty = e.Enc.InstanceID.V, e.Enc.Difficulty
			inferred = true
			pullEntry = true // no zone line names this run, listed map or not
		}
		if !initialized {
			r.StartMs, r.OffsetH, initialized, latestMs = e.TimeMs, e.OffsetH, true, e.TimeMs
			r.PrepSeed = prep.lines()
			seedOwner = prep.owners()
			trustedMs, chainMs, unvouchedMs = e.TimeMs, e.TimeMs, 0
			roster = map[string]bool{}
			buffsOnly = true
		}
		r.LastOffset, r.LastLen = e.Offset, e.Len
		start := e.Kind == model.EncounterStart && e.Enc != nil
		stop := e.Kind == model.EncounterEnd && e.Enc != nil
		if start {
			delete(seenEnds, e.Enc.ID)
		}
		if stop {
			if seenEnds[e.Enc.ID] {
				r.DuplicateEncounterEnds++
				return nil
			}
			seenEnds[e.Enc.ID] = true
		}
		// The chain's clock before this line (see trustedMs).
		corroborated := max(trustedMs, chainMs)
		clock := max(lastMs, latestMs) // the run's clock before this line
		lastMs = e.TimeMs
		for _, id := range names(e) {
			if id != "" {
				roster[id] = true
			}
		}
		actors.observe(e)
		actors.observeClass(e, p)
		if start {
			finish()
		}
		if f != nil && ended && e.TimeMs-encounterEndMs > p.TailMs {
			finish()
		}
		if f != nil && !f.Boss && e.TimeMs-lastCombat > p.PullGapMs {
			finish()
		}
		if start {
			f = &model.Fight{Boss: true, EncounterID: e.Enc.ID, Name: e.Enc.Name, InstanceID: e.Enc.InstanceID.V, DifficultyID: e.Enc.Difficulty, GroupSize: int(e.Enc.GroupSize), StartMs: e.TimeMs}
			afterBuffs = buffsOnly
		}
		buffsOnly = buffsOnly && opensBuff(e, p.PrepAuraCategories)
		if stop && f != nil && f.Boss && f.EncounterID == e.Enc.ID && e.Enc.FightMs.Present {
			clock = max(clock, f.StartMs+e.Enc.FightMs.V) // the END carries its fight's length
			// It corroborates the END only from a START that vouches for
			// it (see startChained), and only when START plus that length
			// is at most PullGapMs after the END's stamp: a START stamped
			// late would otherwise vouch for a spiked END
			// (TestSpikedStartDoesNotCorroborateEnd,
			// TestStartEndAgreementBoundary).
			if bound := f.StartMs + e.Enc.FightMs.V; bound-e.TimeMs <= p.PullGapMs {
				if startChained || startSeen && !startSpiked {
					corroborated = max(corroborated, bound)
				} else if !startSpiked {
					if afterBuffs {
						buffsBound = bound
						bound = min(bound, max(f.EndMs, e.TimeMs))
					}
					unvouchedMs = max(unvouchedMs, bound)
				}
			}
		}
		if stop && (f == nil || !f.Boss || f.EncounterID != e.Enc.ID) {
			finish()
			if len(r.Fights) == 0 {
				r.Partial = true
			}
			f = &model.Fight{Boss: true, Partial: true, EncounterID: e.Enc.ID, Name: e.Enc.Name, InstanceID: e.Enc.InstanceID.V, DifficultyID: e.Enc.Difficulty, GroupSize: int(e.Enc.GroupSize), StartMs: e.TimeMs}
		}
		if f == nil && combat(e) {
			partial := len(r.Fights) == 0 && e.TimeMs-r.StartMs <= p.PullGapMs
			// Unnamed until its owners are known (finish and the run end
			// name it), so a too-large refusal words a trash pull by its
			// start only.
			f = &model.Fight{StartMs: e.TimeMs, InstanceID: instance, DifficultyID: difficulty, Partial: partial}
			if partial {
				r.Partial = true
			}
		}
		chained := e.TimeMs-corroborated <= p.PullGapMs
		switch {
		case start:
			startChained, startSeen, startSpiked = chained, false, false
		case f == nil: // no fight, so no START to check
		case e.TimeMs < corroborated-p.PullGapMs:
			// Earlier than the chain too: this line may be the spiked one,
			// so it shows nothing about the START
			// (TestBClockRetainsOrRefuses, TestOffChainStartBoundaries).
		case e.TimeMs < f.StartMs-p.PullGapMs:
			startSpiked = true
		case chained: // within PullGapMs of the clock before an off-chain START, so of the START too
			startSeen = true
		}
		if f != nil || death >= 0 { // a fight line or a player death
			if latestMs-e.TimeMs > p.PullGapMs {
				latestMs = e.TimeMs // the clock came back: the lines past it were a spike
				// A line the chain reaches (a boss END its START and fight
				// length corroborate) is still corroborated
				// (TestEndAfterSpikedLinesKeepsCorroboratedClock).
				if chained {
					trustedMs = max(trustedMs, e.TimeMs)
				}
			} else if e.TimeMs-clock <= p.PullGapMs {
				latestMs = max(latestMs, e.TimeMs)
				if chained {
					trustedMs = max(trustedMs, e.TimeMs)
				}
			}
		}
		if chained {
			chainMs = max(chainMs, e.TimeMs)
		}
		if f == nil {
			prep.observe(e, p.PrepAuraCategories)
			return nil
		}
		if p.MaxFightBytes > 0 && len(f.Events) > 0 && e.Offset+e.Len-f.Events[0].Offset > p.MaxFightBytes {
			return &FightTooLargeError{StartMs: f.StartMs, Name: f.Name, Limit: p.MaxFightBytes}
		}
		f.Events = append(f.Events, e)
		if ended && buffsBound > 0 { // a line of the boss's tail
			unvouchedMs = max(unvouchedMs, min(buffsBound, e.TimeMs))
		}
		if death >= 0 {
			playerDeaths[death].inFight = true
		}
		if !ended {
			f.EndMs = max(f.StartMs, f.EndMs, e.TimeMs)
		}
		if combat(e) {
			lastCombat = e.TimeMs
		}
		if e.Kind == model.CombatantInfo && e.Info != nil {
			f.Combatants = append(f.Combatants, *e.Info)
		}
		if stop {
			// The END marker owns the tail; an earlier clock spike must not
			// extend it. Clamp display bounds only when END predates START.
			encounterEndMs = e.TimeMs
			f.EndMs = max(f.StartMs, encounterEndMs)
			f.Success, f.DurationMs = e.Enc.Success, e.Enc.FightMs
			ended = true
		}
		return nil
	}
	for e := range events {
		if err := p.stream.failed(); err != nil {
			return Result{}, err
		}
		death := -1
		if e.IsDeath() && player(e.Dst.ID) {
			playerDeaths = append(playerDeaths, playerDeathPosition{at: e.TimeMs})
			death = len(playerDeaths) - 1
		}
		if err := step(e, death); err != nil {
			return Result{}, err
		}
	}
	if rejoin { // the log ends while a rejoin is held: nothing confirmed it
		if err := confirm(false); err != nil {
			return Result{}, err
		}
	}
	flush(lastMs, true)
	if err := p.stream.failed(); err != nil {
		return Result{}, err
	}
	result.countPlayerDeaths(playerDeaths)
	return result, nil
}

// heldEvent is a line read while a header waits for its zone line, with its
// index in the player-death list (-1 when it is none).
type heldEvent struct {
	e     model.Event
	death int
}

func infoPlayer(e model.Event) string {
	if e.Info == nil {
		return ""
	}
	return e.Info.PlayerID
}

// runName is the night file's raid.name rule (Run.InstanceName; the night
// listing, pipeline Page.Title, reads it only for an id not configured): the
// last zone name the log wrote for the run's instance id. The game can write a
// placeholder name and correct it a moment later with the same id; a line
// back into the instance (a repeat or an accepted return) carries the newer
// name. A line without a name (empty, or a bare nil token) keeps the one
// before. Another instance id never reaches here: it opens its own run.
func runName(current, logged string) string {
	if logged == "" || logged == "nil" {
		return current
	}
	return logged
}

// pullName names a trash pull after its first NPC: the first Creature- or
// Vehicle- unit with a name, target before source, in line order. A player,
// a Pet- unit, a unit a player controls (flag 0x100: totems, guardians,
// mind control), one a player owns and an unowned pet or guardian never name
// a pull; with no NPC the name is empty and the night file writes its
// existing fallback. owners and unowned are the fight's projection; the run
// end calls it again with the final ones, so every read mode agrees.
// unowned is sorted (project sorts it), so each candidate is a binary
// search, not a scan: a pull with thousands of unowned guardians would
// otherwise cost candidates x guardians (TestPullNameStaysFastAt16kGuardians).
func pullName(candidates []model.Actor, owners map[string]string, unowned []string) string {
	for _, a := range candidates {
		if !player(owners[a.ID]) && !sortedContains(unowned, a.ID) {
			return a.Name
		}
	}
	return ""
}

// sortedContains reports whether the ascending list ids holds id.
func sortedContains(ids []string, id string) bool {
	i := sort.Search(len(ids), func(i int) bool { return ids[i] >= id })
	return i < len(ids) && ids[i] == id
}

// nameCandidates keeps, per unit, its first line that passes pullName's
// line-local checks, in line order: compact evidence that outlives the
// fight's released events. Ownership depends only on the unit id and is
// checked later against the run's final facts, so the first candidate that
// passes it is the unit a scan of every line would find.
func nameCandidates(events []model.Event) []model.Actor {
	var out []model.Actor
	seen := map[string]bool{}
	for _, e := range events {
		for _, a := range [2]model.Actor{e.Dst, e.Src} {
			if seen[a.ID] || !creature(a.ID) || a.Name == "" || a.Flags&0x100 != 0 || player(a.OwnerID) {
				continue
			}
			seen[a.ID] = true
			out = append(out, model.Actor{ID: a.ID, Name: a.Name})
		}
	}
	return out
}

func combat(e model.Event) bool {
	return e.Kind == model.Damage || e.Kind == model.Missed || e.Kind == model.Interrupt || e.Kind == model.Dispel
}

func validate(p Params) error {
	if p.PullGapMs < 0 || p.TailMs < 0 || p.LowConfidenceFightMs < 0 || p.ReentryGapMs <= 0 || p.InstanceKind == nil || p.BossUnitSelection != "highest_max_health_damaged_creature" {
		return errors.New("fights: invalid window, instance classifier or boss selection")
	}
	if p.TankMinUnitHoldSwings <= 0 {
		return errors.New("fights: invalid unit hold")
	}
	for _, ratio := range []float64{p.TankMinMeleeDamageShare, p.TankMinBossSwingShare, p.TankMinTopRatio} {
		if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 || ratio > 1 {
			return errors.New("fights: invalid tank ratio")
		}
	}
	if math.IsNaN(p.HealerMinHealingDamageRatio) || math.IsInf(p.HealerMinHealingDamageRatio, 0) || p.HealerMinHealingDamageRatio < 0 {
		return errors.New("fights: invalid role ratio")
	}
	return nil
}

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func number(v int64) string  { return strconv.FormatInt(v, 10) }
func bossText(f model.Fight) string {
	fields := []string{"boss", number(f.InstanceID), number(f.EncounterID), number(f.DifficultyID), number(int64(f.GroupSize)), optional(f.Success), optional(f.DurationMs)}
	ids := make(map[string]bool)
	for _, c := range f.Combatants {
		ids[c.PlayerID] = true
	}
	players := make([]string, 0, len(ids))
	for id := range ids {
		players = append(players, id)
	}
	sort.Strings(players)
	return strings.Join(append(fields, players...), "\n")
}
func optional(n model.Opt) string {
	if !n.Present {
		return "unknown"
	}
	return number(n.V)
}
func nightID(fs []model.Fight) string {
	var ids []string
	for _, f := range fs {
		if f.Boss && !f.Partial {
			ids = append(ids, f.ID)
		}
	}
	sort.Strings(ids)
	return digest(strings.Join(ids, "\n"))
}
