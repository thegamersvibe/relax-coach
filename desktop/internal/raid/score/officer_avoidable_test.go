package score_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func officerConfig(t *testing.T, section string) cfg.Config {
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
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	c, err := cfg.LoadHostedFS(os.DirFS("../../../../rules/raid"), raw)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

func officerWaterFight() model.Fight {
	f := fixture("dps", "dps")
	f.EncounterID = 3345
	a := f.Players[0]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events, maxHealth(a, 101000, 100000), mt.At(103000).Src(boss).Dst(a).Spell(1328846, "Boiling Water").Damage(30000, 0).Build())
	return f
}

func TestOfficerAvoidableWeightAndOff(t *testing.T) {
	f := officerWaterFight()
	for _, tc := range []struct {
		section string
		points  int64
		note    string
	}{
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`, 1000, "Boiling Water: turned off by officers"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`, 925, "Boiling Water: weight 0.5 set by officers"},
		{`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0}],"progressBosses":[]}`, 1000, "Boiling Water: weight 0 set by officers"},
	} {
		t.Run(tc.note, func(t *testing.T) {
			c := officerConfig(t, tc.section)
			p := avoidableCounts(t, f, c, f.Players[0])
			if p.Evidence.Counts["points_tenths.avoidable"] != tc.points {
				t.Fatalf("points: %+v", p)
			}
			if !strings.Contains(p.Evidence.Text, tc.note) || !strings.Contains(p.Evidence.Text, "30000") {
				t.Fatalf("missing factual officer explanation: %q", p.Evidence.Text)
			}
			if q := avoidableCounts(t, f, c, f.Players[1]); strings.Contains(q.Evidence.Text, "officers") {
				t.Fatal("invented an override impact for an unhit player")
			}
		})
	}
}

func TestOfficerAvoidableGlobalAndProgress(t *testing.T) {
	f := officerWaterFight()
	for _, section := range []string{
		`{"enabled":false,"abilities":[],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[],"progressBosses":[3345]}`,
	} {
		c := officerConfig(t, section)
		for _, success := range []int64{0, 1} {
			f.Success = model.Some(success)
			p := avoidableCounts(t, f, c, f.Players[0])
			if p.Evidence.Counts["measured.avoidable"] != 0 {
				t.Fatalf("off is unmeasured, never free 100: %+v", p)
			}
			if _, ok := p.Evidence.Counts["points_tenths.avoidable"]; ok {
				t.Fatal("disabled measure has points")
			}
			if !strings.Contains(p.Evidence.Text, "turned off by officers") {
				t.Fatalf("missing explanation: %q", p.Evidence.Text)
			}
		}
	}
	// Another boss's progress designation must not disable this boss.
	c := officerConfig(t, `{"enabled":true,"abilities":[],"progressBosses":[3337]}`)
	if p := avoidableCounts(t, f, c, f.Players[0]); p.Evidence.Counts["points_tenths.avoidable"] != 850 {
		t.Fatalf("other boss disabled: %+v", p)
	}
}

func TestOfficerAvoidableNeutralIsByteIdentical(t *testing.T) {
	f := officerWaterFight()
	base := officerConfig(t, "")
	want, _ := json.Marshal(score.Score([]model.Fight{f}, nil, nil, base))
	for _, section := range []string{
		`{"enabled":true,"abilities":[],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true}],"progressBosses":[]}`,
		`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":1}],"progressBosses":[]}`,
	} {
		c := officerConfig(t, section)
		got, _ := json.Marshal(score.Score([]model.Fight{f}, nil, nil, c))
		if string(got) != string(want) {
			t.Fatal("neutral policy changed score/evidence bytes")
		}
		if !reflect.DeepEqual(c.Encounters, base.Encounters) || c.Scoring.Version != base.Scoring.Version || c.ConfigVersion() != base.ConfigVersion() {
			t.Fatal("policy changed mechanic facts or content/revision provenance")
		}
	}
}
