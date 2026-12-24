package browse

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 40 invented players; 12 bosses, one kill and one wipe each (24 five-minute
// fights), 60 thirty-second pulls; 40 deaths per boss fight. This is an intentionally
// broad JSON-shape workload, not a raw-log throughput/compression forecast.
//
// The night is built and scored once per test binary. Every caller owns its
// config, roster, fights, events, maps and deaths, so it may append to, sort or
// replace them; the scores and the night file are only ever replaced whole.
func fortyPlayerNight(t *testing.T) Input {
	t.Helper()
	in, err := buildFortyPlayerNight()
	if err != nil {
		t.Fatal(err)
	}
	in.Config = in.Config.Snapshot()
	in.Result.Roster = slices.Clone(in.Result.Roster)
	in.Result.Deaths = slices.Clone(in.Result.Deaths)
	in.Result.Fights = slices.Clone(in.Result.Fights)
	for i := range in.Result.Fights {
		f := &in.Result.Fights[i]
		f.Players, f.Events, f.BossUnits = slices.Clone(f.Players), slices.Clone(f.Events), slices.Clone(f.BossUnits)
		f.Classes, f.Roles, f.Specs = maps.Clone(f.Classes), maps.Clone(f.Roles), maps.Clone(f.Specs)
	}
	return in
}

var buildFortyPlayerNight = sync.OnceValues(func() (Input, error) {
	c, err := shippedRules()
	if err != nil {
		return Input{}, err
	}
	in := Input{Config: *c, Result: result.Input{Kind: model.RunRaid, ConfigVersion: c.Scoring.Version, InstanceName: "Synthetic Practice Citadel", InstanceID: model.Some(99)}, Engine: "1.9.3", AdvancedLogging: true, DeathWindowMs: c.Scoring.Death.WindowMs}
	for i := 0; i < 40; i++ {
		in.Result.Roster = append(in.Result.Roster, mt.Player(fmt.Sprintf("Synthetic-%02d", i+1)))
	}
	for fightNo := 0; fightNo < 84; fightNo++ {
		boss := fightNo < 24
		duration := int64(30000)
		if boss {
			duration = 300000
		}
		start := int64(1800000000000) + int64(fightNo)*400000
		enemy := mt.Creature(fmt.Sprintf("Practice Foe %02d", fightNo/2+1), int64(fightNo/2+1))
		id := fmt.Sprintf("%064x", fightNo+1)
		if !boss {
			id = fmt.Sprintf("%064x:%d", 24, fightNo-23)
		}
		f := model.Fight{ID: id, Boss: boss, Name: enemy.Name, StartMs: start, EndMs: start + duration, Players: in.Result.Roster, GroupSize: 40, Classes: map[string]string{}, Roles: map[string]string{}, Specs: map[string]string{}}
		if boss {
			f.EncounterID = int64(fightNo/2 + 1)
			f.DurationMs = model.Some(duration)
			f.Success = model.Some(int64(fightNo % 2))
			f.BossUnits = []string{enemy.ID}
		}
		for _, p := range f.Players {
			f.Classes[p.ID] = "WARRIOR"
			f.Roles[p.ID] = "dps"
			f.Specs[p.ID] = "WARRIOR.arms"
		}
		steps := int(duration / 5000)
		for step := 0; step < steps; step++ {
			for pi, p := range f.Players {
				at := start + int64(step)*5000 + int64(pi)
				spell := int64(step%35 + 1)
				damage := model.Event{TimeMs: at, Kind: model.Damage, Src: p, Dst: enemy, SpellID: spell, SpellName: fmt.Sprintf("Synthetic Strike %02d", spell), Amount: model.Some(int64(900 + pi*37 + step)), Overkill: model.Some(-1), Crit: step%3 == 0}
				heal := model.Event{TimeMs: at + 1, Kind: model.Heal, Src: p, Dst: p, SpellID: spell + 100, SpellName: fmt.Sprintf("Synthetic Mend %02d", spell), Amount: model.Some(int64(500 + pi*13)), Overheal: model.Some(int64(step * 3)), InfoUnit: p.ID, HP: model.Some(8000), HPMax: model.Some(10000)}
				taken := model.Event{TimeMs: at + 2, Kind: model.Damage, Src: enemy, Dst: p, SpellID: spell + 200, SpellName: fmt.Sprintf("Synthetic Hit %02d", spell), Amount: model.Some(int64(700 + pi*9)), Overkill: model.Some(-1), InfoUnit: p.ID, HP: model.Some(7000), HPMax: model.Some(10000)}
				f.Events = append(f.Events, damage, heal, taken)
			}
		}
		if boss {
			for _, p := range f.Players {
				for tick := 0; tick < 10; tick++ {
					f.Events = append(f.Events, model.Event{TimeMs: f.EndMs - 1000 + int64(tick)*50, Kind: model.Damage, Src: enemy, Dst: p, SpellID: 201, SpellName: "Synthetic Hit 01", Amount: model.Some(1000), Overkill: model.Some(-1), InfoUnit: p.ID, HP: model.Some(int64(9000 - tick*1000)), HPMax: model.Some(10000)})
				}
				f.Events = append(f.Events, mt.At(f.EndMs-1).Dst(p).Died(0).Build())
				in.Result.Deaths = append(in.Result.Deaths, model.Death{Player: p, TimeMs: f.EndMs - 1, FightID: f.ID, Cause: model.CauseUnresolved, OwnerKind: model.OwnerUndecided, Confidence: "low"})
			}
		}
		sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
		in.Result.Fights = append(in.Result.Fights, f)
	}
	in.Result.Scores = score.Score(in.Result.Fights, in.Result.Deaths, nil, *c)
	if err := score.Validate(in.Result.Scores); err != nil {
		return Input{}, err
	}
	in.NightFile, err = result.Encode(in.Result)
	return in, err
})

func TestFortyPlayerSizes(t *testing.T) {
	in := fortyPlayerNight(t)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	total, largest, totalGzip, largestGzip, events := 0, 0, 0, 0, 0
	for _, f := range in.Result.Fights {
		events += len(f.Events)
	}
	for i, part := range p.Parts {
		total += len(part.JSON)
		totalGzip += len(part.Gzip)
		if i > 0 {
			largest = max(largest, len(part.JSON))
			largestGzip = max(largestGzip, len(part.Gzip))
		}
		if len(part.JSON) > 1024*1024 || len(part.Gzip) > 1024*1024 {
			t.Fatal("oversized slice")
		}
	}
	if total > 20*1024*1024 || totalGzip > 20*1024*1024 || len(p.Manifest.Fights) != 84 {
		t.Fatal("pack cap/fixture")
	}
	t.Logf("players=40 bosses=12 boss_fights=24 kills=12 wipes=12 pulls=60 deaths=%d events=%d abilities_per_player_per_metric=35 recap_rows_per_death=10", len(in.Result.Deaths), events)
	t.Logf("JSON browse=%d largest_fight=%d total=%d; gzip browse=%d largest_fight=%d total=%d", len(p.Parts[0].JSON), largest, total, len(p.Parts[0].Gzip), largestGzip, totalGzip)
	if largest > 512000 {
		t.Log("FINDING: fight JSON exceeds 512 KB review threshold")
	}
	validateSite(t, p)
	if output := os.Getenv("BROWSE_PACK_OUT"); output != "" {
		exportPack(t, filepath.Join(output, "forty-player"), p)
	}
}
