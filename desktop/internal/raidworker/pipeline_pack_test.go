package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// pipelineMergeConfig is a merge with no RAID_WORKER_PACK_DIR override: the
// worker builds the pack itself.
func pipelineMergeConfig(t *testing.T, f *fakeSite) Config {
	t.Helper()
	c := configFor(t, f.server.URL)
	c.RulesDir = "../../../rules/raid"
	return c
}

func gunzipAll(t *testing.T, b []byte) []byte {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// uploadedRaw is the trimmed night log the worker published.
func (f *fakeSite) uploadedRaw(t *testing.T) []byte {
	t.Helper()
	f.mu.Lock()
	b := f.blobs["/put/raw/read"]
	f.mu.Unlock()
	if b == nil {
		t.Fatal("no raw upload")
	}
	return gunzipAll(t, b)
}

// publishedNight is the one published night pipeline.Build makes for raw.
func publishedNight(t *testing.T, raw []byte, engine string) pipeline.Night {
	t.Helper()
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: engine})
	if err != nil {
		t.Fatal(err)
	}
	var out []pipeline.Night
	for _, n := range nights {
		if n.Status == pipeline.StatusPublished {
			out = append(out, n)
		}
	}
	if len(out) != 1 || out[0].PackError != "" {
		t.Fatalf("published nights=%d", len(out))
	}
	return out[0]
}

func packFormat(t *testing.T, p upload.PackInput) int {
	t.Helper()
	var m struct {
		FormatVersion int `json:"formatVersion"`
	}
	if err := json.Unmarshal(p.Manifest, &m); err != nil {
		t.Fatal(err)
	}
	return m.FormatVersion
}

func formatOne(t *testing.T, n pipeline.Night) upload.PackInput {
	t.Helper()
	for _, p := range n.Packs {
		if packFormat(t, p) == 1 {
			return p
		}
	}
	t.Fatal("no format-1 pack")
	return upload.PackInput{}
}

// strictManifest decodes a pack manifest as the worker contract states it.
func strictManifest(t *testing.T, b []byte) PackManifest {
	t.Helper()
	var m PackManifest
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		t.Fatalf("format-1 manifest does not match the worker contract: %v", err)
	}
	return m
}

// withBuilder swaps the pipeline seam for one test.
func withBuilder(t *testing.T, build func(io.ReadSeeker, []byte, cfg.Config, pipeline.Options) ([]pipeline.Night, error)) {
	t.Helper()
	old := buildNights
	buildNights = build
	t.Cleanup(func() { buildNights = old })
}

// (1) No override: the merge publishes the pipeline's format-1 pack, byte for
// byte what pipeline.Build makes for the same trimmed night log.
func TestMergePublishesPipelineFormatOnePack(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 || f.finishes != 1 {
		t.Fatalf("merge without pack override: %+v err=%v starts=%d finishes=%d", s, err, f.starts, f.finishes)
	}
	raw := f.uploadedRaw(t)
	if sum(raw) != f.expected {
		t.Fatal("published raw is not the trimmed night")
	}
	night := publishedNight(t, raw, Version)
	f.mu.Lock()
	draft := f.blobs["/put/draft/read"]
	f.mu.Unlock()
	if !bytes.Equal(gunzipAll(t, draft), night.File.Bytes) {
		t.Fatal("published night differs from pipeline.Build's night")
	}
	want := formatOne(t, night)
	if m := strictManifest(t, want.Manifest); !reflect.DeepEqual(f.pack, m) || m.FormatVersion != 1 {
		t.Fatalf("published pack manifest differs:\n got %+v\nwant %+v", f.pack, m)
	}
	if len(want.Parts) < 2 || f.packParts != len(want.Parts) {
		t.Fatalf("pack parts: site issued %d, pipeline made %d", f.packParts, len(want.Parts))
	}
	for i, part := range want.Parts {
		if got := f.packUploaded(i); !bytes.Equal(got, part.Gzip) {
			t.Fatalf("pack part %d (%s) differs from pipeline.Build", i, part.Path[strings.LastIndex(part.Path, "/")+1:])
		}
	}
}

// (2) RAID_WORKER_PACK_DIR set: the operator's pack is published as before and
// the pipeline is not consulted.
func TestMergePackDirOverrideWins(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	c := mergeConfig(t, f) // writes the synthetic override pack
	calls := 0
	withBuilder(t, func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		calls++
		return pipeline.Build(r, prep, c, o)
	})
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	override, err := DirectoryPacks{Dir: c.PackDir}.Load(Analysis{Revision: f.revision})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || !reflect.DeepEqual(f.pack, override.Manifest) || f.packParts != 1 || !bytes.Equal(f.packUploaded(0), zip([]byte(`{"syntheticTransportProbe":true}`))) {
		t.Fatalf("override not published: pipeline calls=%d pack=%+v", calls, f.pack)
	}
}

// requireNothingPublished asserts a fail-closed merge: the code, its durable
// failure reason, and no start or PUT at all.
func requireNothingPublished(t *testing.T, f *fakeSite, s Summary, err, want error) {
	t.Helper()
	if !errors.Is(err, want) || f.starts != 0 || f.puts != 0 || s.Merged != 0 {
		t.Fatalf("want %v with nothing uploaded; got %v starts=%d puts=%d merged=%d", want, err, f.starts, f.puts, s.Merged)
	}
	if len(s.Failures) != 1 || s.Failures[0].Reason != want.Error() {
		t.Fatalf("failure reason: %+v", s.Failures)
	}
}

// (3) The pipeline's night must be the worker's own night, byte for byte.
func TestMergeRefusesPipelineNightMismatch(t *testing.T) {
	for name, change := range map[string]func([]pipeline.Night) []pipeline.Night{
		"different_bytes": func(ns []pipeline.Night) []pipeline.Night {
			for i := range ns {
				if ns[i].Status == pipeline.StatusPublished {
					b := append([]byte{}, ns[i].File.Bytes...)
					b[len(b)-2] ^= 1
					ns[i].File.Bytes = b
				}
			}
			return ns
		},
		"not_published": func(ns []pipeline.Night) []pipeline.Night {
			for i := range ns {
				ns[i].Status, ns[i].Error = pipeline.StatusRefused, "refused"
			}
			return ns
		},
		"two_published": func(ns []pipeline.Night) []pipeline.Night { return append(ns, ns...) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			withBuilder(t, func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
				ns, err := pipeline.Build(r, prep, c, o)
				if err != nil {
					t.Fatal(err)
				}
				return change(ns), nil
			})
			s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
			requireNothingPublished(t, f, s, err, ErrPipelineNight)
		})
	}
}

func gz(b []byte) []byte { return gzipBytes(b) }
func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// rewriteFormatOne edits the published night's format-1 pack and re-derives
// every digest, so only the property under test is wrong.
func rewriteFormatOne(t *testing.T, ns []pipeline.Night, edit func(nightID, revision string, browse []byte) (browseGzip []byte, fights [][2]any, extra map[string]any)) []pipeline.Night {
	t.Helper()
	for i := range ns {
		if ns[i].Status != pipeline.StatusPublished {
			continue
		}
		for j, p := range ns[i].Packs {
			if packFormat(t, p) != 1 {
				continue
			}
			m := strictManifest(t, p.Manifest)
			prefix := "nights/" + p.NightID + "/" + m.Revision + "/"
			browse, fights, extra := edit(p.NightID, m.Revision, p.Parts[0].Gzip)
			out := upload.PackInput{NightID: p.NightID, Parts: []upload.PackPart{{Path: prefix + "browse.json.gz", Gzip: browse}}}
			manifest := map[string]any{"formatVersion": 1, "revision": m.Revision, "browse": Object{SHA256: sum(browse), Bytes: int64(len(browse))}}
			total := int64(len(browse))
			list := []FightObject{}
			for _, fight := range fights {
				id, b := fight[0].(string), fight[1].([]byte)
				list = append(list, FightObject{ID: id, Object: Object{SHA256: sum(b), Bytes: int64(len(b))}})
				out.Parts = append(out.Parts, upload.PackPart{Path: prefix + "fight-" + id + ".json.gz", Gzip: b})
				total += int64(len(b))
			}
			manifest["fights"], manifest["totalBytes"] = list, total
			for k, v := range extra {
				manifest[k] = v
			}
			var err error
			if out.Manifest, err = json.Marshal(manifest); err != nil {
				t.Fatal(err)
			}
			ns[i].Packs[j] = out
		}
	}
	return ns
}

// keepFights returns the real pack's fight parts unchanged.
func keepFights(ns []pipeline.Night, t *testing.T) [][2]any {
	for _, n := range ns {
		if n.Status != pipeline.StatusPublished {
			continue
		}
		for _, p := range n.Packs {
			if packFormat(t, p) != 1 {
				continue
			}
			out := [][2]any{}
			for i, f := range strictManifest(t, p.Manifest).Fights {
				out = append(out, [2]any{f.ID, p.Parts[i+1].Gzip})
			}
			return out
		}
	}
	return nil
}

// (4) Any pack error, or a pack outside the worker contract (each object
// <= 1 MiB, total <= 20 MiB, format 1 only), fails closed before start.
func TestMergeRefusesPackOutsideContract(t *testing.T) {
	manyFights := func(t *testing.T, each func() []byte) [][2]any {
		out := [][2]any{}
		for i := 1; i <= 21; i++ {
			out = append(out, [2]any{fmt.Sprintf("start:%d", i), each()})
		}
		return out
	}
	cases := []struct {
		name string
		want error
		edit func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error)
	}{
		{"build_error", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			return nil, errors.New("synthetic build failure")
		}},
		{"pack_error", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			for i := range ns {
				if ns[i].Status == pipeline.StatusPublished {
					ns[i].PackError = "Browse pack not built: synthetic. Night and raw uploads are kept."
				}
			}
			return ns, nil
		}},
		{"pack_limit_error", ErrPackLimit, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			for i := range ns {
				if ns[i].Status == pipeline.StatusPublished {
					ns[i].PackError = upload.ErrPackLimit.Error()
				}
			}
			return ns, nil
		}},
		{"format_two_only", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			for i := range ns {
				if ns[i].Status == pipeline.StatusPublished {
					keep := []upload.PackInput{}
					for _, p := range ns[i].Packs {
						if packFormat(t, p) != 1 {
							keep = append(keep, p)
						}
					}
					ns[i].Packs = keep
				}
			}
			return ns, nil
		}},
		{"unknown_manifest_field", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := keepFights(ns, t)
			return rewriteFormatOne(t, ns, func(_, _ string, browse []byte) ([]byte, [][2]any, map[string]any) {
				return browse, fights, map[string]any{"extras": []any{}}
			}), nil
		}},
		{"object_over_1MiB_gzip", ErrPackLimit, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := keepFights(ns, t)
			big := gz(randomBytes(t, 1<<20)) // incompressible: > 1 MiB gzip, exactly 1 MiB raw
			if len(big) <= 1<<20 {
				t.Fatal("fixture not over the object limit")
			}
			return rewriteFormatOne(t, ns, func(_, _ string, _ []byte) ([]byte, [][2]any, map[string]any) { return big, fights, nil }), nil
		}},
		{"object_over_1MiB_raw", ErrPackLimit, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := keepFights(ns, t)
			bomb := gz(make([]byte, 1<<20+1))
			return rewriteFormatOne(t, ns, func(_, _ string, _ []byte) ([]byte, [][2]any, map[string]any) { return bomb, fights, nil }), nil
		}},
		{"total_over_20MiB_gzip", ErrPackLimit, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			// Incompressible parts: the gzip total passes 20 MiB while the
			// decompressed total stays within it, so only the gzip total trips.
			each := (packTotalLimit - 1) / 21
			fights := manyFights(t, func() []byte { return gz(randomBytes(t, int(each))) })
			browse := gz([]byte{'1'})
			total, raw := int64(len(browse)), int64(1)
			for _, f := range fights {
				total += int64(len(f[1].([]byte)))
				raw += each
			}
			if total <= packTotalLimit || raw > packTotalLimit {
				t.Fatalf("fixture does not isolate the gzip total: gzip=%d raw=%d", total, raw)
			}
			return rewriteFormatOne(t, ns, func(_, _ string, _ []byte) ([]byte, [][2]any, map[string]any) { return browse, fights, nil }), nil
		}},
		{"total_over_20MiB_raw", ErrPackLimit, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := manyFights(t, func() []byte { return gz(make([]byte, 1000*1000)) })
			return rewriteFormatOne(t, ns, func(_, _ string, browse []byte) ([]byte, [][2]any, map[string]any) { return browse, fights, nil }), nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			withBuilder(t, func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
				ns, err := pipeline.Build(r, prep, c, o)
				if err != nil {
					t.Fatal(err)
				}
				return tc.edit(t, ns)
			})
			s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
			requireNothingPublished(t, f, s, err, tc.want)
		})
	}
}

// (5) The pack's engine label is the worker build's Version (set at link time
// with -X .../internal/raidworker.Version=<version>).
func TestMergePackEngineIsWorkerVersion(t *testing.T) {
	if Version == "" {
		t.Fatal("the worker has no version label")
	}
	for _, label := range []string{Version, "9.8.7-label-probe"} {
		t.Run(label, func(t *testing.T) {
			old := Version
			Version = label
			t.Cleanup(func() { Version = old })
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			if s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard); err != nil || s.Merged != 1 {
				t.Fatalf("%+v %v", s, err)
			}
			var browse struct {
				Engine string `json:"engine"`
			}
			if err := json.Unmarshal(gunzipAll(t, f.packUploaded(0)), &browse); err != nil || browse.Engine != label {
				t.Fatalf("pack engine %q, want %q (%v)", browse.Engine, label, err)
			}
			t.Logf("engine=%s", browse.Engine)
		})
	}
}

// contractPack refuses anything but format 1 on its own, even when the caller
// hands it another format's manifest without extras.
func TestContractPackRefusesOtherFormats(t *testing.T) {
	night := publishedNight(t, syntheticNightSegment(t, syntheticLog(t, true, false)), Version)
	best := Analysis{NightID: formatOne(t, night).NightID, Revision: strictManifest(t, formatOne(t, night).Manifest).Revision}
	ok, err := contractPack(t.TempDir(), formatOne(t, night), best)
	if err != nil || ok.Manifest.FormatVersion != 1 {
		t.Fatalf("format 1 refused: %v", err)
	}
	fights := keepFights([]pipeline.Night{night}, t)
	for _, version := range []int{0, 2, 3} {
		copied := night
		copied.Packs = append([]upload.PackInput{}, night.Packs...)
		ns := rewriteFormatOne(t, []pipeline.Night{copied}, func(_, _ string, browse []byte) ([]byte, [][2]any, map[string]any) {
			return browse, fights, map[string]any{"formatVersion": version}
		})
		if _, err := contractPack(t.TempDir(), ns[0].Packs[0], best); err != ErrPackBuild {
			t.Fatalf("format %d: %v", version, err)
		}
	}
}

// A retry after a failure at any upload boundary rebuilds the same pipeline pack
// (deterministic bytes), so resumed descriptors still match and every pack part
// is PUT exactly once.
func TestPipelinePackCrashRetryIsIdempotent(t *testing.T) {
	for _, step := range []string{"start", "put", "confirm_raw", "confirm_pack", "finish"} {
		t.Run(step, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			f.failAt = step
			c := pipelineMergeConfig(t, f)
			_, _ = Run(context.Background(), c, io.Discard)
			for i := 0; i < 5 && f.ready; i++ {
				st, err := openState(c.StateDir)
				if err != nil {
					t.Fatal(err)
				}
				for id, failure := range st.failures {
					failure.NextRetry = time.Now().Add(-time.Second)
					st.failures[id] = failure
				}
				if err := st.saveFailures(); err != nil {
					t.Fatal(err)
				}
				_, _ = Run(context.Background(), c, io.Discard)
			}
			if f.ready || f.starts != 1 || f.finishes != 1 || f.packParts < 2 || f.puts != 2+f.packParts {
				t.Fatalf("ready=%t starts=%d finishes=%d puts=%d packParts=%d", f.ready, f.starts, f.finishes, f.puts, f.packParts)
			}
		})
	}
}
