package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

var (
	// A Creature GUID that looks like an ordinary hostile mob (0xa48) on its
	// first lines; later lines show it is not an NPC of the instance.
	namesStray = model.Actor{ID: "Creature-0-9999-3052-1-424362-0000000007", Name: "Synthetic Stray Guardian", Flags: 0xa48}
	// The same GUID with TYPE_GUARDIAN (0x2000) and still no owner.
	namesStrayGuardian = model.Actor{ID: namesStray.ID, Name: namesStray.Name, Flags: 0x2a48}
	// A unit a player controls (0x100) with no pet/guardian type bit and no owner.
	namesControlled = model.Actor{ID: "Creature-0-9999-3052-1-424363-0000000008", Name: "Synthetic Charmed Ghoul", Flags: 0x911}
	// A player's summon: a Creature GUID without the control bit, linked to its
	// owner only by SPELL_SUMMON.
	namesSummon = model.Actor{ID: "Creature-0-9999-3052-1-424364-0000000009", Name: "Synthetic Bound Imp", Flags: 0xa48}
	// An unowned guardian without the control bit.
	namesGuardian = model.Actor{ID: "Creature-0-9999-3052-1-424365-000000000A", Name: "Synthetic Loose Guardian", Flags: 0x2a48}
)

type namesHashNight struct {
	ContentHash string `json:"contentHash"`
	Fights      []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"fights"`
}

// namesBothReads reads raw streamed and one-pass and returns each read's
// night files, without the byte comparison readRaidPagesChecked fails on, so
// a test can name the field that differs.
func namesBothReads(t *testing.T, raw []byte) (stream, onePass []namesHashNight) {
	t.Helper()
	c := namesConfig(t, "The Barrow Deeps")
	for i, read := range []func() ([]raidPageModel, error){
		func() ([]raidPageModel, error) { return readRaidPages(bytes.NewReader(raw), nil, c) },
		func() ([]raidPageModel, error) { return readRaidPagesOnePass(bytes.NewReader(raw), nil, c) },
	} {
		pages, err := read()
		if err != nil {
			t.Fatal(err)
		}
		var nights []namesHashNight
		for _, p := range pages {
			var n namesHashNight
			if err := json.Unmarshal(p.NightFile.Bytes, &n); err != nil {
				t.Fatal(err)
			}
			nights = append(nights, n)
		}
		if i == 0 {
			stream = nights
		} else {
			onePass = nights
		}
	}
	return stream, onePass
}

func namesPulls(n namesHashNight) []string {
	var got []string
	for _, f := range n.Fights {
		got = append(got, f.Type+":"+f.Name)
	}
	return got
}

// A pull's first unit is a Creature that looks like a hostile mob; only a
// later pull shows it is an unowned guardian, or a player's summon. The pull
// is named from final ownership in every read mode, so the streamed and the
// one-pass night files carry the same pull name and the same contentHash
// (buiden's unowned_melee_test.go:29 .Dst(guard) variant, raw-log form).
func TestRaidTrashPullNameUsesFinalOwnership(t *testing.T) {
	for _, late := range []string{"guardian", "owner"} {
		t.Run("late-"+late, func(t *testing.T) {
			l := newNamesLog(t)
			l.zone(0, 3052, "The Barrow Deeps", 243)
			l.boss(30*time.Second, 3052)
			l.swing(60*time.Second, namesTank, namesStray)
			l.swing(time.Second, namesStray, namesTank)
			l.swing(time.Second, namesGhoul, namesPeer)
			l.swing(time.Second, namesPeer, namesGhoul)
			// A later pull reveals what the stray unit is.
			l.swing(60*time.Second, namesTank, namesBrute)
			switch late {
			case "guardian":
				l.swing(time.Second, namesStrayGuardian, namesBrute)
			case "owner":
				l.write(time.Second, "SPELL_SUMMON", append(append(fixture.Actor(namesPeer), fixture.Actor(namesStray)...), fixture.Number(424362), fixture.Text("Invented Call"), "0x1")...)
			}
			l.swing(time.Second, namesBrute, namesTank)
			stream, onePass := namesBothReads(t, l.raw.Bytes())
			if len(stream) != 1 || len(onePass) != 1 {
				t.Fatalf("runs stream=%d one-pass=%d want 1", len(stream), len(onePass))
			}
			want := []string{"boss:" + namesBoss.Name, "pull:" + namesGhoul.Name, "pull:" + namesBrute.Name}
			for mode, n := range map[string]namesHashNight{"stream": stream[0], "one-pass": onePass[0]} {
				if got := namesPulls(n); strings.Join(got, "|") != strings.Join(want, "|") {
					t.Errorf("%s pull names:\n got  %q\n want %q", mode, got, want)
				}
			}
			if stream[0].ContentHash != onePass[0].ContentHash {
				t.Errorf("contentHash stream %s, one-pass %s", stream[0].ContentHash, onePass[0].ContentHash)
			}
			readNamesNights(t, l.raw.Bytes(), namesConfig(t, "The Barrow Deeps")) // byte parity of whole pages
		})
	}
}

// Each exclusion holds on its own: a unit a player controls with no owner or
// pet bit, a player's summon without the control bit, and an unowned guardian
// without the control bit. Each swings first in its own pull, ahead of an NPC
// that must name the pull.
func TestRaidTrashPullExclusionsEachHoldAlone(t *testing.T) {
	for _, tc := range []struct {
		name string
		unit model.Actor
	}{
		{"controlled-no-owner", namesControlled},
		{"owned-no-control-bit", namesSummon},
		{"unowned-guardian-no-control-bit", namesGuardian},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newNamesLog(t)
			l.zone(0, 3052, "The Barrow Deeps", 243)
			if tc.unit.ID == namesSummon.ID {
				l.write(time.Second, "SPELL_SUMMON", append(append(fixture.Actor(namesTank), fixture.Actor(namesSummon)...), fixture.Number(424364), fixture.Text("Invented Bind"), "0x1")...)
			}
			l.boss(30*time.Second, 3052)
			l.swing(60*time.Second, tc.unit, namesPeer)
			l.swing(time.Second, namesTank, tc.unit)
			l.swing(time.Second, namesHound, namesTank)
			pages, nights := readNamesNights(t, l.raw.Bytes(), namesConfig(t, "The Barrow Deeps"))
			if len(nights) != 1 {
				t.Fatalf("runs=%d want 1", len(nights))
			}
			var got []string
			for _, f := range nights[0].Fights {
				got = append(got, f.Type+":"+f.Name)
			}
			want := []string{"boss:" + namesBoss.Name, "pull:" + namesHound.Name}
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("pull names:\n got  %q\n want %q", got, want)
			}
			if bytes.Contains(pages[0].NightFile.Bytes, []byte(`"name":"`+tc.unit.Name+`"`)) {
				t.Errorf("night file names a pull %q", tc.unit.Name)
			}
		})
	}
}

// The too-large refusal of a trash pull is worded by its start time only: the
// pull's first line can show a guardian or a player's summon before its owner
// is known, so it never names the pull.
func TestRaidTrashPullTooLargeRefusalNamesNoUnit(t *testing.T) {
	defer func(old int64) { raidMaxFightBytes = old }(raidMaxFightBytes)
	raidMaxFightBytes = 256
	for _, tc := range []struct {
		name string
		unit model.Actor
	}{
		{"summon", namesSummon},
		{"guardian", namesGuardian},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newNamesLog(t)
			l.zone(0, 3052, "The Barrow Deeps", 243)
			l.write(time.Second, "SPELL_SUMMON", append(append(fixture.Actor(namesTank), fixture.Actor(namesSummon)...), fixture.Number(424364), fixture.Text("Invented Bind"), "0x1")...)
			l.swing(30*time.Second, namesPeer, tc.unit)
			for i := 0; i < 4; i++ {
				l.swing(time.Second, tc.unit, namesPeer)
			}
			_, err := readRaidPages(bytes.NewReader(l.raw.Bytes()), nil, namesConfig(t, "The Barrow Deeps"))
			if err == nil || !strings.Contains(err.Error(), "was not scored") {
				t.Fatalf("pull past the limit was not refused: %v", err)
			}
			msg := err.Error()
			if !strings.Contains(msg, "the pull starting ") {
				t.Errorf("refusal not worded by start time: %s", msg)
			}
			for _, bad := range []string{tc.unit.Name, "Synthetic", namesTank.Name, namesPeer.Name} {
				if strings.Contains(msg, bad) {
					t.Errorf("refusal names %q: %s", bad, msg)
				}
			}
		})
	}
}

// A bare nil zone name (ZONE_CHANGE,3052,nil,243) names nothing: no raid.name,
// and a named zone line before it keeps its name.
func TestRaidNightNameNilZoneIsAbsent(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first string // "" writes no named line first
		want  any
	}{
		{"nil-only", "", nil},
		{"named-then-nil", "The Barrow Deeps", "The Barrow Deeps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newNamesLog(t)
			if tc.first != "" {
				l.zone(0, 3052, tc.first, 243)
			}
			l.write(150*time.Millisecond, "ZONE_CHANGE", fixture.Number(3052), fixture.Nil, fixture.Number(243))
			l.boss(30*time.Second, 3052)
			pages, nights := readNamesNights(t, l.raw.Bytes(), namesConfig(t, "Configured Barrow Label"))
			if len(nights) != 1 {
				t.Fatalf("runs=%d want 1", len(nights))
			}
			if got := namesRaidName(nights[0]); got != tc.want {
				t.Errorf("raid.name=%#v want %#v", got, tc.want)
			}
			wantTitle := "Configured Barrow Label"
			if tc.want != nil {
				wantTitle = tc.want.(string)
			}
			if pages[0].Title != wantTitle {
				t.Errorf("listing title=%q want %q", pages[0].Title, wantTitle)
			}
		})
	}
}
