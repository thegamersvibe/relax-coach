package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// TestRaidEventPartSizes is a private measurement for the W-PARITY P0 event
// part. It runs only with RELAX_EVENT_SIZES_LOG (a combat log) and
// RELAX_EVENT_SIZES_OUT (a private JSON-lines file). It writes counts and sizes
// only: no names, unit ids, spell names or fight ids, so its output may be
// summarised in a report. Real logs and outputs stay outside the repository.
func TestRaidEventPartSizes(t *testing.T) {
	logPath, outPath := os.Getenv("RELAX_EVENT_SIZES_LOG"), os.Getenv("RELAX_EVENT_SIZES_OUT")
	if logPath == "" || outPath == "" {
		t.Skip("private measurement: set RELAX_EVENT_SIZES_LOG and RELAX_EVENT_SIZES_OUT")
	}
	raw, err := os.Open(logPath)
	if err != nil {
		t.Fatal("log open failed")
	}
	defer raw.Close()
	out, err := os.OpenFile(outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal("output open failed")
	}
	defer out.Close()
	m := &eventMeasure{values: map[string]map[string]any{}, fights: map[string]model.Fight{}}
	if err := raidBrowseExtras.Register(m); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raidBrowseExtras = browse.Registry{} })
	pages, err := readRaidPagesSelected(raw, nil, raidPrepConfig(t), "", -1, true)
	if err != nil {
		t.Fatal("pipeline failed")
	}
	enc := json.NewEncoder(out)
	var full *fights.Result
	for runIndex, page := range pages {
		if len(page.BrowsePacks) == 0 {
			_ = enc.Encode(map[string]any{"run": runIndex, "pack": false, "error": page.BrowseError != "", "dungeon": page.Dungeon, "nonRaid": page.NonRaidLabel != "", "bosses": page.Bosses, "trash": page.Trash, "players": page.Players})
			// Measurement only: a run the app does not pack is encoded as a raid
			// with every fight marked a complete boss (missing encounter id,
			// duration and outcome filled; trash ids rehashed to the boss id form), so every fight player has a summary
			// row to compare with. Totals do not read those fields. The record
			// keeps the fight's real boss flag.
			if full == nil {
				full = readAll(t, raw)
			}
			run := full.Runs[runIndex]
			pseudo := make([]model.Fight, len(run.Fights))
			real := map[string]bool{}
			for i, f := range run.Fights {
				if strings.Contains(f.ID, ":") || len(f.ID) != 64 {
					sum := sha256.Sum256([]byte(f.ID))
					f.ID = hex.EncodeToString(sum[:])
				}
				if f.Name == "" {
					f.Name = "Pull"
				}
				real[f.ID] = f.Boss
				f.Boss, f.Partial = true, false
				if f.EncounterID == 0 {
					f.EncounterID = 1
				}
				if !f.DurationMs.Present {
					f.DurationMs = model.Some(max(1, f.EndMs-f.StartMs))
				}
				if !f.Success.Present {
					f.Success = model.Some(1)
				}
				pseudo[i] = f
			}
			c := raidPrepConfig(t)
			in := browse.Input{Result: result.Input{Kind: model.RunRaid, ConfigVersion: c.Scoring.Version, InstanceID: model.Some(run.InstanceID), Fights: pseudo, Roster: run.Roster}, Engine: "measure", AdvancedLogging: run.Advanced, DeathWindowMs: c.Scoring.Death.WindowMs}
			file, err := result.Encode(in.Result)
			if err != nil {
				_ = enc.Encode(map[string]any{"run": runIndex, "pseudo": "night file refused: " + err.Error()})
				continue
			}
			in.NightFile = file
			pm := &eventMeasure{values: m.values, fights: m.fights, realBoss: real}
			var reg browse.Registry
			_ = reg.Register(pm)
			p, err := reg.Encode(in)
			if err != nil {
				_ = enc.Encode(map[string]any{"run": runIndex, "pseudo": "pack refused: " + err.Error()})
				continue
			}
			parts := []packPart{}
			for _, x := range p.Parts {
				parts = append(parts, packPart{x.Path, x.Gzip})
			}
			report(t, enc, runIndex, true, parts, p.Manifest.TotalBytes, pm.order[0], pm)
			continue
		}
		pack := page.BrowsePacks[len(page.BrowsePacks)-1] // format 2
		parts := []packPart{}
		for _, x := range pack.Parts {
			parts = append(parts, packPart{x.Path, x.Gzip})
		}
		var manifest struct{ TotalBytes int }
		_ = json.Unmarshal(pack.Manifest, &manifest)
		report(t, enc, runIndex, false, parts, manifest.TotalBytes, m.order[packedIndex(pages, runIndex)], m)
	}
}

type packPart struct {
	path string
	gzip []byte
}

func packedIndex(pages []raidPageModel, run int) int {
	n := 0
	for i := 0; i < run; i++ {
		if len(pages[i].BrowsePacks) > 0 {
			n++
		}
	}
	return n
}

func readAll(t *testing.T, raw io.ReadSeeker) *fights.Result {
	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	params := raidFightParams(raidPrepConfig(t))
	params.DetailsFor = func(model.Fight) bool { return true }
	var parsed logfmt.ParseReport
	full, err := fights.Read(raw, func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, params)
	if err != nil {
		t.Fatal("detailed parse failed")
	}
	return &full
}

func report(t *testing.T, enc *json.Encoder, runIndex int, pseudo bool, packParts []packPart, total int, order []string, m *eventMeasure) {
	slices, parts := map[string]map[string]any{}, map[string][]byte{}
	for _, p := range packParts {
		data := gunzip(t, p.gzip)
		name := p.path[strings.LastIndex(p.path, "/")+1:]
		if strings.HasPrefix(name, "fight-") {
			var v map[string]any
			if json.Unmarshal(data, &v) != nil {
				t.Fatal("slice decode failed")
			}
			slices[v["fightId"].(string)] = v
		}
		if i := strings.Index(p.path, "/x/events/"); i >= 0 {
			parts[strings.Split(p.path[i+len("/x/events/"):], "/")[0]] = data
		}
	}
	_ = enc.Encode(map[string]any{"run": runIndex, "pack": true, "pseudo": pseudo, "manifestBytes": total, "eventParts": len(parts)})
	for index, id := range order {
		f, value := m.fights[id], m.values[id]
		if m.realBoss != nil {
			f.Boss = m.realBoss[id]
		}
		rec := measureFight(t, f, value)
		rec["run"], rec["fight"], rec["pseudo"] = runIndex, index, pseudo
		rec["inPack"] = parts[id] != nil
		if parts[id] != nil {
			canonical, _ := result.Canonical(value)
			rec["packBytesEqual"] = bytes.Equal(canonical, parts[id])
		}
		if slice := slices[id]; slice != nil {
			rec["roundTrip"] = roundTrip(value, slice)
		}
		_ = enc.Encode(rec)
	}
}

type eventMeasure struct {
	values   map[string]map[string]any
	fights   map[string]model.Fight
	order    [][]string
	realBoss map[string]bool
}

func (*eventMeasure) Kind() string { return "events" }
func (m *eventMeasure) Write(night browse.Night, fights []model.Fight) ([]browse.ExtraObject, error) {
	ids := []string{}
	for _, f := range fights {
		v, err := browse.EventPart(night, f)
		if err != nil {
			return nil, err
		}
		// Keep counts only; drop the events to bound memory.
		stripped := f
		stripped.Events = dropped(f)
		m.values[f.ID], m.fights[f.ID] = v, stripped
		ids = append(ids, f.ID)
	}
	m.order = append(m.order, ids)
	return browse.Events{}.Write(night, fights)
}

// dropped keeps one marker event per event the part does not write, by kind.
func dropped(f model.Fight) []model.Event {
	out := []model.Event{}
	for _, e := range f.Events {
		switch {
		case e.Kind == model.Damage && e.Stream == model.SwingSource:
			out = append(out, model.Event{Kind: model.Damage, Stream: model.SwingSource})
		case e.Kind == model.UnitDied && !e.IsDeath():
			out = append(out, model.Event{Kind: model.UnitDied})
		case e.Kind == model.AuraRefresh || e.Kind == model.AuraBroken || e.Kind == model.CastFailed || e.Kind == model.PartyKill || e.Kind == model.Other:
			out = append(out, model.Event{Kind: e.Kind})
		}
	}
	return out
}

func gunzip(t *testing.T, b []byte) []byte {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal("gzip failed")
	}
	data, err := io.ReadAll(z)
	if err != nil {
		t.Fatal("gzip read failed")
	}
	return data
}

func sizes(v any) (int, int) {
	raw, err := result.Canonical(v)
	if err != nil {
		panic(err)
	}
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = z.Write(raw)
	_ = z.Close()
	return len(raw), buf.Len()
}

func copyPart(v map[string]any) (map[string]any, map[string]any) {
	out := map[string]any{}
	for k, x := range v {
		out[k] = x
	}
	ev := map[string]any{}
	for k, x := range v["events"].(map[string]any) {
		ev[k] = x
	}
	out["events"] = ev
	return out, ev
}

func measureFight(t *testing.T, f model.Fight, v map[string]any) map[string]any {
	duration := f.EndMs - f.StartMs
	if f.DurationMs.Present {
		duration = f.DurationMs.V
	}
	ev := v["events"].(map[string]any)
	n := len(ev["t"].([]any))
	rec := map[string]any{"boss": f.Boss, "partial": f.Partial, "durationMs": duration, "events": n, "advanced": v["advanced"],
		"units": len(v["units"].([]any)), "spells": len(v["spells"].([]any))}
	rec["json"], rec["gzip"] = sizes(v)
	drop := map[string]int{}
	for _, e := range f.Events {
		name := e.Kind.String()
		if e.Kind == model.Damage {
			name = "SwingSource"
		}
		if e.Kind == model.UnitDied {
			name = "FeignDeath"
		}
		drop[name]++
	}
	rec["dropped"] = drop
	cols := map[string][2]int{}
	for c, x := range ev {
		r, g := sizes(x)
		cols[c] = [2]int{r, g}
	}
	for _, table := range []string{"units", "spells"} {
		r, g := sizes(v[table])
		cols["table:"+table] = [2]int{r, g}
	}
	rec["columns"] = cols
	// Per kind: rows, and gzip of the part restricted to that kind's rows.
	kinds := map[string][3]int{}
	byKind := map[int][]int{}
	for i, k := range ev["k"].([]any) {
		byKind[k.(int)] = append(byKind[k.(int)], i)
	}
	for k, rows := range byKind {
		part, cut := copyPart(v)
		for c, x := range ev {
			all := x.([]any)
			sel := make([]any, len(rows))
			for j, i := range rows {
				sel[j] = all[i]
			}
			cut[c] = sel
		}
		part["count"] = len(rows)
		r, g := sizes(part)
		kinds[browse.EventKinds[k]] = [3]int{len(rows), r, g}
	}
	rec["kinds"] = kinds
	variants := map[string][2]int{}
	// V1: delta-encoded time.
	{
		part, cut := copyPart(v)
		ts := ev["t"].([]any)
		d := make([]any, len(ts))
		var prev int64
		for i, x := range ts {
			d[i] = x.(int64) - prev
			prev = x.(int64)
		}
		cut["t"] = d
		r, g := sizes(part)
		variants["deltaTime"] = [2]int{r, g}
	}
	if v["advanced"] == true {
		// V2: advanced fields only on damage and heal rows.
		part, cut := copyPart(v)
		for _, c := range browse.EventAdvancedColumns {
			all := ev[c].([]any)
			sel := make([]any, len(all))
			for i, k := range ev["k"].([]any) {
				if k.(int) == 0 || k.(int) == 2 {
					sel[i] = all[i]
				}
			}
			cut[c] = sel
		}
		r, g := sizes(part)
		variants["advancedOnDamageHealOnly"] = [2]int{r, g}
		// V3: no position columns; V4: no advanced columns at all.
		part, cut = copyPart(v)
		delete(cut, "x")
		delete(cut, "y")
		r, g = sizes(part)
		variants["noPosition"] = [2]int{r, g}
		part, cut = copyPart(v)
		for _, c := range browse.EventAdvancedColumns {
			delete(cut, c)
		}
		r, g = sizes(part)
		variants["noAdvanced"] = [2]int{r, g}
	}
	// V5: no aura rows (applied, removed, stack).
	{
		part, cut := copyPart(v)
		keep := []int{}
		for i, k := range ev["k"].([]any) {
			if k.(int) < 6 || k.(int) > 8 {
				keep = append(keep, i)
			}
		}
		for c, x := range ev {
			all := x.([]any)
			sel := make([]any, len(keep))
			for j, i := range keep {
				sel[j] = all[i]
			}
			cut[c] = sel
		}
		part["count"] = len(keep)
		r, g := sizes(part)
		variants["noAuras"] = [2]int{r, g}
	}
	rec["variants"] = variants
	return rec
}

// roundTrip compares per-player damage, healing and damage taken summed from
// the part (the documented site rule) with the base slice's player rows.
func roundTrip(v map[string]any, slice map[string]any) map[string]any {
	units := v["units"].([]any)
	credit := func(u any) int {
		if u == nil {
			return -2
		}
		row := units[u.(int)].(map[string]any)
		if p, ok := row["player"].(int); ok {
			return p
		}
		if o, ok := row["owner"].(int); ok {
			if p, ok := units[o].(map[string]any)["player"].(int); ok {
				return p
			}
			return -2
		}
		if row["kind"] == "pet" {
			return -1
		}
		return -2
	}
	ev := v["events"].(map[string]any)
	got := map[int][3]int64{}
	for i, k := range ev["k"].([]any) {
		if k.(int) != 0 && k.(int) != 2 {
			continue
		}
		var n int64
		if a, ok := ev["amount"].([]any)[i].(int64); ok {
			n = max(0, a)
		}
		over := ev["overkill"].([]any)[i]
		if k.(int) == 2 {
			over = ev["overheal"].([]any)[i]
		}
		if o, ok := over.(int64); ok {
			n = max(0, n-o)
		}
		add := func(who, metric int) {
			if who != -2 {
				x := got[who]
				x[metric] += n
				got[who] = x
			}
		}
		if k.(int) == 2 {
			add(credit(ev["src"].([]any)[i]), 1)
		} else {
			add(credit(ev["src"].([]any)[i]), 0)
			add(credit(ev["dst"].([]any)[i]), 2)
		}
	}
	want := map[int][3]int64{}
	for _, r := range slice["players"].([]any) {
		row := r.(map[string]any)
		who := -1
		if p, ok := row["player"].(float64); ok {
			who = int(p)
		}
		want[who] = [3]int64{int64(row["damage"].(float64)), int64(row["healing"].(float64)), int64(row["damageTaken"].(float64))}
	}
	mismatch := []string{}
	for who, x := range want {
		if got[who] != x {
			for metric, name := range []string{"damage", "healing", "damageTaken"} {
				if got[who][metric] != x[metric] {
					mismatch = append(mismatch, name)
				}
			}
		}
	}
	extra := 0
	for who, x := range got {
		if _, ok := want[who]; !ok && x != ([3]int64{}) {
			extra++
		}
	}
	sort.Strings(mismatch)
	return map[string]any{"rows": len(want), "equal": len(mismatch) == 0 && extra == 0, "mismatches": mismatch, "uncreditedRows": extra}
}
