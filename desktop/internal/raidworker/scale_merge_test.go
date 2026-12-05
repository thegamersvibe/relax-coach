package raidworker

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type scaleDiskSite struct {
	mu              sync.Mutex
	server          *httptest.Server
	dir             string
	sources         []Source
	files           map[string]string
	uploaded        map[string]string
	objects         map[string]Object
	manifest        Manifest
	night, expected string
	reports         []SourceResult
	finished        bool
}

func (s *scaleDiskSite) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(v any) {
		if e := json.NewEncoder(w).Encode(v); e != nil {
			return
		}
	}
	if p, ok := s.files[r.URL.Path]; ok {
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(403)
			return
		}
		f, e := os.Open(p)
		if e != nil {
			w.WriteHeader(500)
			return
		}
		defer f.Close()
		io.Copy(w, f)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/put/") {
		if r.Method != "PUT" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(403)
			return
		}
		p := filepath.Join(s.dir, strings.ReplaceAll(r.URL.Path, "/", "_"))
		f, e := os.Create(p)
		if e != nil {
			w.WriteHeader(500)
			return
		}
		_, e = io.Copy(f, r.Body)
		f.Close()
		if e != nil {
			w.WriteHeader(500)
			return
		}
		s.uploaded[r.URL.Path] = p
		reply(map[string]bool{"ok": true})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		w.WriteHeader(403)
		return
	}
	if strings.HasSuffix(r.URL.Path, "ping") {
		reply(map[string]bool{"ok": true})
		return
	}
	if strings.HasSuffix(r.URL.Path, "waiting") {
		n := []string{}
		if !s.finished {
			n = append(n, s.night)
		}
		reply(map[string]any{"nights": n, "next": nil})
		return
	}
	if strings.HasSuffix(r.URL.Path, "originals") {
		reply(originals{Sources: s.sources, Receipt: "scale-receipt"})
		return
	}
	var b struct {
		Action        string         `json:"action"`
		Manifest      Manifest       `json:"manifest"`
		Pack          PackManifest   `json:"pack"`
		SourceResults []SourceResult `json:"sourceResults"`
		Target        string         `json:"target"`
		Part          int            `json:"part"`
	}
	if json.NewDecoder(r.Body).Decode(&b) != nil {
		w.WriteHeader(400)
		return
	}
	switch b.Action {
	case "verify_jobs":
		reply(map[string]any{"jobs": []Job{}, "next": nil})
	case "start":
		if b.Manifest.RawHash != s.expected {
			w.WriteHeader(400)
			return
		}
		s.manifest = b.Manifest
		s.reports = b.SourceResults
		uploads := []Upload{}
		for i, p := range b.Manifest.Parts {
			path := fmt.Sprintf("/put/raw-%d", i)
			s.objects[path] = p.Object
			uploads = append(uploads, Upload{Object: p.Object, Part: i, Path: path, State: "missing", SignedURL: s.server.URL + path})
		}
		path := "/put/pack"
		s.objects[path] = b.Pack.Browse
		reply(Started{RawHash: s.expected, Status: "pending", Uploads: uploads, PackUploads: []Upload{{Object: b.Pack.Browse, Part: 0, Path: path, State: "missing", SignedURL: s.server.URL + path}}, NightUpload: &DraftUpload{Path: "/put/draft", State: "missing", SignedURL: s.server.URL + "/put/draft", MaxBytes: 8 << 20}})
	case "confirm":
		path := "/put/pack"
		if b.Target == "raw" {
			path = fmt.Sprintf("/put/raw-%d", b.Part)
		}
		f, e := os.Open(s.uploaded[path])
		if e != nil {
			w.WriteHeader(400)
			return
		}
		h := sha256.New()
		n, e := io.Copy(h, f)
		f.Close()
		if e != nil || n != s.objects[path].Bytes || hex.EncodeToString(h.Sum(nil)) != s.objects[path].SHA256 {
			w.WriteHeader(400)
			return
		}
		reply(map[string]string{"status": "pending"})
	case "finish":
		s.finished = true
		reply(map[string]string{"rawHash": s.expected, "status": "complete"})
	default:
		w.WriteHeader(400)
	}
}

type countOutput struct{ n int64 }

func (w *countOutput) Write(b []byte) (int, error) { w.n += int64(len(b)); return len(b), nil }

// Opt-in, disk-backed end-to-end measurement. No private input or network site.
func TestScaleFullMerge(t *testing.T) {
	dir := os.Getenv("RAID_WORKER_SCALE_DIR")
	if dir == "" {
		t.Skip("opt-in scale measurement")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	count, cycles := 60, 1
	if s := os.Getenv("RAID_WORKER_SCALE_CYCLES"); s != "" {
		n, e := strconv.Atoi(s)
		if e != nil || n < 1 {
			t.Fatal("cycles")
		}
		cycles = n
	} else {
		a, b := &countOutput{}, &countOutput{}
		writeScaleNight(t, a, count, 1, 0)
		writeScaleNight(t, b, count, 2, 0)
		cycles = int((500000000-a.n)/(b.n-a.n)) + 1
	}
	expectedPath := filepath.Join(dir, "expected.log")
	write := func(path string, source int) int64 {
		f, e := os.Create(path)
		if e != nil {
			t.Fatal(e)
		}
		w := bufio.NewWriterSize(f, 256<<10)
		// The independent complete-output oracle omits only the source framing.
		writeScaleNight(t, w, count, cycles, source, source == 3)
		if e = w.Flush(); e != nil {
			t.Fatal(e)
		}
		st, e := f.Stat()
		if e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
		return st.Size()
	}
	expectedBytes := write(expectedPath, 3)
	f, e := os.Open(expectedPath)
	if e != nil {
		t.Fatal(e)
	}
	want, e := Analyze(context.Background(), f, rules(t))
	f.Close()
	if e != nil || len(want) != 1 {
		t.Fatalf("expected analysis: %v", e)
	}
	s := &scaleDiskSite{dir: dir, night: want[0].NightID, expected: want[0].RawHash, files: map[string]string{}, uploaded: map[string]string{}, objects: map[string]Object{}}
	s.server = httptest.NewServer(http.HandlerFunc(s.serve))
	defer s.server.Close()
	var rawSizes []int64
	for source := 0; source < 3; source++ {
		d := filepath.Join(dir, fmt.Sprintf("source-%d", source))
		if e = os.MkdirAll(d, 0700); e != nil {
			t.Fatal(e)
		}
		path := filepath.Join(d, "raw.log")
		rawSizes = append(rawSizes, write(path, source))
		m, files, _, err := encodeRawFile(context.Background(), d, path, s.night, "Sample01-TestRealm")
		if err != nil {
			t.Fatal(err)
		}
		src := Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m}
		if source == 0 {
			src.Role = "baseline"
			src.Coverage = []string{strings.Repeat("c", 64), strings.Repeat("d", 64)}
		}
		for i, p := range files {
			url := fmt.Sprintf("/source/%d/%d", source, i)
			s.files[url] = p
			src.Parts = append(src.Parts, Download{Object: m.Parts[i].Object, Path: url, SignedURL: s.server.URL + url})
		}
		s.sources = append(s.sources, src)
	}
	c := Config{SiteURL: s.server.URL, TokenFile: filepath.Join(dir, "token"), StateDir: filepath.Join(dir, "state"), RulesDir: "../../../rules/raid", MemoryBytes: 512 << 20, Budget: 30 * time.Minute, RequestTimeout: time.Minute, MaxJobs: 20}
	if e = os.WriteFile(c.TokenFile, []byte(testToken), 0600); e != nil {
		t.Fatal(e)
	}
	packFixture(t, &c, want[0].Revision) // transport envelope only, not W10 generation
	debug.FreeOSMemory()
	var peakHeap, peakRuntime uint64
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				peakHeap = max(peakHeap, m.HeapAlloc)
				peakRuntime = max(peakRuntime, m.Sys-m.HeapReleased)
			}
		}
	}()
	start := time.Now()
	summary, err := Run(context.Background(), c, io.Discard)
	elapsed := time.Since(start)
	close(done)
	<-stopped
	t.Logf("scale raw_bytes=%v expected_bytes=%d players=40 fights=%d cycles=%d wall_seconds=%.3f peak_heap_bytes=%d peak_runtime_bytes=%d summary=%+v err=%v", rawSizes, expectedBytes, count, cycles, elapsed.Seconds(), peakHeap, peakRuntime, summary, err)
	if err != nil || summary.Merged != 1 || !s.finished {
		t.Fatalf("full merge failed: %v", err)
	}
	if len(s.reports) != 3 {
		t.Fatal("missing source report")
	}
	for _, r := range s.reports {
		if r.Status != "verified" {
			t.Fatal("unverified source")
		}
	}
	h := sha256.New()
	var size int64
	for i := range s.manifest.Parts {
		f, e := os.Open(s.uploaded[fmt.Sprintf("/put/raw-%d", i)])
		if e != nil {
			t.Fatal(e)
		}
		z, e := gzip.NewReader(f)
		if e != nil {
			t.Fatal(e)
		}
		n, e := io.Copy(h, z)
		z.Close()
		f.Close()
		if e != nil {
			t.Fatal(e)
		}
		size += n
	}
	if size != expectedBytes || hex.EncodeToString(h.Sum(nil)) != want[0].RawHash {
		t.Fatal("composed raw differs from independently generated best-fight source")
	}
	f, e = os.Open(s.uploaded["/put/draft"])
	if e != nil {
		t.Fatal(e)
	}
	z, e := gzip.NewReader(f)
	if e != nil {
		t.Fatal(e)
	}
	draft, e := io.ReadAll(io.LimitReader(z, 8<<20))
	z.Close()
	f.Close()
	if e != nil || string(draft) != string(want[0].Night.Bytes) {
		t.Fatal("canonical night differs")
	}
	if peakHeap > uint64(c.MemoryBytes) || peakRuntime > uint64(c.MemoryBytes) {
		t.Fatal("memory ceiling exceeded")
	}
	t.Log("verified: 2 inputs + required baseline; selected raw and canonical night byte-identical; 3 verified reports; synthetic pack envelope only")
}
