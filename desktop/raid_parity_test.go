package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// parityEncounters are the reference report's boss kills, by encounter id.
var parityEncounters = []int64{3062, 3063, 3068}

// TestRaidReferenceParity checks the pack's counting rules (browse.Segments)
// against a reference report on a private log, through the production fight
// pipeline. It skips unless RELAX_PARITY_LOG (the combat log) and
// RELAX_PARITY_EXPECTED (the reference table) are set; neither file is in the
// repository. The table is JSON:
//
//	{"views":         {"<encounterId>#<view>": {"<log name>": damageDone}},
//	 "openings":      {"<encounterId>#<view>": {"<log name>": amount}},
//	 "healing":       {"<encounterId>#<view>": {"<log name>": healingDone}},
//	 "taken":         {"<log name>": damageTakenAllViews},
//	 "takenOpenings": {"<log name>": amount}}
//
// Rule: each reference encounter is killed exactly once and splits into the
// listed views; in every view each player's damage done equals the reference
// plus the view's opening event, which must be the view's first counted damage
// event (the reference skips it; we count it), and healing done equals the
// reference exactly. Each player's damage taken over all views (pets folded
// into owners) equals the reference plus the listed opening rows (taken rows
// in a view's opening millisecond, which the reference also skips). The
// uploaded pack must agree: each reference kill's summary damage equals the
// sum of its views. Output is counts only.
func TestRaidReferenceParity(t *testing.T) {
	logPath, expectedPath := os.Getenv("RELAX_PARITY_LOG"), os.Getenv("RELAX_PARITY_EXPECTED")
	if logPath == "" || expectedPath == "" {
		t.Skip("private reference log not configured")
	}
	raw, err := os.ReadFile(expectedPath)
	if err != nil {
		t.Fatal("reference table unreadable")
	}
	var want struct {
		Views, Openings, Healing map[string]map[string]int64
		Taken, TakenOpenings     map[string]int64
	}
	if err := json.Unmarshal(raw, &want); err != nil || len(want.Views) == 0 {
		t.Fatal("reference table malformed")
	}
	c, err := raidConfig()
	if err != nil {
		t.Fatal("config")
	}
	params := raidFightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	params.MaxFightBytes = raidMaxFightBytes
	file, err := os.Open(logPath)
	if err != nil {
		t.Fatal("log unreadable")
	}
	defer file.Close()
	kills := map[int64]int{}
	got := map[string]browse.Segment{}
	names := map[string]string{}
	var parsed logfmt.ParseReport
	_, err = fights.Stream(file, func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, params, func(s fights.StreamedFight) error {
		f := s.Fight
		if !f.Boss || !slices.Contains(parityEncounters, f.EncounterID) || !f.Success.Present || f.Success.V != 1 {
			return nil
		}
		kills[f.EncounterID]++
		for _, p := range f.Players {
			names[p.ID] = p.Name
		}
		for i, seg := range browse.Segments(f) {
			got[fmt.Sprintf("%d#%d", f.EncounterID, i)] = seg
		}
		return nil
	})
	if err != nil {
		t.Fatal("pipeline failed")
	}
	for _, id := range parityEncounters {
		if kills[id] != 1 {
			t.Fatalf("encounter %d: %d kills, want exactly 1", id, kills[id])
		}
	}
	if len(got) != len(want.Views) || len(want.Openings) != len(want.Views) {
		t.Fatalf("views: %d counted, %d in the reference, %d openings", len(got), len(want.Views), len(want.Openings))
	}
	// Players are reported by their position in the sorted reference roster.
	roster := map[string]bool{}
	for _, view := range want.Views {
		for name := range view {
			roster[name] = true
		}
	}
	for name := range want.Taken {
		roster[name] = true
	}
	for _, name := range names {
		roster[name] = true
	}
	ordered := make([]string, 0, len(roster))
	for name := range roster {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	label := map[string]string{}
	for i, name := range ordered {
		label[name] = fmt.Sprintf("P%d", i)
	}
	equal, differ, openings, openingTotal := 0, 0, 0, int64(0)
	for key, reference := range want.Views {
		seg, ok := got[key]
		if !ok {
			t.Fatalf("view %s not counted", key)
		}
		if n := seg.Damage[""]; n != 0 {
			t.Errorf("view %s: %d damage on the unknown-owner pet row", key, n)
		}
		opening := want.Openings[key]
		if len(opening) != 1 {
			t.Fatalf("view %s: want exactly one opening event, table has %d", key, len(opening))
		}
		for name, amount := range opening {
			if !seg.First.Present || names[seg.First.PlayerID] != name || seg.First.Amount != amount {
				t.Errorf("view %s: opening event is not the view's first counted damage event (%s %d)", key, label[name], amount)
			}
			openings++
			openingTotal += amount
		}
		ours := map[string]int64{}
		for id, n := range seg.Damage {
			if id != "" {
				ours[names[id]] += n
			}
		}
		for _, name := range ordered {
			expected := reference[name] + opening[name]
			if ours[name] == expected {
				equal++
				continue
			}
			differ++
			t.Errorf("view %s player %s: counted - reference - opening = %d", key, label[name], ours[name]-expected)
		}
	}
	healEqual, healDiffer := 0, 0
	for key, reference := range want.Healing {
		seg, ok := got[key]
		if !ok {
			t.Fatalf("healing view %s not counted", key)
		}
		ours := map[string]int64{}
		for id, n := range seg.Healing {
			if id == "" && n != 0 {
				t.Errorf("view %s: %d healing on the unknown-owner pet row", key, n)
			}
			ours[names[id]] += n
		}
		for _, name := range ordered {
			if ours[name] == reference[name] {
				healEqual++
				continue
			}
			healDiffer++
			t.Errorf("view %s player %s: healing counted - reference = %d", key, label[name], ours[name]-reference[name])
		}
	}
	takenEqual, takenDiffer, takenOpenings := 0, 0, int64(0)
	if want.Taken != nil {
		ours := map[string]int64{}
		for _, seg := range got {
			for id, n := range seg.Taken {
				if id == "" && n != 0 {
					t.Errorf("%d damage taken on the unknown-owner pet row", n)
				}
				ours[names[id]] += n
			}
		}
		for _, n := range want.TakenOpenings {
			takenOpenings += n
		}
		for _, name := range ordered {
			expected := want.Taken[name] + want.TakenOpenings[name]
			if ours[name] == expected {
				takenEqual++
				continue
			}
			takenDiffer++
			t.Errorf("player %s: damage taken counted - reference - opening rows = %d", label[name], ours[name]-expected)
		}
	}
	// The pack the app uploads must count the same: each reference kill's
	// summary damage equals the sum of its views.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal("rewind")
	}
	pages, err := readRaidPagesSelected(file, nil, c, "", -1, true)
	if err != nil {
		t.Fatal("pages failed")
	}
	packFights := 0
	for _, page := range pages {
		for _, pack := range page.BrowsePacks {
			z, err := gzip.NewReader(bytes.NewReader(pack.Parts[0].Gzip))
			if err != nil {
				t.Fatal("pack gzip")
			}
			var index struct {
				FormatVersion int
				Fights        []struct {
					EncounterID *int64
					Outcome     *string
					Damage      int64
				}
			}
			if err := json.NewDecoder(z).Decode(&index); err != nil {
				t.Fatal("pack index")
			}
			for _, f := range index.Fights {
				if f.EncounterID == nil || f.Outcome == nil || *f.Outcome != "kill" || !slices.Contains(parityEncounters, *f.EncounterID) {
					continue
				}
				var views int64
				for key, seg := range got {
					if strings.HasPrefix(key, fmt.Sprintf("%d#", *f.EncounterID)) {
						for _, n := range seg.Damage {
							views += n
						}
					}
				}
				if f.Damage != views {
					t.Errorf("pack format %d encounter %d: summary damage - views = %d", index.FormatVersion, *f.EncounterID, f.Damage-views)
				}
				packFights++
			}
		}
	}
	if packFights != 2*len(parityEncounters) {
		t.Errorf("reference kills found in the packs: %d, want %d (formats 1 and 2)", packFights, 2*len(parityEncounters))
	}
	t.Logf("views=%d players=%d equal=%d differ=%d openings=%d openingTotal=%d healingEqual=%d healingDiffer=%d takenEqual=%d takenDiffer=%d takenOpenings=%d packFights=%d", len(got), len(ordered), equal, differ, openings, openingTotal, healEqual, healDiffer, takenEqual, takenDiffer, takenOpenings, packFights)
}
