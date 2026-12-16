package pipeline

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

type packSpan struct{ at, bytes int64 }

// PackCapture keeps each detailed fight in a temporary file until the run's
// browse packs are written.
type PackCapture struct {
	file  *os.File
	spans map[string]packSpan
	err   error
}

// NewPackCapture keeps the capture file in the OS temp directory.
func NewPackCapture() *PackCapture { return packCaptureIn("") }

// packCaptureIn keeps the capture file in dir ("" is the OS temp directory).
func packCaptureIn(dir string) *PackCapture {
	f, err := os.CreateTemp(dir, "relax-browse-*")
	return &PackCapture{file: f, spans: map[string]packSpan{}, err: err}
}
func (s *PackCapture) Close() {
	if s != nil && s.file != nil {
		_ = s.file.Close()
		_ = os.Remove(s.file.Name())
	}
}

// Capture the same detailed fights the scorer saw, before Stream drops events.
// Gzip/gob is local temporary storage only; the site gets the browse writer bytes.
func (s *PackCapture) Add(f model.Fight) {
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
	s.spans[f.ID] = packSpan{at, end - at}
}
func (s *PackCapture) Load(id string) (model.Fight, error) {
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

// encodePack encodes one browse pack. Tests replace it to inject a failure of
// one format.
var encodePack = (*browse.Registry).Encode

func (b *Builder) buildPacks(p *Page, run fights.Run) {
	if b.pack == nil || len(p.NightFile.Bytes) == 0 || run.Kind != model.RunRaid {
		return
	}
	if b.pack.err != nil {
		p.BrowseError = "Browse pack not built: temporary fight storage is unavailable. Night and raw uploads are kept."
		return
	}
	in := browse.Input{Config: b.c, Activity: browse.ActivityCache{}, IncludeSpecs: result.SpecsReaderReady, IncludeCoverageDetail: result.CoverageDetailReady, Result: b.ResultInput(run), NightFile: p.NightFile, Engine: b.o.Engine, AdvancedLogging: run.Advanced, DeathWindowMs: b.c.Scoring.Death.WindowMs, LoadFight: b.pack.Load, IncludeAbsorbs: score.AbsorbsReaderReady}
	extras := b.o.Extras
	if extras == nil {
		extras = &browse.Registry{}
	}
	formats := b.o.PackFormats
	if formats == nil {
		formats = []int{1, 2}
	}
	// BrowseError is the last format's failure: a later format that builds
	// clears an earlier one's (format 1 refuses tail deaths; format 2 carries
	// them), so a night with a pack shows no "not built".
	for _, version := range formats {
		in.FormatVersion = version
		pack, err := encodePack(extras, in)
		p.BrowseError = ""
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
