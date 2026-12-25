package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// After a difficulty-0 run (an open-world map run, a zone or inferred
// difficulty 0) the source keeps a flask drunk outside for the raid's pull, so
// the copy must carry it too (Astra AST1106L Q0): met 1, Preparation 50.0 on
// source, app and copy. Since scoring 1.13.0 the same holds after a raid.
//
// Shapes (Astra's shapes.go.txt), then the raid B pull (3052, 3345):
//   - map-trash: map 1 (difficulty 0) trash, ID-0 exit, flask, B;
//   - map-boss: map 1, the outdoor Warden pull, exit, flask, B;
//   - map-listed: map 2981 with difficulty 0, a Hyjal boss, exit, flask, B;
//   - map-inferred: header, an instance-1 pull with difficulty 0 (inferred),
//     exit, flask, B;
//   - map-double: map-trash with two repeated outside zones before the flask;
//   - map-pull: map-trash without B's zone-in (B's listed pull enters);
//   - map-header (control): map-trash with a header after the flask; the
//     header cuts and clears, so nothing is credited (met 0);
//   - trash / pull: Hyjal (2981, 242) trash, or a Hyjal boss and B's pull
//     without a zone-in; the flask comes after leaving Hyjal, met 1.
func TestB1TrimKeepsGapAfterDifficultyZeroRun(t *testing.T) {
	const met1, met0 = "flask met 1 missing 0, Preparation 50.0", "flask met 0 missing 1, Preparation 25.0"
	// The first, open-world run is a worker night when its pull is admitted:
	// the outdoor Warden (no preparation measured) or a Hyjal boss pulled on a
	// difficulty-0 zone (its own flask missing).
	const none, hyjal = "flask met 0 missing 0, Preparation 0.0", "flask met 0 missing 1, Preparation 50.0"
	// Per worker night, in order; trash-only open-world runs are none.
	want := map[string][]string{
		"map-trash":    {met1},
		"map-boss":     {none, met1},
		"map-listed":   {hyjal, met1},
		"map-inferred": {hyjal, met1},
		"map-double":   {met1},
		"map-pull":     {met1},
		"map-header":   {met0},
		"trash":        {met1},
		"pull":         {hyjal, met1},
	}
	for _, k := range []string{"map-trash", "map-boss", "map-listed", "map-inferred", "map-double", "map-pull", "map-header", "trash", "pull"} {
		t.Run(k, func(t *testing.T) {
			b1TrimEveryRun(t, b1MapWire(t, k), d16gConfig(t), k, want[k])
		})
	}
}

// The same map-trash, map-header and trash shapes with the real flask (Flask
// of Distilled Wisdom, 17627) under hosted rules that require it (Astra's
// realid probe; testdata rules, no fetch).
func TestB1TrimKeepsGapAfterDifficultyZeroRunHosted(t *testing.T) {
	b, err := os.ReadFile("../raid/cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.ReplaceAll(b, []byte("900101"), []byte("17627"))
	b = bytes.ReplaceAll(b, []byte("Synthetic Flask of the Titans"), []byte("Flask of Distilled Wisdom"))
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, r := range m["roles"].(map[string]any) {
		r.(map[string]any)["flask"] = map[string]any{"required": true, "only": []int{17627}}
	}
	if b, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	h, err := cfg.LoadHostedFS(os.DirFS("../../../rules/raid"), b)
	if err != nil || !h.RulesSource().Hosted {
		t.Fatal(err)
	}
	want := map[string][]string{
		"map-trash":  {"flask met 1 missing 0, Preparation 50.0"},
		"map-header": {"flask met 0 missing 1, Preparation 25.0"},
		"trash":      {"flask met 1 missing 0, Preparation 50.0"},
	}
	for _, k := range []string{"map-trash", "map-header", "trash"} {
		t.Run(k, func(t *testing.T) {
			raw := bytes.ReplaceAll(b1MapWire(t, k), []byte("900101"), []byte("17627"))
			raw = bytes.ReplaceAll(raw, []byte("Synthetic Flask"), []byte("Flask of Distilled Wisdom"))
			if !bytes.Contains(raw, []byte(",17627,")) {
				t.Fatal("fixture: no real flask")
			}
			b1TrimEveryRun(t, raw, *h, k, want[k])
		})
	}
}

// Astra's TestASTWorldThenRaid: an open-world fight on map 1 (the Warden pull
// names difficulty 1, the zone stays 0), ID 0, then the other-raid-20s tail
// (flask outside, raid 3052). The raid credits the flask everywhere.
func TestB1TrimWorldThenRaid(t *testing.T) {
	l := newClockLog(t)
	l.header(0)
	l.zone(1, 1, "Fields", 0)
	l.wardenPull(1000)
	l.zone(70000, 0, "Out", 0)
	tail := b1Wire(t, "other-raid-20s")
	at := bytes.Index(tail, []byte("  SPELL_AURA_APPLIED,"))
	if at < 0 {
		t.Fatal("fixture: no flask")
	}
	l.b.Write(tail[lineStart(tail, at):])
	b1TrimEveryRun(t, l.b.Bytes(), d16gConfig(t), "world-then-raid", []string{"flask met 0 missing 0, Preparation 0.0", "flask met 1 missing 0, Preparation 50.0"})
}

// b1TrimEveryRun trims every worker run of raw: each copy reads back as one
// run, equivalent to the source, and source = app = copy = want[i].
func b1TrimEveryRun(t *testing.T, raw []byte, c cfg.Config, k string, want []string) {
	t.Helper()
	ctx := context.Background()
	runs, err := Analyze(ctx, bytes.NewReader(raw), c)
	if err != nil || len(runs) != len(want) {
		t.Fatalf("source: %d runs, want %d, %v", len(runs), len(want), err)
	}
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{})
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "source.log")
	if err := os.WriteFile(src, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for i, run := range runs {
		app := "none"
		for _, p := range pages {
			if bytes.Equal(p.NightFile.Bytes, run.Night.Bytes) {
				app = b1Prep(t, p.NightFile.Bytes)
			}
		}
		path, err := trimNight(ctx, t.TempDir(), src, run)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		trimmed, err := Analyze(ctx, bytes.NewReader(b), c)
		if err != nil {
			t.Fatalf("run %d trimmed: %v", i, err)
		}
		if n, m := bytes.Count(b, []byte(",900101,")), bytes.Count(raw, []byte(",900101,")); n > m {
			t.Errorf("run %d: the copy holds %d flask lines, the source %d", i, n, m)
		}
		eq := trimmedNightEquivalent(run, trimmed)
		tp := "none"
		if len(trimmed) > 0 {
			tp = b1Prep(t, trimmed[len(trimmed)-1].Night.Bytes)
		}
		sp := b1Prep(t, run.Night.Bytes)
		t.Logf("B1map | %s | run %d | offset %d first %d len %d copy %d | trimmed runs %d | source %s | app %s | trimmed %s | eq %v", k, i, run.offset, run.first, run.length, len(b), len(trimmed), sp, app, tp, eq)
		if len(trimmed) != 1 {
			t.Errorf("run %d: the trimmed copy reads back as %d runs, want 1", i, len(trimmed))
		}
		if eq != nil {
			t.Errorf("run %d: worker would refuse the night: %v", i, eq)
		}
		for name, got := range map[string]string{"source": sp, "app": app, "trimmed": tp} {
			if got != want[i] {
				t.Errorf("run %d %s: %s, want %s", i, name, got, want[i])
			}
		}
	}
}

// b1MapWire builds Astra's map-predecessor shapes (shapes.go.txt astWire).
func b1MapWire(t *testing.T, k string) []byte {
	l := newClockLog(t)
	p := l.p
	aura := func(ms int64) {
		l.line(ms, "SPELL_AURA_APPLIED", append(append(fixture.Actor(p), fixture.Actor(p)...), "900101", fixture.Text("Synthetic Flask"), "0x1", "BUFF")...)
	}
	hit := func(ms int64) {
		a := append(fixture.Actor(p), fixture.Actor(l.boss)...)
		a = append(a, "20569", fixture.Text("Practice Attack"), "0x1")
		l.line(ms, "SPELL_CAST_SUCCESS", a...)
		a = append(a, fixture.Advanced(model.Event{InfoUnit: l.boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		l.line(ms+100, "SPELL_DAMAGE", append(a, "87", "87", "-1", "1", "0", "0", "0", "0", "0", "0", "ST")...)
	}
	boss := func(ms, inst, id, diff int64) {
		d := fixture.Number(diff)
		name := fixture.Text("Practice Keeper")
		l.line(ms, "ENCOUNTER_START", fixture.Number(id), name, d, "20", fixture.Number(inst))
		l.line(ms+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24), Auras: []model.Aura{{CasterID: p.ID, SpellID: 71, Stacks: 1}}})...)
		hit(ms + 1000)
		l.line(ms+2000, "SWING_DAMAGE_LANDED", append(append(fixture.Actor(l.boss), fixture.Actor(p)...), "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")...)
		l.line(ms+60000, "ENCOUNTER_END", fixture.Number(id), name, d, "20", "1", "60000")
	}
	l.header(0)
	switch k {
	case "map-trash", "map-header", "map-pull", "map-double":
		l.zone(1, 1, "Map", 0)
		hit(1000)
	case "map-boss":
		l.zone(1, 1, "Map", 0)
		l.wardenPull(1000)
	case "map-listed":
		l.zone(1, 2981, "Map", 0)
		boss(1000, 2981, 3337, 242)
	case "map-inferred":
		boss(1000, 1, 700009, 0)
	case "trash":
		l.zone(1, 2981, "A", 242)
		hit(1000)
	case "pull":
		l.zone(1, 2981, "A", 242)
		boss(1000, 2981, 3337, 242)
	default:
		t.Fatal("shape", k)
	}
	l.zone(70000, 0, "Out", 0)
	switch k {
	case "map-header":
		aura(80000)
		l.header(81000)
	case "map-double":
		l.zone(71200, 3, "Town", 0)
		l.zone(74000, 0, "Town", 0)
		aura(80000)
	default:
		aura(80000)
	}
	if k != "pull" && k != "map-pull" {
		l.zone(150000, 3052, "B", 243)
	}
	boss(151000, 3052, 3345, 243)
	l.zone(219000, 0, "Depart", 0)
	return l.b.Bytes()
}

// Ruling R9d (Astra AST1106N Q0): the prefix takes the real exit. Inside a
// known zone, a line naming the entered instance again (2981 at difficulty 0)
// keeps fights.Build inside (fights.go:603-610); the real exit is the later ID
// 0 line. A prefix of header + 2981/242 + 2981/0 left the copy's parser inside
// 2981, so a later raid entered by its listed pull alone (3052) read as 2981
// and the worker refused it (raid.instanceId). Shapes, A then B (3052, 3345):
//   - small: trash in 2981/242, 2981/0, ID 0, ID 0 again (Astra's
//     TestASTSmall/5; A is no worker night);
//   - double: a Hyjal boss (3337) instead of the trash
//     (TestASTExitPublish/double);
//   - no-repeat: double without the second ID-0 line (refused on K and N);
//
// each with B entered by its pull alone and with an explicit 3052 zone-in.
// B's copy reads back once, equivalent, as raid 3052, and publishes: one
// merge, start/PUT/finish 1/4/1, the uploaded raw is the copy.
func TestB1TrimPrefixTakesRealExit(t *testing.T) {
	for _, k := range []string{"small", "double", "no-repeat"} {
		for _, zoneIn := range []bool{false, true} {
			name := k + "/pull-only"
			if zoneIn {
				name = k + "/zone-in"
			}
			t.Run(name, func(t *testing.T) {
				b1PublishLaterRaid(t, b1SameIDExitWire(t, k, zoneIn), k != "small")
			})
		}
	}
}

func b1SameIDExitWire(t *testing.T, k string, zoneIn bool) []byte {
	t.Helper()
	l := newClockLog(t)
	l.header(0)
	l.zone(1, 2981, "Summit", 242)
	if k == "small" {
		l.line(31000, "SWING_DAMAGE_LANDED", append(append(fixture.Actor(l.boss), fixture.Actor(l.p)...), "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")...)
	} else {
		l.hyjalPull(1000, 3337)
	}
	l.zone(70000, 2981, "Summit", 0)
	l.zone(71000, 0, "Out", 0)
	if k != "no-repeat" {
		l.zone(72000, 0, "Town", 0)
	}
	tail := b1Wire(t, "other-raid-20s")
	needle := "  ENCOUNTER_START,3345,"
	if zoneIn {
		needle = "  ZONE_CHANGE,3052,"
	}
	at := bytes.Index(tail, []byte(needle))
	if at < 0 {
		t.Fatal("fixture: no", needle)
	}
	l.b.Write(tail[lineStart(tail, at):])
	raw := l.b.Bytes()
	if !bytes.Contains(raw, []byte("  ZONE_CHANGE,2981,\"Summit\",0")) {
		t.Fatal("fixture: no same-id difficulty-0 line")
	}
	if got := bytes.Contains(raw, []byte("  ZONE_CHANGE,3052,")); got != zoneIn {
		t.Fatalf("fixture: B zone-in %v, want %v", got, zoneIn)
	}
	return raw
}

// b1PublishLaterRaid trims the last worker night of raw (raid B) and publishes
// it through the fake site; with twoNights, A is a worker night as well.
func b1PublishLaterRaid(t *testing.T, raw []byte, twoNights bool) {
	t.Helper()
	ctx := context.Background()
	c := rules(t)
	runs, err := Analyze(ctx, bytes.NewReader(raw), c)
	want := 1
	if twoNights {
		want = 2
	}
	if err != nil || len(runs) != want {
		t.Fatalf("source: %d runs, want %d, %v", len(runs), want, err)
	}
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{})
	if err != nil || len(pages) != 2 || !bytes.Equal(pages[1].NightFile.Bytes, runs[len(runs)-1].Night.Bytes) {
		t.Fatalf("app: %d pages, %v", len(pages), err)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "raw")
	if err := os.WriteFile(src, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var copyB []byte
	for i, run := range runs {
		path, err := trimNight(ctx, t.TempDir(), src, run)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		trimmed, err := Analyze(ctx, bytes.NewReader(b), c)
		if err != nil || len(trimmed) != 1 {
			t.Fatalf("run %d: the copy reads back as %d runs, %v", i, len(trimmed), err)
		}
		if eq := trimmedNightEquivalent(run, trimmed); eq != nil {
			t.Fatalf("run %d: worker would refuse the night: %v", i, eq)
		}
		copyB = b
	}
	b := runs[len(runs)-1]
	trimmed, _ := Analyze(ctx, bytes.NewReader(copyB), c)
	for label, night := range map[string][]byte{"source": b.Night.Bytes, "copy": trimmed[0].Night.Bytes} {
		var m struct {
			Raid struct {
				InstanceID int64 `json:"instanceId"`
			} `json:"raid"`
		}
		if err := json.Unmarshal(night, &m); err != nil || m.Raid.InstanceID != 3052 {
			t.Fatalf("%s raid.instanceId %d, want 3052 (%v)", label, m.Raid.InstanceID, err)
		}
	}
	ids := make([]string, len(runs))
	for i, run := range runs {
		ids[i] = run.NightID
	}
	f := newFakeSite(t, copyB, withNextSession(t, raw))
	f.night = b.NightID
	sharedNightSource(t, f, raw, ids)
	for i := range f.sources {
		f.sources[i].Manifest.NightIDs = ids
	}
	z, err := Run(ctx, pipelineMergeConfig(t, f), io.Discard)
	starts, puts, finishes := f.published()
	t.Logf("B1exit | offset %d first %d len %d copy %d | merged %d start/PUT/finish %d/%d/%d | %v", b.offset, b.first, b.length, len(copyB), z.Merged, starts, puts, finishes, err)
	if err != nil || z.Merged != 1 || starts != 1 || puts != 4 || finishes != 1 {
		t.Fatalf("not published: merged %d start/PUT/finish %d/%d/%d failures %+v, %v", z.Merged, starts, puts, finishes, z.Failures, err)
	}
	if !bytes.Equal(copyB, f.uploadedRaw(t)) || f.manifest.RawHash != sum(copyB) {
		t.Fatal("the uploaded raw is not the copy")
	}
}
