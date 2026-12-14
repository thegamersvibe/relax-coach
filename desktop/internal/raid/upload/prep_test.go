package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

const prepFixture = "RelaxRaidDB = {version=1,prep={version=2,nights={}}}\n"

func gunzip(t *testing.T, gz []byte) []byte {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFreezePrepDescriptorIsExactAndDeterministic(t *testing.T) {
	if PrepMaxBytes != 1<<20 {
		t.Fatalf("prep limit %d is not the site's PREP_MAX_BYTES", PrepMaxBytes)
	}
	dir := t.TempDir()
	raw := []byte(prepFixture)
	d, err := FreezePrep(dir, raw)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := os.ReadFile(filepath.Join(dir, prepDir, d.SHA256+".gz"))
	if err != nil {
		t.Fatal(err)
	}
	if d.SHA256 != sum(gz) || d.Bytes != int64(len(gz)) || d.RawBytes != int64(len(raw)) || !bytes.Equal(gunzip(t, gz), raw) {
		t.Fatalf("descriptor %+v for %d gzip bytes", d, len(gz))
	}
	z, _ := gzip.NewReader(bytes.NewReader(gz))
	if z.Name != "" || !z.ModTime.IsZero() || z.Comment != "" || z.Extra != nil {
		t.Fatalf("gzip header carries metadata: %+v", z.Header)
	}
	again, err := FreezePrep(t.TempDir(), raw)
	if err != nil || *again != *d {
		t.Fatalf("not deterministic: %+v vs %+v", again, d)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(filepath.Join(dir, prepDir, d.SHA256+".gz"))
		if st.Mode().Perm() != 0600 {
			t.Fatalf("frozen prep mode %v", st.Mode())
		}
	}
	b, _ := json.Marshal(d)
	var keys map[string]any
	_ = json.Unmarshal(b, &keys)
	if len(keys) != 3 || keys["sha256"] != d.SHA256 || keys["bytes"] != float64(d.Bytes) || keys["rawBytes"] != float64(d.RawBytes) {
		t.Fatalf("descriptor wire %s", b)
	}
}

func TestFreezePrepBounds(t *testing.T) {
	dir := t.TempDir()
	exact := bytes.Repeat([]byte("a"), int(PrepMaxBytes))
	if d, err := FreezePrep(dir, exact); err != nil || d.RawBytes != PrepMaxBytes {
		t.Fatalf("exactly 1 MiB refused: %v", err)
	}
	if d, err := FreezePrep(dir, append(exact, 'a')); !errors.Is(err, ErrPrepOversize) || d != nil {
		t.Fatalf("1 MiB + 1 raw accepted: %+v %v", d, err)
	}
	// Incompressible: the raw fits but its gzip does not.
	noise := make([]byte, PrepMaxBytes)
	_, _ = rand.Read(noise)
	if d, err := FreezePrep(dir, noise); !errors.Is(err, ErrPrepOversize) || d != nil {
		t.Fatalf("gzip over 1 MiB accepted: %+v %v", d, err)
	}
	if d, err := FreezePrep(dir, nil); err == nil || d != nil {
		t.Fatal("empty excerpt frozen")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, prepDir))
	if len(entries) != 1 {
		t.Fatalf("omitted excerpts left files: %d", len(entries))
	}
}

func TestFrozenPrepIntegrity(t *testing.T) {
	dir := t.TempDir()
	d, err := FreezePrep(dir, []byte(prepFixture))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = frozenPrep(dir, *d); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label string
		d     PrepDescriptor
	}{
		{"rawBytes short", PrepDescriptor{d.SHA256, d.Bytes, d.RawBytes - 1}},
		{"rawBytes long", PrepDescriptor{d.SHA256, d.Bytes, d.RawBytes + 1}},
		{"bytes", PrepDescriptor{d.SHA256, d.Bytes + 1, d.RawBytes}},
		{"other hash", PrepDescriptor{strings.Repeat("c", 64), d.Bytes, d.RawBytes}},
		{"rawBytes over limit", PrepDescriptor{d.SHA256, d.Bytes, PrepMaxBytes + 1}},
	} {
		if _, err := frozenPrep(dir, tc.d); err != errPrepIntegrity {
			t.Fatalf("%s accepted: %v", tc.label, err)
		}
	}
	path := filepath.Join(dir, prepDir, d.SHA256+".gz")
	// Another valid excerpt of the same lengths under this name: only the
	// hash tells it apart.
	other := prepGzip([]byte(strings.Replace(prepFixture, "nights={}", "nights={ }", 1)[1:]))
	if int64(len(other)) == d.Bytes {
		good, _ := os.ReadFile(path)
		_ = os.WriteFile(path, other, 0600)
		if _, err := frozenPrep(dir, *d); err != errPrepIntegrity {
			t.Fatal("substituted frozen prep accepted")
		}
		_ = os.WriteFile(path, good, 0600)
	} else {
		t.Fatalf("substitute fixture is %d bytes, want %d", len(other), d.Bytes)
	}
	gz, _ := os.ReadFile(path)
	gz[len(gz)/2] ^= 1
	_ = os.WriteFile(path, gz, 0600)
	if _, err := frozenPrep(dir, *d); err != errPrepIntegrity {
		t.Fatal("corrupt frozen prep accepted")
	}
	_ = os.Remove(path)
	if _, err := frozenPrep(dir, *d); err != errPrepIntegrity {
		t.Fatal("missing frozen prep accepted")
	}
}

// legacyManifest is Manifest before the prep field: an older reader.
type legacyManifest struct {
	FormatVersion int          `json:"formatVersion"`
	RawHash       string       `json:"rawHash"`
	RawBytes      int64        `json:"rawBytes"`
	PartCount     int          `json:"partCount"`
	Parts         []PartDigest `json:"parts"`
	PartsDigest   string       `json:"partsDigest"`
	NightIDs      []string     `json:"nightIds"`
	Logger        string       `json:"logger"`
}

func TestManifestWithoutPrepIsUnchangedAndOldReadersAccept(t *testing.T) {
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	p, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	b, _ := json.Marshal(p.Manifest)
	var keys map[string]json.RawMessage
	_ = json.Unmarshal(b, &keys)
	names := []string{}
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"formatVersion", "logger", "nightIds", "partCount", "parts", "partsDigest", "rawBytes", "rawHash"}) || p.prep != "" {
		t.Fatalf("manifest without prep changed: %s", b)
	}
	var old legacyManifest
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&old); err != nil {
		t.Fatal(err)
	}
	if again, _ := json.Marshal(old); !bytes.Equal(again, b) {
		t.Fatalf("old reader round trip\n%s\n%s", again, b)
	}
	// A job queued by an older build has no Prep: its id is unchanged.
	raw, _ := json.Marshal(in)
	if bytes.Contains(raw, []byte(`"Prep"`)) || bytes.Contains(raw, []byte(`"PrepExcerpt"`)) {
		t.Fatalf("absent prep persisted: %s", raw)
	}
	// With prep, a non-strict older reader still reads everything else.
	dir := t.TempDir()
	d, _ := FreezePrep(dir, []byte(prepFixture))
	in.Prep = d
	p2, err := Prepare(context.Background(), filepath.Join(dir, "staging"), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	b2, _ := json.Marshal(p2.Manifest)
	var old2 legacyManifest
	if err := json.Unmarshal(b2, &old2); err != nil || !reflect.DeepEqual(old2, old) {
		t.Fatalf("older reader with prep: %v %+v", err, old2)
	}
	if !bytes.Contains(b2, []byte(`"prep":{"sha256":"`+d.SHA256+`","bytes":`)) || p2.Manifest.PartCount != p.Manifest.PartCount || p2.Manifest.PartsDigest != p.Manifest.PartsDigest {
		t.Fatalf("prep manifest %s", b2)
	}
}

func TestUploadRawSendsFrozenPrepAtItsOrdinal(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	d, err := FreezePrep(c.dir, []byte(prepFixture))
	if err != nil {
		t.Fatal(err)
	}
	in.Prep = d
	if err := c.UploadRaw(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if !f.complete || f.manifest.Prep == nil || *f.manifest.Prep != *d || f.manifest.PartCount != 1 {
		t.Fatalf("site manifest %+v", f.manifest)
	}
	key := f.keys[1]
	if !strings.HasPrefix(key, "raw/"+f.manifest.RawHash+"/prep.json-") || !reflect.DeepEqual(f.puts, []int{0, 1}) || !reflect.DeepEqual(f.confirms, []int{0, 1}) {
		t.Fatalf("prep object %q puts %v confirms %v", key, f.puts, f.confirms)
	}
	if got := f.objects[key]; sum(got) != d.SHA256 || !bytes.Equal(gunzip(t, got), []byte(prepFixture)) {
		t.Fatal("sent prep differs from the frozen object")
	}
}

// A manifest that declared prep never goes without it: a missing or damaged
// frozen object stops the upload before the site sees any manifest.
func TestUploadRawMissingFrozenPrepIsLocalIntegrityFailure(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	d, _ := FreezePrep(c.dir, []byte(prepFixture))
	in.Prep = d
	_ = os.Remove(filepath.Join(c.dir, prepDir, d.SHA256+".gz"))
	if err := c.UploadRaw(context.Background(), in); err == nil || len(f.calls) != 0 {
		t.Fatalf("upload without its declared prep: %v %v", err, f.calls)
	}
}

func TestStartReplyMustListThePrepObject(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	d, _ := FreezePrep(c.dir, []byte(prepFixture))
	in.Prep = d
	for _, patch := range []func(map[string]any){
		func(v map[string]any) { v["uploads"] = v["uploads"].([]map[string]any)[:1] },
		func(v map[string]any) { v["uploads"].([]map[string]any)[1]["bytes"] = d.Bytes + 1 },
		func(v map[string]any) {
			u := v["uploads"].([]map[string]any)[1]
			u["path"] = strings.Replace(u["path"].(string), "prep.json-", "index.json-", 1)
		},
	} {
		f.patchStart, f.starts, f.calls = patch, 0, nil
		var r *Refusal
		if err := c.UploadRaw(context.Background(), in); !errors.As(err, &r) || r.Code != "unexpected_response" {
			t.Fatalf("bad prep upload accepted: %v", err)
		}
	}
}

func TestEnqueueFreezesPrepOnceAndKeepsIt(t *testing.T) {
	dir := t.TempDir()
	f := &testTransport{linked: true}
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	in := rawInput(t, []byte("synthetic\n"))
	plain := in
	in.PrepExcerpt = []byte(prepFixture)
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	job := m.state.Jobs[0]
	if job.Input.Prep == nil || job.Input.PrepExcerpt != nil {
		t.Fatalf("job %+v", job.Input)
	}
	first := *job.Input.Prep
	if _, err := frozenPrep(dir, first); err != nil {
		t.Fatal(err)
	}
	state, _ := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	if bytes.Contains(state, []byte("RelaxRaidDB")) || bytes.Contains(state, []byte("PrepExcerpt")) {
		t.Fatal("excerpt bytes persisted in the queue state")
	}
	// The same raw queued again with another capture keeps the frozen prep.
	again := in
	again.PrepExcerpt = []byte(strings.Replace(prepFixture, "nights={}", "nights={} ", 1))
	again.Nights = append([]NightFile(nil), in.Nights...)
	again.Nights[0].Name = "raid-20260101-bbbbbbbb.json"
	if err = m.Enqueue(again); err != nil {
		t.Fatal(err)
	}
	if len(m.state.Jobs) != 1 || m.state.Jobs[0].Input.Prep == nil || *m.state.Jobs[0].Input.Prep != first {
		t.Fatalf("queued prep changed: %+v", m.state.Jobs)
	}
	m.Close()
	// Restart: the job and its descriptor survive; no capture is needed.
	next, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if next.state.Jobs[0].Input.Prep == nil || *next.state.Jobs[0].Input.Prep != first {
		t.Fatal("prep lost on restart")
	}
	// Without an excerpt the job is as before: no Prep, same id.
	other, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err = other.Enqueue(plain); err != nil {
		t.Fatal(err)
	}
	if other.state.Jobs[0].Input.Prep != nil {
		t.Fatal("prep without an excerpt")
	}
	// An oversized excerpt is omitted; the raw upload is still queued.
	big := plain
	big.Path = rawInput(t, []byte("other\n")).Path
	big.Nights = rawInput(t, []byte("other\n")).Nights
	big.PrepExcerpt = make([]byte, PrepMaxBytes+1)
	if err = other.Enqueue(big); err != nil || len(other.state.Jobs) != 2 || other.state.Jobs[1].Input.Prep != nil {
		t.Fatalf("oversize: %v %+v", err, other.state.Jobs)
	}
}
