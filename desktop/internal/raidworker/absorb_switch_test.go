package raidworker

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// workerAbsorbConfig is the shipped rules plus the synthetic foreverlogs
// snapshot, so a holy priest on encounter 3062 is scored against the external
// hps cell (the only comparison that can carry compared_absorbs_excluded).
func workerAbsorbConfig(t *testing.T) cfg.Config {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../rules/raid/*.json")
	if err != nil || len(names) == 0 {
		t.Fatal("rules", err)
	}
	for _, name := range append(names, "../raid/cfg/testdata/baseline-forever-synthetic.json") {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		base := filepath.Base(name)
		if strings.HasPrefix(base, "baseline-forever-") {
			base = "baseline-forever.json"
		}
		files[base] = &fstest.MapFile{Data: b}
	}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// workerAbsorbLog is one raid kill of encounter 3062 by six players. The first
// is a holy priest (31 talent points in the holy tab), who only heals and puts
// a shield of the given amount on a damage dealer.
func workerAbsorbLog(t *testing.T, c cfg.Config, shield int64) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 1, 2, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	var holy [][3]int64
	left := int64(31)
	for _, node := range c.TalentNodes.Trees["1114"].Tabs[1].Nodes {
		if rank := min(left, c.TalentNodes.MaxRanks[node]); rank > 0 {
			holy = append(holy, [3]int64{node, 1, rank})
			left -= rank
		}
	}
	if c.TalentNodes.Trees["1114"].Class != "PRIEST" || c.TalentNodes.Trees["1114"].Tabs[1].Tab != "holy" || left != 0 {
		t.Fatal("synthetic holy talents do not fit the shipped talent table")
	}
	boss := model.Actor{ID: "Creature-0-1-99-1-42-00000001", Name: "Training Colossus", Flags: 0xa48}
	players := make([]model.Actor, 6)
	for i := range players {
		players[i] = model.Actor{ID: "Player-8888-0000AB0" + string(rune('1'+i)), Name: "Absorbswitch" + string(rune('A'+i)) + "-Example", Flags: 0x514}
	}
	healer, target := players[0], players[1]
	nums := func(fields []fixture.Field, values ...int64) []fixture.Field {
		for _, v := range values {
			fields = append(fields, fixture.Number(v))
		}
		return fields
	}
	write(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	write(time.Millisecond, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Synthetic Instance"), fixture.Number(1))
	write(time.Second, "ENCOUNTER_START", fixture.Number(3062), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(99))
	for i, p := range players {
		info := model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)}
		if i == 0 {
			info.Talents = holy
		}
		write(time.Second+time.Millisecond, "COMBATANT_INFO", fixture.Combatant(info)...)
	}
	for i, p := range players[1:] {
		hit := append(fixture.Actor(p), fixture.Actor(boss)...)
		hit = append(hit, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		write(time.Duration(i+2)*time.Second, "SWING_DAMAGE_LANDED", nums(hit, 6000, 6000, -1, 1, 0, 0, 0, 0, 0, 0)...)
		swing := append(fixture.Actor(boss), fixture.Actor(p)...)
		swing = append(swing, fixture.Advanced(model.Event{InfoUnit: p.ID, HP: model.Some(5000), HPMax: model.Some(10000)})...)
		write(time.Duration(i+2)*time.Second+time.Millisecond, "SWING_DAMAGE_LANDED", nums(swing, 4000, 4000, -1, 1, 0, 0, 0, 0, 0, 0)...)
	}
	heal := append(fixture.Actor(healer), fixture.Actor(target)...)
	heal = append(heal, fixture.Number(2050), fixture.Text("Synthetic Mend"), "0x2")
	heal = append(heal, fixture.Advanced(model.Event{InfoUnit: target.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	write(10*time.Second, "SPELL_HEAL", nums(heal, 4000, 0, 0, 0, 0)...)
	if shield > 0 {
		absorbed := append(fixture.Actor(boss), fixture.Actor(target)...)
		absorbed = append(absorbed, fixture.Actor(healer)...)
		write(20*time.Second, "SPELL_ABSORBED", append(absorbed, fixture.Number(17), fixture.Text("Synthetic Shield"), fixture.Number(2), fixture.Number(shield), fixture.Number(shield), fixture.Number(0))...)
	}
	write(61*time.Second, "ENCOUNTER_END", fixture.Number(3062), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
	write(70*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes()
}

// The raid worker's analyze path (engine.go) is the second producer of the
// night file (re-score, upload retry and the worker binary all use it), so it
// must pass score.AbsorbsReaderReady to Night.IncludeAbsorbEvidence, never a
// fixed value. A night whose holy priest is compared against the external hps
// baseline must carry compared_absorbs_excluded exactly when the release switch
// is on. The assertion is key-present == score.AbsorbsReaderReady, not
// "absent", so the test stays correct when the constant is flipped to true for
// release; today (false) it pins main's bytes, and hard-wiring
// IncludeAbsorbEvidence(true) at the call site fails it.
func TestEngineAbsorbEvidenceFollowsReleaseSwitch(t *testing.T) {
	c := workerAbsorbConfig(t)
	for _, shield := range []int64{0, 300} {
		runs, err := Analyze(context.Background(), bytes.NewReader(workerAbsorbLog(t, c, shield)), c)
		if err != nil || len(runs) != 1 {
			t.Fatalf("shield %d: runs=%d err=%v", shield, len(runs), err)
		}
		night := runs[0].Night.Bytes
		// Guard the fixture: the night must hold the external hps comparison,
		// or the absent key would prove nothing.
		if !bytes.Contains(night, []byte(`"external:forever-logs:2026-01-02"`)) || !bytes.Contains(night, []byte(`"compared_total"`)) {
			t.Fatalf("shield %d: night file has no external hps comparison: %.1500s", shield, night)
		}
		if got := bytes.Contains(night, []byte(`"compared_absorbs_excluded"`)); got != score.AbsorbsReaderReady {
			t.Fatalf("shield %d: night file carries compared_absorbs_excluded=%v, release switch is %v", shield, got, score.AbsorbsReaderReady)
		}
		if want := fmt.Sprintf(`"compared_absorbs_excluded":%d`, shield); score.AbsorbsReaderReady && !bytes.Contains(night, []byte(want)) {
			t.Fatalf("shield %d: switch on but night file lacks %s", shield, want)
		}
	}
}
