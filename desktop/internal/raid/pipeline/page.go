package pipeline

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/compare"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Page projection plus separately encoded canonical bytes. EXPLAIN lines are
// also published as optional text; display values never become score input.
type Page struct {
	BrowsePacks                                             []upload.PackInput `json:"-"`
	BrowseError                                             string
	NightFile                                               result.File
	NoBossNight                                             string // legacy basename, only for page saving and exact sidecar cleanup
	SavedNight, SavedPage, SaveError                        string
	LocalPageName, NightFileError                           string
	Parsed                                                  logfmt.ParseReport
	PrepSkipped                                             map[string]int
	Comparison                                              *compare.Report
	ComparisonError                                         string
	OutsideRuns, MissingPulls                               int64
	UnlistedInstancePulls                                   int64 `json:",omitempty"` // file-wide diagnostic, see fights.Result
	ClassAmbiguousPlayers, ClassDisagreements               int
	TalentRejectedSnapshots                                 int
	Deaths                                                  []DeathView
	Wipes                                                   []WipeView
	NotEngaged                                              []NotEngagedView `json:",omitempty"`
	Summary                                                 *RaidSummaryView `json:",omitempty"` // EXPLAIN raid summary (raid only) // scoring 1.8.0 dropped boss wipes (raid only)
	Excluded                                                int
	Unmatched                                               []model.PrepReport
	Warnings                                                []string
	Title, Date, Logger, Duration, ConfigVersion, LogStatus string
	RulesRefused                                            string `json:",omitempty"` // set only after a refused rules download
	NonRaidLabel                                            string
	Dungeon                                                 bool
	Bosses, WipePulls, Kills, Trash, PrepPlayers, Players   int
	Ranked, Provisional, Unscored                           []PlayerView
	// Source is the digest and length of the bytes this page was scored from
	// (ReadPagesSelected: every byte both passes read, which must match).
	Source model.Source `json:"-"`
	// RefusedBossNight: the night file was refused and the run has a complete
	// boss pull. A visit without one can be refused too: Encode checks the
	// roster before it looks for a boss.
	RefusedBossNight bool `json:"-"`
	kind             model.RunKind
}

// NotEngagedView is a boss wipe left out of the scores because fewer than
// scoring.night.drop_wipe_observed_below of the players present acted in it.
type NotEngagedView struct {
	Fight, Duration   string
	Observed, Present int
}

type PlayerView struct {
	Key                           int
	Name, Role, Score, Rank       string
	Coverage                      int
	Fights                        []FightView
	NightParts                    []NightPartView
	NightReason                   string
	ExcludedParts, UnrankedReason string
	// NoRank replaces the Unranked line with a whole no-rank sentence
	// (RankStatus); empty for every other night.
	NoRank string `json:",omitempty"`
	Flags  []string
	// EXPLAIN (raid nights, display only): one line per part and the top
	// next-raid fixes, from the engine's parts, evidence and death rows.
	Why  []string `json:",omitempty"`
	Next []string `json:",omitempty"`
}

// Tenths formats a score in tenths, or absent when it was not measured.
func Tenths(v model.Opt, absent string) string {
	if !v.Present {
		return absent
	}
	return fmt.Sprintf("%d.%d", v.V/10, v.V%10)
}

// BuildPage builds one run's page from a one-pass read (every fight's events kept).
func BuildPage(run fights.Run, parsed logfmt.ParseReport, save []byte, c cfg.Config, o Options) (Page, error) {
	return BuildPageWithOfficer(run, parsed, save, c, o, "")
}

func BuildPageWithOfficer(run fights.Run, parsed logfmt.ParseReport, save []byte, c cfg.Config, o Options, officerPath string) (Page, error) {
	b := NewBuilder(run, func(i int) (int8, bool) {
		if len(run.Fights[i].Events) == 0 {
			return 0, false
		}
		return run.Fights[i].Events[0].OffsetH, true
	}, save, c, o)
	for _, f := range run.Fights {
		if err := b.Fight(f, run.EndMs); err != nil {
			return Page{}, err
		}
	}
	return b.Page(run, parsed, officerPath)
}

// Builder builds one run's page a fight at a time, so a streamed read
// can drop each fight's events once its deaths and scores are taken. It is
// seeded with the run's final fight metadata; Fight must then see each fight
// with its events in run order, and Page takes the run's final Result.
type Builder struct {
	breakdowns     map[string]result.Breakdown
	explain        map[string]result.Explanation // scoring-time lines shared by night and browse validation
	pack           *PackCapture
	p              Page
	c              cfg.Config
	o              Options
	kind           model.RunKind
	prep           PrepResult
	prepErr        error // reported by page, after every fight's deaths, as before
	classCasts     map[string][]string
	identityParams fights.Params
	night          *score.Night
	offsetH        func(int) (int8, bool)
	// The night file needs every fight's deaths and wipes for the whole run.
	deaths     []model.Death
	nightWipes []model.Wipe
	account    death.Account
	avoid      AvoidTally // EXPLAIN display tally, raid nights only
}

// meleeCellsReady is the tank survival switch (W3) the page's Why reads:
// always score.MeleeCellsReady, the switch the night is scored with; only a
// test turns it on, to see the Why lines the switch would show.
var meleeCellsReady = score.MeleeCellsReady

// NewBuilder seeds a run's builder. offsetH reports fight i's clock offset.
func NewBuilder(run fights.Run, offsetH func(int) (int8, bool), save []byte, c cfg.Config, o Options) *Builder {
	c = c.ForRun(run.FirstPull())
	b := &Builder{c: c, o: o, kind: run.Kind, offsetH: offsetH}
	b.prep, b.prepErr = Prep(save, run.Fights, offsetH)
	b.classCasts = run.ClassCasts
	b.identityParams = FightParams(c)
	b.identityParams.PrepClass = PrepClass(b.prep.Matched, c)
	if b.prepErr == nil {
		b.night = score.NewNight(run.Kind, run.Fights, b.prep.Reports, c)
		b.night.IncludeAbsorbEvidence(score.AbsorbsReaderReady)
		b.night.IncludeWarcraftLogsBaseline(score.WarcraftLogsReaderReady)
		b.night.IncludeMeleeCells(score.MeleeCellsReady)
	}
	return b
}

// Fight takes one fight's deaths and scores, with its events, in run order.
func (b *Builder) Fight(f model.Fight, runEndMs int64) error {
	fights.ResolveClasses(&f, b.classCasts, b.identityParams)
	p, c := &b.p, b.c
	if b.kind == model.RunRaid && len(f.Players) == 0 {
		return nil
	}
	if f.Boss {
		p.Bosses++
		if f.Success.Present && f.Success.V == 1 {
			p.Kills++
		}
		if f.Success.Present && f.Success.V == 0 {
			p.WipePulls++
		}
	} else {
		p.Trash++
	}
	ds, wipes, excluded, err := death.Review(f, runEndMs, c)
	if err != nil {
		return err
	}
	b.deaths = append(b.deaths, ds...)
	b.nightWipes = append(b.nightWipes, wipes...)
	rows := DeathRows(f, ds, c)
	p.Deaths = append(p.Deaths, rows...)
	p.Excluded += excluded
	b.account.Add(f, runEndMs)
	for _, wipe := range wipes {
		v := WipeView{Number: len(p.Wipes) + 1, Fight: f.Name, Duration: "unknown duration", fightID: f.ID}
		if f.DurationMs.Present {
			v.Duration = (time.Duration(f.DurationMs.V) * time.Millisecond).String()
		}
		if wipe.FirstDeath >= 0 && wipe.FirstDeath < len(rows) {
			v.First = rows[wipe.FirstDeath]
			v.HasFirst = true
		}
		if c.Scoring.Death.SummaryWindowMs != nil {
			v.Window = (time.Duration(*c.Scoring.Death.SummaryWindowMs) * time.Millisecond).String()
		}
		for _, i := range wipe.Following {
			v.Following = append(v.Following, rows[i])
		}
		p.Wipes = append(p.Wipes, v)
	}
	if b.kind == model.RunRaid {
		b.avoid.Add(f, c)
	}
	if b.night != nil {
		// Scoring counts only deaths carrying this fight's ID.
		b.night.Fight(f, ds)
	}
	b.pack.Add(f)
	return nil
}

// Page takes the run's final Result and returns its page with the night file
// and, when a pack capture is on, the browse packs.
func (b *Builder) Page(run fights.Run, parsed logfmt.ParseReport, officerPath string) (Page, error) {
	if b.prepErr != nil {
		return Page{}, b.prepErr
	}
	c, p := b.c, b.p
	run.Fights = append([]model.Fight(nil), run.Fights...)
	p.ClassAmbiguousPlayers = run.ClassAmbiguousPlayers
	p.TalentRejectedSnapshots = run.TalentRejectedSnapshots
	p.ClassDisagreements = fights.ResolveRunClasses(run.Fights, b.classCasts, b.identityParams)
	p.Parsed, p.Title, p.Date, p.Logger = parsed, fmt.Sprintf("Unlisted instance %d", run.InstanceID), time.UnixMilli(run.StartMs).UTC().Format("2 Jan 2006"), run.Logger.Name
	p.Duration, p.ConfigVersion, p.LogStatus = (time.Duration(run.EndMs-run.StartMs) * time.Millisecond).String(), c.ConfigVersion(), "complete"
	if b.o.RulesLine != nil {
		p.RulesRefused = b.o.RulesLine(c)
	}
	roster := (result.Input{Kind: run.Kind, Fights: run.Fights, Roster: run.Roster}).NightRoster()
	p.Dungeon, p.Players = run.Kind == model.RunDungeon, len(roster)
	p.kind = run.Kind
	if run.Kind == model.RunRaid {
		names := map[string]bool{}
		for _, a := range roster {
			names[a.Name] = true
		}
		p.Deaths = nil
		for _, d := range b.p.Deaths {
			if names[d.Player] {
				p.Deaths = append(p.Deaths, d)
			}
		}
	}
	if run.Kind == model.RunDungeon {
		p.NonRaidLabel = "Dungeon run"
	} else if run.Kind != model.RunRaid {
		p.NonRaidLabel = "Unlisted instance run"
	}
	// The listing shows the configured name of the instance id. An id that is
	// not configured keeps the log's text (run.InstanceName, the last area it
	// named), then the id. Display only: the night file keeps the log's text.
	// A listed map keeps its name whatever the run's size: a small group's run
	// of a listed raid is no raid (its kind and NonRaidLabel say so), but its
	// map is not unlisted.
	if run.InstanceName != "" {
		p.Title = run.InstanceName
	}
	for _, i := range c.Instances.Instances {
		if i.ID == run.InstanceID {
			p.Title = i.Name
		}
	}
	if run.Partial {
		p.LogStatus = "partial"
	}
	for _, n := range parsed.Skipped {
		if n > 0 {
			p.LogStatus = "incomplete: skipped log lines"
		}
	}
	prep := b.prep
	prep.Scores = b.night.Result()
	p.NotEngaged = notEngagedViews(run.Fights, b.night.Dropped())
	var err error
	if run.Kind != model.RunUnknown {
		// Retain the scorer's publication guard at the application/writer boundary.
		if err := score.Validate(prep.Scores); err != nil {
			return Page{}, err
		}
		b.explain, b.breakdowns, err = NightExplanations(run, prep.Scores, p.Deaths, b.avoid, b.night.Dropped(), c, result.BreakdownReady, b.night.Cost)
		if err != nil {
			return Page{}, err
		}
		p.NightFile, err = result.Encode(b.ResultInput(run))
		if err == nil && run.AmbiguousClock {
			// A boss pulled after a quiet stretch and a clock spike read the
			// same here: publishing could drop a death or count one twice.
			p.NightFile, err = result.File{}, errAmbiguousClock
		}
		if err == nil && !b.account.Settled(run.LostDeaths) {
			p.NightFile, err = result.File{}, errDeathsUnsettled
		}
		if errors.Is(err, result.ErrNoBossFight) {
			p.NoBossNight = NoBossNightName(run)
		} else if err != nil {
			// Publication metadata is stricter than local viewing. Keep the
			// scored page, but neither publish nor clean up a night file.
			p.LocalPageName = NoBossNightName(run)
			p.NightFileError = "Night file not saved: " + err.Error()
			_, p.RefusedBossNight = result.NightID(run.Kind, run.Fights)
		}
	} else if kind, listed := runListing(c, run); listed && kind == model.RunRaid {
		// A listed raid without an admitted boss stays unknown in 1.9.2.
		// Saving its local notice must not change that admission or its scores.
		complete := false
		for _, f := range run.Fights {
			complete = complete || f.Boss && !f.Partial
		}
		if !complete {
			p.NoBossNight = NoBossNightName(run)
		}
	}
	b.buildPacks(&p, run)
	if officerPath != "" {
		report, err := b.compare(officerPath, prep.Scores, run, c)
		if err != nil {
			p.ComparisonError = err.Error()
		} else {
			p.Comparison = &report
		}
	}
	p.PrepPlayers = len(prep.Matched)
	p.PrepSkipped = prep.Diagnostics.Skipped
	p.Unmatched = prep.Unmatched
	p.Warnings = prep.Diagnostics.Warnings
	explain := run.Kind == model.RunRaid
	// Counted pulls only: a boss wipe left out of the scores (not engaged)
	// adds no hit or death to any summary or player line.
	var dropped []model.DroppedPull
	if b.night != nil {
		dropped = b.night.Dropped()
	}
	countedAvoid := b.avoid.Without(dropped)
	fightsByID := map[string]model.Fight{}
	if explain {
		var encounters []int64
		for _, f := range run.Fights {
			fightsByID[f.ID] = f
			if f.Boss {
				encounters = append(encounters, f.EncounterID)
			}
		}
		// The raid-wide list applies each player's night-role exclusion, as
		// his own line does.
		nightRoles := map[string]string{}
		for _, ns := range prep.Scores {
			if sum, err := score.NightRoleParts(run.Kind, run.Fights, ns, c); err == nil {
				nightRoles[ns.PlayerID] = sum.Role
			}
		}
		avoid := RaidAvoidable(countedAvoid, nightRoles)
		if admitted, ok := AdmittedRaidAvoidable(prep.Scores, fightsByID, c); ok {
			avoid = admitted // the avoidable PR's admitted hits, not the flat tally
		}
		s := RaidSummary(RaidSummaryInput{Wipes: p.Wipes, Deaths: countedDeaths(p.Deaths, dropped), Avoid: avoid, Labelled: countedAvoid.Labelled, Encounters: encounters, Dropped: b.night.Dropped()})
		if len(s.WipeCauses)+len(s.Avoidable)+len(s.KillsDiffer)+len(s.Usage) > 0 {
			p.Summary = &s // no lines: no empty summary card
		}
	}
	byID := map[string]model.NightScore{}
	// Score has already admitted each fight; a non-raid label must not hide
	// eligible trash evidence. Ranking remains governed by the run kind below.
	for _, s := range prep.Scores {
		byID[s.PlayerID] = s
	}
	// The player's own evidence reads the night score's contributing set
	// (Kills only leaves wipes and trash out of it too).
	mineSkips := playerEvidenceSkips(run.Kind, run.Fights, dropped, c)
	playerAvoid := b.avoid.Without(mineSkips)
	for i, a := range roster {
		s := byID[a.ID]
		summary, err := score.NightRoleParts(run.Kind, run.Fights, s, c)
		if err != nil {
			return Page{}, err
		}
		role := summary.Role
		if role == "" {
			role = "see fights"
		}
		if summary.Split {
			role = "split evenly"
		}
		row := PlayerView{Key: i, Name: a.Name, Role: role, Score: Tenths(s.Tenths, "not enough data"), Coverage: s.Coverage}
		row.ExcludedParts = strings.Join(s.ExcludedParts(), ", ")
		row.UnrankedReason, row.NoRank = RankStatus(s, run.Kind)
		row.NightParts, row.NightReason = NightParts(summary, c)
		row.Fights, row.Flags = PlayerEvidence(s, run.Fights, c)
		if explain {
			var mine []DeathView
			// His own deaths in counted boss pulls (no trash, no dropped pull).
			for _, d := range countedDeaths(p.Deaths, mineSkips) {
				if d.Player == a.Name && d.Fight != "trash" {
					mine = append(mine, d)
				}
			}
			row.Why, row.Next = raiderCard(run.Roster, ExplainInput{Night: s, Summary: summary, Fights: fightsByID, Deaths: mine, Avoidable: playerAvoid.Player[a.ID], AvoidRoles: playerAvoid.Roles, Config: c, RunKind: run.Kind, MeleeCells: meleeCellsReady, Swings: playerAvoid.Swings, dropped: dropped, Cost: func(m score.Mistake) model.Opt { return b.night.Cost(a.ID, m) }})
		}
		if !s.Tenths.Present {
			p.Unscored = append(p.Unscored, row)
		} else if s.Rank.Present && run.Kind == model.RunRaid {
			row.Rank = fmt.Sprint(s.Rank.V)
			p.Ranked = append(p.Ranked, row)
		} else if run.Kind == model.RunDungeon && float64(s.Coverage) >= c.Scoring.Confidence.MinCoverage*100 {
			p.Ranked = append(p.Ranked, row)
		} else {
			p.Provisional = append(p.Provisional, row)
		}
	}
	// The engine owns ranks. Sort by its numeric ranks, not formatted score text.
	sort.SliceStable(p.Ranked, func(i, j int) bool {
		a, b := p.Ranked[i], p.Ranked[j]
		sa, sb := byID[roster[a.Key].ID], byID[roster[b.Key].ID]
		if sa.Rank.V != sb.Rank.V {
			return sa.Rank.V < sb.Rank.V
		}
		return a.Name < b.Name
	})
	return p, nil
}

// ResultInput is the night-file input of the run this builder has seen.
// RankStatus is a night's no-rank display: the Unranked reason, or for a dps
// or healer night whose every candidate pull was form-unclear the whole
// sentence model.NoRankFormUnclear instead. Only a raid ranks; a dungeon or
// unlisted run shows neither.
func RankStatus(s model.NightScore, kind model.RunKind) (unranked, noRank string) {
	if kind != model.RunRaid {
		return "", ""
	}
	if s.OutputFormUnclearOnEveryPull() {
		return "", model.NoRankFormUnclear
	}
	return s.UnrankedReason, ""
}

// notEngagedViews names the dropped pulls in run order.
func notEngagedViews(all []model.Fight, dropped []model.DroppedPull) []NotEngagedView {
	names := map[string]string{}
	for _, f := range all {
		names[f.ID] = f.Name
	}
	var out []NotEngagedView
	for _, d := range dropped {
		v := NotEngagedView{Fight: names[d.FightID], Duration: "unknown duration", Observed: d.Observed, Present: d.Present}
		if d.DurationMs.Present {
			v.Duration = (time.Duration(d.DurationMs.V) * time.Millisecond).String()
		}
		out = append(out, v)
	}
	return out
}

func (b *Builder) ResultInput(run fights.Run) result.Input {
	loggers := []string{}
	if run.Logger.Name != "" {
		loggers = append(loggers, run.Logger.Name)
	}
	instance := model.Opt{}
	if run.InstanceID != 0 {
		instance = model.Some(run.InstanceID)
	}
	return result.Input{Explain: b.explain, IncludeBreakdown: result.BreakdownReady, Breakdowns: b.breakdowns, IncludeMana: result.ManaReaderReady, IncludeNightMode: result.NightModeReaderReady, IncludeSpecs: result.SpecsReaderReady, IncludeCoverageDetail: result.CoverageDetailReady, IncludePartReasons: result.PartReasonsReady, Kind: run.Kind, ConfigVersion: b.c.ConfigVersion(), NightMode: b.c.NightMode(), Build: run.Build, InstanceID: instance, Partial: run.Partial, Fights: b.encodeFights(run.Fights), Roster: run.Roster, Loggers: loggers, Scores: b.night.Result(), Deaths: b.deaths, Wipes: b.nightWipes, Source: run.Source, InstanceName: run.InstanceName, OffsetH: run.OffsetH}
}

// encodeFights gives each fight its own clock offset for the night file. A
// streamed run drops fight events, and the encoder reads a fight's offset from
// its first event, so a one-event stub carries the offset kept at index time.
func (b *Builder) encodeFights(fs []model.Fight) []model.Fight {
	out := make([]model.Fight, len(fs))
	copy(out, fs)
	for i := range out {
		if len(out[i].Events) > 0 || b.offsetH == nil {
			continue
		}
		if h, ok := b.offsetH(i); ok {
			out[i].Events = []model.Event{{OffsetH: h}}
		}
	}
	return out
}

// compare runs the caller's officer comparison; without one there is none.
func (b *Builder) compare(path string, scores []model.NightScore, run fights.Run, c cfg.Config) (compare.Report, error) {
	if b.o.Comparison == nil {
		return compare.Report{}, errors.New("officer comparison is unavailable")
	}
	return b.o.Comparison(path, scores, run, c)
}

// Deaths are the reviewed deaths of every fight seen so far, in fight order.
func (b *Builder) Deaths() []model.Death { return b.deaths }

// CapturePack turns on the browse-pack capture for this run; Close releases it.
func (b *Builder) CapturePack() { b.pack = packCaptureIn(b.o.TempDir) }

// Close releases the run's temporary pack storage.
func (b *Builder) Close() { b.pack.Close() }

// Kind is the run kind the fights layer assigned to this page's run.
func (p Page) Kind() model.RunKind { return p.kind }

// errAmbiguousClock refuses a run whose clock cannot be trusted (fights.Run
// AmbiguousClock).
var errAmbiguousClock = errors.New("the run's clock is ambiguous (a boss pulled after a quiet stretch reads like a clock spike), so a death could be lost or counted twice. " + refusedNightAdvice)

// errDeathsUnsettled refuses a run whose death lines don't add up
// (death.Account, fights.Run.LostDeaths).
var errDeathsUnsettled = errors.New("the log's death lines don't add up, so a death could be lost or counted twice. " + refusedNightAdvice)

// refusedNightAdvice is what an officer can do with such a night: the fault is
// in this one recording, and another raider's log of the raid has its own.
const refusedNightAdvice = "Ask another raider who logged this raid to upload their log."

// runListing is the run's instance kind at its largest group (the fights
// package's run decision): a small group's run of a listed raid reads as
// unlisted, so it gets no listed-raid notice.
func runListing(c cfg.Config, run fights.Run) (model.RunKind, bool) {
	var size int64
	for _, f := range run.Fights {
		size = max(size, f.AdmissionGroupSize())
	}
	return c.InstanceKind(run.InstanceID, size)
}
