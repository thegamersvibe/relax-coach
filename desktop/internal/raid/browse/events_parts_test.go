package browse

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// rowsFight is a synthetic fight with exactly n written rows (invented names).
func rowsFight(id string, boss bool, n int) (Night, model.Fight) {
	p := mt.Player("Practice-Counter")
	mob := mt.Creature("Practice Dummy", 50)
	f := model.Fight{ID: strings.Repeat(id, 64), Boss: boss, StartMs: 1000, EndMs: 1000 + int64(n)*10, Players: []model.Actor{p}}
	if boss {
		f.DurationMs, f.Success = model.Some(int64(n)*10), model.Some(1)
	}
	f.Events = make([]model.Event, 0, n)
	for i := 0; i < n; i++ {
		f.Events = append(f.Events, mt.At(int64(1000+i*10)).Src(p).Dst(mob).Spell(int64(900000+i%5), "Practice Tap").Damage(int64(10+i%89), -1).Build())
	}
	return Night{Players: []model.Actor{p}}, f
}

func partsOf(t *testing.T, w Events, night Night, f model.Fight) EventFight {
	t.Helper()
	fp, err := EventFightParts(night, f, w.Caps())
	if err != nil {
		t.Fatal(err)
	}
	return fp
}

func canonicalOf(t *testing.T, v map[string]any) []byte {
	t.Helper()
	raw, err := result.Canonical(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestEventLimitsAsRuled(t *testing.T) {
	if limits.EventPartRows != 25000 || limits.EventFightBytes != 4<<20 || limits.EventTrashBytes != 40<<20 {
		t.Fatalf("event limits %d rows, %d fight, %d trash", limits.EventPartRows, limits.EventFightBytes, limits.EventTrashBytes)
	}
	// The per-part limits are the seam's and can only be lowered, never raised.
	if c := (Events{PartGzipBytes: 1 << 30, PartJSONBytes: 1 << 30}).Caps(); c.PartGzip != limits.SliceBytes || c.PartJSON != limits.ExtraJSONBytes {
		t.Fatalf("part caps above the seam: %+v", c)
	}
	if c := (Events{}).Caps(); c != (EventCaps{Rows: 25000, PartGzip: limits.SliceBytes, PartJSON: limits.ExtraJSONBytes, FightGzip: 4 << 20, TrashGzip: 40 << 20, BossGzip: 20 << 20}) {
		t.Fatalf("default caps %+v", c)
	}
}

// The boss budget is 20 MiB gzip per night; a writer may lower it, never
// raise it. With the 40 MiB trash budget and the largest possible notes, the
// events lane stays under the seam's 64 MiB pack cap by construction.
func TestEventBossBudgetAsRuled(t *testing.T) {
	if limits.EventBossBytes != 20<<20 {
		t.Fatalf("boss budget %d, want 20 MiB", limits.EventBossBytes)
	}
	if c := (Events{BossGzipBytes: limits.EventBossBytes + 1}).Caps(); c.BossGzip != limits.EventBossBytes {
		t.Fatalf("boss budget raised to %d", c.BossGzip)
	}
	if c := (Events{BossGzipBytes: 7}).Caps(); c.BossGzip != 7 {
		t.Fatalf("boss budget not lowered: %d", c.BossGzip)
	}
	f := model.Fight{ID: strings.Repeat("f", 64), Boss: true, StartMs: 1, EndMs: 1 << 40, DurationMs: model.Some(int64(1) << 40)}
	note := 0
	for _, reason := range EventOmitReasons {
		_, gz, err := EventPartSize(eventNote(f, 1<<62, reason).Value)
		if err != nil {
			t.Fatal(err)
		}
		note = max(note, gz)
	}
	if lane := limits.EventTrashBytes + limits.EventBossBytes + limits.MaxExtras*note; note > 1024 || lane >= limits.Format2Bytes {
		t.Fatalf("events lane %d bytes (note %d), pack cap %d", lane, note, limits.Format2Bytes)
	}
}

// 25,000 rows fit one part; 25,001 rows make two (25,000 and 1), each with the
// fight's full tables, and the parts together are the single-part rows.
func TestEventChunkBoundaries(t *testing.T) {
	for _, c := range []struct {
		rows   int
		counts []int
	}{{25000, []int{25000}}, {25001, []int{25000, 1}}} {
		night, f := rowsFight("e", true, c.rows)
		fp := partsOf(t, Events{}, night, f)
		if fp.Omitted != "" || fp.Rows != c.rows || len(fp.Objects) != len(c.counts) {
			t.Fatalf("%d rows: %d parts, omitted %q", c.rows, len(fp.Objects), fp.Omitted)
		}
		whole, err := EventPart(night, f)
		if err != nil {
			t.Fatal(err)
		}
		joined := map[string][]any{}
		for seq, o := range fp.Objects {
			v := o.Value
			if o.Seq != seq || o.FightID != f.ID || v["seq"] != seq || v["parts"] != len(c.counts) || v["first"] != seq*25000 || v["count"] != c.counts[seq] || v["total"] != c.rows {
				t.Fatalf("%d rows, part %d: seq %v parts %v first %v count %v", c.rows, seq, v["seq"], v["parts"], v["first"], v["count"])
			}
			for _, k := range []string{"units", "spells", "missTypes", "bossDeaths", "durationMs", "spanMs", "advanced", "kinds"} {
				if !reflect.DeepEqual(v[k], whole[k]) {
					t.Fatalf("part %d table %s differs from the fight's", seq, k)
				}
			}
			for col, xs := range v["events"].(object) {
				if len(xs.([]any)) != c.counts[seq] {
					t.Fatalf("part %d column %s: %d rows", seq, col, len(xs.([]any)))
				}
				joined[col] = append(joined[col], xs.([]any)...)
			}
		}
		for col, xs := range whole["events"].(object) {
			if !reflect.DeepEqual(joined[col], xs) {
				t.Fatalf("%d rows: column %s differs once joined", c.rows, col)
			}
		}
	}
}

// A small row limit exercises the same split through the real pack: numbered
// paths, the seam accepts every seq, and the bytes repeat exactly.
func TestEventPartsThroughPackDeterministic(t *testing.T) {
	in, _ := eventFixture(t)
	w := Events{PartEvents: 10}
	a, _, _ := encodeEvents(t, in, w)
	b, _, _ := encodeEvents(t, in, w)
	id := in.Result.Fights[0].ID
	paths := []string{}
	for i, x := range a.Parts {
		if strings.Contains(x.Path, "/x/events/") {
			paths = append(paths, x.Path[strings.Index(x.Path, "/x/events/"):])
			v := obj(t, x.JSON)
			if v["parts"] != float64(3) || v["omitted"] != nil {
				t.Fatalf("part %s: parts %v", x.Path, v["parts"])
			}
		}
		if !bytes.Equal(x.Gzip, b.Parts[i].Gzip) || x.Path != b.Parts[i].Path {
			t.Fatal("same input gave different bytes")
		}
	}
	want := []string{"/x/events/" + id + "/000.json.gz", "/x/events/" + id + "/001.json.gz", "/x/events/" + id + "/002.json.gz"}
	if !reflect.DeepEqual(paths, want) || !bytes.Equal(a.ManifestJSON, b.ManifestJSON) || len(a.Manifest.Extras) != 3 {
		t.Fatalf("paths %v", paths)
	}
}

// The per-part JSON and gzip limits: a part exactly at a limit is kept; one
// byte over omits the fight's events whole, with the note.
func TestEventPartByteLimits(t *testing.T) {
	night, f := rowsFight("a", true, 1200)
	w := Events{PartEvents: 500}
	fp := partsOf(t, w, night, f)
	if len(fp.Objects) != 3 {
		t.Fatalf("want 3 parts, got %d", len(fp.Objects))
	}
	maxRaw, maxGzip := 0, 0
	for _, o := range fp.Objects {
		raw, gz, err := EventPartSize(o.Value)
		if err != nil {
			t.Fatal(err)
		}
		maxRaw, maxGzip = max(maxRaw, raw), max(maxGzip, gz)
	}
	for _, c := range []struct {
		w    Events
		kept bool
	}{
		{Events{PartEvents: 500, PartGzipBytes: maxGzip}, true},
		{Events{PartEvents: 500, PartGzipBytes: maxGzip - 1}, false},
		{Events{PartEvents: 500, PartJSONBytes: maxRaw}, true},
		{Events{PartEvents: 500, PartJSONBytes: maxRaw - 1}, false},
	} {
		got := partsOf(t, c.w, night, f)
		if c.kept && (got.Omitted != "" || len(got.Objects) != 3) {
			t.Fatalf("%+v: omitted %q", c.w, got.Omitted)
		}
		if !c.kept {
			checkNote(t, got, f, "partBytes", 1200)
		}
	}
}

func checkNote(t *testing.T, got EventFight, f model.Fight, reason string, rows int) {
	t.Helper()
	if got.Omitted != reason || got.Gzip != 0 || len(got.Objects) != 1 {
		t.Fatalf("want one %s note, got %q with %d objects", reason, got.Omitted, len(got.Objects))
	}
	o := got.Objects[0]
	v := o.Value
	if o.Seq != 0 || o.FightID != f.ID || v["seq"] != 0 || v["parts"] != 1 || v["count"] != 0 || v["total"] != rows || v["kind"] != "events" {
		t.Fatalf("note envelope %v", v)
	}
	if !reflect.DeepEqual(v["omitted"], object{"reason": reason}) {
		t.Fatalf("note reason %v", v["omitted"])
	}
	for _, c := range EventColumns {
		if len(v["events"].(object)[c].([]any)) != 0 {
			t.Fatalf("a note carries rows in %s", c)
		}
	}
	if len(v["units"].([]any)) != 0 || len(v["spells"].([]any)) != 0 || len(v["bossDeaths"].([]any)) != 0 {
		t.Fatal("a note carries tables")
	}
}

// The per-fight cap: the fight's parts together exactly at the cap are kept;
// one byte over omits the fight's events whole. The fight stays in the pack.
func TestEventFightCapOmitsWhole(t *testing.T) {
	night, f := rowsFight("b", true, 1200)
	w := Events{PartEvents: 500}
	total := partsOf(t, w, night, f).Gzip
	if got := partsOf(t, Events{PartEvents: 500, FightGzipBytes: total}, night, f); got.Omitted != "" || len(got.Objects) != 3 {
		t.Fatalf("at the cap: omitted %q", got.Omitted)
	}
	checkNote(t, partsOf(t, Events{PartEvents: 500, FightGzipBytes: total - 1}, night, f), f, "fightBytes", 1200)

	// Through the pack: the slice and summary stay; the manifest has the note.
	in, _ := eventFixture(t)
	fp := partsOf(t, Events{PartEvents: 10}, Night{Players: in.Result.NightRoster()}, in.Result.Fights[0])
	p, slice, part := encodeEvents(t, in, Events{PartEvents: 10, FightGzipBytes: fp.Gzip - 1})
	if slice == nil || part == nil || len(p.Manifest.Extras) != 1 || part["omitted"].(map[string]any)["reason"] != "fightBytes" {
		t.Fatalf("over-cap fight in the pack: extras %d, note %v", len(p.Manifest.Extras), part)
	}
	b := obj(t, p.Parts[0].JSON)
	if b["fights"].([]any)[0].(map[string]any)["hasSlice"] != true {
		t.Fatal("the fight itself must stay")
	}
}

// The seam numbers objects 000..999; the per-fight parts cap the site shares
// (eventFightParts, 16) is inside that range: 16 parts fit, 17 do not.
func TestEventSeqLimit(t *testing.T) {
	n := limits.EventFightParts
	for _, c := range []struct {
		rows int
		kept bool
	}{{n, true}, {n + 1, false}} {
		night, f := rowsFight("c", false, c.rows)
		got := partsOf(t, Events{PartEvents: 1}, night, f)
		if c.kept && (got.Omitted != "" || len(got.Objects) != n || got.Objects[n-1].Seq != n-1 || n-1 > maxExtraSeq) {
			t.Fatalf("%d rows: %q, %d parts", c.rows, got.Omitted, len(got.Objects))
		}
		if !c.kept {
			checkNote(t, got, f, "fightBytes", c.rows)
		}
	}
}

// Bosses are never charged to the trash budget (they have their own): a boss
// after the trash budget ran out, and a boss larger than the whole trash
// budget, are both kept. Trash that does not fit gets the note; the budget's
// edge is inclusive.
func TestEventTrashBudgetBossesAlways(t *testing.T) {
	n1, t1 := rowsFight("1", false, 300)
	_, b2 := rowsFight("2", true, 3000)
	_, t3 := rowsFight("3", false, 400) // larger than t1
	_, b4 := rowsFight("4", true, 2000)
	night := n1
	trash := partsOf(t, Events{}, night, t1).Gzip
	trash3 := partsOf(t, Events{}, night, t3).Gzip
	boss := partsOf(t, Events{}, night, b2).Gzip
	if boss <= trash+trash3 || trash3 <= trash {
		t.Fatalf("fixture: boss %d, trash %d and %d", boss, trash, trash3)
	}
	run := func(budget int) (kept, notes string) {
		objects, err := Events{TrashGzipBytes: budget}.Write(night, []model.Fight{t1, b2, t3, b4})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range objects {
			if o.Value["omitted"] == nil {
				kept += o.FightID[:1]
			} else if o.Value["omitted"].(object)["reason"] == "trashBudget" {
				notes += o.FightID[:1]
			}
		}
		return
	}
	for _, c := range []struct {
		budget      int
		kept, notes string
	}{
		{trash + trash3, "1234", ""},
		{trash + trash3 - 1, "124", "3"},
		{trash, "124", "3"},
		{trash - 1, "24", "13"},
	} {
		if kept, notes := run(c.budget); kept != c.kept || notes != c.notes {
			t.Fatalf("budget %d: kept %q notes %q, want %q %q", c.budget, kept, notes, c.kept, c.notes)
		}
	}
}

// budgetRun writes the fights and returns, per fight id letter, the kept ids
// and the noted ids with their reasons.
func budgetRun(t *testing.T, w Events, night Night, fights []model.Fight) (kept, notes string) {
	t.Helper()
	objects, err := w.Write(night, fights)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range objects {
		if o.Value["omitted"] == nil {
			kept += o.FightID[:1]
		} else {
			reason := o.Value["omitted"].(object)["reason"].(string)
			if !slices.Contains(EventOmitReasons, reason) {
				t.Fatalf("reason %q is not in the closed list", reason)
			}
			notes += o.FightID[:1] + ":" + reason + " "
		}
	}
	return kept, strings.TrimSpace(notes)
}

// The boss budget mirrors the trash budget: bosses are charged in night order;
// exactly at the budget is kept, one byte over gives that boss the bossBudget
// note (not charged), and a later smaller boss that still fits is written.
func TestEventBossBudget(t *testing.T) {
	night, b1 := rowsFight("1", true, 300)
	_, t2 := rowsFight("2", false, 500)
	_, b3 := rowsFight("3", true, 3000)
	_, b4 := rowsFight("4", true, 400)
	fights := []model.Fight{b1, t2, b3, b4}
	s1, tr, s3, s4 := partsOf(t, Events{}, night, b1).Gzip, partsOf(t, Events{}, night, t2).Gzip, partsOf(t, Events{}, night, b3).Gzip, partsOf(t, Events{}, night, b4).Gzip
	if s3 <= s1+s4 || s4 <= s1 {
		t.Fatalf("fixture: bosses %d %d %d", s1, s3, s4)
	}
	for _, c := range []struct {
		boss, trash int
		kept, notes string
	}{
		{s1 + s3 + s4, 0, "1234", ""},
		{s1 + s3 + s4 - 1, 0, "123", "4:bossBudget"},
		{s1 + s4, 0, "124", "3:bossBudget"},
		{s1 + s4 - 1, 0, "12", "3:bossBudget 4:bossBudget"},
		{s1, 0, "12", "3:bossBudget 4:bossBudget"},
		{s3, 0, "124", "3:bossBudget"},
		{s1 - 1, 0, "2", "1:bossBudget 3:bossBudget 4:bossBudget"},
		{1, 0, "2", "1:bossBudget 3:bossBudget 4:bossBudget"},
		// The trash budget is unaffected by bosses, and the reverse.
		{1, tr, "2", "1:bossBudget 3:bossBudget 4:bossBudget"},
		{0, tr, "1234", ""},
		{0, tr - 1, "134", "2:trashBudget"},
		{s1 + s3 + s4, tr - 1, "134", "2:trashBudget"},
		{s1 + s3 + s4 - 1, tr, "123", "4:bossBudget"},
	} {
		kept, notes := budgetRun(t, Events{BossGzipBytes: c.boss, TrashGzipBytes: c.trash}, night, fights)
		if kept != c.kept || notes != c.notes {
			t.Fatalf("boss %d trash %d: kept %q notes %q, want %q %q", c.boss, c.trash, kept, notes, c.kept, c.notes)
		}
	}
	// The note is the closed shape: seq 0, no rows, the fight's row total.
	s := Events{BossGzipBytes: s1}.Stream(night)
	for _, f := range fights[:3] {
		objects, err := s.Fight(f)
		if err != nil {
			t.Fatal(err)
		}
		if f.ID == b3.ID {
			checkNote(t, EventFight{Objects: objects, Omitted: "bossBudget"}, b3, "bossBudget", 3000)
		}
	}
	// A boss already noted for the fight cap is not charged to the budget.
	kept, notes := budgetRun(t, Events{BossGzipBytes: s1 + s4, FightGzipBytes: s3 - 1}, night, fights)
	if kept != "124" || notes != "3:fightBytes" {
		t.Fatalf("fight cap before the boss budget: kept %q notes %q", kept, notes)
	}
	// Same input, same bytes.
	w := Events{BossGzipBytes: s1 + s4}
	a, err := w.Write(night, fights)
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.Write(night, fights)
	if err != nil || len(a) != len(b) {
		t.Fatalf("second write: %v, %d vs %d objects", err, len(a), len(b))
	}
	for i := range a {
		if a[i].FightID != b[i].FightID || a[i].Seq != b[i].Seq || !bytes.Equal(canonicalOf(t, a[i].Value), canonicalOf(t, b[i].Value)) {
			t.Fatalf("object %d differs between runs", i)
		}
	}
}

// Through the real pack: a boss over the boss budget keeps its fight and slice;
// its events lane is the one bossBudget note.
func TestEventBossBudgetThroughPack(t *testing.T) {
	in, _ := eventFixture(t)
	f := in.Result.Fights[0]
	if !f.Boss {
		t.Fatal("fixture: the first fight must be a boss")
	}
	fp := partsOf(t, Events{}, Night{Players: in.Result.NightRoster()}, f)
	p, slice, part := encodeEvents(t, in, Events{BossGzipBytes: fp.Gzip - 1})
	if slice == nil || part == nil || len(p.Manifest.Extras) != 1 || part["omitted"].(map[string]any)["reason"] != "bossBudget" || part["count"] != float64(0) {
		t.Fatalf("over-budget boss in the pack: extras %d, note %v", len(p.Manifest.Extras), part)
	}
	if obj(t, p.Parts[0].JSON)["fights"].([]any)[0].(map[string]any)["hasSlice"] != true {
		t.Fatal("the fight itself must stay")
	}
	a, _, _ := encodeEvents(t, in, Events{BossGzipBytes: fp.Gzip - 1})
	if !bytes.Equal(a.ManifestJSON, p.ManifestJSON) {
		t.Fatal("same input gave a different manifest")
	}
	if _, _, kept := encodeEvents(t, in, Events{BossGzipBytes: fp.Gzip}); kept["omitted"] != nil {
		t.Fatal("a boss exactly at the budget must be kept")
	}
}

// Write is the stream (Stream, Fight per fight, Finish) over the whole night.
func TestEventStreamEqualsWrite(t *testing.T) {
	n1, t1 := rowsFight("1", false, 300)
	_, b2 := rowsFight("2", true, 700)
	_, t3 := rowsFight("3", false, 300)
	fights := []model.Fight{t1, b2, t3}
	w := Events{PartEvents: 250, TrashGzipBytes: partsOf(t, Events{PartEvents: 250}, n1, t1).Gzip}
	whole, err := w.Write(n1, fights)
	if err != nil {
		t.Fatal(err)
	}
	s := w.Stream(n1)
	streamed := []ExtraObject{}
	for _, f := range fights {
		objects, err := s.Fight(f)
		if err != nil {
			t.Fatal(err)
		}
		streamed = append(streamed, objects...)
	}
	tail, err := s.Finish()
	if err != nil || len(tail) != 0 {
		t.Fatalf("finish: %v %d", err, len(tail))
	}
	if len(whole) != len(streamed) || len(whole) != 2+3+1 {
		t.Fatalf("objects: write %d, stream %d", len(whole), len(streamed))
	}
	for i := range whole {
		if whole[i].FightID != streamed[i].FightID || whole[i].Seq != streamed[i].Seq || !bytes.Equal(canonicalOf(t, whole[i].Value), canonicalOf(t, streamed[i].Value)) {
			t.Fatalf("object %d differs between Write and the stream", i)
		}
	}
	if whole[5].Value["omitted"].(object)["reason"] != "trashBudget" {
		t.Fatal("the second trash fight must be over the budget")
	}
}

// Boss deaths: each configured boss unit's first death (two for a two-boss
// kill), never a non-boss death, none on a wipe. Window: rows from the fight
// start (t = 0 kept, earlier rows not written); header spans as the slice.
func TestEventBossDeathsAndWindow(t *testing.T) {
	p := mt.Player("Practice-Raider")
	left, right, add := mt.Creature("Practice Left", 61), mt.Creature("Practice Right", 62), mt.Creature("Practice Add", 63)
	f := model.Fight{ID: strings.Repeat("f", 64), Boss: true, StartMs: 10000, EndMs: 60000, DurationMs: model.Some(45000), Success: model.Some(1),
		Players: []model.Actor{p}, BossUnits: []string{left.ID, right.ID}, Events: []model.Event{
			mt.At(9000).Src(p).Dst(left).Spell(900001, "Practice Early").Aura(model.AuraApplied, "BUFF").Build(),
			mt.At(10000).Src(p).Dst(left).Damage(5, -1).Build(),
			mt.At(20000).Dst(add).Died(0).Build(),
			mt.At(30000).Dst(left).Died(0).Build(),
			mt.At(31000).Dst(left).Died(0).Build(),
			mt.At(40000).Dst(right).Died(1).Build(),
			mt.At(44000).Dst(right).Died(0).Build(),
			mt.At(62000).Src(p).Dst(right).Damage(1, -1).Build(),
		}}
	night := Night{Players: []model.Actor{p}}
	v, err := EventPart(night, f)
	if err != nil {
		t.Fatal(err)
	}
	units := v["units"].([]any)
	name := func(i any) any { return units[i.(int)].(object)["name"] }
	deaths := v["bossDeaths"].([]any)
	if len(deaths) != 2 || name(deaths[0].(object)["unit"]) != left.Name || deaths[0].(object)["t"] != int64(20000) ||
		name(deaths[1].(object)["unit"]) != right.Name || deaths[1].(object)["t"] != int64(34000) {
		t.Fatalf("boss deaths %v", deaths)
	}
	ts := v["events"].(object)["t"].([]any)
	if v["total"] != 6 || ts[0] != int64(0) || ts[len(ts)-1] != int64(52000) || v["spanMs"] != int64(52000) || v["durationMs"] != int64(45000) {
		t.Fatalf("window: total %v t %v span %v duration %v", v["total"], ts, v["spanMs"], v["durationMs"])
	}
	f.Success = model.Some(0)
	if v, _ := EventPart(night, f); len(v["bossDeaths"].([]any)) != 0 {
		t.Fatal("a wipe has no boss deaths")
	}
	trash := f
	trash.Boss, trash.DurationMs, trash.Success = false, model.Opt{}, model.Opt{}
	if v, _ := EventPart(night, trash); v["durationMs"] != int64(50000) {
		t.Fatalf("trash durationMs is end minus start: %v", v["durationMs"])
	}
}

// The header's durationMs and spanMs equal the fight summary's and slice's.
func TestEventHeaderMatchesSlice(t *testing.T) {
	in, _ := eventFixture(t)
	p, slice, part := encodeEvents(t, in, Events{})
	summary := obj(t, p.Parts[0].JSON)["fights"].([]any)[0].(map[string]any)
	if part["spanMs"] != slice["spanMs"] || part["durationMs"] != summary["durationMs"] || part["spanMs"] == nil {
		t.Fatalf("span %v/%v duration %v/%v", part["spanMs"], slice["spanMs"], part["durationMs"], summary["durationMs"])
	}
}

// Melee: the landed swing stream is written with spell null; the attacker-side
// SWING_DAMAGE copy of the same hit is not (the slice reads the landed stream).
func TestEventMeleeFromLandedStream(t *testing.T) {
	p := mt.Player("Practice-Fighter")
	mob := mt.Creature("Practice Brute", 64)
	src := mt.At(2000).Src(mob).Dst(p).Damage(40, -1).Build()
	src.Stream = model.SwingSource
	f := model.Fight{ID: strings.Repeat("9", 64), StartMs: 1000, EndMs: 5000, Players: []model.Actor{p}, Events: []model.Event{
		src, mt.At(2000).Src(mob).Dst(p).Damage(40, -1).Landed().Build(), mt.At(2500).Src(p).Dst(mob).Damage(30, -1).Landed().Build()}}
	v, err := EventPart(Night{Players: []model.Actor{p}}, f)
	if err != nil {
		t.Fatal(err)
	}
	ev := v["events"].(object)
	if v["total"] != 2 || !reflect.DeepEqual(ev["spell"], []any{nil, nil}) || !reflect.DeepEqual(ev["amount"], []any{int64(40), int64(30)}) {
		t.Fatalf("melee rows: total %v spell %v amount %v", v["total"], ev["spell"], ev["amount"])
	}
}

// Units: hostile is the reaction bits only (0x40), whatever the other bits.
func TestEventUnitHostile(t *testing.T) {
	p := mt.Player("Practice-Scout")
	p.Flags = 0x511
	neutral, hostile, other := mt.Creature("Practice Neutral", 70), mt.Creature("Practice Hostile", 71), mt.Creature("Practice Odd", 72)
	neutral.Flags, hostile.Flags, other.Flags = 0xa28, 0xa48, 0x0b0f
	f := model.Fight{ID: strings.Repeat("8", 64), StartMs: 1000, EndMs: 5000, Players: []model.Actor{p}, Events: []model.Event{
		mt.At(2000).Src(p).Dst(neutral).Damage(1, -1).Build(), mt.At(2001).Src(p).Dst(hostile).Damage(1, -1).Build(), mt.At(2002).Src(p).Dst(other).Damage(1, -1).Build()}}
	v, err := EventPart(Night{Players: []model.Actor{p}}, f)
	if err != nil {
		t.Fatal(err)
	}
	got := []any{}
	for _, u := range v["units"].([]any) {
		got = append(got, u.(object)["hostile"])
	}
	if !reflect.DeepEqual(got, []any{false, false, true, false}) {
		t.Fatalf("hostile %v", got)
	}
}
