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
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

// strictManifest decodes a pack manifest as the worker contract states it.
func strictManifest(t *testing.T, b []byte) PackManifest {
	t.Helper()
	var m PackManifest
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		t.Fatalf("pack manifest does not match the worker contract: %v", err)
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

// (1) No override: the merge publishes the pipeline's format-2 pack (no
// extras), byte for byte what pipeline.Build makes for the same trimmed night
// log.
func TestMergePublishesPipelineFormatTwoPack(t *testing.T) {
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
	want := formatTwo(t, night)
	if m := strictManifest(t, want.Manifest); !reflect.DeepEqual(f.pack, m) || m.FormatVersion != 2 || m.Extras == nil {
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
	starts, puts, _ := f.published()
	if !errors.Is(err, want) || starts != 0 || puts != 0 || s.Merged != 0 {
		t.Fatalf("want %v with nothing uploaded; got %v starts=%d puts=%d merged=%d", want, err, starts, puts, s.Merged)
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

// rewriteFormatTwo edits the published night's format-2 pack (extras []) and
// re-derives every digest, so only the property under test is wrong.
func rewriteFormatTwo(t *testing.T, ns []pipeline.Night, edit func(nightID, revision string, browse []byte) (browseGzip []byte, fights [][2]any, extra map[string]any)) []pipeline.Night {
	t.Helper()
	for i := range ns {
		if ns[i].Status != pipeline.StatusPublished {
			continue
		}
		for j, p := range ns[i].Packs {
			if packFormat(t, p) != 2 {
				continue
			}
			m := strictManifest(t, p.Manifest)
			browse, fights, extra := edit(p.NightID, m.Revision, p.Parts[0].Gzip)
			// A replaced revision is also the parts' path segment, so the
			// paths stay consistent with the manifest that is under test.
			if revision, ok := extra["revision"].(string); ok {
				m.Revision = revision
			}
			prefix := "nights/" + p.NightID + "/" + m.Revision + "/"
			out := upload.PackInput{NightID: p.NightID, Parts: []upload.PackPart{{Path: prefix + "browse.json.gz", Gzip: browse}}}
			manifest := map[string]any{"formatVersion": 2, "extras": []any{}, "revision": m.Revision, "browse": Object{SHA256: sum(browse), Bytes: int64(len(browse))}}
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
			if packFormat(t, p) != 2 {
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
// <= 1 MiB, total <= 20 MiB, format 2 without extras only), fails closed
// before start.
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
		{"no_format_two", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			for i := range ns {
				if ns[i].Status == pipeline.StatusPublished {
					keep := []upload.PackInput{}
					for _, p := range ns[i].Packs {
						if packFormat(t, p) != 2 {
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
			return rewriteFormatTwo(t, ns, func(_, _ string, browse []byte) ([]byte, [][2]any, map[string]any) {
				return browse, fights, map[string]any{"unknownField": true}
			}), nil
		}},
		{"object_over_1MiB_gzip", ErrPackLimit, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := keepFights(ns, t)
			big := gz(randomBytes(t, 1<<20)) // incompressible: > 1 MiB gzip, exactly 1 MiB raw
			if len(big) <= 1<<20 {
				t.Fatal("fixture not over the object limit")
			}
			return rewriteFormatTwo(t, ns, func(_, _ string, _ []byte) ([]byte, [][2]any, map[string]any) { return big, fights, nil }), nil
		}},
		{"object_over_1MiB_raw", ErrPackLimit, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := keepFights(ns, t)
			bomb := gz(make([]byte, 1<<20+1))
			return rewriteFormatTwo(t, ns, func(_, _ string, _ []byte) ([]byte, [][2]any, map[string]any) { return bomb, fights, nil }), nil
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
			return rewriteFormatTwo(t, ns, func(_, _ string, _ []byte) ([]byte, [][2]any, map[string]any) { return browse, fights, nil }), nil
		}},
		{"total_over_20MiB_raw", ErrPackLimit, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := manyFights(t, func() []byte { return gz(make([]byte, 1000*1000)) })
			return rewriteFormatTwo(t, ns, func(_, _ string, browse []byte) ([]byte, [][2]any, map[string]any) { return browse, fights, nil }), nil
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

// contractPack refuses anything but format 2 on its own, even when the caller
// hands it another format's manifest with extras [] (REVERSE of S1's format-1
// pin: format 2 without extras is now the worker's pack).
func TestContractPackRefusesOtherFormats(t *testing.T) {
	night := publishedNight(t, syntheticNightSegment(t, syntheticLog(t, true, false)), Version)
	best := Analysis{NightID: formatTwo(t, night).NightID, Revision: strictManifest(t, formatTwo(t, night).Manifest).Revision}
	ok, err := contractPack(t.TempDir(), formatTwo(t, night), best)
	if err != nil || ok.Manifest.FormatVersion != 2 {
		t.Fatalf("format 2 refused: %v", err)
	}
	fights := keepFights([]pipeline.Night{night}, t)
	rewritten := slices.IndexFunc(night.Packs, func(p upload.PackInput) bool { return packFormat(t, p) == 2 })
	for _, version := range []int{0, 1, 3} {
		copied := night
		copied.Packs = append([]upload.PackInput{}, night.Packs...)
		ns := rewriteFormatTwo(t, []pipeline.Night{copied}, func(_, _ string, browse []byte) ([]byte, [][2]any, map[string]any) {
			return browse, fights, map[string]any{"formatVersion": version}
		})
		if _, err := contractPack(t.TempDir(), ns[0].Packs[rewritten], best); err != ErrPackBuild {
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

// editFormatTwo changes the published night's format-2 pack in place after any
// rewrite, for properties rewriteFormatTwo keeps consistent (paths, bytes).
func editFormatTwo(t *testing.T, ns []pipeline.Night, edit func(p *upload.PackInput)) []pipeline.Night {
	t.Helper()
	for i := range ns {
		if ns[i].Status != pipeline.StatusPublished {
			continue
		}
		for j := range ns[i].Packs {
			if packFormat(t, ns[i].Packs[j]) == 2 {
				p := ns[i].Packs[j]
				p.Parts = append([]upload.PackPart{}, p.Parts...)
				edit(&p)
				ns[i].Packs[j] = p
			}
		}
	}
	return ns
}

// S3: the contract checks on the worker's own pack, one property wrong at a
// time (every other field, digest and limit stays valid), and a budget or
// memory refusal inside the build keeps its own reason.
func TestMergeRefusesPackContractFields(t *testing.T) {
	cases := []struct {
		name string
		want error
		edit func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error)
	}{
		{"total_bytes_mismatch", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := keepFights(ns, t)
			return rewriteFormatTwo(t, ns, func(_, _ string, browse []byte) ([]byte, [][2]any, map[string]any) {
				total := int64(len(browse))
				for _, f := range fights {
					total += int64(len(f[1].([]byte)))
				}
				return browse, fights, map[string]any{"totalBytes": total + 1}
			}), nil
		}},
		{"other_revision", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := keepFights(ns, t)
			return rewriteFormatTwo(t, ns, func(_, revision string, browse []byte) ([]byte, [][2]any, map[string]any) {
				other := strings.Repeat("0", len(revision))
				if other == revision {
					other = strings.Repeat("1", len(revision))
				}
				return browse, fights, map[string]any{"revision": other}
			}), nil
		}},
		{"part_path", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			return editFormatTwo(t, ns, func(p *upload.PackInput) {
				p.Parts[0].Path = strings.Replace(p.Parts[0].Path, "browse.json.gz", "browse2.json.gz", 1)
			}), nil
		}},
		{"part_digest", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			// Same length, still valid gzip of the same JSON (only the gzip
			// header's mtime differs), so only the digest disagrees.
			return editFormatTwo(t, ns, func(p *upload.PackInput) {
				b := append([]byte{}, p.Parts[0].Gzip...)
				b[4] ^= 1
				p.Parts[0].Gzip = b
			}), nil
		}},
		{"duplicate_fight_id", ErrPackBuild, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			fights := keepFights(ns, t)
			if len(fights) == 0 {
				t.Fatal("fixture has no fight")
			}
			return rewriteFormatTwo(t, ns, func(_, _ string, browse []byte) ([]byte, [][2]any, map[string]any) {
				return browse, append(fights, fights[0]), nil
			}), nil
		}},
		{"budget_in_build", ErrBudget, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			return nil, fmt.Errorf("pipeline read: %w", ErrBudget)
		}},
		{"memory_in_build", ErrMemory, func(t *testing.T, ns []pipeline.Night) ([]pipeline.Night, error) {
			return nil, fmt.Errorf("pipeline read: %w", ErrMemory)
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

// The part_digest fixture is the property it claims: valid gzip, same length
// and same content, different digest.
func TestPackDigestFixtureIsValidGzip(t *testing.T) {
	night := publishedNight(t, syntheticNightSegment(t, syntheticLog(t, true, false)), Version)
	part := formatTwo(t, night).Parts[0].Gzip
	b := append([]byte{}, part...)
	b[4] ^= 1
	if len(b) != len(part) || sum(b) == sum(part) || !bytes.Equal(gunzipAll(t, b), gunzipAll(t, part)) {
		t.Fatal("digest fixture changes more than the digest")
	}
}

// A1 (REVERSE of S1's format-1 pin): worker merges build format 2 only, so a
// format-1 failure (a tail death, which the pipeline reports as the night's
// PackError when format 1 is built) cannot fail a worker merge. The app's
// options still build both (pipeline tests).
func TestMergeBuildsFormatTwoOnly(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	var asked [][]int
	withBuilder(t, func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		asked = append(asked, o.PackFormats)
		ns, err := pipeline.Build(r, prep, c, o)
		if err != nil {
			t.Fatal(err)
		}
		for i := range ns {
			if ns[i].Status != pipeline.StatusPublished {
				continue
			}
			for _, p := range ns[i].Packs {
				if packFormat(t, p) != 2 {
					t.Errorf("worker merge built format %d", packFormat(t, p))
				}
			}
			// Inject a format-1-only failure: it applies only when the
			// options build format 1, as the pipeline would report it.
			if o.PackFormats == nil || slices.Contains(o.PackFormats, 1) {
				ns[i].PackError = "Browse pack not built: synthetic format-1 failure. Night and raw uploads are kept."
			}
		}
		return ns, nil
	})
	s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 || f.finishes != 1 {
		t.Fatalf("format-1 failure failed a worker merge: %+v err=%v", s, err)
	}
	if len(asked) != 1 || !reflect.DeepEqual(asked[0], []int{2}) || asked[0] == nil {
		t.Fatalf("worker asked for pack formats %v, want [[2]]", asked)
	}
}

// D1: the pipeline's fight capture lives in the merge attempt's work dir under
// the state dir (removed with it after success and failure, and by the
// startup clean after a kill), never in TMPDIR (a small tmpfs in the deploy).
func TestMergePipelineCaptureStaysInWorkDir(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			c := pipelineMergeConfig(t, f)
			osTemp := t.TempDir()
			t.Setenv("TMPDIR", osTemp)
			seen := map[string]bool{}
			var workDir string
			withBuilder(t, func(r io.ReadSeeker, prep []byte, conf cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
				workDir = o.TempDir
				// RulesLine (unset by the worker) runs while the capture is open.
				o.RulesLine = func(cfg.Config) string {
					for _, g := range []string{filepath.Join(c.StateDir, "work-*", "relax-browse-*"), filepath.Join(osTemp, "relax-browse-*")} {
						found, err := filepath.Glob(g)
						if err != nil {
							t.Fatal(err)
						}
						for _, f := range found {
							seen[f] = true
						}
					}
					return ""
				}
				ns, err := pipeline.Build(r, prep, conf, o)
				if err != nil || !fail {
					return ns, err
				}
				for i := range ns {
					ns[i].Status, ns[i].Error = pipeline.StatusRefused, "refused"
				}
				return ns, nil
			})
			s, err := Run(context.Background(), c, io.Discard)
			if fail {
				requireNothingPublished(t, f, s, err, ErrPipelineNight)
			} else if err != nil || s.Merged != 1 {
				t.Fatalf("%+v %v", s, err)
			}
			if len(seen) != 1 {
				t.Fatalf("capture files seen while building: %v", seen)
			}
			for path := range seen {
				if filepath.Dir(path) != workDir || filepath.Dir(workDir) != c.StateDir || !strings.HasPrefix(filepath.Base(workDir), "work-") {
					t.Fatalf("capture %s is not in the attempt's work dir %s under %s", path, workDir, c.StateDir)
				}
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("capture left after the merge: %v", err)
				}
			}
			if left, _ := filepath.Glob(filepath.Join(c.StateDir, "work-*")); len(left) != 0 {
				t.Fatalf("work dirs left: %v", left)
			}
		})
	}
}
