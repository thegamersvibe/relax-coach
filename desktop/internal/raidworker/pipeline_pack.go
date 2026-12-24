package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// The worker contract's pack limits, the app's format-2 limits for a pack with
// no extras (upload/pack-limits.json slice and base): each object at most
// 1 MiB (gzip and its JSON), the base objects (browse and fights, here the
// whole pack) at most 20 MiB (gzip and JSON). Format 2's 64 MiB total and 4 MiB
// extra-object caps only bind extras, which a worker pack never carries.
const (
	packObjectLimit int64 = 1 << 20
	packTotalLimit  int64 = 20 << 20
	packMaxFights         = 400
)

// ErrPipelineNight: the app pipeline's night for the trimmed log is not the
// worker's own night byte for byte, so its pack would describe another night.
var ErrPipelineNight = errors.New("pipeline_night_mismatch")

// ErrPackBuild: the pipeline built no usable format-2 pack (a build error, a
// pack error, no single format-2 pack, a pack carrying extras or a manifest
// outside the contract's shape).
var ErrPackBuild = errors.New("pack_build_failed")

// ErrPackLimit: the pack exceeds the worker contract's size limits.
var ErrPackLimit = errors.New("pack_limit_exceeded")

// buildNights is the app's night and pack builder. Tests replace it to inject
// a builder that disagrees with the worker.
var buildNights = pipeline.Build

// publicationPack returns the pack published with the merged night.
// RAID_WORKER_PACK_DIR, when set, is an operator override used exactly as
// before (DirectoryPacks; a missing pack there is pack_writer_unavailable).
// Otherwise the worker builds the app pipeline's format-2 pack, with no
// extras, for the trimmed night log itself. Every failure is returned before
// any upload starts.
func publicationPack(ctx context.Context, conf Config, rules cfg.Config, work, output string, best Analysis) (Pack, error) {
	if conf.PackDir != "" {
		return DirectoryPacks{Dir: conf.PackDir}.Load(best)
	}
	return pipelinePack(ctx, conf, rules, work, output, best)
}

// guardedFile is the trimmed log with the run budget and memory ceiling
// checked on every read, as analyze reads it.
type guardedFile struct {
	ctx context.Context
	f   *os.File
}

func (g guardedFile) Read(p []byte) (int, error) { return contextReader{g.ctx, g.f}.Read(p) }
func (g guardedFile) Seek(offset int64, whence int) (int64, error) {
	return g.f.Seek(offset, whence)
}

func pipelinePack(ctx context.Context, conf Config, rules cfg.Config, work, output string, best Analysis) (Pack, error) {
	p, _, e := pipelineBuild(ctx, conf, rules, work, output, best, nil)
	return p, e
}

// pipelineBuild is pipelinePack with the reference raw's prep excerpt (a score
// job's; nil for a merge) and the published night file it built. Without prep
// the pipeline's night must be the worker's own night byte for byte
// (pipeline_night_mismatch). With prep the night carries preparation the
// worker's own analysis does not read, so it must be the same night only:
// one published night with the same nightId (night_identity), and its pack
// describes the pipeline's own night revision.
func pipelineBuild(ctx context.Context, conf Config, rules cfg.Config, work, output string, best Analysis, prep []byte) (Pack, []byte, error) {
	f, e := os.Open(output)
	if e != nil {
		return Pack{}, nil, ErrLocal
	}
	defer f.Close()
	ctx, m := withMemory(ctx, conf.MemoryBytes)
	// No prep report: a merged night has no single uploader's prep (S2). Format
	// 2 only, with no extras registry (Extras nil is the pipeline's empty
	// registry): format 1 refuses a whole night for one death after its fight's
	// duration (a tail death), format 2 keeps it, and the site's worker start
	// accepts format 2 with extras []. Format 1 is not built, so it cannot fail
	// the merge. The fight capture stays in this attempt's work dir on the state
	// volume (removed with it, and by the startup clean after a kill), never in
	// TMPDIR.
	nights, e := buildNights(guardedFile{ctx, f}, prep, rules, pipeline.Options{Engine: Version, MaxFightBytes: memoryBytes(conf.MemoryBytes) / 32, TempDir: work, PackFormats: []int{2}})
	if e != nil {
		for _, known := range []error{ErrBudget, ErrMemory} {
			if errors.Is(e, known) {
				return Pack{}, nil, known
			}
		}
		if ctx.Err() != nil {
			return Pack{}, nil, ErrBudget
		}
		if m.err != nil {
			return Pack{}, nil, m.err
		}
		return Pack{refused: packRefusal(e.Error())}, nil, ErrPackBuild
	}
	// guardedFile covers only the reads. Fight replay and pack encoding run
	// after the last one, so the run budget and memory ceiling are checked
	// again before the build counts: an exhausted run stages nothing.
	if ctx.Err() != nil {
		return Pack{}, nil, ErrBudget
	}
	if e = m.check(0); e != nil {
		return Pack{}, nil, e
	}
	var published []pipeline.Night
	for _, n := range nights {
		if n.Status == pipeline.StatusPublished {
			published = append(published, n)
		}
	}
	if prep == nil && (len(published) != 1 || !bytes.Equal(published[0].File.Bytes, best.Night.Bytes)) {
		return Pack{}, nil, ErrPipelineNight
	}
	if prep != nil {
		var id struct {
			NightID     string `json:"nightId"`
			ContentHash string `json:"contentHash"`
		}
		if len(published) != 1 || json.Unmarshal(published[0].File.Bytes, &id) != nil || id.NightID != best.NightID || !validHash(id.ContentHash) {
			return Pack{}, nil, ErrNightIdentity
		}
		best.Revision = id.ContentHash
	}
	night := published[0]
	if night.PackError != "" {
		if night.PackError == upload.ErrPackLimit.Error() {
			return Pack{}, nil, ErrPackLimit
		}
		return Pack{refused: packRefusal(night.PackError)}, nil, ErrPackBuild
	}
	var formatTwo []upload.PackInput
	for _, p := range night.Packs {
		var v struct {
			FormatVersion int `json:"formatVersion"`
		}
		if json.Unmarshal(p.Manifest, &v) != nil {
			return Pack{}, nil, ErrPackBuild
		}
		if v.FormatVersion == 2 {
			formatTwo = append(formatTwo, p)
		}
	}
	if len(formatTwo) != 1 {
		return Pack{}, nil, ErrPackBuild
	}
	pack, e := contractPack(work, formatTwo[0], best)
	return pack, night.File.Bytes, e
}

// contractPack checks one pipeline pack against the worker contract (format 2,
// extras exactly [], so every object is a base object) and writes its objects
// for upload. A pack with extras fails the strict decode (EmptyExtras).
func contractPack(work string, p upload.PackInput, best Analysis) (Pack, error) {
	var m PackManifest
	d := json.NewDecoder(bytes.NewReader(p.Manifest))
	d.DisallowUnknownFields()
	if d.Decode(&m) != nil || d.Decode(new(any)) != io.EOF {
		return Pack{}, ErrPackBuild
	}
	// The extras list must be named exactly "extras" (lowercase), with no
	// other casing beside it: encoding/json would fill m.Extras from either.
	if exact, variant := extrasKeys(p.Manifest); !exact || variant {
		return Pack{}, ErrPackBuild
	}
	if m.FormatVersion != 2 || m.Extras == nil || m.Revision != best.Revision || p.NightID != best.NightID || m.Fights == nil || len(m.Fights) > packMaxFights || len(p.Parts) != 1+len(m.Fights) {
		return Pack{}, ErrPackBuild
	}
	descriptors := []Object{m.Browse}
	names := []string{"browse.json.gz"}
	seen := map[string]bool{}
	for _, f := range m.Fights {
		if !fightIDPattern.MatchString(f.ID) || seen[f.ID] {
			return Pack{}, ErrPackBuild
		}
		seen[f.ID] = true
		names = append(names, "fight-"+f.ID+".json.gz")
		descriptors = append(descriptors, f.Object)
	}
	var total, rawTotal int64
	for i, o := range descriptors {
		part := p.Parts[i]
		if part.Path != "nights/"+best.NightID+"/"+m.Revision+"/"+names[i] || o.Bytes != int64(len(part.Gzip)) || o.Bytes < 1 || digest(part.Gzip) != o.SHA256 {
			return Pack{}, ErrPackBuild
		}
		if o.Bytes > packObjectLimit {
			return Pack{}, ErrPackLimit
		}
		z, e := gzip.NewReader(bytes.NewReader(part.Gzip))
		if e != nil {
			return Pack{}, ErrPackBuild
		}
		n, e := io.Copy(io.Discard, io.LimitReader(z, packObjectLimit+1))
		z.Close()
		if n > packObjectLimit {
			return Pack{}, ErrPackLimit
		}
		if e != nil {
			return Pack{}, ErrPackBuild
		}
		total += o.Bytes
		rawTotal += n
	}
	if total > packTotalLimit || rawTotal > packTotalLimit {
		return Pack{}, ErrPackLimit
	}
	if total != m.TotalBytes {
		return Pack{}, ErrPackBuild
	}
	dir := filepath.Join(work, "pack")
	if os.Mkdir(dir, 0700) != nil {
		return Pack{}, ErrLocal
	}
	out := Pack{Manifest: m}
	for i, name := range names {
		path := filepath.Join(dir, name)
		if os.WriteFile(path, p.Parts[i].Gzip, 0600) != nil {
			return Pack{}, ErrLocal
		}
		out.Files = append(out.Files, path)
	}
	return out, nil
}
