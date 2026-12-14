package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

var (
	namesTank = model.Actor{ID: "Player-9999-0AB00031", Name: "Namestank-Example", Flags: 0x511}
	namesPeer = model.Actor{ID: "Player-9999-0AB00032", Name: "Namespeer-Example", Flags: 0x512}
	// A player's hunter pet and a player's totem (a Creature GUID the player
	// summoned and controls): neither may name a pull.
	namesPet   = model.Actor{ID: "Pet-0-9999-3052-1-424360-0100000003", Name: "Namespetty", Flags: 0x1111}
	namesTotem = model.Actor{ID: "Creature-0-9999-3052-1-424361-0000000004", Name: "Synthetic Ward Totem", Flags: 0x2111}
	namesBoss  = model.Actor{ID: "Creature-0-9999-3052-1-424350-0000000001", Name: "Synthetic Barrow Warden", Flags: 0xa48}
	namesGhoul = model.Actor{ID: "Creature-0-9999-3052-1-424351-0000000002", Name: "Synthetic Barrow Ghoul", Flags: 0xa48}
	namesBrute = model.Actor{ID: "Creature-0-9999-3052-1-424352-0000000005", Name: "Synthetic Barrow Brute", Flags: 0xa48}
	namesHound = model.Actor{ID: "Creature-0-9999-3052-1-424353-0000000006", Name: "Synthetic Barrow Hound", Flags: 0xa48}
	// The same player on a line that carries no unit flags: the GUID alone
	// must keep the player's name off the pull.
	namesBare = model.Actor{ID: namesTank.ID, Name: namesTank.Name}
)

type namesLog struct {
	t   *testing.T
	raw bytes.Buffer
	at  time.Time
}

func newNamesLog(t *testing.T) *namesLog {
	return &namesLog{t: t, at: time.Date(2026, 12, 13, 19, 0, 0, 0, time.UTC)}
}

func (l *namesLog) write(delta time.Duration, event string, fields ...fixture.Field) {
	l.t.Helper()
	l.at = l.at.Add(delta)
	if err := fixture.Write(&l.raw, l.at, 4, event, fields...); err != nil {
		l.t.Fatal(err)
	}
}

func (l *namesLog) zone(delta time.Duration, instance int64, name string, difficulty int64) {
	l.t.Helper()
	l.write(delta, "ZONE_CHANGE", fixture.Number(instance), fixture.Text(name), fixture.Number(difficulty))
}

func (l *namesLog) swing(delta time.Duration, src, dst model.Actor) {
	l.t.Helper()
	fields := append(append(fixture.Actor(src), fixture.Actor(dst)...), fixture.Advanced(model.Event{InfoUnit: src.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	for _, v := range []int64{100, 100, -1, 1, 0, 0, 0, 0, 0, 0} {
		fields = append(fields, fixture.Number(v))
	}
	l.write(delta, "SWING_DAMAGE_LANDED", fields...)
}

// boss writes one killed encounter in instance with both players on it.
func (l *namesLog) boss(delta time.Duration, instance int64) {
	l.t.Helper()
	l.write(delta, "ENCOUNTER_START", fixture.Number(424350), fixture.Text(namesBoss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(instance))
	l.swing(time.Second, namesTank, namesBoss)
	l.swing(time.Second, namesPeer, namesBoss)
	l.swing(time.Second, namesBoss, namesTank)
	l.write(57*time.Second, "ENCOUNTER_END", fixture.Number(424350), fixture.Text(namesBoss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
}

// namesConfig lists 3052 under label (the shipped label is "The Barrow Deeps").
func namesConfig(t *testing.T, label string) cfg.Config {
	t.Helper()
	c := raidPrepConfig(t)
	var listed []cfg.Instance
	for _, i := range c.Instances.Instances {
		if i.ID == 3052 {
			if i.Name != "The Barrow Deeps" || i.Kind != "raid" {
				t.Fatalf("shipped instances.json changed for 3052: %+v", i)
			}
			i.Name = label
		}
		listed = append(listed, i)
	}
	c.Instances.Instances = listed
	return c
}

type namesNight struct {
	Raid struct {
		Name       *string `json:"name"`
		InstanceID *int64  `json:"instanceId"`
	} `json:"raid"`
	Fights []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"fights"`
}

func readNamesNights(t *testing.T, raw []byte, c cfg.Config) ([]raidPageModel, []namesNight) {
	t.Helper()
	pages, err := readRaidPagesChecked(t, raw, nil, c) // streamed and one-pass builds, byte-compared
	if err != nil {
		t.Fatal(err)
	}
	var nights []namesNight
	for _, p := range pages {
		if len(p.Parsed.Skipped) != 0 {
			t.Fatalf("fixture lost log lines: %v", p.Parsed.Skipped)
		}
		var n namesNight
		if err := json.Unmarshal(p.NightFile.Bytes, &n); err != nil {
			t.Fatal(err)
		}
		nights = append(nights, n)
	}
	return pages, nights
}

func namesRaidName(n namesNight) any {
	if n.Raid.Name == nil {
		return nil
	}
	return *n.Raid.Name
}

// The game writes a placeholder zone name for an instance id and corrects it
// 0.15 s later with the same id (13 Dec 10-man: "Mount Hyjal", then "The
// Barrow Deeps", both 3052). The night file's raid.name and the night listing
// (Page.Title, which the picker and the upload listing print) follow one rule:
// the last zone name the log wrote for the run's instance id.
func TestRaidNightNameIsLastZoneNameForRunInstance(t *testing.T) {
	for _, label := range []string{"The Barrow Deeps", "Configured Barrow Label"} {
		t.Run("listed-as-"+strings.ReplaceAll(label, " ", "-"), func(t *testing.T) {
			c := namesConfig(t, label)
			l := newNamesLog(t)
			l.zone(0, 3052, "Mount Hyjal", 243)
			l.zone(150*time.Millisecond, 3052, "The Barrow Deeps", 243)
			l.boss(30*time.Second, 3052)
			pages, nights := readNamesNights(t, l.raw.Bytes(), c)
			if len(nights) != 1 {
				t.Fatalf("runs=%d want 1", len(nights))
			}
			if got := namesRaidName(nights[0]); got != "The Barrow Deeps" {
				t.Errorf("night file raid.name=%#v want \"The Barrow Deeps\"", got)
			}
			if pages[0].Title != "The Barrow Deeps" {
				t.Errorf("listing title=%q want \"The Barrow Deeps\"", pages[0].Title)
			}
			if bytes.Contains(pages[0].NightFile.Bytes, []byte("Mount Hyjal")) {
				t.Error("night file still carries the replaced zone name")
			}
		})
	}
	t.Run("different-instance-does-not-rename", func(t *testing.T) {
		c := namesConfig(t, "The Barrow Deeps")
		l := newNamesLog(t)
		l.zone(0, 3052, "Mount Hyjal", 243)
		l.zone(150*time.Millisecond, 3052, "The Barrow Deeps", 243)
		l.boss(30*time.Second, 3052)
		l.zone(30*time.Second, 99052, "Synthetic Other Halls", 1)
		l.boss(30*time.Second, 99052)
		pages, nights := readNamesNights(t, l.raw.Bytes(), c)
		if len(nights) != 2 {
			t.Fatalf("runs=%d want 2", len(nights))
		}
		for i, want := range []string{"The Barrow Deeps", "Synthetic Other Halls"} {
			if got := namesRaidName(nights[i]); got != want {
				t.Errorf("run %d raid.name=%#v want %q", i, got, want)
			}
			if pages[i].Title != want {
				t.Errorf("run %d listing title=%q want %q", i, pages[i].Title, want)
			}
		}
	})
	t.Run("single-line-unchanged", func(t *testing.T) {
		c := namesConfig(t, "The Barrow Deeps")
		l := newNamesLog(t)
		l.zone(0, 3052, "The Barrow Deeps", 243)
		l.boss(30*time.Second, 3052)
		pages, nights := readNamesNights(t, l.raw.Bytes(), c)
		if len(nights) != 1 || namesRaidName(nights[0]) != "The Barrow Deeps" || pages[0].Title != "The Barrow Deeps" {
			t.Fatalf("runs=%d", len(nights))
		}
	})
}

// A trash pull is named after an NPC in it, never a player, a player's pet or
// a unit a player controls; with none, the night file's existing fallback.
func TestRaidTrashPullNeverNamedAfterPlayer(t *testing.T) {
	c := namesConfig(t, "The Barrow Deeps")
	l := newNamesLog(t)
	l.zone(0, 3052, "The Barrow Deeps", 243)
	l.write(time.Second, "SPELL_SUMMON", append(append(fixture.Actor(namesTank), fixture.Actor(namesTotem)...), fixture.Number(424361), fixture.Text("Invented Ward"), "0x1")...)
	l.boss(30*time.Second, 3052)
	// 1. The NPC swings first: the first unit the pull sees is a player.
	l.swing(60*time.Second, namesGhoul, namesTank)
	l.swing(time.Second, namesTank, namesGhoul)
	l.swing(time.Second, namesPeer, namesGhoul)
	// 2. Players only.
	l.swing(60*time.Second, namesTank, namesPeer)
	l.swing(time.Second, namesPeer, namesTank)
	// 3. A player's pet first, then players.
	l.swing(60*time.Second, namesPeer, namesPet)
	l.swing(time.Second, namesPet, namesTank)
	l.swing(time.Second, namesTank, namesPeer)
	// 4. A player's totem first, then players.
	l.swing(60*time.Second, namesTotem, namesPeer)
	l.swing(time.Second, namesPeer, namesTank)
	// 5. Unchanged: the first unit is an NPC.
	l.swing(60*time.Second, namesTank, namesBrute)
	l.swing(time.Second, namesBrute, namesTank)
	// 6. The NPC swings first at a player line without flags.
	l.swing(60*time.Second, namesHound, namesBare)
	l.swing(time.Second, namesTank, namesHound)
	pages, nights := readNamesNights(t, l.raw.Bytes(), c)
	if len(nights) != 1 {
		t.Fatalf("runs=%d want 1", len(nights))
	}
	var got []string
	for _, f := range nights[0].Fights {
		got = append(got, f.Type+":"+f.Name)
	}
	want := []string{"boss:" + namesBoss.Name, "pull:" + namesGhoul.Name, "pull:Unnamed fight", "pull:Unnamed fight", "pull:Unnamed fight", "pull:" + namesBrute.Name, "pull:" + namesHound.Name}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("pull names:\n got  %q\n want %q", got, want)
	}
	// Scan every pull name in the whole night file for any player-side name.
	var whole any
	if err := json.Unmarshal(pages[0].NightFile.Bytes, &whole); err != nil {
		t.Fatal(err)
	}
	forbidden := []string{namesTank.Name, namesPeer.Name, namesPet.Name, namesTotem.Name}
	for _, n := range forbidden {
		forbidden = append(forbidden, strings.SplitN(n, "-", 2)[0])
	}
	pulls := 0
	for _, f := range whole.(map[string]any)["fights"].([]any) {
		name, _ := f.(map[string]any)["name"].(string)
		pulls++
		for _, bad := range forbidden {
			if strings.Contains(name, bad) {
				t.Errorf("pull named after a player-side unit: %q", name)
			}
		}
	}
	if pulls != len(want) {
		t.Fatalf("scanned %d pulls want %d", pulls, len(want))
	}
}
