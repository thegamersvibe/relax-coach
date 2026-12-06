package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The golden was produced by this exact test on main before night membership
// (RELAX_WRITE_NONRAID_GOLDEN=1 regenerates it, which only a ruling may do).
// Night membership is raid-only, so dungeon and trash-only output stays equal.
const raidNonRaidGolden = "testdata/raid-nonraid-parity.json"

var (
	nonRaidMember   = model.Actor{ID: "Player-9999-0AB00001", Name: "Nonraidmember-Example", Flags: 0x511}
	nonRaidHunter   = model.Actor{ID: "Player-9999-0AB00002", Name: "Nonraidhunter-Example", Flags: 0x512}
	nonRaidZero     = model.Actor{ID: "Player-9999-0AB00003", Name: "Nonraidzero-Example"}
	nonRaidOutsider = model.Actor{ID: "Player-9999-0AB00004", Name: "Nonraidoutsider-Example", Flags: 0x518}
	nonRaidPet      = model.Actor{ID: "Pet-0-1-99-1-4242-00000AB001", Name: "Nonraidpet", Flags: 0x1112}
)

// A dungeon (instance 329, one boss) or a trash-only run in an unlisted
// instance with a raid-sized group. The trash fight has a zero-flag player, an
// explicit outsider (0x518), a pet whose owner acts only through it, a heal and
// a death of the zero-flag player. mixedBoss keeps the listed dungeon zone but
// lets its boss report an unlisted instance (99) with a raid-sized group, so
// the boss fight alone would admit as a raid while the run stays a dungeon;
// that boss comes after the trash, so it is the run's last admitted fight.
func raidNonRaidLog(t *testing.T, dungeon, mixedBoss bool) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 2, 3, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	pair := func(src, dst model.Actor) []fixture.Field { return append(fixture.Actor(src), fixture.Actor(dst)...) }
	swing := func(delta time.Duration, src, dst model.Actor, amount int64) {
		fields := append(pair(src, dst), fixture.Advanced(model.Event{InfoUnit: src.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		for _, v := range []int64{amount, amount, -1, 1, 0, 0, 0, 0, 0, 0} {
			fields = append(fields, fixture.Number(v))
		}
		write(delta, "SWING_DAMAGE_LANDED", fields...)
	}
	instance, group := int64(99), []model.Actor{nonRaidMember}
	if dungeon {
		instance = 329
	} else {
		for i := 0; i < 6; i++ {
			group = append(group, model.Actor{ID: "Player-9999-0AB0001" + string(rune('0'+i)), Name: "Nonraidparty" + string(rune('A'+i)) + "-Example", Flags: 0x514})
		}
	}
	write(0, "ZONE_CHANGE", fixture.Number(instance), fixture.Text("Synthetic Parity Instance"), fixture.Number(1))
	bossAt, end := time.Duration(0), 280*time.Second
	if mixedBoss {
		bossAt, end = 300*time.Second, 400*time.Second
	}
	bossFight := func() {
		if !dungeon {
			return
		}
		boss := model.Actor{ID: "Creature-0-1-329-1-424243-00000001", Name: "Synthetic Parity Warden", Flags: 0xa48}
		bossInstance, bossGroup := instance, int64(5)
		if mixedBoss {
			bossInstance, bossGroup = 99, 10
		}
		write(bossAt+time.Second, "ENCOUNTER_START", fixture.Number(424243), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(bossGroup), fixture.Number(bossInstance))
		swing(bossAt+2*time.Second, nonRaidMember, boss, 300)
		swing(bossAt+3*time.Second, nonRaidHunter, boss, 200)
		swing(bossAt+4*time.Second, boss, nonRaidMember, 400)
		write(bossAt+61*time.Second, "ENCOUNTER_END", fixture.Number(424243), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(bossGroup), fixture.Number(1), fixture.Number(60000))
	}
	if !mixedBoss {
		bossFight()
	}
	npc := model.Actor{ID: "Creature-0-1-99-1-424244-00000002", Name: "Synthetic Parity Brute", Flags: 0xa48}
	base := 200 * time.Second
	for i, p := range group {
		swing(base+time.Duration(i)*time.Millisecond, p, npc, 110)
	}
	swing(base+time.Second, nonRaidZero, npc, 120)
	swing(base+2*time.Second, nonRaidOutsider, npc, 130)
	write(base+3*time.Second, "SPELL_SUMMON", append(pair(nonRaidHunter, nonRaidPet), fixture.Number(883), fixture.Text("Call Pet"), "0x1")...)
	swing(base+4*time.Second, nonRaidPet, npc, 140)
	heal := append(pair(nonRaidOutsider, nonRaidZero), fixture.Number(900101), fixture.Text("Synthetic Mend"), "0x2")
	heal = append(heal, fixture.Advanced(model.Event{InfoUnit: nonRaidZero.ID, HP: model.Some(5000), HPMax: model.Some(10000)})...)
	write(base+5*time.Second, "SPELL_HEAL", append(heal, fixture.Number(500), fixture.Number(0), fixture.Number(0), fixture.Number(0), fixture.Number(0))...)
	swing(base+6*time.Second, npc, nonRaidZero, 9000)
	write(base+6*time.Second+time.Millisecond, "UNIT_DIED", append(pair(model.Actor{}, nonRaidZero), fixture.Number(0))...)
	if mixedBoss {
		bossFight()
	}
	write(end, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes()
}

type raidNonRaidCase struct {
	Kind         model.RunKind
	StreamPages  []raidNonRaidPage
	BuildPages   []raidNonRaidPage
	BuildFights  []raidNonRaidFight
	BuildRosters [][]string
}

// The night file is kept as its exact JSON text rather than base64.
type raidNonRaidPage struct {
	Page      json.RawMessage
	NightFile json.RawMessage
}
type raidNonRaidFight struct {
	ID, Name string
	Boss     bool
	Players  []string
	Owners   map[string]string
	Unowned  []string
	Roles    map[string]string
	Damage   map[string]int64
	Healing  map[string]int64
}

func raidNonRaidPageJSON(t *testing.T, p raidPageModel) raidNonRaidPage {
	t.Helper()
	night := json.RawMessage("null")
	if p.NightFile.Bytes != nil {
		if !json.Valid(p.NightFile.Bytes) {
			t.Fatal("night file is not JSON")
		}
		night = append(json.RawMessage{}, p.NightFile.Bytes...)
	}
	p.NightFile.Bytes = nil
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return raidNonRaidPage{Page: b, NightFile: night}
}

func raidNonRaidOutput(t *testing.T, dungeon, mixedBoss bool) raidNonRaidCase {
	t.Helper()
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	raw := raidNonRaidLog(t, dungeon, mixedBoss)
	var out raidNonRaidCase
	pages, err := readRaidPagesSelected(bytes.NewReader(raw), nil, c, "", -1, true)
	if err != nil || len(pages) != 1 {
		t.Fatalf("stream read: %v, %d pages", err, len(pages))
	}
	for _, p := range pages {
		out.StreamPages = append(out.StreamPages, raidNonRaidPageJSON(t, p))
	}
	var parsed logfmt.ParseReport
	var events []model.Event
	for e := range logfmt.Decode(bytes.NewReader(raw), &parsed) {
		events = append(events, e)
	}
	params := raidFightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	built, err := fights.Build(events, params)
	if err != nil || len(built.Runs) != 1 {
		t.Fatalf("build: %v, %d runs", err, len(built.Runs))
	}
	for _, run := range built.Runs {
		out.Kind = run.Kind
		roster := []string{}
		for _, a := range run.Roster {
			roster = append(roster, a.ID+" "+a.Name)
		}
		out.BuildRosters = append(out.BuildRosters, roster)
		for i, f := range run.Fights {
			row := raidNonRaidFight{ID: f.ID, Name: f.Name, Boss: f.Boss, Owners: f.Owners, Unowned: f.Unowned, Roles: f.Roles, Damage: map[string]int64{}, Healing: map[string]int64{}}
			for _, a := range f.Players {
				row.Players = append(row.Players, a.ID+" "+a.Name)
			}
			for id, tl := range run.Details[i].Timelines {
				row.Damage[id], row.Healing[id] = tl.DamageDone, tl.HealingDone
			}
			out.BuildFights = append(out.BuildFights, row)
		}
		page, err := buildRaidPage(run, parsed, nil, c)
		if err != nil {
			t.Fatal(err)
		}
		out.BuildPages = append(out.BuildPages, raidNonRaidPageJSON(t, page))
	}
	return out
}

func TestRaidPageNonRaidRunsMatchMain(t *testing.T) {
	got := map[string]raidNonRaidCase{"dungeon": raidNonRaidOutput(t, true, false), "trashOnly": raidNonRaidOutput(t, false, false), "mixedInstanceDungeon": raidNonRaidOutput(t, true, true)}
	if got["dungeon"].Kind != model.RunDungeon || got["trashOnly"].Kind != model.RunUnknown || got["mixedInstanceDungeon"].Kind != model.RunDungeon {
		t.Fatalf("fixture kinds changed: %v %v %v", got["dungeon"].Kind, got["trashOnly"].Kind, got["mixedInstanceDungeon"].Kind)
	}
	// Coverage pins that keep the fixture meaningful (main's values).
	for _, name := range []string{"dungeon", "mixedInstanceDungeon"} {
		if n := len(got[name].BuildRosters[0]); n != 4 {
			t.Fatalf("%s roster %d, want member, hunter, zero-flag and outsider", name, n)
		}
	}
	if n := len(got["trashOnly"].BuildRosters[0]); n != 10 {
		t.Fatalf("trash-only roster %d, want 7 flagged, hunter, zero-flag and outsider", n)
	}
	for name, tc := range got {
		var trash raidNonRaidFight
		for _, f := range tc.BuildFights {
			if !f.Boss {
				trash = f
			}
		}
		if trash.ID == "" || trash.Damage[nonRaidHunter.ID] != 140 || len(trash.Players) < 4 {
			t.Fatalf("%s: trash pet credit or participants lost: %+v", name, trash)
		}
	}
	b, err := json.MarshalIndent(got, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if os.Getenv("RELAX_WRITE_NONRAID_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(raidNonRaidGolden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(raidNonRaidGolden, b, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Skip("golden written")
	}
	want, err := os.ReadFile(raidNonRaidGolden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, b) {
		t.Fatalf("non-raid output differs from main's golden (%d vs %d bytes)", len(b), len(want))
	}
}
