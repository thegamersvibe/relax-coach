package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDerivedRawPartsAreNativeByteExactAndDeterministic(t *testing.T) {
	dir := t.TempDir()
	raw := bytes.Repeat([]byte("invented raw row\n"), 3<<20)
	path := filepath.Join(dir, "source.log")
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	m, files, objects, e := encodeRawFile(ctx, dir, path, strings.Repeat("a", 64), "Synthetic")
	if e != nil || m.validate() != nil {
		t.Fatal(e)
	}
	if len(files) != 2 || len(objects) != 2 || m.RawHash != sum(raw) || m.RawBytes != int64(len(raw)) {
		t.Fatal("derived manifest")
	}
	var got bytes.Buffer
	for i, f := range files {
		b, e := os.ReadFile(f)
		if e != nil {
			t.Fatal(e)
		}
		if sum(b) != objects[i].SHA256 || int64(len(b)) != objects[i].Bytes {
			t.Fatal("compressed descriptor")
		}
		gz, e := gzip.NewReader(bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		plain, e := io.ReadAll(gz)
		gz.Close()
		if e != nil || sum(plain) != m.Parts[i].RawSHA256 {
			t.Fatal("raw descriptor")
		}
		got.Write(plain)
	}
	if !bytes.Equal(got.Bytes(), raw) {
		t.Fatal("raw bytes changed")
	}
	again, _, _, e := encodeRawFile(ctx, dir, path, strings.Repeat("a", 64), "Synthetic")
	if e != nil || again.PartsDigest != m.PartsDigest || again.Parts[0].SHA256 != m.Parts[0].SHA256 {
		t.Fatal("not deterministic")
	}
}
