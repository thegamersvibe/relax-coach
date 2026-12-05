package raidworker

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// A raw-sized cut stays under the site's compressed ceiling even for ordinary
// incompressible deflate input. Check the actual compressed size independently.
const outputRawPartBytes int64 = 36 << 20

func encodeRawFile(ctx context.Context, dir, path, nightID, logger string) (Manifest, []string, []Object, error) {
	m := Manifest{FormatVersion: 1, NightIDs: []string{nightID}, Logger: logger}
	var files []string
	var objects []Object
	f, e := os.Open(path)
	if e != nil {
		return m, nil, nil, ErrLocal
	}
	defer f.Close()
	stat, e := f.Stat()
	if e != nil || stat.Size() < 1 || stat.Size() > maxRawBytes {
		return m, nil, nil, ErrParseBudget
	}
	whole := sha256.New()
	remaining := stat.Size()
	hashes := []string{}
	for i := 0; remaining > 0; i++ {
		if ctx.Err() != nil {
			return m, nil, nil, ErrBudget
		}
		if i >= maxRawParts {
			return m, nil, nil, ErrParseBudget
		}
		n := min(remaining, outputRawPartBytes)
		name := filepath.Join(dir, fmt.Sprintf("derived-%d.gz", i))
		out, e := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e != nil {
			return m, nil, nil, ErrLocal
		}
		compressed, part := sha256.New(), sha256.New()
		gz := gzip.NewWriter(io.MultiWriter(out, compressed))
		written, e := io.CopyBuffer(&budgetWriter{ctx: ctx, w: io.MultiWriter(gz, whole, part), left: n}, io.LimitReader(f, n), make([]byte, 256<<10))
		ze := gz.Close()
		st, se := out.Stat()
		ce := out.Close()
		if e != nil || ze != nil || se != nil || ce != nil || written != n {
			return m, nil, nil, ErrTransfer
		}
		if st.Size() < 1 || st.Size() > maxPartBytes {
			return m, nil, nil, ErrParseBudget
		}
		p := RawPart{Object: Object{SHA256: hex.EncodeToString(compressed.Sum(nil)), Bytes: st.Size()}, RawSHA256: hex.EncodeToString(part.Sum(nil)), RawBytes: n}
		m.Parts = append(m.Parts, p)
		hashes = append(hashes, p.RawSHA256)
		objects = append(objects, p.Object)
		files = append(files, name)
		remaining -= n
	}
	m.RawBytes = stat.Size()
	m.RawHash = hex.EncodeToString(whole.Sum(nil))
	m.PartCount = len(m.Parts)
	m.PartsDigest = digest([]byte(strings.Join(hashes, "\n")))
	if m.validate() != nil {
		return m, nil, nil, ErrProtocol
	}
	return m, files, objects, nil
}
func (x *fightAssembler) accepts(a Analysis) bool {
	if a.NightID != x.nightID || len(a.spans) != len(x.picks) {
		return false
	}
	spans := map[string]fightSpan{}
	for _, s := range a.spans {
		spans[s.ID] = s
	}
	for _, p := range x.picks {
		if spans[p.frame.ID].Safety != p.selected.Safety {
			return false
		}
	}
	return true
}
