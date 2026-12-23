package browse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// streamNight is a 10-player, 16-fight synthetic night (6 boss pulls, 10
// trash pulls) carrying every input the three pack extras read: coordinates
// (positions; fights 3 and 10 have none), buff/debuff lines (auras) and
// per-fight equipment snapshots with gear and talent changes and one
// out-of-range item (gear, including its clip flag). pad adds that many cast
// lines per fight to give each fight a measurable footprint. Synthetic only.
func streamNight(t *testing.T, pad int) Input {
	t.Helper()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	in := Input{Config: c.Snapshot(), Result: result.Input{Kind: model.RunRaid, ConfigVersion: c.Scoring.Version, InstanceName: "Synthetic Practice Citadel", InstanceID: model.Some(99)}, Engine: "1.9.3", AdvancedLogging: true, DeathWindowMs: c.Scoring.Death.WindowMs}
	for i := 0; i < 10; i++ {
		in.Result.Roster = append(in.Result.Roster, mt.Player(fmt.Sprintf("Synthetic-%02d", i+1)))
	}
	for fi := 0; fi < 16; fi++ {
		boss := fi < 6
		duration := int64(30000)
		if boss {
			duration = 120000
		}
		start := int64(1800000000000) + int64(fi)*400000
		enemy := mt.Creature(fmt.Sprintf("Practice Foe %02d", fi/2+1), int64(fi/2+1))
		id := fmt.Sprintf("%064x", fi+1)
		if !boss {
			id = fmt.Sprintf("%064x:%d", 6, fi-5)
		}
		f := model.Fight{ID: id, Boss: boss, Name: enemy.Name, StartMs: start, EndMs: start + duration, Players: in.Result.Roster, GroupSize: 10, Classes: map[string]string{}, Roles: map[string]string{}, Specs: map[string]string{}}
		if boss {
			f.EncounterID = int64(fi/2 + 1)
			f.DurationMs = model.Some(duration)
			f.Success = model.Some(int64(fi % 2))
			f.BossUnits = []string{enemy.ID}
		}
		for _, p := range f.Players {
			f.Classes[p.ID], f.Roles[p.ID], f.Specs[p.ID] = "WARRIOR", "dps", "WARRIOR.arms"
		}
		for step := int64(0); step < duration/5000; step++ {
			for pi, p := range f.Players {
				at := start + step*5000 + int64(pi)
				spell := step%7 + 1
				f.Events = append(f.Events,
					model.Event{TimeMs: at, Kind: model.Damage, Src: p, Dst: enemy, SpellID: spell, SpellName: fmt.Sprintf("Synthetic Strike %02d", spell), Amount: model.Some(900 + int64(pi)*37 + step), Overkill: model.Some(-1), Crit: step%3 == 0},
					model.Event{TimeMs: at + 1, Kind: model.Heal, Src: p, Dst: p, SpellID: spell + 100, SpellName: fmt.Sprintf("Synthetic Mend %02d", spell), Amount: model.Some(500 + int64(pi)*13), Overheal: model.Some(step * 3), InfoUnit: p.ID, HP: model.Some(8000), HPMax: model.Some(10000)},
					model.Event{TimeMs: at + 2, Kind: model.Damage, Src: enemy, Dst: p, SpellID: spell + 200, SpellName: fmt.Sprintf("Synthetic Hit %02d", spell), Amount: model.Some(700 + int64(pi)*9), Overkill: model.Some(-1), InfoUnit: p.ID, HP: model.Some(7000), HPMax: model.Some(10000)})
			}
		}
		for i := 0; i < pad; i++ {
			p := f.Players[i%len(f.Players)]
			f.Events = append(f.Events, model.Event{TimeMs: start + int64(i)%duration, Kind: model.CastSuccess, Src: p, SpellID: 300, SpellName: "Synthetic Pad"})
		}
		if boss {
			for _, p := range f.Players[:2] {
				f.Events = append(f.Events, mt.At(f.EndMs-1).Dst(p).Died(0).Build())
				in.Result.Deaths = append(in.Result.Deaths, model.Death{Player: p, TimeMs: f.EndMs - 1, FightID: f.ID, Cause: model.CauseUnresolved, OwnerKind: model.OwnerUndecided, Confidence: "low"})
			}
		}
		actors := append(append([]model.Actor{}, f.Players[:6]...), enemy)
		if fi%7 == 3 {
			actors = nil // a fight without coordinates writes no positions object
		}
		seed := uint64(fi + 7)
		for ai, a := range actors {
			x, y := int64(1000*ai), int64(-500*ai)
			for at := f.StartMs + 250; at < f.EndMs; at += 2000 {
				seed = seed*1664525 + 1013904223
				x += int64((seed>>16)%301) - 150
				seed = seed*1664525 + 1013904223
				y += int64((seed>>16)%301) - 150
				f.Events = append(f.Events, positionEvent(at, a, a, a.ID, x, y))
			}
		}
		for pi, p := range f.Players[:5] {
			f.Events = append(f.Events, auraEvent(f.StartMs+1000+int64(pi), model.AuraApplied, p, 9001))
			if fi%3 == 0 {
				f.Events = append(f.Events, auraEvent(f.StartMs+20000+int64(pi), model.AuraRemoved, p, 9001))
			}
		}
		f.Events = append(f.Events, auraEvent(f.StartMs+3000, model.AuraRefresh, f.Players[5], 9002))
		debuff := auraEvent(f.StartMs+4000, model.AuraApplied, enemy, 9100)
		debuff.AuraType = "DEBUFF"
		removed := debuff
		removed.TimeMs, removed.Kind = f.StartMs+9000, model.AuraRemoved
		f.Events = append(f.Events, debuff, removed)
		for pi, p := range f.Players[:6] {
			c := model.Combatant{PlayerID: p.ID}
			for slot := 0; slot < 3; slot++ {
				level := int64(60)
				if pi == 1 {
					level += int64(fi / 5)
				}
				item := int64(1000 + slot*10 + pi)
				if pi == 3 && slot == 1 {
					item = 2000000 // above the site's itemId cap: clipped, sets truncated
				}
				c.Gear = append(c.Gear, model.GearSlot{ItemID: item, ItemLevel: level})
			}
			if pi == 2 {
				c.Talents = [][3]int64{{1, 2, 3}}
				if fi >= 8 {
					c.Talents = [][3]int64{{1, 2, 4}}
				}
			}
			f.Combatants = append(f.Combatants, c)
		}
		sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
		in.Result.Fights = append(in.Result.Fights, f)
	}
	in.Result.Scores = score.Score(in.Result.Fights, in.Result.Deaths, nil, *c)
	if err := score.Validate(in.Result.Scores); err != nil {
		t.Fatal(err)
	}
	rebind(t, &in)
	return in
}

func configuredAurasForTest(t *testing.T) Auras {
	t.Helper()
	w, err := NewAuras(AuraConfig{
		Consumables: []AuraSpell{{SpellID: 9001, Name: "Synthetic Flask", Category: "flask", Evidence: "Synthetic", Ticked: true}},
		RaidBuffs:   []AuraSpell{{SpellID: 9002, Name: "Synthetic Blessing", Category: "world", Evidence: "Synthetic", Ticked: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

type extrasConfig struct {
	name    string
	writers []Extra
}

func extrasConfigs(t *testing.T) []extrasConfig {
	configured := configuredAurasForTest(t)
	return []extrasConfig{
		{"gear", []Extra{GearExtra{}}},
		{"positions", []Extra{Positions{}}},
		{"auras", []Extra{Auras{}}},
		{"auras-configured", []Extra{configured}},
		{"all", []Extra{GearExtra{}, Positions{}, Auras{}}},
		{"all-configured", []Extra{GearExtra{}, Positions{}, configured}},
	}
}

func encodeWith(t *testing.T, in Input, writers []Extra) Pack {
	t.Helper()
	var r Registry
	for _, w := range writers {
		if err := r.Register(w); err != nil {
			t.Fatal(err)
		}
	}
	p, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// packDigests pins every published byte and its order: the canonical manifest
// (which lists each part's gzip SHA-256 and size in order), the part count per
// path kind, and one SHA-256 over every part's path, JSON and gzip in order.
func packDigests(p Pack) []string {
	all, kinds := sha256.New(), map[string]int{}
	for _, part := range p.Parts {
		for _, b := range [][]byte{[]byte(part.Path), part.JSON, part.Gzip} {
			fmt.Fprintf(all, "%d:", len(b))
			all.Write(b)
		}
		name := part.Path[strings.Index(part.Path, p.Manifest.Revision)+len(p.Manifest.Revision)+1:]
		if strings.HasPrefix(name, "x/") {
			name = name[:strings.Index(name[2:], "/")+2]
		} else if strings.HasPrefix(name, "fight-") {
			name = "fight"
		}
		kinds[name]++
	}
	manifest := sha256.Sum256(p.ManifestJSON)
	out := []string{"manifest " + hex.EncodeToString(manifest[:]), "parts " + hex.EncodeToString(all.Sum(nil))}
	for _, k := range slices.Sorted(maps.Keys(kinds)) {
		out = append(out, fmt.Sprintf("%s %d", k, kinds[k]))
	}
	return out
}

// replayed returns in with LoadFight replaying the detailed fights (the app's
// path); the retained copies keep one event so they cannot feed an extra.
func replayed(in Input) Input {
	source := map[string]model.Fight{}
	for _, f := range in.Result.Fights {
		source[f.ID] = f
	}
	in.Result.Fights = append([]model.Fight(nil), in.Result.Fights...)
	for i := range in.Result.Fights {
		in.Result.Fights[i].Events = in.Result.Fights[i].Events[:1]
		in.Result.Fights[i].Combatants = nil
	}
	in.LoadFight = func(id string) (model.Fight, error) {
		f := source[id]
		f.Events = slices.Clone(f.Events)
		return f, nil
	}
	return in
}

// TestExtrasPackBytesPinned pins the exact pack bytes (manifest, every part's
// JSON and gzip, and part order) for each extra alone and for all three
// together, on the R10 golden night and the 16-fight stream night, from the
// retained-fight and the replayed (LoadFight) paths. The extras parts are
// byte-identical to the whole-night writer API's output (7f6fd3b); the base
// pack parts were regenerated when main changed them (measured activeMs and
// the raid tank rule's role). Regenerate only with
// BROWSE_EXTRAS_STREAM_UPDATE=1 and a reviewed reason.
func TestExtrasPackBytesPinned(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	r10, night := goldenInput(t), streamNight(t, 0)
	got := map[string][]string{}
	for _, c := range extrasConfigs(t) {
		got["r10/"+c.name] = packDigests(encodeWith(t, r10, c.writers))
		retained := encodeWith(t, night, c.writers)
		got["stream/"+c.name] = packDigests(retained)
		for _, part := range retained.Parts {
			if strings.Contains(part.Path, "/x/gear/") && !strings.Contains(string(part.JSON), `"truncated":true`) {
				t.Fatalf("%s: the stream night's gear object is not clipped", c.name)
			}
		}
		replay := encodeWith(t, replayed(night), c.writers)
		if !reflect.DeepEqual(replay, retained) {
			t.Fatalf("%s: replayed pack differs from the retained-fight pack", c.name)
		}
	}
	for name, digests := range got {
		if len(digests) < 2 {
			t.Fatalf("%s: no parts", name)
		}
	}
	for _, row := range []string{"x/gear 1", "x/positions 14", "x/auras 16", "fight 16"} {
		if !slices.Contains(got["stream/all"], row) {
			t.Fatalf("stream night lacks %q: %v", row, got["stream/all"])
		}
	}
	path := filepath.Join("testdata", "extras-stream", "digests.json")
	if os.Getenv("BROWSE_EXTRAS_STREAM_UPDATE") == "1" {
		raw, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string][]string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) != len(got) {
		t.Fatalf("pinned %d packs, built %d", len(want), len(got))
	}
	for name, digests := range want {
		if !slices.Equal(digests, got[name]) {
			t.Errorf("%s: pack bytes differ from the pinned whole-night output", name)
		}
	}
}

// liveHeap is the post-GC live heap, the figure that shows what an encode
// retains rather than what it churns through.
func liveHeap() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// replayPeak encodes the night through LoadFight with the given writers and
// returns the largest live-heap growth seen at replay points: what the encode
// holds while it reads the night one fight at a time.
func replayPeak(t *testing.T, in Input, writers []Extra) (int64, Pack) {
	t.Helper()
	in = replayed(in)
	load, calls, total := in.LoadFight, 0, len(in.Result.Fights)
	var base, peak int64
	in.LoadFight = func(id string) (model.Fight, error) {
		calls++
		switch {
		case calls == 1:
			base = liveHeap()
		case calls%6 == 0 || calls == total:
			peak = max(peak, liveHeap()-base)
		}
		return load(id)
	}
	p := encodeWith(t, in, writers)
	if calls != total {
		t.Fatalf("replayed %d of %d fights", calls, total)
	}
	return peak, p
}

// TestExtrasEncodeHoldsOneFightAtATime is the memory guard for registering the
// extras: with gear, positions and auras registered, the encoder must hold no
// more than the parts it built plus about one replayed fight, as the base pack
// does. The whole-night writer API kept every fight of the night (16 here)
// resident until the end.
func TestExtrasEncodeHoldsOneFightAtATime(t *testing.T) {
	in := streamNight(t, 4000)
	var largest int64
	for _, f := range in.Result.Fights {
		largest = max(largest, int64(len(f.Events))*int64(reflect.TypeOf(model.Event{}).Size()))
	}
	basePeak, basePack := replayPeak(t, in, nil)
	extrasPeak, extrasPack := replayPeak(t, in, []Extra{GearExtra{}, Positions{}, configuredAurasForTest(t)})
	if len(extrasPack.Manifest.Extras) == 0 || len(basePack.Manifest.Extras) != 0 {
		t.Fatalf("extras=%d base extras=%d", len(extrasPack.Manifest.Extras), len(basePack.Manifest.Extras))
	}
	partBytes := func(parts []Part) (n int64) {
		for _, p := range parts {
			n += int64(len(p.Path) + len(p.JSON) + len(p.Gzip))
		}
		return n
	}
	baseBytes, extraBytes := partBytes(basePack.Parts), partBytes(extrasPack.Parts[len(basePack.Parts):])
	t.Logf("live growth: base %d MiB, with extras %d MiB (base parts %d MiB, extra parts %d MiB, largest fight %d MiB)", basePeak>>20, extrasPeak>>20, baseBytes>>20, extraBytes>>20, largest>>20)
	// At a replay point an encode may hold the parts it already built (they
	// are the pack) plus the fight in hand and the one before it (the loop's
	// previous value), with one more as slack, never the night's 16.
	for _, c := range []struct {
		name          string
		peak, allowed int64
	}{{"base", basePeak, baseBytes + 3*largest}, {"with extras", extrasPeak, baseBytes + extraBytes + 3*largest}} {
		if c.peak > c.allowed {
			t.Fatalf("%s: the encode held %d MiB at a replay point (allowed %d MiB): the night's fights stay resident", c.name, c.peak>>20, c.allowed>>20)
		}
	}
}
