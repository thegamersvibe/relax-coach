package pipeline

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The 3489 melee unit is tank exposure only (16 Dec ruling): it never joins
// the boss damage target set, Output or aggro. An invented 3489 kill with no
// tank-capable holder (a hunter takes the 20 melee-unit swings) must publish
// the night files main 81bb5e22 (scoring 1.10.2, no 3489 entry) publishes,
// both when every dps hit goes to the caster and when one dps splits his
// damage onto the melee unit: byte for byte once configVersion and
// contentHash (the scoring version moves past main's) are masked and the
// card's later "Against our own raid." is taken out, and nothing else. testdata/barrow-3489-nontank-*.json are main's files.

var (
	baseHolder = model.Actor{ID: "Player-999-FB0B0001", Name: "SampleT-TestRealm", Flags: 0x511}
	baseDps    = model.Actor{ID: "Player-999-FB0B0002", Name: "SampleD-TestRealm", Flags: 0x512}
	baseDps2   = model.Actor{ID: "Player-999-FB0B0003", Name: "SampleE-TestRealm", Flags: 0x512}
)

// barrowNonTankLog: caster 259902 (5M max health) takes the players' damage
// and never swings; melee unit 271308 (1M) swings 20 times at a hunter
// (Auto Shot casts). With split, the first dps hits the melee unit 10 times.
func barrowNonTankLog(t *testing.T, split bool) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	adv := func(unit model.Actor, hp, max int64) []fixture.Field {
		return fixture.Advanced(model.Event{InfoUnit: unit.ID, HP: model.Some(hp), HPMax: model.Some(max)})
	}
	nums := func(v ...int64) []fixture.Field {
		out := make([]fixture.Field, len(v))
		for i, n := range v {
			out[i] = fixture.Number(n)
		}
		return out
	}
	pair := func(src, dst model.Actor) []fixture.Field { return append(fixture.Actor(src), fixture.Actor(dst)...) }
	caster := model.Actor{ID: "Creature-0-0-0-0-259902-00000001", Name: "Synthetic Spinner", Flags: 0xa48}
	melee := model.Actor{ID: "Creature-0-0-0-0-271308-00000002", Name: "Synthetic Claw", Flags: 0xa48}
	cast := func(ms int64, src model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "3052", fixture.Text("Synthetic Deeps"), "243")
	line(1000, "ENCOUNTER_START", "3489", fixture.Text("Synthetic Spinner"), "243", "20", "3052")
	cast(1500, baseHolder, 75)
	cast(1600, baseDps, 75)
	cast(1600, baseDps2, 75)
	for i := int64(0); i < 20; i++ {
		ms := 2000 + i*2000
		f := append(pair(melee, baseHolder), adv(melee, 900000, 1000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(100, 100, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		f = append(pair(baseHolder, caster), adv(caster, 4000000, 5000000)...)
		line(ms+10, "SWING_DAMAGE_LANDED", append(f, nums(50, 50, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		for _, p := range []model.Actor{baseDps, baseDps2} {
			f := append(append(pair(p, caster), fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"), adv(caster, 4000000, 5000000)...)
			if split && p.ID == baseDps.ID && i < 10 {
				f = append(append(pair(p, melee), fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"), adv(melee, 900000, 1000000)...)
			}
			line(ms+20, "SPELL_DAMAGE", append(append(f, nums(200, 200, -1, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
		}
	}
	line(60000, "UNIT_DIED", append(pair(model.Actor{}, caster), "0")...)
	line(61000, "ENCOUNTER_END", "3489", fixture.Text("Synthetic Spinner"), "243", "20", "1", "60000")
	line(200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

func barrowNonTankNight(t *testing.T, split bool) []byte {
	t.Helper()
	ns, err := ReadPages(bytes.NewReader(barrowNonTankLog(t, split)), nil, testConfig(t), Options{Engine: "test", PackFormats: []int{}})
	if err != nil || len(ns) != 1 {
		t.Fatalf("pages=%d err=%v", len(ns), err)
	}
	return ns[0].NightFile.Bytes
}

func TestBarrow3489NonTankNightIsBaseBytes(t *testing.T) {
	for _, tc := range []struct {
		split bool
		file  string
	}{{false, "barrow-3489-nontank-caster.json"}, {true, "barrow-3489-nontank-split.json"}} {
		got := barrowNonTankNight(t, tc.split)
		if dir := os.Getenv("BARROW_BASE_OUT"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, tc.file), got, 0o600); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(filepath.Join("testdata", tc.file))
		if err != nil {
			t.Fatal(err)
		}
		// 1.11.0 adds one sentence to the card's example pulls; without it the
		// night is still main's.
		added := []byte(" Against our own raid.")
		if !bytes.Contains(got, added) {
			t.Fatalf("split=%t: no example names its comparison", tc.split)
		}
		if !bytes.Equal(maskVersion(t, bytes.ReplaceAll(got, added, nil)), maskVersion(t, want)) {
			g, w := sha256.Sum256(got), sha256.Sum256(want)
			t.Errorf("split=%t: night file %s, want base %s (%s)", tc.split, hex.EncodeToString(g[:]), hex.EncodeToString(w[:]), tc.file)
		}
	}
}

// maskVersion blanks the night file's configVersion and contentHash values
// (each exactly once) and nothing else.
func maskVersion(t *testing.T, b []byte) []byte {
	t.Helper()
	for _, re := range []*regexp.Regexp{
		regexp.MustCompile(`"configVersion":"[0-9]+\.[0-9]+\.[0-9]+"`),
		regexp.MustCompile(`"contentHash":"[0-9a-f]{64}"`),
	} {
		if n := len(re.FindAllIndex(b, -1)); n != 1 {
			t.Fatalf("%s occurs %d times, want 1", re, n)
		}
		b = re.ReplaceAllFunc(b, func(m []byte) []byte {
			k := bytes.IndexByte(m, ':')
			return append(append([]byte{}, m[:k+1]...), `"-"`...)
		})
	}
	return b
}
