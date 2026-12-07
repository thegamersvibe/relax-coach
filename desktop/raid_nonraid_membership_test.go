package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"testing"
)

// The pin holds main's non-raid membership facts, taken from main's parity
// golden before any scoring change: run kinds, rosters, fights (participants,
// pet owners, roles, damage and healing), each page's player list and deaths,
// and each night file's players, fight rows and deaths. Scoring entries
// (scores, coverage, parts, reasons, flags, config version and hash) are left
// out, so regenerating the parity golden for a scoring ruling cannot move it.
// RELAX_WRITE_NONRAID_MEMBERSHIP=1 rewrites it from the parity golden, which
// only a ruling may do.
const raidNonRaidMembershipPin = "testdata/raid-nonraid-membership.json"

func raidNonRaidMembership(t *testing.T, cases map[string]raidNonRaidCase) []byte {
	t.Helper()
	out := map[string]any{}
	for name, tc := range cases {
		pages := []any{}
		for _, section := range [][]raidNonRaidPage{tc.StreamPages, tc.BuildPages} {
			for _, p := range section {
				pages = append(pages, map[string]any{"Page": raidNonRaidPageMembership(t, p.Page), "NightFile": raidNonRaidNightMembership(t, p.NightFile)})
			}
		}
		out[name] = map[string]any{"Kind": tc.Kind, "BuildRosters": tc.BuildRosters, "BuildFights": tc.BuildFights, "Pages": pages}
	}
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// raidNonRaidPageMembership keeps every page field except the scoring entries,
// and replaces the player rows by the sorted list of names they show.
func raidNonRaidPageMembership(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var page map[string]any
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, list := range []string{"Ranked", "Provisional", "Unscored"} {
		rows, _ := page[list].([]any)
		for _, row := range rows {
			names = append(names, row.(map[string]any)["Name"].(string))
		}
		delete(page, list)
	}
	sort.Strings(names)
	page["PlayerNames"] = names
	for _, key := range []string{"ConfigVersion", "Comparison", "ComparisonError"} {
		delete(page, key)
	}
	return page
}

// raidNonRaidNightMembership keeps the night file's fights and, per player,
// its class, deaths and which fights it has rows in.
func raidNonRaidNightMembership(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var night map[string]any
	if err := json.Unmarshal(raw, &night); err != nil {
		t.Fatal(err)
	}
	delete(night, "configVersion")
	delete(night, "contentHash")
	players, _ := night["players"].(map[string]any)
	for name, v := range players {
		p := v.(map[string]any)
		fights := []string{}
		rows, _ := p["fights"].(map[string]any)
		for id := range rows {
			fights = append(fights, id)
		}
		sort.Strings(fights)
		players[name] = map[string]any{"class": p["class"], "deaths": p["deaths"], "fights": fights}
	}
	return night
}

func TestRaidPageNonRaidMembershipMatchesMain(t *testing.T) {
	got := map[string]raidNonRaidCase{"dungeon": raidNonRaidOutput(t, true, false), "trashOnly": raidNonRaidOutput(t, false, false), "mixedInstanceDungeon": raidNonRaidOutput(t, true, true)}
	live := raidNonRaidMembership(t, got)
	golden, err := os.ReadFile(raidNonRaidGolden)
	if err != nil {
		t.Fatal(err)
	}
	var fromGolden map[string]raidNonRaidCase
	if err := json.Unmarshal(golden, &fromGolden); err != nil {
		t.Fatal(err)
	}
	stored := raidNonRaidMembership(t, fromGolden)
	if os.Getenv("RELAX_WRITE_NONRAID_MEMBERSHIP") == "1" {
		if err := os.WriteFile(raidNonRaidMembershipPin, stored, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Skip("membership pin written from the parity golden")
	}
	want, err := os.ReadFile(raidNonRaidMembershipPin)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, live) {
		t.Fatalf("non-raid membership differs from main's (%d vs %d bytes)", len(live), len(want))
	}
	if !bytes.Equal(want, stored) {
		t.Fatal("the parity golden's membership differs from main's pin")
	}
}
