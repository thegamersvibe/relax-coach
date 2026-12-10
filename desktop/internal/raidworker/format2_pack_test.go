package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

// tailDeathLog is syntheticLog with the player killed by the boss just after
// ENCOUNTER_END: the death lies inside the boss fight's retained span but past
// its logged duration (a tail death). Format 1 refuses such a fight.
func tailDeathLog(t *testing.T, damage bool) []byte {
	t.Helper()
	raw := syntheticLog(t, damage, false)
	cut := bytes.LastIndex(raw, []byte("  ZONE_CHANGE,"))
	cut = bytes.LastIndexByte(raw[:cut], '\n') + 1
	var tail bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&tail, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	swing := append(fixture.Actor(boss), fixture.Actor(p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	line(61500, "SWING_DAMAGE_LANDED", swing...)
	died := append(fixture.Actor(model.Actor{}), fixture.Actor(p)...)
	line(61550, "UNIT_DIED", append(died, "0")...)
	out := append([]byte{}, raw[:cut]...)
	out = append(out, tail.Bytes()...)
	return append(out, raw[cut:]...)
}

// requireTailDeathFixture proves the fixture is what it claims: the pipeline
// builds the night, its format-1 pack is refused for the tail death, and the
// format-2 slice lists a death past the fight's duration.
func requireTailDeathFixture(t *testing.T, raw []byte) {
	t.Helper()
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	refused := false
	for _, n := range nights {
		if n.Status == pipeline.StatusPublished && strings.Contains(n.PackError, "tail deaths require site pack format 2") {
			refused = true
		}
	}
	if !refused {
		t.Fatal("fixture: format 1 does not refuse the tail death")
	}
	p := formatTwoOnly(t, raw)
	var browseDoc struct {
		Fights []struct {
			ID         string `json:"id"`
			DurationMs *int64 `json:"durationMs"`
		} `json:"fights"`
	}
	if err := json.Unmarshal(gunzipAll(t, p.Parts[0].Gzip), &browseDoc); err != nil {
		t.Fatal(err)
	}
	tail := false
	for i, f := range browseDoc.Fights {
		if f.DurationMs == nil || i+1 >= len(p.Parts) {
			continue
		}
		var slice struct {
			Deaths []struct {
				AtMs int64 `json:"atMs"`
			} `json:"deaths"`
		}
		if !strings.HasSuffix(p.Parts[i+1].Path, "fight-"+f.ID+".json.gz") {
			continue
		}
		if err := json.Unmarshal(gunzipAll(t, p.Parts[i+1].Gzip), &slice); err != nil {
			t.Fatal(err)
		}
		for _, d := range slice.Deaths {
			if d.AtMs > *f.DurationMs {
				tail = true
			}
		}
	}
	if !tail {
		t.Fatal("fixture: no format-2 death after its fight's duration")
	}
}

// formatTwoOnly is the pipeline's format-2 pack (no extras registry) for raw,
// built alone so a format-1 refusal cannot hide it.
func formatTwoOnly(t *testing.T, raw []byte) upload.PackInput {
	t.Helper()
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if err != nil {
		t.Fatal(err)
	}
	var out []upload.PackInput
	for _, n := range nights {
		if n.Status == pipeline.StatusPublished {
			if n.PackError != "" {
				t.Fatal(n.PackError)
			}
			out = append(out, formatTwo(t, n))
		}
	}
	if len(out) != 1 {
		t.Fatalf("published nights=%d", len(out))
	}
	return out[0]
}

func formatTwo(t *testing.T, n pipeline.Night) upload.PackInput {
	t.Helper()
	for _, p := range n.Packs {
		if packFormat(t, p) == 2 {
			return p
		}
	}
	t.Fatal("no format-2 pack")
	return upload.PackInput{}
}

// requireEmptyExtras: the descriptor the worker sent is format 2 and carries
// the extras key as exactly [] (not absent, not null).
func requireEmptyExtras(t *testing.T, descriptor []byte) {
	t.Helper()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(descriptor, &envelope); err != nil {
		t.Fatal(err)
	}
	if string(envelope["formatVersion"]) != "2" || string(envelope["extras"]) != "[]" {
		t.Fatalf("published pack descriptor: formatVersion=%s extras=%s", envelope["formatVersion"], envelope["extras"])
	}
}

// A1 (tail-death must-fix): a night with a death after its fight's duration
// publishes, with the pipeline's format-2 pack without extras. On format 1 it
// was pack_build_failed and the night never merged.
func TestMergePublishesTailDeathNight(t *testing.T) {
	full, thin := tailDeathLog(t, true), tailDeathLog(t, false)
	requireTailDeathFixture(t, syntheticNightSegment(t, full))
	f := newFakeSite(t, full, thin)
	s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 || f.finishes != 1 || len(s.Failures) != 0 {
		t.Fatalf("tail-death night not published: %+v err=%v starts=%d finishes=%d", s, err, f.starts, f.finishes)
	}
	requireEmptyExtras(t, f.packJSON)
	raw := f.uploadedRaw(t)
	want := formatTwoOnly(t, raw)
	if len(want.Parts) < 2 || f.packParts != len(want.Parts) {
		t.Fatalf("pack parts: site issued %d, pipeline made %d", f.packParts, len(want.Parts))
	}
	for i := range want.Parts {
		if !bytes.Equal(f.packUploaded(i), want.Parts[i].Gzip) {
			t.Fatalf("pack part %d differs from the pipeline's format-2 part", i)
		}
	}
}

// withExtra adds one extra object (a valid gzip part with its digest) to a
// format-2 pack and keeps every other field consistent, so only the extras
// list is wrong for the worker.
func withExtra(t *testing.T, p upload.PackInput) upload.PackInput {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(p.Manifest, &m); err != nil {
		t.Fatal(err)
	}
	var revision string
	_ = json.Unmarshal(mustJSON(t, m["revision"]), &revision)
	part := gz([]byte(`{"probe":true}`))
	m["extras"] = []any{map[string]any{"kind": "gear", "fightId": nil, "seq": 0, "sha256": sum(part), "bytes": len(part)}}
	m["totalBytes"] = m["totalBytes"].(float64) + float64(len(part))
	out := upload.PackInput{NightID: p.NightID, Manifest: mustJSON(t, m), Parts: append(append([]upload.PackPart{}, p.Parts...), upload.PackPart{Path: "nights/" + p.NightID + "/" + revision + "/x/gear/night/000.json.gz", Gzip: part})}
	return out
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// setManifestKey rewrites one manifest key (delete when v is nil and del).
func setManifestKey(t *testing.T, p upload.PackInput, key string, v any, del bool) upload.PackInput {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(p.Manifest, &m); err != nil {
		t.Fatal(err)
	}
	if del {
		delete(m, key)
	} else {
		m[key] = mustJSON(t, v)
	}
	p.Manifest = mustJSON(t, m)
	return p
}

// A1: the worker's contract accepts format 2 with extras exactly [] and
// refuses, locally and with pack_build_failed, a format-2 pack that carries
// extras (or lacks the key, or has null), and any other format. The control
// (the pipeline's own pack) passes, so each refusal is the field under test.
func TestContractPackFormatTwoExtras(t *testing.T) {
	night := publishedNight(t, syntheticNightSegment(t, syntheticLog(t, true, false)), Version)
	p := formatTwo(t, night)
	var head struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal(p.Manifest, &head); err != nil {
		t.Fatal(err)
	}
	best := Analysis{NightID: p.NightID, Revision: head.Revision}
	ok, err := contractPack(t.TempDir(), p, best)
	if err != nil || ok.Manifest.FormatVersion != 2 || len(ok.Files) != len(p.Parts) {
		t.Fatalf("format 2 without extras refused: %v", err)
	}
	if b := mustJSON(t, ok.Manifest); !bytes.Contains(b, []byte(`"extras":[]`)) {
		t.Fatalf("accepted manifest does not send extras as []: %s", b)
	}
	for name, bad := range map[string]upload.PackInput{
		"non_empty_extras": withExtra(t, p),
		// The same extra listed without its object: only the strict extras
		// decode can refuse it (parts and total bytes still match the base).
		"extras_listed_only": setManifestKey(t, p, "extras", []any{map[string]any{"kind": "gear", "fightId": nil, "seq": 0, "sha256": strings.Repeat("a", 64), "bytes": 1}}, false),
		"extras_missing":     setManifestKey(t, p, "extras", nil, true),
		"extras_null":        setManifestKey(t, p, "extras", nil, false),
		"format_1":           setManifestKey(t, setManifestKey(t, p, "extras", nil, true), "formatVersion", 1, false),
		"format_3":           setManifestKey(t, p, "formatVersion", 3, false),
		// encoding/json matches field names case-insensitively: only the exact
		// lowercase key counts as the extras list.
		"extras_capitalised_only": setManifestKey(t, setManifestKey(t, p, "extras", nil, true), "Extras", []any{}, false),
		"extras_upper_only":       setManifestKey(t, setManifestKey(t, p, "extras", nil, true), "EXTRAS", []any{}, false),
		"extras_and_case_variant": setManifestKey(t, p, "Extras", []any{}, false),
	} {
		if _, err := contractPack(t.TempDir(), bad, best); err != ErrPackBuild {
			t.Errorf("%s: %v, want %v", name, err, ErrPackBuild)
		}
	}
}

// A1: a pipeline pack with extras is refused before start in a real merge
// (nothing uploaded, durable reason pack_build_failed).
func TestMergeRefusesPackWithExtras(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	withBuilder(t, func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		ns, err := pipeline.Build(r, prep, c, o)
		if err != nil {
			t.Fatal(err)
		}
		for i := range ns {
			for j := range ns[i].Packs {
				if packFormat(t, ns[i].Packs[j]) == 2 {
					ns[i].Packs[j] = withExtra(t, ns[i].Packs[j])
				}
			}
		}
		return ns, nil
	})
	s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
	requireNothingPublished(t, f, s, err, ErrPackBuild)
}

// appRegistry is the app's release composition of pack extras (desktop
// raid_pack.go: gear with the rules' enchant check, positions, auras from the
// embedded lists), rebuilt here because package main cannot be imported.
func appRegistry(t *testing.T) *browse.Registry {
	t.Helper()
	c := rules(t)
	auras, err := raidrules.Auras()
	if err != nil {
		t.Fatal(err)
	}
	r := &browse.Registry{}
	for _, x := range []browse.Extra{browse.GearExtra{Enchants: c.EnchantRules}, browse.Positions{}, auras} {
		if err := r.Register(x); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// A1 field diff: for the same trimmed night, the worker's published pack is
// the app's format-2 pack minus its extras. The manifests agree on every key
// but extras and totalBytes; the worker's extras is []; its totalBytes is the
// app's minus the extras' bytes; its parts are the app's base parts (browse
// and fights) byte for byte, same paths, nothing more. Anything else differing
// fails.
func TestWorkerPackIsAppFormatTwoWithoutExtras(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
	if err != nil || s.Merged != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	raw := f.uploadedRaw(t)
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, Extras: appRegistry(t)})
	if err != nil {
		t.Fatal(err)
	}
	var app upload.PackInput
	for _, n := range nights {
		if n.Status == pipeline.StatusPublished {
			if n.PackError != "" {
				t.Fatal(n.PackError)
			}
			app = formatTwo(t, n)
		}
	}
	var worker, appManifest map[string]json.RawMessage
	if err := json.Unmarshal(f.packJSON, &worker); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(app.Manifest, &appManifest); err != nil {
		t.Fatal(err)
	}
	var extras []struct {
		Bytes int64 `json:"bytes"`
	}
	if err := json.Unmarshal(appManifest["extras"], &extras); err != nil || len(extras) == 0 {
		t.Fatalf("fixture: the app's format-2 pack has no extras to leave out (%v)", err)
	}
	var extraBytes int64
	for _, x := range extras {
		extraBytes += x.Bytes
	}
	var workerTotal, appTotal int64
	_ = json.Unmarshal(worker["totalBytes"], &workerTotal)
	_ = json.Unmarshal(appManifest["totalBytes"], &appTotal)
	if string(worker["extras"]) != "[]" || workerTotal != appTotal-extraBytes {
		t.Fatalf("extras=%s totalBytes=%d, want [] and %d", worker["extras"], workerTotal, appTotal-extraBytes)
	}
	for _, m := range []map[string]json.RawMessage{worker, appManifest} {
		delete(m, "extras")
		delete(m, "totalBytes")
	}
	if !reflect.DeepEqual(canonical(t, worker), canonical(t, appManifest)) {
		t.Fatalf("manifest fields differ beyond extras:\nworker %v\n   app %v", canonical(t, worker), canonical(t, appManifest))
	}
	var fights []json.RawMessage
	_ = json.Unmarshal(appManifest["fights"], &fights)
	base := 1 + len(fights)
	if f.packParts != base || len(app.Parts) != base+len(extras) {
		t.Fatalf("parts: worker %d, app %d (base %d + %d extras)", f.packParts, len(app.Parts), base, len(extras))
	}
	for i := 0; i < base; i++ {
		if !bytes.Equal(f.packUploaded(i), app.Parts[i].Gzip) {
			t.Fatalf("base part %d (%s) differs from the app's", i, app.Parts[i].Path[strings.LastIndex(app.Parts[i].Path, "/")+1:])
		}
	}
}

func canonical(t *testing.T, m map[string]json.RawMessage) map[string]any {
	t.Helper()
	out := map[string]any{}
	for k, v := range m {
		var x any
		if err := json.Unmarshal(v, &x); err != nil {
			t.Fatal(err)
		}
		out[k] = x
	}
	return out
}

// RAID_WORKER_PACK_DIR keeps reading a format-1 pack exactly as before: the
// override's control loads; an extras key (even [] or null) or format 2 in
// the operator's manifest is refused as a protocol error, as any other
// manifest outside the override's format-1 shape is.
func TestDirectoryPacksStayFormatOne(t *testing.T) {
	revision := strings.Repeat("d", 64)
	write := func(t *testing.T, edit func(map[string]any)) string {
		t.Helper()
		c := Config{}
		packFixture(t, &c, revision)
		path := filepath.Join(c.PackDir, revision, "manifest.json")
		var m map[string]any
		b, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(b, &m) != nil {
			t.Fatal(err)
		}
		edit(m)
		if err := os.WriteFile(path, mustJSON(t, m), 0600); err != nil {
			t.Fatal(err)
		}
		return c.PackDir
	}
	control := write(t, func(map[string]any) {})
	if p, err := (DirectoryPacks{Dir: control}).Load(Analysis{Revision: revision}); err != nil || p.Manifest.FormatVersion != 1 || p.Manifest.Extras != nil {
		t.Fatalf("format-1 override refused: %v", err)
	}
	if b := mustJSON(t, PackManifest{FormatVersion: 1, Fights: []FightObject{}}); bytes.Contains(b, []byte("extras")) {
		t.Fatalf("a format-1 manifest is sent with an extras key: %s", b)
	}
	for name, edit := range map[string]func(map[string]any){
		"extras_empty_on_format_1": func(m map[string]any) { m["extras"] = []any{} },
		"extras_null_on_format_1":  func(m map[string]any) { m["extras"] = nil },
		"format_2_with_extras":     func(m map[string]any) { m["formatVersion"], m["extras"] = 2, []any{} },
		// Case variants decode into the same field (encoding/json is
		// case-insensitive), so they are refused like the lowercase key.
		"extras_capitalised_on_format_1": func(m map[string]any) { m["Extras"] = []any{} },
		"extras_upper_on_format_1":       func(m map[string]any) { m["EXTRAS"] = []any{} },
		// A null under a case variant leaves m.Extras nil; only the key scan
		// refuses it.
		"extras_capitalised_null_on_format_1": func(m map[string]any) { m["Extras"] = nil },
	} {
		if _, err := (DirectoryPacks{Dir: write(t, edit)}).Load(Analysis{Revision: revision}); err != ErrProtocol {
			t.Errorf("%s: %v, want %v", name, err, ErrProtocol)
		}
	}
}

// The worker's pack limits are the app's format-2 limits for the objects a
// worker pack holds (base objects only): upload/pack-limits.json slice (each
// object, gzip and JSON) and base (all base objects, gzip and JSON).
func TestWorkerPackLimitsAreAppFormatTwoBaseLimits(t *testing.T) {
	b, err := os.ReadFile("../raid/upload/pack-limits.json")
	if err != nil {
		t.Fatal(err)
	}
	var app struct {
		Slice, Base int64
	}
	if err := json.Unmarshal(b, &app); err != nil || app.Slice == 0 || app.Base == 0 {
		t.Fatalf("app pack limits unreadable: %v", err)
	}
	if packObjectLimit != app.Slice || packTotalLimit != app.Base {
		t.Fatalf("worker limits object=%d total=%d, app slice=%d base=%d", packObjectLimit, packTotalLimit, app.Slice, app.Base)
	}
}
