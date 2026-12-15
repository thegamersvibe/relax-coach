package score_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// officerSections are officer policies that touch the Gharalis abilities:
// the water off, at weight 0 or halved, the carrier off, carrier and water off,
// the boss in progress, and every per-spell ability off (the carrier alone
// stays weighted).
var officerSections = []string{
	`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
	`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0}],"progressBosses":[]}`,
	`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`,
	`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1298630,"enabled":false}],"progressBosses":[]}`,
	`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1298630,"enabled":false},{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
	`{"enabled":true,"abilities":[],"progressBosses":[3345]}`,
	`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":false},{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`,
}

func officerKeys(counts map[string]int64) []string {
	var keys []string
	for k := range counts {
		if strings.HasPrefix(k, "officer_") {
			keys = append(keys, k)
		}
	}
	return keys
}

// #198 on #197: a fight with a backward clock step is unmeasured and writes
// no built-in per-ability count (#197: admission reads time differences the
// step makes meaningless). The officers' classification counts equal the
// built-in per-ability counts for the same night (#198), so they are absent
// too, under every officer policy: no officer line from admission the
// scorer refuses to read.
func TestOfficerAvoidableBackwardClockWritesNoOfficerCount(t *testing.T) {
	builtIn := officerConfig(t, "")
	ordered := officerCarrierFight(t, builtIn)
	ordered.Events = append([]model.Event(nil), ordered.Events...)
	sort.SliceStable(ordered.Events, func(i, j int) bool { return ordered.Events[i].TimeMs < ordered.Events[j].TimeMs })
	a, b := ordered.Players[0], ordered.Players[1]
	// The same lines plus one stamped before the line ahead of it.
	step := ordered
	step.Events = append(append([]model.Event(nil), ordered.Events...), maxHealth(b, 100500, 100000))
	mechanics := func(f model.Fight, section string) model.Part {
		return part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, officerConfig(t, section)), a), "mechanics")
	}
	if p := mechanics(step, ""); p.Evidence.Counts["measured.avoidable"] != 0 || p.Evidence.Counts["avoidable_spell_1328846_hits"] != 0 {
		t.Fatalf("control: the built-in policy leaves a backward-step fight unmeasured with no per-ability count: %+v", p.Evidence.Counts)
	}
	for _, section := range officerSections {
		// Control: in log order the officer counts are written.
		if p := mechanics(ordered, section); len(officerKeys(p.Evidence.Counts)) == 0 {
			t.Fatalf("control %s: ordered fight has no officer count: %+v", section, p.Evidence.Counts)
		}
		p := mechanics(step, section)
		if keys := officerKeys(p.Evidence.Counts); len(keys) != 0 {
			t.Errorf("%s: backward-step fight wrote officer counts %v: %+v", section, keys, p.Evidence.Counts)
		}
		if p.Evidence.Counts["measured.avoidable"] != 0 {
			t.Errorf("%s: backward-step fight measured: %+v", section, p.Evidence.Counts)
		}
		if lines := score.OfficerAvoidableExplanations(3345, p.Evidence.Counts, officerConfig(t, section)); len(lines) != 0 {
			t.Errorf("%s: backward-step fight explains %q", section, lines)
		}
	}
}

// #198 on #197: an admitted hit on him with no damage amount leaves the
// built-in avoidable measure unmeasured (#197). Officer switches never
// measure a fight the built-in policy leaves unmeasured (#198): switching
// that ability off or to weight 0 must not turn the carrier splash alone
// into a measured penalty.
func TestOfficerAvoidableExcludedMissingAmountStaysUnmeasured(t *testing.T) {
	builtIn := officerConfig(t, "")
	f := officerCarrierFight(t, builtIn)
	a := f.Players[0]
	boss := model.Actor{ID: f.BossUnits[0]}
	noAmount := mt.At(104000).Src(boss).Dst(a).Spell(1328846, "Boiling Water").Damage(30000, 0).Build()
	noAmount.Amount, noAmount.Overkill = model.Opt{}, model.Opt{}
	missing := f
	missing.Events = append(append([]model.Event(nil), f.Events...), noAmount)
	if p := avoidableCounts(t, missing, builtIn, a); p.Evidence.Counts["measured.avoidable"] != 0 {
		t.Fatalf("control: the built-in policy leaves a no-amount hit unmeasured: %+v", p.Evidence.Counts)
	}
	for _, section := range officerSections {
		c := officerConfig(t, section)
		p := avoidableCounts(t, missing, c, a)
		if p.Evidence.Counts["measured.avoidable"] != 0 {
			t.Errorf("%s turned a no-amount fight into a measured penalty: %+v", section, p.Evidence.Counts)
		}
		if _, ok := p.Evidence.Counts["points_tenths.avoidable"]; ok {
			t.Errorf("%s: unmeasured fight has avoidable points", section)
		}
	}
	// Control: with the amount in the log, the damage ability off leaves the
	// carrier splash measured (10 points), as before.
	off := officerConfig(t, officerSections[0])
	if q := avoidableCounts(t, f, off, a); q.Evidence.Counts["measured.avoidable"] != 1 || q.Evidence.Counts["points_tenths.avoidable"] != 900 {
		t.Errorf("control: the fight with amounts changed: %+v", q.Evidence.Counts)
	}
}
