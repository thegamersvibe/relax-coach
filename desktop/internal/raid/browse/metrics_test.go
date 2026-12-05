package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"testing"
)

func parsedFight(t *testing.T, in Input) (map[string]any, map[string]any) {
	t.Helper()
	rebind(t, &in)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	return obj(t, p.Parts[0].JSON), obj(t, p.Parts[1].JSON)
}
func sumRows(rows []any, key string) float64 {
	var n float64
	for _, r := range rows {
		n += r.(map[string]any)[key].(float64)
	}
	return n
}
func TestMetricsPetsRollupsAndSums(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	enemy := mt.Creature("Practice Target", 44)
	pet := model.Actor{ID: "Pet-owned", Name: "Sample Pet"}
	stray := model.Actor{ID: "Pet-unowned", Name: "Sample Guardian"}
	f.Owners = map[string]string{pet.ID: p.ID}
	f.Unowned = []string{stray.ID}
	f.Events = nil
	for i := 0; i < 35; i++ {
		f.Events = append(f.Events, model.Event{TimeMs: 11000, Kind: model.Damage, Src: pet, Dst: enemy, SpellID: int64(i + 1), SpellName: fmt.Sprintf("Practice %02d", i), Amount: model.Some(100), Overkill: model.Some(10)}, model.Event{TimeMs: 12000, Kind: model.Heal, Src: p, Dst: p, SpellID: int64(i + 1), SpellName: fmt.Sprintf("Mend %02d", i), Amount: model.Some(80), Overheal: model.Some(20)}, model.Event{TimeMs: 13000, Kind: model.Damage, Src: enemy, Dst: p, SpellID: int64(i + 1), Amount: model.Some(50), Overkill: model.Some(-1)})
	}
	f.Events = append(f.Events, mt.At(14000).Src(stray).Dst(enemy).Damage(17, -1).Build(), model.Event{TimeMs: 15000, Src: p, Dst: enemy, Kind: model.Damage, Stream: model.SwingSource, Amount: model.Some(9999)})
	b, s := parsedFight(t, in)
	rows := s["players"].([]any)
	if len(rows) != 2 || rows[1].(map[string]any)["player"] != nil {
		t.Fatalf("missing unowned row: %v", rows)
	}
	for _, metric := range []string{"damage", "healing", "damageTaken"} {
		summary := b["fights"].([]any)[0].(map[string]any)
		total := sumRows(rows, metric)
		if summary[metric] != total {
			t.Fatalf("summary %s mismatch", metric)
		}
		var raidSum float64
		for _, v := range s["raid"].(map[string]any)[metric].([]any) {
			raidSum += v.(float64)
		}
		if raidSum != total {
			t.Fatal("raid sum")
		}
		for _, v := range rows {
			row := v.(map[string]any)
			abilities := row["abilities"].(map[string]any)[metric].([]any)
			if sumRows(abilities, "total") != row[metric] {
				t.Fatal("ability sum")
			}
			limit := 20
			if metric == "damageTaken" {
				limit = 10
			}
			if len(abilities) > limit+1 {
				t.Fatalf("rollup %s: %d", metric, len(abilities))
			}
			if len(abilities) == limit+1 && abilities[limit].(map[string]any)["spellId"] != nil {
				t.Fatal("missing Other")
			}
		}
	}
	if rows[0].(map[string]any)["damage"] != float64(3150) {
		t.Fatal("owned pet or swing stream")
	}
	enemies := s["enemies"].([]any)
	if len(enemies) != 1 || enemies[0].(map[string]any)["name"] != enemy.Name {
		t.Fatal("pets counted as enemies")
	}
}

func TestLongBucketsAndActivityFact(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	f.DurationMs = model.Some(1200000)
	f.EndMs = f.StartMs + f.DurationMs.V
	for i := int64(0); i <= 1200; i++ {
		e := f.Events[0]
		e.TimeMs = f.StartMs + i*1000
		e.Stream = model.SwingLanded
		f.Events = append(f.Events, e)
	}
	in.Result.Scores = []model.NightScore{{PlayerID: f.Players[0].ID, Fights: []model.FightScore{{FightID: f.ID, PlayerID: f.Players[0].ID, Parts: []model.Part{{Name: "activity", Tenths: model.Some(800), Coverage: 100, Baseline: "role", Evidence: model.Evidence{Text: "Synthetic activity", Counts: map[string]int64{"active_ms": 600000}}}}}}}}
	_, s := parsedFight(t, in)
	if s["buckets"].(float64) > 300 || s["bucketMs"] != float64(4000) || s["playerBucketMs"] != float64(10000) {
		t.Fatal("resolution", s["buckets"], s["bucketMs"], s["playerBucketMs"])
	}
	p := s["players"].([]any)[0].(map[string]any)
	if p["activeMs"] != float64(1200000) {
		t.Fatal("activity did not use the interval union independently of score evidence")
	}
	if len(p["series"].(map[string]any)["damage"].([]any)) > 240 {
		t.Fatal("too many player buckets")
	}
}

func TestPublishedDeathsAndAdvancedOff(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	enemy := mt.Creature("Practice Sentinel", 42)
	e := mt.At(18000).Src(enemy).Dst(p).Damage(20, -1).Build()
	e.InfoUnit = p.ID
	e.HP = model.Some(10)
	e.HPMax = model.Some(100)
	f.Events = append(f.Events, e, mt.At(19000).Dst(p).Died(0).Build())
	in.Result.Deaths = []model.Death{{Player: p, FightID: f.ID, TimeMs: 19000, Cause: model.CauseUnresolved, SuggestedCause: model.CauseUnhealed, Confidence: "low", OwnerKind: model.OwnerUndecided}}
	for _, advanced := range []bool{true, false} {
		in.AdvancedLogging = advanced
		b, s := parsedFight(t, in)
		ds := s["deaths"].([]any)
		if len(ds) != 1 {
			t.Fatal("death omitted")
		}
		d := ds[0].(map[string]any)
		if d["cause"] != "unresolved" || d["suggestedCause"] != "unhealed" || d["atMs"] != float64(9000) {
			t.Fatal("death reclassified", d)
		}
		recap := d["recap"].([]any)
		if len(recap) != 1 {
			t.Fatal("recap missing")
		}
		r := recap[0].(map[string]any)
		if advanced && r["hp"] != float64(10) {
			t.Fatal("hp missing")
		}
		if !advanced && (r["hp"] != nil || r["hpMax"] != nil) {
			t.Fatal("invented hp")
		}
		if b["fights"].([]any)[0].(map[string]any)["deaths"] != float64(1) {
			t.Fatal("death sum")
		}
	}
}
