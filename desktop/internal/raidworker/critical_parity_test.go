package raidworker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Independently invented wire rows: one boss pull whose damage and heal rows
// carry periodic prefixes and different spell schools. periodic=false logs the
// same amounts as direct SPELL_DAMAGE/SPELL_HEAL rows with school 0x1.
func periodicSchoolLog(t *testing.T, periodic bool) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 3, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	q := model.Actor{ID: "Player-999-FA001ABD", Name: "SampleB-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	line(1000, "ENCOUNTER_START", fixture.Number(700001), fixture.Text("Practice Keeper"), "1", "40", "555")
	line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
	line(1002, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: q.ID, Stats: make([]int64, 24)})...)
	dmg, heal, school := "SPELL_DAMAGE", "SPELL_HEAL", []string{"0x1", "0x1", "0x1"}
	if periodic {
		dmg, heal, school = "SPELL_PERIODIC_DAMAGE", "SPELL_PERIODIC_HEAL", []string{"0x20", "0x7f", "0x2"}
	}
	for i := int64(0); i < 3; i++ {
		f := append(fixture.Actor(p), fixture.Actor(boss)...)
		f = append(f, fixture.Number(900010+i), fixture.Text("Practice Rot"), fixture.Field(school[i]))
		f = append(f, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000 - 100*i), HPMax: model.Some(10000)})...)
		f = append(f, "100", "100", "-1", "32", "0", "0", "0", "0", "0", "0", "ST")
		line(20000+i*1000, dmg, f...)
		h := append(fixture.Actor(q), fixture.Actor(p)...)
		h = append(h, fixture.Number(900020+i), fixture.Text("Practice Mend"), fixture.Field(school[2-i]))
		h = append(h, fixture.Advanced(model.Event{InfoUnit: p.ID, HP: model.Some(900), HPMax: model.Some(1000)})...)
		h = append(h, "50", "50", "0", "0", "nil")
		line(20500+i*1000, heal, h...)
	}
	swing := append(fixture.Actor(boss), fixture.Actor(p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	line(31000, "SWING_DAMAGE_LANDED", swing...)
	line(61000, "ENCOUNTER_END", fixture.Number(700001), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// criticalDigest is the production per-boss Safety list plus a digest of every
// decoded critical event in file order (all fights, not only boss pulls).
func criticalDigest(t *testing.T, raw []byte) (spans []string, events int, digest string) {
	t.Helper()
	runs, e := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range runs {
		for _, s := range r.spans {
			spans = append(spans, s.ID+"="+s.Safety)
		}
	}
	sort.Strings(spans)
	h := sha256.New()
	var report logfmt.ParseReport
	for event := range logfmt.Decode(bytes.NewReader(raw), &report) {
		if b := criticalBytes(event); b != nil {
			events++
			h.Write(b)
			h.Write([]byte{'\n'})
		}
	}
	return spans, events, hex.EncodeToString(h.Sum(nil))
}

// Pinned from origin/main 0d17efc (merge-base 4657be9 for model/logfmt/fights/raidworker):
// the decoder fields added for event parts must not reach the worker's critical
// identity, so every fight's criticalBytes stays byte-identical to main.
var mainCritical = map[string]struct {
	spans  []string
	events int
	digest string
}{
	"one-boss":          {spans: []string{"a91a2a5f5adf26cb7f84d2c9b1fdc74e02b036857294e270c0d80d01c6da7da2=5fe8c50c1cd046fe2ef3f106c9a228bb6e86ddda2a8ae31b729f224b49fedeb1"}, events: 2, digest: "5fe8c50c1cd046fe2ef3f106c9a228bb6e86ddda2a8ae31b729f224b49fedeb1"},
	"two-boss":          {spans: []string{"659a95e9e04b459d7205987d5bb8468856e21de8223c4275d54d34a2d6e8e79f=5fe8c50c1cd046fe2ef3f106c9a228bb6e86ddda2a8ae31b729f224b49fedeb1", "a91a2a5f5adf26cb7f84d2c9b1fdc74e02b036857294e270c0d80d01c6da7da2=5fe8c50c1cd046fe2ef3f106c9a228bb6e86ddda2a8ae31b729f224b49fedeb1"}, events: 4, digest: "c2063adaf72b865ae04dff4c590da67cc74c760cea33d7a9063b07e5892d1b7c"},
	"aura-only":         {spans: []string{"a91a2a5f5adf26cb7f84d2c9b1fdc74e02b036857294e270c0d80d01c6da7da2=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}, events: 0, digest: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
	"periodic-school":   {spans: []string{"8c8d0dd6497b0100b7d14e6650b9211d1663bcb3fe65854ddb3e08474d46e60f=bc3de7c5a2a4c480e15111e73006777ffbaf60c8d0bbacec6baf069f3369ee63"}, events: 7, digest: "bc3de7c5a2a4c480e15111e73006777ffbaf60c8d0bbacec6baf069f3369ee63"},
	"direct-one-school": {spans: []string{"8c8d0dd6497b0100b7d14e6650b9211d1663bcb3fe65854ddb3e08474d46e60f=bc3de7c5a2a4c480e15111e73006777ffbaf60c8d0bbacec6baf069f3369ee63"}, events: 7, digest: "bc3de7c5a2a4c480e15111e73006777ffbaf60c8d0bbacec6baf069f3369ee63"},
}

const mainEventSize = 568 // unsafe.Sizeof(model.Event{}) on origin/main 0d17efc (amd64)

func criticalParityFixtures(t *testing.T) map[string][]byte {
	return map[string][]byte{
		"one-boss":          syntheticLog(t, true, false),
		"two-boss":          syntheticLog(t, true, true, true),
		"aura-only":         syntheticLog(t, false, false),
		"periodic-school":   periodicSchoolLog(t, true),
		"direct-one-school": periodicSchoolLog(t, false),
	}
}

func TestCriticalBytesMatchMainOnSyntheticFights(t *testing.T) {
	for name, raw := range criticalParityFixtures(t) {
		spans, events, digest := criticalDigest(t, raw)
		if os.Getenv("P0_CRITICAL_PRINT") != "" {
			t.Logf("%q: {spans: %#v, events: %d, digest: %q},", name, spans, events, digest)
			continue
		}
		want, ok := mainCritical[name]
		if !ok {
			t.Fatalf("%s: no pinned main value", name)
		}
		if strings.Join(spans, ",") != strings.Join(want.spans, ",") || events != want.events || digest != want.digest {
			t.Errorf("%s: criticalBytes differ from main\n got spans=%v events=%d digest=%s\nwant spans=%v events=%d digest=%s", name, spans, events, digest, want.spans, want.events, want.digest)
		}
	}
}

// The memory budget charges unsafe.Sizeof(model.Event{}) per detailed event;
// the new fields sit in existing padding, so the charge equals main's.
func TestEventSizeMatchesMain(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("pinned for 64-bit targets")
	}
	if got := unsafe.Sizeof(model.Event{}); got != mainEventSize {
		t.Fatalf("unsafe.Sizeof(model.Event{}) = %d, main %d", got, mainEventSize)
	}
}

func TestCriticalBytesIgnorePeriodicAndSchool(t *testing.T) {
	base := model.Event{Kind: model.Damage, SpellID: 900010, SpellName: "Practice Rot", Amount: model.Some(100)}
	for _, mut := range []func(*model.Event){
		func(e *model.Event) { e.Periodic = true },
		func(e *model.Event) { e.School = 0x20 },
		func(e *model.Event) { e.Periodic, e.School = true, 0x7f },
	} {
		e := base
		mut(&e)
		if !bytes.Equal(criticalBytes(e), criticalBytes(base)) {
			t.Fatalf("Periodic/School changed criticalBytes: %s vs %s", criticalBytes(e), criticalBytes(base))
		}
	}
	if strings.Contains(string(criticalBytes(base)), "Periodic") || strings.Contains(string(criticalBytes(base)), "School") {
		t.Fatalf("criticalBytes names the event-part fields: %s", criticalBytes(base))
	}
}

// Blocked and Crushing (tank judging B) are json:"-" in Event padding: the
// critical identity and fight selection stay main's.
func TestCriticalBytesIgnoreBlockedAndCrushing(t *testing.T) {
	base := model.Event{Kind: model.Damage, Stream: model.SwingLanded, Amount: model.Some(100)}
	for _, mut := range []func(*model.Event){
		func(e *model.Event) { e.Blocked = 312 },
		func(e *model.Event) { e.Crushing = true },
		func(e *model.Event) { e.Blocked, e.Crushing = 4294967295, true },
	} {
		e := base
		mut(&e)
		if !bytes.Equal(criticalBytes(e), criticalBytes(base)) {
			t.Fatalf("Blocked/Crushing changed criticalBytes: %s vs %s", criticalBytes(e), criticalBytes(base))
		}
	}
	if strings.Contains(string(criticalBytes(base)), "Blocked") || strings.Contains(string(criticalBytes(base)), "Crushing") {
		t.Fatalf("criticalBytes names the new fields: %s", criticalBytes(base))
	}
}

// Sub (the exact log subevent) sits in Event's padding with json:"-", so the
// critical identity and fight selection stay main's.
func TestCriticalBytesIgnoreSub(t *testing.T) {
	base := model.Event{Kind: model.Damage, SpellID: 900010, SpellName: "Practice Rot", Amount: model.Some(100)}
	for _, sub := range []model.Sub{model.SubSpellDamage, model.SubSpellPeriodicDamage, model.SubEnvironmentalDamage} {
		e := base
		e.Sub = sub
		if !bytes.Equal(criticalBytes(e), criticalBytes(base)) {
			t.Fatalf("Sub %d changed criticalBytes: %s vs %s", sub, criticalBytes(e), criticalBytes(base))
		}
	}
	if strings.Contains(string(criticalBytes(base)), "Sub") {
		t.Fatalf("criticalBytes names Sub: %s", criticalBytes(base))
	}
}

// buiden's case: the same pull logged twice, where the incoming copy differs
// only by periodic prefixes and spell schools. Replacement (compose.go via
// retainsCritical) and the assembler's Safety match must both still accept it,
// exactly as on main.
func TestPeriodicSchoolDifferenceKeepsFightSelection(t *testing.T) {
	dir := t.TempDir()
	oldRaw, newRaw := periodicSchoolLog(t, false), periodicSchoolLog(t, true)
	oldPath, newPath := filepath.Join(dir, "old.txt"), filepath.Join(dir, "new.txt")
	if os.WriteFile(oldPath, oldRaw, 0o600) != nil || os.WriteFile(newPath, newRaw, 0o600) != nil {
		t.Fatal("write")
	}
	span := func(raw []byte) fightSpan {
		runs, e := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
		if e != nil || len(runs) != 1 || len(runs[0].spans) != 1 {
			t.Fatalf("runs=%d err=%v", len(runs), e)
		}
		return runs[0].spans[0]
	}
	o, n := span(oldRaw), span(newRaw)
	if o.Safety != n.Safety {
		t.Fatalf("Safety differs only by Periodic/School: %s vs %s", o.Safety, n.Safety)
	}
	keeps, e := retainsCritical(context.Background(), oldPath, o, newPath, n)
	if e != nil || !keeps {
		t.Fatalf("higher-coverage replacement refused: keeps=%v err=%v", keeps, e)
	}
}
