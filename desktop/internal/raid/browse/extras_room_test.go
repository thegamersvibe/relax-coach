package browse

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The room rule: each extra is charged against what is left of the format-2
// pack (format2Bytes) after the base parts and every extra committed before
// it. An extra that does not fit is dropped alone through the writer-failure
// path; the pack is still written. These tests lower format2Bytes through the
// encode bounds instead of writing 64 MiB.

// roomNoise is incompressible enough that gzip size grows with n.
func roomNoise(seed int64, n int) string {
	rng := rand.New(rand.NewSource(seed))
	alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[rng.Intn(len(alphabet))]
	}
	return string(b)
}

// roomExtra writes one night-level object per size, Seq 0, 1, ...
func roomExtra(kind string, sizes ...int) registeredExtra {
	objects := []ExtraObject{}
	for i, n := range sizes {
		objects = append(objects, ExtraObject{Seq: i, Value: object{"kind": kind, "data": roomNoise(int64(len(kind)*1000+i), n)}})
	}
	return registeredExtra{kind, extension(kind, objects...)}
}

// laneBytes is the gzip bytes an extra adds to the pack when it is alone.
func laneBytes(t *testing.T, in Input, x registeredExtra) int {
	t.Helper()
	base, err := encode(in, limits)
	if err != nil {
		t.Fatal(err)
	}
	alone, err := encode(in, limits, x)
	if err != nil || len(alone.Manifest.Extras) == 0 {
		t.Fatalf("%s control was not kept: %v", x.kind, err)
	}
	return alone.Manifest.TotalBytes - base.Manifest.TotalBytes
}

func roomBounds(total int) budgets {
	b := limits
	b.Format2Bytes = total
	return b
}

func captureRoomLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	out, flags := log.Writer(), log.Flags()
	log.SetOutput(&logs)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(out); log.SetFlags(flags) })
	return &logs
}

func keptKinds(p Pack) []string {
	kinds := []string{}
	for _, x := range p.Manifest.Extras {
		if len(kinds) == 0 || kinds[len(kinds)-1] != x.Kind {
			kinds = append(kinds, x.Kind)
		}
	}
	return kinds
}

// assertRoomPack checks a written pack: within the room, totalBytes equal to
// the summed part gzip bytes, and no part or descriptor of a dropped kind.
func assertRoomPack(t *testing.T, p Pack, bounds budgets, dropped ...string) {
	t.Helper()
	sum := 0
	for _, part := range p.Parts {
		sum += len(part.Gzip)
		for _, kind := range dropped {
			if strings.Contains(part.Path, "/x/"+kind+"/") {
				t.Fatalf("dropped %s extra left part %s", kind, part.Path)
			}
		}
	}
	for _, x := range p.Manifest.Extras {
		for _, kind := range dropped {
			if x.Kind == kind {
				t.Fatalf("dropped %s extra left a manifest entry", kind)
			}
		}
	}
	if len(p.Parts) != 1+len(p.Manifest.Fights)+len(p.Manifest.Extras) || sum != p.Manifest.TotalBytes || sum > bounds.Format2Bytes {
		t.Fatalf("pack parts=%d total=%d sum=%d room=%d", len(p.Parts), p.Manifest.TotalBytes, sum, bounds.Format2Bytes)
	}
	var m struct {
		TotalBytes int `json:"totalBytes"`
	}
	if err := json.Unmarshal(p.ManifestJSON, &m); err != nil || m.TotalBytes != sum {
		t.Fatalf("manifest totalBytes %d, parts %d: %v", m.TotalBytes, sum, err)
	}
}

func omittedLine(kinds ...string) string {
	s := ""
	for _, k := range kinds {
		s += fmt.Sprintf("browse: %s extra omitted after writer failure\n", k)
	}
	return s
}

// (1) Exactly filling the room is kept; one byte more drops that extra alone,
// including the part of it that did fit, and the pack is still written.
func TestExtraRoomExactFitKeptOneByteMoreDroppedAlone(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	auras, gear := roomExtra("auras", 3000), roomExtra("gear", 2000, 2000)
	b, a, g := base.Manifest.TotalBytes, laneBytes(t, in, auras), laneBytes(t, in, gear)
	both, err := encode(in, limits, auras, gear)
	if err != nil {
		t.Fatal(err)
	}
	logs := captureRoomLogs(t)
	exact := roomBounds(b + a + g)
	got, err := encode(in, exact, auras, gear)
	assertExtraKept(t, both, got, err)
	assertRoomPack(t, got, exact)
	if logs.Len() != 0 {
		t.Fatalf("exact fit logged %q", logs.String())
	}
	over := roomBounds(b + a + g - 1)
	got, err = encode(in, over, auras, gear)
	want, wantErr := encode(in, limits, auras)
	if wantErr != nil {
		t.Fatal(wantErr)
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("one byte over did not drop gear alone: kinds=%v err=%v", keptKinds(got), err)
	}
	assertRoomPack(t, got, over, "gear")
	if logs.String() != omittedLine("gear") {
		t.Fatalf("log = %q", logs.String())
	}
}

// (2) The extra committed first takes the room; the later one is dropped even
// when it alone would fit. Commit order is kind order, not registration order.
func TestExtraRoomGoesToEarlierExtraFirst(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	b := base.Manifest.TotalBytes
	for _, tc := range []struct {
		name        string
		auras, gear registeredExtra
	}{
		{"big first", roomExtra("auras", 6000), roomExtra("gear", 1500)},
		{"big second", roomExtra("auras", 1500), roomExtra("gear", 6000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureRoomLogs(t)
			a, g := laneBytes(t, in, tc.auras), laneBytes(t, in, tc.gear)
			room := roomBounds(b + max(a, g))
			if a+g <= room.Format2Bytes-b {
				t.Fatal("fixture: both extras fit")
			}
			got, err := encode(in, room, tc.auras, tc.gear)
			want, wantErr := encode(in, limits, tc.auras)
			if wantErr != nil {
				t.Fatal(wantErr)
			}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("earlier extra did not keep its room: kinds=%v err=%v", keptKinds(got), err)
			}
			assertRoomPack(t, got, room, "gear")
			if logs.String() != omittedLine("gear") {
				t.Fatalf("log = %q", logs.String())
			}
			// Through the Registry, either registration order gives the same pack.
			saved := limits
			limits = room
			t.Cleanup(func() { limits = saved })
			for _, order := range [][]registeredExtra{{tc.auras, tc.gear}, {tc.gear, tc.auras}} {
				var r Registry
				for _, x := range order {
					if err := r.Register(x.writer); err != nil {
						t.Fatal(err)
					}
				}
				got, err := r.Encode(in)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("registration order %s first changed the pack: kinds=%v err=%v", order[0].kind, keptKinds(got), err)
				}
			}
			limits = saved
		})
	}
}

// (3) Bytes of a dropped extra (including a prefix that fitted) go back to the
// room: smaller later extras still fit, exactly.
func TestExtraRoomFreedByDroppedExtraGoesToLaterOnes(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	auras := roomExtra("auras", 1500, 8000)
	events, gear := roomExtra("events", 1500), roomExtra("gear", 1500)
	b, a, e, g := base.Manifest.TotalBytes, laneBytes(t, in, auras), laneBytes(t, in, events), laneBytes(t, in, gear)
	prefix := laneBytes(t, in, roomExtra("auras", 1500))
	if a <= e+g || prefix > e+g {
		t.Fatalf("fixture: auras %d (prefix %d), events+gear %d", a, prefix, e+g)
	}
	logs := captureRoomLogs(t)
	room := roomBounds(b + e + g)
	got, err := encode(in, room, auras, events, gear)
	want, wantErr := encode(in, limits, events, gear)
	if wantErr != nil {
		t.Fatal(wantErr)
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("later extras lost the dropped extra's room: kinds=%v err=%v", keptKinds(got), err)
	}
	assertRoomPack(t, got, room, "auras")
	if logs.String() != omittedLine("auras") {
		t.Fatalf("log = %q", logs.String())
	}
	logs.Reset()
	tight := roomBounds(b + e + g - 1)
	got, err = encode(in, tight, auras, events, gear)
	want, wantErr = encode(in, limits, events)
	if wantErr != nil {
		t.Fatal(wantErr)
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("one byte short: kinds=%v err=%v", keptKinds(got), err)
	}
	assertRoomPack(t, got, tight, "auras", "gear")
	if logs.String() != omittedLine("auras", "gear") {
		t.Fatalf("log = %q", logs.String())
	}
}

// (4) The base is not charged against the format-2 room. It is refused whole
// above packBytes, extras or not (unchanged); with no room left every extra is
// dropped and the base pack is written as before.
func TestExtraRoomLeavesBaseBehaviourUnchanged(t *testing.T) {
	if limits.PackBytes >= limits.Format2Bytes {
		t.Fatal("base cap must leave room in the format-2 pack")
	}
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	auras, gear := roomExtra("auras", 1500), roomExtra("gear", 1500)
	jsonTotal, gzipTotal := 0, 0
	for _, p := range base.Parts {
		jsonTotal += len(p.JSON)
		gzipTotal += len(p.Gzip)
	}
	capped := limits
	capped.PackBytes = max(jsonTotal, gzipTotal) - 1
	for _, extras := range [][]registeredExtra{nil, {auras, gear}} {
		if p, err := encode(in, capped, extras...); !errors.Is(err, ErrLimit) || !reflect.DeepEqual(p, Pack{}) {
			t.Fatalf("base over packBytes with %d extras: err=%v", len(extras), err)
		}
	}
	logs := captureRoomLogs(t)
	for _, total := range []int{base.Manifest.TotalBytes, base.Manifest.TotalBytes - 1} {
		logs.Reset()
		got, err := encode(in, roomBounds(total), auras, gear)
		if err != nil || !reflect.DeepEqual(got, base) {
			t.Fatalf("room %d: base pack changed: kinds=%v err=%v", total, keptKinds(got), err)
		}
		if logs.String() != omittedLine("auras", "gear") {
			t.Fatalf("log = %q", logs.String())
		}
	}
}

// (5) The production path replays one fight at a time (LoadFight). Extras with
// one object per fight get the same room there, summed across fights.
func TestExtraRoomSameOnReplayPath(t *testing.T) {
	in := goldenInput(t)
	if len(in.Result.Fights) < 2 {
		t.Fatal("fixture needs several fights")
	}
	perFight := func(kind string, n int) registeredExtra {
		return registeredExtra{kind, extraFunc{kind: kind, write: func(_ Night, fights []model.Fight) ([]ExtraObject, error) {
			objects := []ExtraObject{}
			for i, f := range fights {
				objects = append(objects, ExtraObject{FightID: f.ID, Value: object{"kind": kind, "data": roomNoise(int64(i), n)}})
			}
			return objects, nil
		}}}
	}
	auras, gear := perFight("auras", 600), perFight("gear", 600)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	b, a, g := base.Manifest.TotalBytes, laneBytes(t, in, auras), laneBytes(t, in, gear)
	replay := in
	fights := map[string]model.Fight{}
	for _, f := range in.Result.Fights {
		fights[f.ID] = f
	}
	replay.Result.Fights = append([]model.Fight(nil), in.Result.Fights...)
	for i := range replay.Result.Fights {
		replay.Result.Fights[i].Events = replay.Result.Fights[i].Events[:1]
	}
	replay.LoadFight = func(id string) (model.Fight, error) { return fights[id], nil }
	captureRoomLogs(t)
	for _, tc := range []struct {
		total int
		kept  []string
	}{{b + a + g, []string{"auras", "gear"}}, {b + a + g - 1, []string{"auras"}}, {b + min(a, g) - 1, []string{}}} {
		bounds := roomBounds(tc.total)
		retained, err := encode(in, bounds, auras, gear)
		if err != nil || !reflect.DeepEqual(keptKinds(retained), tc.kept) {
			t.Fatalf("room %d: retained kinds=%v err=%v", tc.total, keptKinds(retained), err)
		}
		got, err := encode(replay, bounds, auras, gear)
		if err != nil || !reflect.DeepEqual(got, retained) {
			t.Fatalf("room %d: replay kinds=%v err=%v", tc.total, keptKinds(got), err)
		}
		assertRoomPack(t, got, bounds)
	}
}

// (6) The room is counted in the measure the whole-pack check uses: the gzip
// bytes of every part, summed into manifest totalBytes, which the upload
// validator recomputes from the descriptors and compares with the site's
// total (upload/pack-limits.json, equal to format2Bytes here).
func TestExtraRoomUsesTheWholePackMeasure(t *testing.T) {
	raw, err := os.ReadFile("../upload/pack-limits.json")
	if err != nil {
		t.Fatal(err)
	}
	var site struct{ Total, Base int }
	if err := json.Unmarshal(raw, &site); err != nil || site.Total != limits.Format2Bytes || site.Base != limits.PackBytes {
		t.Fatalf("site total %d base %d, writer format2 %d base %d: %v", site.Total, site.Base, limits.Format2Bytes, limits.PackBytes, err)
	}
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	auras, gear := roomExtra("auras", 1500), roomExtra("gear", 1500, 1500)
	room := roomBounds(base.Manifest.TotalBytes + laneBytes(t, in, auras) + laneBytes(t, in, gear))
	p, err := encode(in, room, auras, gear)
	if err != nil || len(p.Manifest.Extras) != 3 {
		t.Fatalf("boundary pack: extras=%d err=%v", len(p.Manifest.Extras), err)
	}
	var m struct {
		Browse     struct{ Bytes int }
		Fights     []struct{ Bytes int }
		Extras     []struct{ Bytes int }
		TotalBytes int `json:"totalBytes"`
	}
	if err := json.Unmarshal(p.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	descriptors := []int{m.Browse.Bytes}
	for _, f := range m.Fights {
		descriptors = append(descriptors, f.Bytes)
	}
	for _, x := range m.Extras {
		descriptors = append(descriptors, x.Bytes)
	}
	if len(descriptors) != len(p.Parts) {
		t.Fatalf("%d descriptors for %d parts", len(descriptors), len(p.Parts))
	}
	sum := 0
	for i, n := range descriptors {
		if n != len(p.Parts[i].Gzip) {
			t.Fatalf("part %d: descriptor %d bytes, gzip %d", i, n, len(p.Parts[i].Gzip))
		}
		sum += n
	}
	if sum != m.TotalBytes || sum != p.Manifest.TotalBytes || sum != room.Format2Bytes {
		t.Fatalf("descriptor sum %d, manifest %d, charged %d, room %d", sum, m.TotalBytes, p.Manifest.TotalBytes, room.Format2Bytes)
	}
}
