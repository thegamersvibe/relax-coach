package raidworker

// Review of #166 (pre-review A): /reload, zone and pet probes, synthetic
// only. Each published night must equal main 0a80e40's, or be refused.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

var aPlayer = model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
var aOther = model.Actor{ID: "Player-999-FA002ABC", Name: "SampleB-TestRealm", Flags: 0x511}
var aPetUnit = model.Actor{ID: "Creature-0-0-0-9-800004-00000022", Name: "Synthetic Guardian", Flags: 0x2114}

func aLine(t *testing.T, ms int64, event string, f ...fixture.Field) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := fixture.Write(&b, time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC).Add(time.Duration(ms)*time.Millisecond), 0, event, f...); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func aActorLine(t *testing.T, ms int64, event string, src, dst model.Actor, extra ...fixture.Field) []byte {
	t.Helper()
	f := append(fixture.Actor(src), fixture.Actor(dst)...)
	return aLine(t, ms, event, append(f, extra...)...)
}
func aPetHit(t *testing.T, ms int64, owner string) []byte {
	target := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	f := append(fixture.Actor(aPetUnit), fixture.Actor(target)...)
	f = append(f, "900001", fixture.Text("Practice Bolt"), "0x4")
	if owner != "" {
		f = append(f, fixture.Advanced(model.Event{InfoUnit: aPetUnit.ID, InfoOwnerID: owner, HP: model.Some(900), HPMax: model.Some(1000)})...)
	}
	f = append(f, "50", "50", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	return aLine(t, ms, "SPELL_DAMAGE", f...)
}
func aCut(t *testing.T, raw []byte) []byte {
	return bytes.TrimSuffix(raw, zoneExitLine(t, raw, "Synthetic Town"))
}
func aTrash(raw []byte) []byte {
	var out []byte
	for _, l := range bytes.SplitAfter(raw, []byte{'\n'}) {
		if !bytes.Contains(l, []byte(" ENCOUNTER_")) && !bytes.Contains(l, []byte(" COMBATANT_INFO,")) {
			out = append(out, l...)
		}
	}
	return out
}
func aSecond(t *testing.T) []byte {
	return bytes.ReplaceAll(shiftedLog(t, tailDeathLog(t, true), 5*time.Minute), []byte("700001"), []byte("700002"))
}
func aInsertAfterZone(t *testing.T, raw, extra []byte, shift time.Duration) []byte {
	var out []byte
	seen := false
	for _, l := range bytes.SplitAfter(raw, []byte{'\n'}) {
		if seen && len(bytes.TrimSpace(l)) > 0 {
			l = shiftedLog(t, l, shift)
		}
		out = append(out, l...)
		if !seen && bytes.Contains(l, []byte(" ZONE_CHANGE,")) {
			seen = true
			out = append(out, extra...)
		}
	}
	return out
}
func aRaw(t *testing.T, kind string) []byte {
	t.Helper()
	a := aCut(t, tailDeathLog(t, true))
	b := aSecond(t)
	switch kind {
	case "shared_control":
	case "new_cast_10s", "new_cast_10001ms", "new_info_10001ms", "new_death_10001ms":
		var extra []byte
		switch kind {
		case "new_info_10001ms":
			extra = aLine(t, 300002, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: aOther.ID, Stats: make([]int64, 24)})...)
		case "new_death_10001ms":
			extra = aActorLine(t, 300002, "UNIT_DIED", model.Actor{}, aOther, "0")
		default:
			extra = aActorLine(t, 300002, "SPELL_CAST_SUCCESS", aOther, aOther, "900001", fixture.Text("Practice Buff"), "0x4")
		}
		shift := time.Duration(9003) * time.Millisecond
		if kind == "new_cast_10s" {
			shift = 9002 * time.Millisecond
		}
		b = aInsertAfterZone(t, b, extra, shift)
		a = aTrash(a)
	case "idle_double_reload", "outdoor_and_back", "other_instance_and_back":
		header := aLine(t, 300500, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
		var firstZone []byte
		for _, l := range bytes.SplitAfter(b, []byte{'\n'}) {
			if bytes.Contains(l, []byte(" ZONE_CHANGE,")) {
				firstZone = shiftedLog(t, l, 500*time.Millisecond)
				break
			}
		}
		if kind == "outdoor_and_back" {
			header = aLine(t, 300500, "ZONE_CHANGE", "1", fixture.Text("Synthetic Outside"), "0")
		}
		if kind == "other_instance_and_back" {
			header = aLine(t, 300500, "ZONE_CHANGE", "409", fixture.Text("Synthetic Other"), "9")
		}
		b = aInsertAfterZone(t, b, append(header, firstZone...), 0)
		a = aTrash(a)
	case "summon_pet_only_eof", "advanced_pet_only_control", "chain_pet_only_eof":
		switch kind {
		case "advanced_pet_only_control":
			a = append(a, aPetHit(t, 61600, aPlayer.ID)...)
		case "summon_pet_only_eof":
			a = append(a, aActorLine(t, 61600, "SPELL_SUMMON", aPlayer, aPetUnit, "900002", fixture.Text("Practice Summon"), "0x4")...)
		case "chain_pet_only_eof":
			parent := model.Actor{ID: "Pet-0-0-0-9-800006-00000023", Name: "Synthetic Parent", Flags: 0x1111}
			saved := aPetUnit
			aPetUnit = parent
			a = append(a, aPetHit(t, 61600, aPlayer.ID)...)
			aPetUnit = saved
			a = append(a, aPetHit(t, 61601, parent.ID)...)
		}
		b = aCut(t, b)
		var out []byte
		for _, l := range bytes.SplitAfter(b, []byte{'\n'}) {
			if bytes.Contains(l, []byte(" COMBATANT_INFO,")) || bytes.Contains(l, []byte(" UNIT_DIED,")) {
				continue
			}
			if bytes.Contains(l, []byte(" SPELL_")) || bytes.Contains(l, []byte(" SWING_")) {
				l = bytes.ReplaceAll(l, []byte(aPlayer.ID), []byte(aPetUnit.ID))
				l = bytes.ReplaceAll(l, []byte(aPlayer.Name), []byte(aPetUnit.Name))
				l = bytes.ReplaceAll(l, []byte("0x511"), []byte("0x2114"))
			}
			out = append(out, l...)
		}
		b = out
	case "owner_crosses_closed_run":
		old := aCut(t, tailDeathLog(t, true))
		old = append(old, aPetHit(t, 61600, aPlayer.ID)...)
		exit := zoneExitLine(t, tailDeathLog(t, true), "Synthetic Town")
		old = append(old, exit...)
		old = shiftedLog(t, old, -10*time.Minute)
		// The middle run has a different player and the NPC guardian. Its own
		// summon evidence identifies the guardian as belonging to an NPC.
		middle := aCut(t, otherSession(t, 0, true))
		npc := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
		summoned := aActorLine(t, 1001, "SPELL_SUMMON", npc, aPetUnit, "900002", fixture.Text("Practice Summon"), "0x4")
		middle = aInsertAfterZone(t, middle, summoned, 0)
		// Observe the guardian without a new advanced-owner field.
		middle = append(middle, aPetHit(t, 61600, "")...)
		a = append(old, middle...)
	default:
		t.Fatal("unknown shape", kind)
	}
	return append(a, b...)
}

type aPublished struct {
	ID                                string
	SourceDeaths, DraftDeaths         int
	Bosses                            int64
	Fights, Players                   int
	Status, PackError, Trim, RunError string
	Merged, Starts, Finishes          int
}

func aTrim(t *testing.T, raw []byte, a Analysis) ([]byte, []Analysis, error) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "source.log")
	if err := os.WriteFile(src, raw, 0600); err != nil {
		t.Fatal(err)
	}
	path, err := trimNight(context.Background(), dir, src, a)
	if err != nil {
		return nil, nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(b), rules(t))
	return b, runs, err
}
func aPublish(t *testing.T, raw []byte) []aPublished {
	t.Helper()
	var rep logfmt.ParseReport
	for range logfmt.Decode(bytes.NewReader(raw), &rep) {
	}
	if rep.ReadError != nil || len(rep.Skipped) != 0 || len(rep.UnknownEvents) != 0 {
		t.Fatalf("invalid fixture: lines=%d skips=%v unknown=%v err=%v", rep.LinesRead, rep.Skipped, rep.UnknownEvents, rep.ReadError)
	}
	rr, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil {
		t.Fatal(err)
	}
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if err != nil {
		t.Fatal(err)
	}
	published := map[string]pipeline.Night{}
	for _, night := range nights {
		if night.Status == pipeline.StatusPublished {
			var doc struct{ NightID string }
			if err := json.Unmarshal(night.File.Bytes, &doc); err != nil {
				t.Fatal(err)
			}
			published[doc.NightID] = night
		}
	}
	var ids []string
	for _, s := range rr {
		ids = append(ids, s.NightID)
	}
	var out []aPublished
	for _, s := range rr {
		trimmed, re, trimErr := aTrim(t, raw, s)
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		f.night = s.NightID
		if len(re) > 0 {
			f.expected, f.revision = sum(trimmed), re[0].Revision
		}
		sharedNightSource(t, f, raw, ids)
		m, z := fixtureManifest(append(append([]byte{}, raw...), '\n'))
		m.NightIDs = ids
		f.blobs["/source/1"] = z[0]
		f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
		res, runErr := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
		starts, _, finishes := f.published()
		n := aPublished{ID: s.NightID, SourceDeaths: qDeaths(t, s.Night.Bytes), DraftDeaths: -1, Bosses: s.Bosses, Merged: res.Merged, Starts: starts, Finishes: finishes}
		var doc struct {
			Fights  []json.RawMessage
			Players map[string]json.RawMessage
		}
		if err := json.Unmarshal(s.Night.Bytes, &doc); err != nil {
			t.Fatal(err)
		}
		n.Fights, n.Players = len(doc.Fights), len(doc.Players)
		if night, ok := published[s.NightID]; ok {
			n.Status = fmt.Sprint(night.Status)
			n.PackError = night.PackError
		}
		if trimErr != nil {
			n.Trim = trimErr.Error()
		} else if e := trimmedNightEquivalent(s, re); e != nil {
			n.Trim = e.Error()
		}
		if runErr != nil {
			n.RunError = runErr.Error()
		}
		if finishes == 1 {
			n.DraftDeaths = qDeaths(t, unzipForTest(t, f.blobs["/put/draft/read"]))
		}
		out = append(out, n)
	}
	return out
}
func TestAReloadPublishedMatrix(t *testing.T) {
	for _, kind := range []string{"shared_control", "new_cast_10s", "new_cast_10001ms", "new_info_10001ms", "new_death_10001ms", "idle_double_reload", "outdoor_and_back", "other_instance_and_back", "advanced_pet_only_control", "summon_pet_only_eof", "chain_pet_only_eof", "owner_crosses_closed_run"} {
		t.Run(kind, func(t *testing.T) {
			if filter := os.Getenv("A_FILTER"); filter != "" && !strings.Contains(kind, filter) {
				t.Skip("filtered")
			}
			raw := aRaw(t, kind)
			if dir := os.Getenv("A_FIXTURES"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, kind+".log"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			got := aPublish(t, raw)
			j, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("A_PUBLISH %s %s", kind, j)
		})
	}
}
