package browse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

type auraRowTest struct {
	Spell        int     `json:"spell"`
	UptimeMs     int64   `json:"uptimeMs"`
	Applications int     `json:"applications"`
	MaxStacks    int64   `json:"maxStacks"`
	OpenAtStart  bool    `json:"openAtStart"`
	Intervals    []int64 `json:"intervals"`
}
type auraDocTest struct {
	Kind, FightID string
	DurationMs    *int64
	SpanMs        int64
	Spells        [][]any
	Players       []struct {
		Player int
		Auras  []auraRowTest
	}
	Enemies []struct {
		Name  string
		Auras []auraRowTest
	}
	Consumables []struct {
		Player   int
		Category string
		Spell    *int
		State    string
	}
	RaidBuffs []struct {
		Spell, Have, Of int
		Missing         []int
	}
}

func auraEvent(at int64, kind model.Kind, dst model.Actor, spell int64) model.Event {
	return model.Event{TimeMs: at, Kind: kind, Src: mt.Player("Caster"), Dst: dst, SpellID: spell, SpellName: fmt.Sprintf("Synthetic Aura %d", spell), AuraType: "BUFF"}
}
func auraFixture() (Night, model.Fight) {
	p := mt.Player("Example Alder")
	return Night{Players: []model.Actor{p}}, model.Fight{ID: "start:1", StartMs: 1000, EndMs: 11000, Players: []model.Actor{p}}
}
func writeAuraTest(t *testing.T, w Extra, n Night, f model.Fight) (auraDocTest, []byte) {
	t.Helper()
	out, err := w.Write(n, []model.Fight{f})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Seq != 0 || out[0].FightID != f.ID || w.Kind() != "auras" {
		t.Fatalf("bad descriptor: %+v", out)
	}
	b, err := result.Canonical(out[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	var d auraDocTest
	if err = json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d, b
}
func TestAurasUptime(t *testing.T) {
	n, f := auraFixture()
	p := n.Players[0]
	f.Events = []model.Event{
		auraEvent(3000, model.AuraApplied, p, 1), auraEvent(5000, model.AuraRefresh, p, 1),
		auraEvent(7000, model.AuraRemoved, p, 1), auraEvent(8000, model.AuraApplied, p, 1),
		auraEvent(4000, model.AuraRemoved, p, 2),  // present at pull; no apply
		auraEvent(12000, model.AuraRemoved, p, 3), // retained tail; no apply
	}
	f.Events[1].Amount = model.Some(3)
	d, first := writeAuraTest(t, Auras{}, n, f)
	want := []auraRowTest{{0, 8000, 2, 3, false, []int64{2000, 6000, 7000, 11000}}, {1, 3000, 0, 1, true, []int64{0, 3000}}, {2, 11000, 0, 1, true, []int64{0, 11000}}}
	if d.DurationMs != nil || d.SpanMs != 11000 || len(d.Players) != 1 || !reflect.DeepEqual(d.Players[0].Auras, want) {
		t.Fatalf("got %+v want %+v", d, want)
	}
	_, second := writeAuraTest(t, Auras{}, n, f)
	if !bytes.Equal(first, second) {
		t.Fatal("nondeterministic")
	}
}
func TestAurasFortyPlayerSizes(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	in := fortyPlayerNight(t)
	for _, enriched := range []bool{false, true} {
		if enriched {
			for fi := range in.Result.Fights {
				f := &in.Result.Fights[fi]
				for pi, p := range f.Players {
					for spell := int64(1); spell <= 40; spell++ {
						// Four deterministic spans with varied boundaries; no private log input.
						for span := int64(0); span < 4; span++ {
							start := f.StartMs + span*(f.EndMs-f.StartMs)/4 + int64(pi)*3 + spell
							end := min(f.EndMs, start+(f.EndMs-f.StartMs)/8+spell*7)
							f.Events = append(f.Events, auraEvent(start, model.AuraApplied, p, spell), auraEvent(end, model.AuraRemoved, p, spell))
						}
					}
				}
				sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
			}
		}
		var registry Registry
		if err := registry.Register(Auras{}); err != nil {
			t.Fatal(err)
		}
		pack, err := registry.Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		count, totalJSON, totalGzip, maxJSON, maxGzip := 0, 0, 0, 0, 0
		for _, p := range pack.Parts[len(pack.Manifest.Fights)+1:] {
			count++
			totalJSON += len(p.JSON)
			totalGzip += len(p.Gzip)
			maxJSON = max(maxJSON, len(p.JSON))
			maxGzip = max(maxGzip, len(p.Gzip))
		}
		if count != 84 {
			t.Fatal(count)
		}
		t.Logf("enriched=%t players=40 fights=%d JSON_total=%d gzip_total=%d largest_JSON=%d largest_gzip=%d", enriched, count, totalJSON, totalGzip, maxJSON, maxGzip)
		if maxJSON > 150000 || maxGzip > 30000 || totalGzip > 3000000 {
			t.Log("FINDING for architect: exceeds estimated aura size; no redesign")
		}
	}
}
func TestAurasSyntheticGolden(t *testing.T) {
	in := sample(t)
	f := in.Result.Fights[0]
	n := Night{Players: in.Result.Roster}
	p := n.Players[0]
	f.Events = []model.Event{auraEvent(f.StartMs+1000, model.AuraApplied, p, 1), auraEvent(f.StartMs+12050, model.AuraRemoved, p, 1), auraEvent(f.StartMs+3000, model.AuraRemoved, p, 2)}
	_, raw := writeAuraTest(t, Auras{}, n, f)
	path := "testdata/auras-small.json"
	if os.Getenv("UPDATE_AURAS_GOLDEN") == "1" {
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, want) {
		t.Fatal("aura golden differs")
	}
	if dst := os.Getenv("AURAS_FIXTURE_OUT"); dst != "" {
		if err := os.WriteFile(dst, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
