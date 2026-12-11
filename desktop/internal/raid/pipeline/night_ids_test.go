package pipeline

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// pullSpec is one invented encounter in a synthetic night log.
type pullSpec struct {
	instance  int64 // ZONE_CHANGE before the pull when it differs from the last
	encounter int64
	size      int64
	atMs      int64
	ended     bool
	success   bool
}

// emptyEncounter is a boss pull no player took part in: the encounter lines
// alone, which a raid night file drops.
const emptyEncounter = 799999

var (
	nightPlayerA = model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm"}
	nightPlayerB = model.Actor{ID: "Player-999-FA002ABC", Name: "SampleB-TestRealm"}
)

// syntheticNightLog writes invented pulls by two group members; logger picks
// which of them wrote the log (flags 0x511 = mine, 0x514 = raid member).
// Never a captured or anonymized player log.
func syntheticNightLog(t *testing.T, logger int, pulls []pullSpec) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	a, p := nightPlayerA, nightPlayerB
	a.Flags, p.Flags = 0x511, 0x514
	if logger == 1 {
		a.Flags, p.Flags = 0x514, 0x511
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	zone := int64(-1)
	last := int64(0)
	for _, pull := range pulls {
		if pull.instance != zone {
			line(pull.atMs-500, "ZONE_CHANGE", fixture.Number(pull.instance), fixture.Text("Synthetic Hall"), "1")
			zone = pull.instance
		}
		boss := model.Actor{ID: "Creature-0-0-0-0-" + strconv.FormatInt(pull.encounter, 10) + "-00000001", Name: "Practice Keeper", Flags: 0xa48}
		size := fixture.Number(pull.size)
		line(pull.atMs, "ENCOUNTER_START", fixture.Number(pull.encounter), fixture.Text("Practice Keeper"), "1", size, fixture.Number(pull.instance))
		for _, who := range []model.Actor{a, p} {
			if pull.encounter == emptyEncounter {
				break
			}
			line(pull.atMs+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: who.ID, Stats: make([]int64, 24)})...)
		}
		for i, who := range []model.Actor{a, p} {
			if pull.encounter == emptyEncounter {
				break
			}
			fields := append(fixture.Actor(who), fixture.Actor(boss)...)
			fields = append(fields, "900001", fixture.Text("Practice Bolt"), "0x4")
			line(pull.atMs+1000+int64(i), "SPELL_CAST_SUCCESS", fields...)
			fields = append(fields, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
			fields = append(fields, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
			line(pull.atMs+1100+int64(i), "SPELL_DAMAGE", fields...)
			swing := append(fixture.Actor(boss), fixture.Actor(who)...)
			swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
			line(pull.atMs+1200+int64(i), "SWING_DAMAGE_LANDED", swing...)
		}
		last = pull.atMs + 60000
		if pull.ended {
			success := fixture.Field("0")
			if pull.success {
				success = "1"
			}
			line(last, "ENCOUNTER_END", fixture.Number(pull.encounter), fixture.Text("Practice Keeper"), "1", size, success, "60000")
		}
	}
	line(last+400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// declared is what one published raid night file declares to the raw upload.
type declared struct {
	ID, Logger string
	StartMs    int64
	Source     model.Source
}

// declaredByNightFiles runs the full scoring path (Build: scoring, night files,
// packs) and reads each raid night file's header, as the app's raw upload does.
func declaredByNightFiles(t *testing.T, raw []byte) []declared {
	t.Helper()
	nights, err := Build(bytes.NewReader(raw), nil, testConfig(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := []declared{}
	for _, n := range nights {
		if n.Status != StatusPublished {
			continue
		}
		var h struct {
			Kind    string
			NightID string `json:"nightId"`
			Loggers []string
			Start   struct{ TimeMs int64 }
			Source  model.Source `json:"sourceLog"`
		}
		if err := json.Unmarshal(n.File.Bytes, &h); err != nil {
			t.Fatal(err)
		}
		if h.Kind != "raid" {
			continue
		}
		d := declared{ID: h.NightID, StartMs: h.Start.TimeMs, Source: h.Source}
		if len(h.Loggers) == 1 {
			d.Logger = h.Loggers[0]
		}
		out = append(out, d)
	}
	return out
}

func foundNights(t *testing.T, raw []byte) []declared {
	t.Helper()
	refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := []declared{}
	for _, r := range refs {
		out = append(out, declared{ID: r.ID, Logger: r.Logger, StartMs: r.StartMs, Source: r.Source})
	}
	return out
}

func nightLogCases(t *testing.T) map[string][]byte {
	return map[string][]byte{
		"one boss":                    syntheticRaid(t),
		"kill and wipe":               syntheticNightLog(t, 0, []pullSpec{{555, 700001, 40, 1000, true, false}, {555, 700001, 40, 200000, true, true}}),
		"two raids":                   syntheticNightLog(t, 0, []pullSpec{{555, 700001, 40, 1000, true, true}, {556, 700002, 40, 2000000, true, true}}),
		"complete then unfinished":    syntheticNightLog(t, 1, []pullSpec{{555, 700001, 40, 1000, true, true}, {555, 700003, 40, 200000, false, false}}),
		"unfinished pull only":        syntheticNightLog(t, 0, []pullSpec{{555, 700001, 40, 1000, false, false}}),
		"dungeon only":                syntheticNightLog(t, 0, []pullSpec{{329, 700004, 5, 1000, true, true}}),
		"dungeon then raid":           syntheticNightLog(t, 0, []pullSpec{{329, 700004, 5, 1000, true, true}, {555, 700001, 40, 2000000, true, true}}),
		"kill and an empty pull":      syntheticNightLog(t, 0, []pullSpec{{555, 700001, 40, 1000, true, true}, {555, emptyEncounter, 40, 200000, true, true}}),
		"listed raid, unlisted later": syntheticNightLog(t, 1, []pullSpec{{2981, 700005, 40, 1000, true, true}, {555, 700001, 40, 2000000, true, true}}),
	}
}

// The find pass names exactly the raid nights whose night files the full
// scoring path writes, with the same id, logger, start and source digest.
func TestNightIDsEqualTheNightFilesDeclared(t *testing.T) {
	nonEmpty := 0
	for name, raw := range nightLogCases(t) {
		want, got := declaredByNightFiles(t, raw), foundNights(t, raw)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: find pass %+v, night files %+v", name, got, want)
		}
		if len(want) > 0 {
			nonEmpty++
		}
	}
	if nonEmpty < 5 {
		t.Fatalf("only %d cases hold a raid night; the equivalence is too thin", nonEmpty)
	}
}

// The find pass keeps the scoring read's per-fight limit: past it both refuse
// the log with the same message; within it (the app's 24 MiB) both name the
// same nights.
func TestNightIDsKeepTheFightLimit(t *testing.T) {
	refused := 0
	for name, raw := range nightLogCases(t) {
		for _, limit := range []int64{200, 24 << 20} {
			o := Options{MaxFightBytes: limit}
			nights, buildErr := Build(bytes.NewReader(raw), nil, testConfig(t), o)
			refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), o)
			if buildErr != nil {
				refused++
				if err == nil || err.Error() != buildErr.Error() || refs != nil {
					t.Errorf("%s limit %d: scoring refused with %q, find pass refs=%+v err=%v", name, limit, buildErr, refs, err)
				}
				continue
			}
			published := 0
			for _, n := range nights {
				if n.Status == StatusPublished && n.Kind == model.RunRaid {
					published++
				}
			}
			if err != nil || len(refs) != published {
				t.Errorf("%s limit %d: find pass refs=%d err=%v, scoring published %d raid nights", name, limit, len(refs), err, published)
			}
		}
	}
	if refused == 0 {
		t.Fatal("no case passed the small limit; the refusal is untested")
	}
}

// The find pass runs the scoring read's log check first and stops on its refusal.
func TestNightIDsKeepTheLogCheck(t *testing.T) {
	refusal := errors.New("synthetic log refusal")
	raw := syntheticRaid(t)
	refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), Options{CheckLog: func(io.ReadSeeker) error { return refusal }})
	if err != refusal || refs != nil {
		t.Fatalf("refs=%+v err=%v", refs, err)
	}
}

// Each id is the night-file contract (sha256 of the sorted complete boss pull
// IDs), checked here without the shared function, so breaking that function
// in both paths at once still fails.
func TestNightIDsMatchTheContractDigest(t *testing.T) {
	raw := syntheticNightLog(t, 0, []pullSpec{{555, 700001, 40, 1000, true, false}, {555, 700001, 40, 200000, true, true}})
	refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), Options{})
	if err != nil || len(refs) != 1 {
		t.Fatalf("refs=%+v err=%v", refs, err)
	}
	res, err := readIndex(t, raw)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range res {
		if f.Boss && !f.Partial && len(f.Players) > 0 {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("complete pulls=%d", len(ids))
	}
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	if refs[0].ID != hex.EncodeToString(sum[:]) {
		t.Fatalf("id %s is not the contract digest", refs[0].ID)
	}
}

// Two officers logging the same night name one night: same id, own logger.
func TestNightIDsTwoLoggersOneNight(t *testing.T) {
	pulls := []pullSpec{{555, 700001, 40, 1000, true, false}, {555, 700001, 40, 200000, true, true}}
	first, second := foundNights(t, syntheticNightLog(t, 0, pulls)), foundNights(t, syntheticNightLog(t, 1, pulls))
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("nights %d and %d, want one each", len(first), len(second))
	}
	if first[0].ID != second[0].ID {
		t.Fatalf("two loggers gave two night ids: %s %s", first[0].ID, second[0].ID)
	}
	if first[0].Logger != nightPlayerA.Name || second[0].Logger != nightPlayerB.Name {
		t.Fatalf("loggers %q %q", first[0].Logger, second[0].Logger)
	}
}

// No raid night: an empty list and no error, for the caller's refusal line.
func TestNightIDsNoRaidNight(t *testing.T) {
	for name, raw := range map[string][]byte{
		"empty":            nil,
		"dungeon only":     syntheticNightLog(t, 0, []pullSpec{{329, 700004, 5, 1000, true, true}}),
		"unfinished pull":  syntheticNightLog(t, 0, []pullSpec{{555, 700001, 40, 1000, false, false}}),
		"not a combat log": []byte("not a combat log\n"),
	} {
		refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), Options{})
		if err != nil || len(refs) != 0 {
			t.Errorf("%s: refs=%+v err=%v", name, refs, err)
		}
	}
}

// readIndex is an index-only read of raw's fights, independent of NightIDs.
func readIndex(t *testing.T, raw []byte) ([]model.Fight, error) {
	t.Helper()
	var parsed logfmt.ParseReport
	res, err := fights.Read(bytes.NewReader(raw), func(r io.Reader, emit func(model.Event)) error {
		for e := range logfmt.Decode(r, &parsed) {
			emit(e)
		}
		return parsed.ReadError
	}, FightParams(testConfig(t)))
	if err != nil {
		return nil, err
	}
	var out []model.Fight
	for _, run := range res.Runs {
		if run.Kind == model.RunRaid {
			out = append(out, run.Fights...)
		}
	}
	return out, nil
}
