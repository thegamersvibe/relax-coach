package pipeline

// buiden-proxy repro (PR #198): an officer switch that only changes the
// avoidable SCORING charge must not hide the raid summary's death-review
// line. Deaths are still classified avoidable and charged (the section
// cannot reclassify a death), yet the "<ability> was the killing blow in N
// boss-pull deaths; N of them classified avoidable and charged" line is keyed
// on the raid-wide avoidable list, which the scorer now leaves empty for an
// excluded ability.

import (
	"encoding/json"
	"io/fs"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func proxy198Config(t *testing.T, section string) cfg.Config {
	t.Helper()
	return hostedConfigFS(t, os.DirFS("../../../../rules/raid"), section)
}

// hostedConfigFS loads the officer test document, its avoidable section
// replaced by section (kept when empty), over the rules in files.
func hostedConfigFS(t *testing.T, files fs.FS, section string) cfg.Config {
	t.Helper()
	raw, err := os.ReadFile("../cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if section != "" {
		doc["avoidable"] = json.RawMessage(section)
	}
	if raw, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	c, err := cfg.LoadHostedFS(files, raw)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

func proxy198WaterFight() model.Fight {
	boss := mt.Creature("Gharalis the Abyssal", 250075)
	start, end := mt.Encounter(model.Encounter{ID: 3345, GroupSize: 10, InstanceID: model.Some(2981), Success: model.Some(0), FightMs: model.Some(60000)}, 100000, 160000)
	b := mt.NewFight("pull-1", *end.Enc, start, end).BossUnits(boss)
	a, o := mt.Player("Alia-Stone-PvP-EU"), mt.Player("Bram-Oak-Hill-PvP-EU")
	b.Players(a).Role(a, "dps").Players(o).Role(o, "dps")
	f := b.Build()
	f.InstanceID = 2981
	f.EncounterID = 3345
	for _, p := range f.Players {
		f.Events = append(f.Events, mt.At(110000).Src(p).Dst(boss).Damage(6000, -1).Build(), model.Event{TimeMs: 110000, Kind: model.CastSuccess, Src: p})
	}
	hp := mt.At(101000).Src(a).Dst(a).Heal(1, 0).Build()
	hp.InfoUnit, hp.HPMax = a.ID, model.Some(100000)
	f.Events = append(f.Events, hp, mt.At(103000).Src(boss).Dst(a).Spell(1328846, "Boiling Water").Damage(30000, 0).Build())
	// Lines in log (time) order, as a real log writes them: an earlier stamp
	// after a later one is a backward clock step (cfg.Monotonic), which leaves
	// the fight unmeasured (#197).
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	return f
}

func proxy198Summary(t *testing.T, c cfg.Config) RaidSummaryView {
	t.Helper()
	f := proxy198WaterFight()
	scores := score.Score([]model.Fight{f}, nil, nil, c)
	avoid, ok := AdmittedRaidAvoidable(scores, map[string]model.Fight{f.ID: f}, c)
	if !ok {
		t.Fatal("1.8.0 rules: admitted keys are authoritative")
	}
	// The same death row under both configs: the officer section cannot
	// reclassify it, so it stays "classified avoidable and charged".
	death := DeathView{Fight: "Gharalis the Abyssal", Player: "Alia", KilledBy: "Boiling Water", Cause: model.CauseAvoidable}
	return RaidSummary(RaidSummaryInput{Deaths: []DeathView{death}, Avoid: avoid, Labelled: true, Encounters: []int64{3345}})
}

func hasKillingBlowLine(s RaidSummaryView) bool {
	for _, l := range s.Avoidable {
		if strings.HasPrefix(l, "Boiling Water was the killing blow") {
			return true
		}
	}
	return false
}

func TestProxy198OfficerOffKeepsKillingBlowDeathReview(t *testing.T) {
	builtIn := proxy198Summary(t, proxy198Config(t, ""))
	if !hasKillingBlowLine(builtIn) {
		t.Fatalf("control: built-in policy shows the killing-blow line, got %q", builtIn.Avoidable)
	}
	for _, section := range []string{
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[],"progressBosses":[3345]}`,
		`{"enabled":false,"abilities":[],"progressBosses":[]}`,
	} {
		got := proxy198Summary(t, proxy198Config(t, section))
		if !hasKillingBlowLine(got) {
			t.Errorf("officer scoring switch %s hid the death-review line (death still classified avoidable and charged); summary: %q", section, got.Avoidable)
		}
	}
}
