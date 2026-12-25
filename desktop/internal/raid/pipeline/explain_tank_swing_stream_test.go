package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The tank's Why swing lines read facts counted while each pull still held
// its events, so a streamed read (each pull's events dropped once it is
// scored) and a one-pass read (every pull's events kept) give the same lines.

var (
	streamTank = model.Actor{ID: "Player-999-FB0C0001", Name: "SampleT-TestRealm", Flags: 0x511}
	streamDps  = model.Actor{ID: "Player-999-FB0C0002", Name: "SampleD-TestRealm", Flags: 0x512}
	streamDps2 = model.Actor{ID: "Player-999-FB0C0003", Name: "SampleE-TestRealm", Flags: 0x512}
)

// streamSwingLog is an invented 3489 kill: the caster (npc 259902) takes the
// players' damage and never swings; the melee unit (npc 271308) swings at a
// protection warrior (talent snapshot) 30 times: 4 dodges, 3 parries, 2
// misses, 1 block, 1 fully absorbed swing and 19 landed hits (one crit, two
// crushing blows, two partly blocked, one partly absorbed). An unlisted add
// swings at him 6 times, landed and missed, and is never boss melee.
func streamSwingLog(t *testing.T) []byte {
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
	melee := model.Actor{ID: "Creature-0-0-0-0-271308-00000002", Name: "Synthetic Talon", Flags: 0xa48}
	add := model.Actor{ID: "Creature-0-0-0-0-900777-00000003", Name: "Synthetic Whelp", Flags: 0xa48}
	cast := func(ms int64, src model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	// landed: amount, base, overkill, school, resisted, blocked, absorbed, crit, glancing, crushing
	landed := func(ms int64, src model.Actor, amount, blocked, absorbed, crit, crushing int64) {
		f := append(pair(src, streamTank), adv(src, 900000, 1000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(amount, amount, -1, 1, 0, blocked, absorbed, crit, 0, crushing)...)...)
	}
	missed := func(ms int64, src model.Actor, reason string) {
		line(ms, "SWING_MISSED", append(pair(src, streamTank), fixture.Field(reason), fixture.Nil)...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "3052", fixture.Text("Synthetic Deeps"), "243")
	line(1000, "ENCOUNTER_START", "3489", fixture.Text("Synthetic Spinner"), "243", "20", "3052")
	// 31 protection points (talent-nodes.json, WARRIOR tree 1117).
	prot := [][3]int64{{105962, 0, 5}, {105975, 0, 5}, {105976, 0, 5}, {113570, 0, 5}, {105961, 0, 3}, {105967, 0, 3}, {105968, 0, 3}, {110856, 0, 2}}
	line(1001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: streamTank.ID, Stats: make([]int64, 24), Talents: prot})...)
	cast(1500, streamTank, 20569)
	cast(1600, streamDps, 75)
	cast(1600, streamDps2, 75)
	misses := []string{"DODGE", "DODGE", "DODGE", "DODGE", "PARRY", "PARRY", "PARRY", "MISS", "MISS", "BLOCK", "ABSORB"}
	for i := int64(0); i < 30; i++ {
		ms := 2000 + i*1500
		switch {
		case i < int64(len(misses)):
			missed(ms, melee, misses[i])
		case i == 11:
			landed(ms, melee, 150, 0, 30, 1, 0) // crit, partly absorbed
		case i == 12 || i == 13:
			landed(ms, melee, 80, 0, 0, 0, 1) // crushing
		case i == 14 || i == 15:
			landed(ms, melee, 60, 40, 0, 0, 0) // partly blocked
		default:
			landed(ms, melee, 100, 0, 0, 0, 0)
		}
		if i%5 == 0 {
			if i%10 == 0 {
				landed(ms+5, add, 999, 9, 0, 1, 1)
			} else {
				missed(ms+5, add, "PARRY")
			}
		}
		f := append(pair(streamTank, caster), adv(caster, 4000000, 5000000)...)
		line(ms+10, "SWING_DAMAGE_LANDED", append(f, nums(50, 50, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		for _, p := range []model.Actor{streamDps, streamDps2} {
			f := append(append(pair(p, caster), fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"), adv(caster, 4000000, 5000000)...)
			line(ms+20, "SPELL_DAMAGE", append(append(f, nums(200, 200, -1, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
		}
	}
	line(60000, "UNIT_DIED", append(pair(model.Actor{}, caster), "0")...)
	line(61000, "ENCOUNTER_END", "3489", fixture.Text("Synthetic Spinner"), "243", "20", "1", "60000")
	line(200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// tankWhy is the tank row's Why swing lines on the run's pages.
func tankWhy(t *testing.T, pages []Page) []string {
	t.Helper()
	var out []string
	seen := 0
	for _, p := range pages {
		for _, v := range append(append(append([]PlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...) {
			if v.Name == streamTank.Name {
				seen++
				out = tankLines(v.Why)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("tank rows on the pages: %d, want 1", seen)
	}
	return out
}

// With the tank survival switch on, the streamed read and the one-pass read
// of the same log give the tank the same, non-empty Why swing lines.
func TestTankSwingWhyStreamMatchesOnePass(t *testing.T) {
	was := meleeCellsReady
	meleeCellsReady = true
	t.Cleanup(func() { meleeCellsReady = was })
	c := withCells(t, ExplainInput{}, map[int64][]string{3489: {"avoided", "crit_crush"}}).Config
	raw := streamSwingLog(t)

	streamed, err := ReadPages(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}

	params := FightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	params.PrepClassFor = runPrepClass(nil, c)
	var parsed logfmt.ParseReport
	res, err := fights.Read(bytes.NewReader(raw), func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, params)
	if err != nil {
		t.Fatal(err)
	}
	var onePass []Page
	for _, run := range res.Runs {
		if len(run.Fights) == 0 || len(run.Fights[0].Events) == 0 {
			t.Fatal("fixture: the one-pass read kept no events")
		}
		p, err := BuildPage(run, parsed, nil, c, Options{Engine: "test", PackFormats: []int{}})
		if err != nil {
			t.Fatal(err)
		}
		onePass = append(onePass, p)
	}

	// swings: 10 avoided + 1 absorbed + 19 landed = 30 (the add's 6 never count)
	// hits: 14 x 100 + (150+30) + 2 x 80 + 2 x (60+40) = 1940 / 19 = 102.1 -> 102
	want := []string{
		"Avoided 10 of 30 boss swings (33.3%): dodge 4, parry 3, miss 2, block 1",
		"1 crit and 2 crushing blows from 19 boss hits",
		"Boss hits averaged 102 damage before absorbs and blocks; 2 of 19 partly blocked",
	}
	one, str := tankWhy(t, onePass), tankWhy(t, streamed)
	if !slices.Equal(one, want) {
		t.Fatalf("one-pass why = %q\nwant %q", one, want)
	}
	if !slices.Equal(str, one) {
		t.Fatalf("streamed why = %q\none-pass why = %q", str, one)
	}
}
