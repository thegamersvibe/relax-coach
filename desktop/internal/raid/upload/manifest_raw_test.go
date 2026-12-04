package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// Decode the wire fields separately: a builder using the old shape must compile
// and fail assertions, not merely fail to compile against new Go field names.
func assertRawPartIdentity(t *testing.T, p *Prepared) {
	t.Helper()
	wire, err := json.Marshal(p.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		PartsDigest string `json:"partsDigest"`
		RawBytes    int64  `json:"rawBytes"`
		Parts       []struct {
			RawSHA256 string `json:"rawSha256"`
			RawBytes  int64  `json:"rawBytes"`
		} `json:"parts"`
	}
	if err = json.Unmarshal(wire, &m); err != nil {
		t.Fatal(err)
	}
	var total int64
	hashes := make([]string, 0, len(p.parts))
	for i, path := range p.parts {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		z, err := gzip.NewReader(file)
		if err != nil {
			file.Close()
			t.Fatal(err)
		}
		raw, err := io.ReadAll(z)
		_ = z.Close()
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
		want := sum(raw)
		if m.Parts[i].RawSHA256 != want || m.Parts[i].RawBytes != int64(len(raw)) {
			t.Errorf("part %d decompressed identity: got %+v, want %s/%d", i, m.Parts[i], want, len(raw))
		}
		total += m.Parts[i].RawBytes
		hashes = append(hashes, want)
	}
	if total != m.RawBytes {
		t.Errorf("sum of raw part lengths %d != rawBytes %d", total, m.RawBytes)
	}
	want := sum([]byte(strings.Join(hashes, "\n")))
	if m.PartsDigest != want {
		t.Errorf("partsDigest %q != ordered ASCII-LF digest %s", m.PartsDigest, want)
	}
}

func fixturePartDigest(raw, compressed []byte) PartDigest {
	return PartDigest{Digest: Digest{sum(compressed), int64(len(compressed))}, RawSHA256: sum(raw), RawBytes: int64(len(raw))}
}

func TestPrepareRawPartIdentity(t *testing.T) {
	// Several gzip members must contribute to ONE raw part hash, including a
	// deliberate fight boundary, CRLF, binary bytes and an unterminated tail.
	raw := append(bytes.Repeat([]byte("synthetic raw member\r\n"), 240000), 0, 255, 'x')
	in := rawInput(t, raw)
	in.Boundaries = []int64{int64(len("synthetic raw member\r\n")) * 3}
	p, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if len(p.parts) != 1 {
		t.Fatal("fixture must put multiple members in one part")
	}
	assertRawPartIdentity(t, p)
	if p.Manifest.RawHash != sum(raw) || p.Manifest.RawBytes != int64(len(raw)) {
		t.Fatal("whole-file identity changed")
	}
}
