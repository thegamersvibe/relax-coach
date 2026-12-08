package main

import (
	"compress/gzip"
	"encoding/gob"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// Optional payload lanes register here at composition time. Neither transport
// nor queue code knows their kinds. This release registers gear, positions and
// auras. The events lane is not registered.
var raidBrowseExtras browse.Registry

func init() { registerRaidBrowseExtras() }

// registerRaidBrowseExtras registers the release's pack extras on an empty
// registry. The auras writer reads the embedded lists, which the raidrules
// tests load, and Register refuses only a nil, unknown or repeated kind, so a
// failure here is a programming error and stops the app at start.
func registerRaidBrowseExtras() {
	auras, err := raidAuras()
	if err != nil {
		panic(err)
	}
	for _, x := range []browse.Extra{browse.GearExtra{Enchants: raidEnchantRules}, browse.Positions{}, auras} {
		if err := raidBrowseExtras.Register(x); err != nil {
			panic(err)
		}
	}
}

type raidPackSpan struct{ at, bytes int64 }
type raidPackCapture struct {
	file  *os.File
	spans map[string]raidPackSpan
	err   error
}

func newRaidPackCapture() *raidPackCapture {
	f, err := os.CreateTemp("", "relax-browse-*")
	return &raidPackCapture{file: f, spans: map[string]raidPackSpan{}, err: err}
}
func (s *raidPackCapture) close() {
	if s != nil && s.file != nil {
		_ = s.file.Close()
		_ = os.Remove(s.file.Name())
	}
}

// Capture the same detailed fights the scorer saw, before Stream drops events.
// Gzip/gob is local temporary storage only; the site gets the browse writer bytes.
func (s *raidPackCapture) add(f model.Fight) {
	if s == nil || s.err != nil {
		return
	}
	at, err := s.file.Seek(0, io.SeekCurrent)
	if err != nil {
		s.err = err
		return
	}
	z := gzip.NewWriter(s.file)
	err = gob.NewEncoder(z).Encode(f)
	closeErr := z.Close()
	if err == nil {
		err = closeErr
	}
	end, e := s.file.Seek(0, io.SeekCurrent)
	if err == nil {
		err = e
	}
	if err != nil {
		s.err = err
		return
	}
	s.spans[f.ID] = raidPackSpan{at, end - at}
}
func (s *raidPackCapture) load(id string) (model.Fight, error) {
	var f model.Fight
	if s.err != nil {
		return f, errors.New("browse capture unavailable")
	}
	span, ok := s.spans[id]
	if !ok {
		return f, errors.New("browse fight unavailable")
	}
	z, err := gzip.NewReader(io.NewSectionReader(s.file, span.at, span.bytes))
	if err != nil {
		return f, err
	}
	defer z.Close()
	err = gob.NewDecoder(z).Decode(&f)
	if err == nil {
		_, err = io.Copy(io.Discard, z)
	} // verify gzip trailer before publication
	return f, err
}
func (b *raidPageBuilder) buildPacks(p *raidPageModel, run fights.Run) {
	if b.pack == nil || len(p.NightFile.Bytes) == 0 || run.Kind != model.RunRaid {
		return
	}
	if b.pack.err != nil {
		p.BrowseError = "Browse pack not built: temporary fight storage is unavailable. Night and raw uploads are kept."
		return
	}
	in := browse.Input{Config: b.c, Activity: browse.ActivityCache{}, IncludeSpecs: result.SpecsReaderReady, IncludeCoverageDetail: result.CoverageDetailReady, Result: b.resultInput(run), NightFile: p.NightFile, Engine: Version, AdvancedLogging: run.Advanced, DeathWindowMs: b.c.Scoring.Death.WindowMs, LoadFight: b.pack.load, IncludeAbsorbs: score.AbsorbsReaderReady}
	for _, version := range []int{1, 2} {
		in.FormatVersion = version
		pack, err := raidBrowseExtras.Encode(in)
		if err != nil {
			if errors.Is(err, browse.ErrLimit) {
				p.BrowseError = upload.ErrPackLimit.Error()
			} else {
				p.BrowseError = "Browse pack not built: " + err.Error() + ". Night and raw uploads are kept."
			}
			continue
		}
		var header struct {
			NightID string `json:"nightId"`
		}
		_ = json.Unmarshal(p.NightFile.Bytes, &header)
		out := upload.PackInput{NightID: header.NightID, Manifest: pack.ManifestJSON}
		for _, part := range pack.Parts {
			out.Parts = append(out.Parts, upload.PackPart{Path: part.Path, Gzip: part.Gzip})
		}
		p.BrowsePacks = append(p.BrowsePacks, out)
	}
}
