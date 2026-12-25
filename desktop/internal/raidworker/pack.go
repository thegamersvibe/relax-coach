package raidworker

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// PackProvider is the pack integration seam. By default the worker builds the
// app pipeline's format-2 pack without extras itself (pipeline_pack.go);
// DirectoryPacks is the RAID_WORKER_PACK_DIR operator override, which reads a
// format-1 pack exactly as before (no extras key). An override must hold a real
// revision-bound pack; an empty or synthesized browse payload is not a substitute.
type PackProvider interface{ Load(Analysis) (Pack, error) }
type Pack struct {
	Manifest PackManifest
	Files    []string
	refused  string // the refusal's text for Summary.PackNotes; never uploaded
}
type DirectoryPacks struct{ Dir string }

var fightIDPattern = regexp.MustCompile(`^(?:[a-f0-9]{64}(?::[1-9][0-9]{0,9})?|start:[1-9][0-9]{0,9})$`)

func (p DirectoryPacks) Load(a Analysis) (Pack, error) {
	if p.Dir == "" {
		return Pack{}, ErrPackUnavailable
	}
	if !validHash(a.Revision) {
		return Pack{}, ErrProtocol
	}
	dir := filepath.Join(p.Dir, a.Revision)
	b, e := readRegular(filepath.Join(dir, "manifest.json"), 256<<10)
	if os.IsNotExist(e) {
		return Pack{}, ErrPackUnavailable
	}
	if e != nil {
		return Pack{}, ErrPackUnavailable
	}
	var m PackManifest
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&m) != nil {
		return Pack{}, ErrProtocol
	}
	if m.FormatVersion != 1 || hasExtrasKey(b) || m.Extras != nil || m.Revision != a.Revision || len(m.Fights) > 400 || m.Fights == nil {
		return Pack{}, ErrProtocol
	}
	descriptors := []Object{m.Browse}
	names := []string{"browse.json.gz"}
	seen := map[string]bool{}
	for _, f := range m.Fights {
		if !fightIDPattern.MatchString(f.ID) || seen[f.ID] {
			return Pack{}, ErrProtocol
		}
		seen[f.ID] = true
		names = append(names, "fight-"+f.ID+".json.gz")
		descriptors = append(descriptors, f.Object)
	}
	var total, rawTotal int64
	out := Pack{Manifest: m}
	for i, o := range descriptors {
		if !validHash(o.SHA256) || o.Bytes < 1 || o.Bytes > 1<<20 {
			return Pack{}, ErrProtocol
		}
		path := filepath.Join(dir, names[i])
		b, e := readRegular(path, 1<<20)
		if e != nil || int64(len(b)) != o.Bytes || digest(b) != o.SHA256 {
			return Pack{}, ErrIntegrity
		}
		gz, e := gzip.NewReader(bytes.NewReader(b))
		if e != nil {
			return Pack{}, ErrIntegrity
		}
		n, e := io.Copy(io.Discard, io.LimitReader(gz, 1<<20+1))
		gz.Close()
		if e != nil || n > 1<<20 {
			return Pack{}, ErrIntegrity
		}
		total += o.Bytes
		rawTotal += n
		out.Files = append(out.Files, path)
	}
	if total != m.TotalBytes || total > 20<<20 || rawTotal > 20<<20 {
		return Pack{}, ErrProtocol
	}
	return out, nil
}
func readRegular(path string, cap int64) ([]byte, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() > cap {
		return nil, ErrLocal
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !os.SameFile(info, st) {
		return nil, ErrLocal
	}
	b, e := io.ReadAll(io.LimitReader(f, cap+1))
	if int64(len(b)) > cap {
		return nil, ErrLocal
	}
	return b, e
}
