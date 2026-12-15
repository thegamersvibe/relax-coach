package upload

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	MaxParts    = 60
	QuietPeriod = 5 * time.Minute
	EmptyHash   = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validHash(s string) bool { return hashPattern.MatchString(s) && s != EmptyHash }

type Digest struct {
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// PartDigest binds both the immutable compressed object and its raw bytes.
// Keep Digest separate: night sourceLog still has only sha256 and bytes.
type PartDigest struct {
	Digest
	RawSHA256 string `json:"rawSha256"`
	RawBytes  int64  `json:"rawBytes"`
}

type Manifest struct {
	FormatVersion int          `json:"formatVersion"`
	RawHash       string       `json:"rawHash"`
	RawBytes      int64        `json:"rawBytes"`
	PartCount     int          `json:"partCount"`
	Parts         []PartDigest `json:"parts"`
	PartsDigest   string       `json:"partsDigest"`
	NightIDs      []string     `json:"nightIds"`
	Logger        string       `json:"logger"`
	// Prep is the optional bounded prep excerpt (EXTRACTION-CONTRACT v1). It
	// is absent, not empty, when there is none, so a manifest without prep is
	// byte for byte the earlier one.
	Prep *PrepDescriptor `json:"prep,omitempty"`
}

// Boundaries are optional raw line-boundary offsets from the existing parser.
// The optional site index is not required and is not sent by this uploader.
type RawInput struct {
	Path       string
	Nights     []NightFile
	Boundaries []int64
	// Found names the nights from the app's find pass instead of night files
	// (upload-only). It never travels with Nights; a scored input omits it, so
	// its persisted shape and job id are unchanged.
	Found *Found `json:",omitempty"`
	// Prep names the excerpt frozen for this job (FreezePrep) by its exact
	// descriptor. Omitted when there is none, so older jobs keep their shape
	// and id, and a retry never captures a new one.
	Prep *PrepDescriptor `json:",omitempty"`
	// PrepExcerpt is the caller's freshly built excerpt (prepread.Excerpt),
	// never persisted: Enqueue freezes it (FreezePrep) and records Prep.
	PrepExcerpt []byte `json:"-"`
	// replayPrep: Prep is the descriptor a complete receipt recorded as
	// sent (UploadRaw), never persisted. Its frozen bytes may be gone; the
	// manifest still declares it, so it equals the stored row.
	replayPrep bool
}

// InputScope is the declared night ids and source digest the manifest for in
// will carry, for binding a prep excerpt's scope to the queued upload.
func InputScope(in RawInput) ([]string, Digest, error) {
	ids, source, _, err := inputMetadata(in)
	return ids, source, err
}

// Found is what upload-only reads from the find pass in place of the night
// files' headers: the night ids, the single logger and the log's digest.
type Found struct {
	NightIDs []string
	Logger   string
	Source   Digest
}
type Prepared struct {
	Manifest Manifest
	dir      string
	parts    []string
	source   string
	snapshot os.FileInfo
	prep     string // staged frozen prep object, when the manifest declares one
}

// objectPath is raw object i in the site's ordinal space: the parts, then the
// prep object (this uploader sends no index).
func (p *Prepared) objectPath(i int) string {
	if i == len(p.parts) {
		return p.prep
	}
	return p.parts[i]
}

func (p *Prepared) Close() error { return os.RemoveAll(p.dir) }
func (p *Prepared) Unchanged(now time.Time) error {
	st, err := os.Lstat(p.source)
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(st, p.snapshot) || st.Size() != p.snapshot.Size() || !st.ModTime().Equal(p.snapshot.ModTime()) || now.Sub(st.ModTime()) < QuietPeriod {
		return errors.New("Combat log changed or is still being written. Wait until it has been quiet for five minutes.")
	}
	return nil
}

type nightMeta struct {
	NightID   string   `json:"nightId"`
	SourceLog Digest   `json:"sourceLog"`
	Loggers   []string `json:"loggers"`
	Fights    []struct {
		Type    string `json:"type"`
		Partial bool   `json:"partial"`
	} `json:"fights"`
}

// ErrNoRaidNight is a local skip, not a refusal received from the site.
var ErrNoRaidNight = errors.New("Only raid night files (night-*.json or raid-*.json) can be uploaded. Dungeon night files and their logs are skipped.")

func isRaidNight(file NightFile) bool {
	return len(file.Bytes) <= NightMaxRawBytes && raidNightShape(file)
}

// raidNightShape is isRaidNight without the size limit: a raid night's name
// and kind.
func raidNightShape(file NightFile) bool {
	if filepath.Base(file.Name) != file.Name || strings.ContainsAny(file.Name, `\/`) || (!strings.HasPrefix(file.Name, "raid-") && !strings.HasPrefix(file.Name, "night-")) || !strings.HasSuffix(file.Name, ".json") || len(file.Bytes) == 0 {
		return false
	}
	var header struct {
		Kind string `json:"kind"`
	}
	return json.Unmarshal(file.Bytes, &header) == nil && header.Kind == "raid"
}

// nightTooLarge is a local skip like ErrNoRaidNight: a raid night file over
// the site's decompressed night limit (the site's decompressed_too_large).
type nightTooLarge struct{ bytes int }

// megabytes is n bytes in MB (2^20 bytes), rounded up to one decimal so an
// oversize file never reads as the limit itself.
func megabytes(n int) float64 { return math.Ceil(math.Ldexp(float64(n), -20)*10) / 10 }

func (e *nightTooLarge) Error() string {
	return fmt.Sprintf("Night file is %.1f MB, over the site's %.1f MB limit.", megabytes(e.bytes), megabytes(NightMaxRawBytes))
}

// noRaidNight explains why files hold no raid night: a raid night over the
// size limit reports its size, anything else is ErrNoRaidNight.
func noRaidNight(files []NightFile) error {
	for _, file := range files {
		if len(file.Bytes) > NightMaxRawBytes && raidNightShape(file) {
			return &nightTooLarge{len(file.Bytes)}
		}
	}
	return ErrNoRaidNight
}

func raidNightFiles(files []NightFile) []NightFile {
	out := make([]NightFile, 0, len(files))
	for _, file := range files {
		if isRaidNight(file) {
			out = append(out, file)
		}
	}
	return out
}

func metadata(files []NightFile) ([]string, Digest, string, error) {
	if len(files) == 0 {
		return nil, Digest{}, "", &Refusal{Code: "no_boss_fight"}
	}
	raid := raidNightFiles(files)
	if len(raid) == 0 {
		return nil, Digest{}, "", noRaidNight(files)
	}
	files = raid
	ids := map[string]bool{}
	var source Digest
	logger := ""
	for i, n := range files {
		var m nightMeta
		if n.Name == "" || len(n.Bytes) == 0 || len(n.Bytes) > NightMaxRawBytes || json.Unmarshal(n.Bytes, &m) != nil {
			return nil, source, "", errors.New("A written night file is required before uploading its combat log.")
		}
		complete := false
		for _, f := range m.Fights {
			complete = complete || (f.Type == "boss" && !f.Partial)
		}
		if !validHash(m.NightID) || !complete {
			return nil, source, "", &Refusal{Code: "no_boss_fight"}
		}
		if !validHash(m.SourceLog.SHA256) || m.SourceLog.Bytes < 1 || m.SourceLog.Bytes > RawMaxBytes || len(m.Loggers) != 1 || len(m.Loggers[0]) == 0 || len([]rune(m.Loggers[0])) > 256 {
			return nil, source, "", errors.New("Night file must identify its source log and single logger before raw upload.")
		}
		if i == 0 {
			source = m.SourceLog
			logger = m.Loggers[0]
		} else if source != m.SourceLog || logger != m.Loggers[0] {
			return nil, source, "", errors.New("Night files belong to different combat logs.")
		}
		ids[m.NightID] = true
	}
	if len(ids) > 100 {
		return nil, source, "", errors.New("Too many nights in one log.")
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, source, logger, nil
}

// inputMetadata is metadata for either input: night files, or the find
// pass's ids held to the same rules (valid ids, at most 100, one named
// logger, a source digest within the raw limit).
func inputMetadata(in RawInput) ([]string, Digest, string, error) {
	if in.Found == nil {
		return metadata(in.Nights)
	}
	f := in.Found
	if len(in.Nights) != 0 {
		return nil, Digest{}, "", errors.New("Upload-only names its nights without night files.")
	}
	if len(f.NightIDs) == 0 {
		return nil, Digest{}, "", &Refusal{Code: "no_boss_fight"}
	}
	ids := map[string]bool{}
	for _, id := range f.NightIDs {
		if !validHash(id) {
			return nil, Digest{}, "", &Refusal{Code: "no_boss_fight"}
		}
		ids[id] = true
	}
	if !validHash(f.Source.SHA256) || f.Source.Bytes < 1 || f.Source.Bytes > RawMaxBytes || len(f.Logger) == 0 || len([]rune(f.Logger)) > 256 {
		return nil, Digest{}, "", errors.New("Night file must identify its source log and single logger before raw upload.")
	}
	if len(ids) > 100 {
		return nil, Digest{}, "", errors.New("Too many nights in one log.")
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, f.Source, f.Logger, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Prepare never writes to, renames or deletes the source. Disk staging and a
// bounded member buffer avoid holding a whole log (or whole 40 MiB part) in RAM.
func Prepare(ctx context.Context, dir string, in RawInput, now time.Time) (p *Prepared, err error) {
	ids, source, logger, err := inputMetadata(in)
	if err != nil {
		return nil, err
	}
	st, err := os.Lstat(in.Path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("Combat log must be a readable regular file.")
	}
	if st.Size() < 1 || st.Size() > RawMaxBytes {
		return nil, errors.New("Combat log must be non-empty and at most 2 GiB.")
	}
	f, err := os.Open(in.Path)
	if err != nil {
		return nil, errors.New("Cannot read combat log.")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return nil, errors.New("Combat log changed before reading.")
	}
	p = &Prepared{source: in.Path, snapshot: st, Manifest: Manifest{FormatVersion: 1, NightIDs: ids, Logger: logger}}
	if err = p.Unchanged(now); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, errors.New("Cannot create upload staging directory.")
	}
	p.dir, err = os.MkdirTemp(dir, "raw-*")
	if err != nil {
		return nil, errors.New("Cannot stage combat log.")
	}
	defer func() {
		if err != nil {
			_ = p.Close()
		}
	}()
	cuts := map[int64]bool{}
	for _, n := range in.Boundaries {
		if n < 0 || n > st.Size() {
			return p, errors.New("Invalid fight byte boundary.")
		}
		cuts[n] = true
	}
	delete(cuts, 0)
	delete(cuts, st.Size())
	rawHash := sha256.New()
	rawBytes := int64(0)
	var part *os.File
	var partHash, partRawHash hash.Hash
	var partBytes, partRawBytes int64
	defer func() {
		if part != nil {
			_ = part.Close()
		}
	}()
	closePart := func() error {
		if part == nil {
			return nil
		}
		if e := part.Close(); e != nil {
			return e
		}
		part = nil
		p.Manifest.Parts = append(p.Manifest.Parts, PartDigest{
			Digest:    Digest{hex.EncodeToString(partHash.Sum(nil)), partBytes},
			RawSHA256: hex.EncodeToString(partRawHash.Sum(nil)), RawBytes: partRawBytes,
		})
		return nil
	}
	writeMember := func(raw []byte) error {
		if len(raw) == 0 {
			return nil
		}
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		if _, e := z.Write(raw); e != nil {
			return e
		}
		if e := z.Close(); e != nil {
			return e
		}
		if part != nil && partBytes+int64(buf.Len()) > PartMaxBytes {
			if e := closePart(); e != nil {
				return e
			}
		}
		if part == nil {
			if len(p.parts) >= MaxParts {
				return errors.New("Combat log needs more than 60 parts.")
			}
			name := filepath.Join(p.dir, fmt.Sprintf("part-%03d.gz", len(p.parts)))
			var e error
			part, e = os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			p.parts = append(p.parts, name)
			partHash, partRawHash = sha256.New(), sha256.New()
			partBytes, partRawBytes = 0, 0
		}
		n, e := io.Copy(io.MultiWriter(part, partHash), &buf)
		partBytes += n
		if e == nil {
			_, _ = partRawHash.Write(raw)
			partRawBytes += int64(len(raw))
		}
		return e
	}
	r := bufio.NewReaderSize(contextReader{ctx, io.LimitReader(f, RawMaxBytes+1)}, limits.Reader)
	member := make([]byte, 0, MemberRawBytes)
	line := make([]byte, 0, limits.Line)
	for {
		fragment, e := r.ReadSlice('\n')
		line = append(line, fragment...)
		if len(line) > MemberRawBytes {
			return p, errors.New("A combat-log line exceeds the 4 MiB member budget.")
		}
		if e == bufio.ErrBufferFull {
			continue
		}
		if e != nil && e != io.EOF {
			return p, errors.New("Could not read combat log.")
		}
		if len(line) > 0 {
			if cuts[rawBytes] || len(member)+len(line) > MemberRawBytes {
				if err = writeMember(member); err != nil {
					return p, err
				}
				member = member[:0]
				delete(cuts, rawBytes)
			}
			member = append(member, line...)
			rawHash.Write(line)
			rawBytes += int64(len(line))
			line = line[:0]
			if rawBytes > RawMaxBytes {
				return p, errors.New("Combat log exceeds 2 GiB.")
			}
		}
		if e == io.EOF {
			break
		}
	}
	if len(cuts) > 0 {
		return p, errors.New("A fight boundary is not a log line boundary.")
	}
	if err = writeMember(member); err != nil {
		return p, err
	}
	if err = closePart(); err != nil {
		return p, err
	}
	p.Manifest.RawHash = hex.EncodeToString(rawHash.Sum(nil))
	p.Manifest.RawBytes = rawBytes
	p.Manifest.PartCount = len(p.parts)
	p.Manifest.PartsDigest = orderedPartsDigest(p.Manifest.Parts)
	if p.Manifest.RawHash != source.SHA256 || rawBytes != source.Bytes {
		return p, errors.New("Night file does not match this unchanged combat log. Score it again before uploading.")
	}
	if err = p.Unchanged(now); err != nil {
		return p, err
	}
	if err = p.verify(ctx); err != nil {
		return p, err
	}
	if in.Prep != nil {
		// dir is <upload state>/staging; frozen excerpts live beside it.
		gz, e := frozenPrep(filepath.Dir(dir), *in.Prep)
		if e != nil && in.replayPrep {
			// The site already holds this object for the complete row; the
			// copy went when the job that sent it ended. Declare it with
			// nothing staged: a complete start transfers nothing.
			d := *in.Prep
			p.Manifest.Prep = &d
			return p, nil
		}
		if e != nil {
			// Optional data: never fail or stall the raw upload over it.
			log.Printf("raid upload: frozen prep excerpt missing or damaged; uploading without it")
			return p, nil
		}
		p.prep = filepath.Join(p.dir, "prep.json.gz")
		if e = os.WriteFile(p.prep, gz, 0600); e != nil {
			return p, errors.New("Cannot stage the preparation excerpt.")
		}
		d := *in.Prep
		p.Manifest.Prep = &d
	}
	return p, nil
}

// Hash lowercase ASCII hex in part order, separated by LF, never a trailing LF.
// This is not the whole-file rawHash; that identity is retained independently.
func orderedPartsDigest(parts []PartDigest) string {
	hashes := make([]string, len(parts))
	for i, part := range parts {
		hashes[i] = part.RawSHA256
	}
	h := sha256.Sum256([]byte(strings.Join(hashes, "\n")))
	return hex.EncodeToString(h[:])
}

func (p *Prepared) verify(ctx context.Context) error {
	h := sha256.New()
	var count int64
	for _, name := range p.parts {
		f, err := os.Open(name)
		if err != nil {
			return errors.New("Cannot verify staged log.")
		}
		z, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return errors.New("Invalid staged gzip.")
		}
		n, e := io.Copy(h, contextReader{ctx, io.LimitReader(z, RawMaxBytes-count+1)})
		count += n
		_ = z.Close()
		_ = f.Close()
		if e != nil || count > RawMaxBytes {
			return errors.New("Staged log verification failed.")
		}
	}
	if count != p.Manifest.RawBytes || hex.EncodeToString(h.Sum(nil)) != p.Manifest.RawHash {
		return errors.New("Staged log hash does not match the original.")
	}
	return nil
}
