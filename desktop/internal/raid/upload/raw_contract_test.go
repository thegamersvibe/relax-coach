package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

// Wire fixture: site PR #7, including the verify-only worker wait. Unlike the
// state-machine fake this accepts exactly the real control bodies. In particular
// confirm does NOT accept an attemptId: path holds the server's attempt identity.
type rawContractFake struct {
	// Adversarial response mutation only; nil follows the real site contract.
	patchStart                                  func(map[string]any)
	mu                                          sync.Mutex
	t                                           *testing.T
	url                                         string
	manifest                                    Manifest
	onStart                                     func(Manifest) // sees every start manifest
	quietConflict                               bool           // a changed manifest conflicts like the site, without failing the test
	redeclare                                   bool           // site 0048: a complete row admits a manifest that differs only in nightIds
	redeclares                                  int
	keys                                        []string
	generation                                  []int
	objects                                     map[string][]byte
	confirmed                                   []int
	complete                                    bool
	abandoned, abandonFailure                   bool
	abandons                                    int
	confirmError                                string
	quota                                       bool
	finishYields, finishes                      int
	omitProgress                                bool
	verifying                                   bool
	wholeFileYields                             int
	rejectWholeFile, mismatched                 bool
	finishPartBudget, finishVerified            int
	finishTimes                                 []time.Time
	calls                                       []string
	puts, confirms                              []int
	starts                                      int
	interrupt, corrupt                          int
	missingInterruption, interrupted, corrupted bool
}

func newRawContract(t *testing.T) (*Client, *rawContractFake) {
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	c, s := testClient(t, f.serve)
	f.url = s.URL
	return c, f
}
func (f *rawContractFake) key(i int) string {
	if i == f.manifest.PartCount {
		// Site 0036: the optional prep object after the parts.
		return fmt.Sprintf("raw/%s/prep.json-00000000-0000-4000-8000-%012x.gz", f.manifest.RawHash, f.generation[i]+1)
	}
	return fmt.Sprintf("raw/%s/part-%03d-00000000-0000-4000-8000-%012x.gz", f.manifest.RawHash, i, f.generation[i]+1)
}
func (f *rawContractFake) summary() map[string]any {
	status := "pending"
	if f.verifying {
		status = "verifying"
	}
	if f.complete {
		status = "complete"
	}
	return map[string]any{"rawHash": f.manifest.RawHash, "status": status, "confirmed": append([]int{}, f.confirmed...)}
}

// Keep the entire start response in this one place for contract revisions.
func (f *rawContractFake) startReply() map[string]any {
	uploads := []map[string]any{}
	for i, d := range f.objectDigests() {
		key := f.keys[i]
		state := "missing"
		if contains(f.confirmed, i) {
			state = "confirmed"
		} else if _, ok := f.objects[key]; ok {
			state = "uploaded"
		}
		part := map[string]any{"part": i, "path": key, "sha256": d.SHA256, "bytes": d.Bytes, "state": state}
		if state == "missing" {
			part["signedUrl"] = f.url + "/storage/" + key
		}
		uploads = append(uploads, part)
	}
	v := f.summary()
	v["uploads"] = uploads
	v["maxPartBytes"] = 40 * 1024 * 1024
	v["maxRawBytes"] = int64(2 * 1024 * 1024 * 1024)
	if f.patchStart != nil {
		f.patchStart(v)
	}
	return v
}

// objectDigests is the site's rawObjects: the parts, then the prep object.
func (f *rawContractFake) objectDigests() []Digest {
	out := []Digest{}
	for _, d := range f.manifest.Parts {
		out = append(out, d.Digest)
	}
	if p := f.manifest.Prep; p != nil {
		out = append(out, Digest{SHA256: p.SHA256, Bytes: p.Bytes})
	}
	return out
}
func (f *rawContractFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	refuse := func(status int, code string) { reply(w, status, map[string]string{"error": code}) }
	if strings.HasPrefix(r.URL.Path, "/storage/") {
		key := strings.TrimPrefix(r.URL.Path, "/storage/")
		part := -1
		for i, k := range f.keys {
			if key == k {
				part = i
			}
		}
		if part < 0 {
			refuse(404, "not_found")
			return
		}
		if r.Method != "PUT" || r.Header.Get("Content-Type") != "application/gzip" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("x-upsert") != "false" {
			f.t.Error("storage request boundary")
		}
		if _, exists := f.objects[key]; exists {
			f.t.Error("existing immutable attempt overwritten")
			refuse(409, "KeyAlreadyExists")
			return
		}
		interrupt := part == f.interrupt && !f.interrupted
		b, err := io.ReadAll(r.Body)
		f.puts = append(f.puts, part)
		if err != nil {
			// Cancelling a held PUT can close the connection before its body arrives.
			// Only the armed interruption may do this; never store a partial body.
			if interrupt {
				f.interrupted = true
			} else {
				f.t.Error(err)
			}
			refuse(503, "unavailable")
			return
		}
		if !interrupt || !f.missingInterruption {
			f.objects[key] = b
		}
		if part == f.corrupt && !f.corrupted {
			f.corrupted = true
			f.objects[key] = []byte("corrupt")
		}
		if interrupt {
			f.interrupted = true
			refuse(503, "unavailable")
			return
		}
		reply(w, 200, map[string]any{})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		refuse(401, "unauthorized")
		return
	}
	if r.URL.Path == "/api/companion/me" {
		if r.Method != "GET" {
			f.t.Error("me method")
		}
		reply(w, 200, map[string]any{"role": "member", "isOfficer": false})
		return
	}
	// This models admission after W6, separately from night_test's current-PR-2
	// device-only 401 fixture. A member is refused, without blocking raw routes.
	if r.URL.Path == "/api/raid-nights/upload-url" {
		refuse(403, "forbidden")
		return
	}
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Content-Encoding") != "" {
		f.t.Error("raw control boundary")
	}
	b, _ := io.ReadAll(r.Body)
	var body map[string]json.RawMessage
	if json.Unmarshal(b, &body) != nil {
		refuse(400, "invalid_json")
		return
	}
	switch r.URL.Path {
	case "/api/raid-logs/upload/start":
		var m Manifest
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if dec.Decode(&m) != nil {
			refuse(400, "invalid_manifest")
			return
		}
		if len(m.NightIDs) == 0 || containsString(m.NightIDs, EmptyHash) {
			refuse(400, "no_boss_fight")
			return
		}
		keys := 8
		if m.Prep != nil {
			keys = 9
			if p := m.Prep; !hashPattern.MatchString(p.SHA256) || p.Bytes < 1 || p.Bytes > 1048576 || p.RawBytes < 1 || p.RawBytes > 1048576 {
				refuse(400, "invalid_manifest")
				return
			}
		}
		if len(body) != keys || m.FormatVersion != 1 || m.RawHash == EmptyHash || len(m.RawHash) != 64 || m.RawBytes < 1 || m.RawBytes > 2147483648 || m.PartCount < 1 || m.PartCount > 60 || len(m.Parts) != m.PartCount {
			refuse(400, "invalid_manifest")
			return
		}
		var rawBytes int64
		rawHashes := make([]string, 0, len(m.Parts))
		for _, d := range m.Parts {
			if d.Bytes < 1 || d.Bytes > 41943040 || !hashPattern.MatchString(d.SHA256) || d.RawBytes < 1 || d.RawBytes > 2147483648 || !hashPattern.MatchString(d.RawSHA256) {
				refuse(400, "invalid_manifest")
				return
			}
			rawBytes += d.RawBytes
			rawHashes = append(rawHashes, d.RawSHA256)
		}
		if rawBytes != m.RawBytes || m.PartsDigest != sum([]byte(strings.Join(rawHashes, "\n"))) {
			refuse(400, "invalid_manifest")
			return
		}
		if f.onStart != nil {
			f.onStart(m)
		}
		if f.quota {
			refuse(429, "quota_exceeded")
			return
		}
		if f.abandoned || f.mismatched {
			// Site owner restart is a new admission with fresh immutable keys.
			f.abandoned = false
			f.mismatched = false
			f.verifying = false
			f.complete = false
			f.confirmed = nil
			f.finishVerified = 0
			f.manifest = m
			// The new row's object count follows its manifest (a restart
			// may drop or add prep).
			n := len(f.objectDigests())
			for len(f.generation) < n {
				f.generation = append(f.generation, 0)
				f.keys = append(f.keys, "")
			}
			f.generation, f.keys = f.generation[:n], f.keys[:n]
			for i := range f.generation {
				f.generation[i]++
				f.keys[i] = f.key(i)
			}
		}
		if f.starts == 0 {
			f.manifest = m
			f.generation = make([]int, len(f.objectDigests()))
			f.keys = make([]string, len(f.objectDigests()))
			for i := range f.keys {
				f.keys[i] = f.key(i)
			}
		} else if f.redeclare && f.complete && redeclares(m, f.manifest) {
			// Site 0048: a complete row whose manifest differs only in
			// nightIds appends the new ids and answers complete, no transfer.
			for _, id := range m.NightIDs {
				if !containsString(f.manifest.NightIDs, id) {
					f.manifest.NightIDs = append(f.manifest.NightIDs, id)
				}
			}
			f.redeclares++
		} else if !reflect.DeepEqual(m, f.manifest) {
			if !f.quietConflict {
				f.t.Error("resume manifest changed")
			}
			refuse(409, "upload_conflict")
			return
		}
		f.starts++
		reply(w, 200, f.startReply())
	case "/api/raid-logs/upload/abandon":
		var hash string
		if len(body) != 1 || json.Unmarshal(body["rawHash"], &hash) != nil || !validHash(hash) {
			refuse(400, "invalid_control")
			return
		}
		f.abandons++
		if f.abandonFailure {
			refuse(503, "unavailable")
			return
		}
		if hash != f.manifest.RawHash {
			refuse(404, "not_found")
			return
		}
		if f.complete {
			refuse(409, "upload_conflict")
			return
		}
		f.abandoned = true
		reply(w, 200, map[string]string{"rawHash": hash, "status": "abandoned"})
	case "/api/raid-logs/upload/confirm", "/api/raid-logs/upload/finish":
		var hash string
		_ = json.Unmarshal(body["rawHash"], &hash)
		if hash != f.manifest.RawHash || f.abandoned {
			refuse(404, "not_found")
			return
		}
		if strings.HasSuffix(r.URL.Path, "confirm") {
			var part int
			if len(body) != 2 || json.Unmarshal(body["part"], &part) != nil {
				refuse(400, "invalid_control")
				return
			}
			if part < 0 || part >= len(f.keys) {
				refuse(400, "invalid_part")
				return
			}
			f.confirms = append(f.confirms, part)
			if f.confirmError != "" {
				refuse(503, f.confirmError)
				return
			}
			if contains(f.confirmed, part) {
				reply(w, 200, f.summary())
				return
			}
			key := f.keys[part]
			object, ok := f.objects[key]
			if !ok {
				refuse(409, "object_missing")
				return
			}
			d := f.objectDigests()[part]
			if int64(len(object)) != d.Bytes || sum(object) != d.SHA256 {
				f.generation[part]++
				f.keys[part] = f.key(part)
				refuse(400, "part_hash_mismatch")
				return
			}
			z, err := gzip.NewReader(bytes.NewReader(object))
			if err != nil {
				refuse(400, "invalid_gzip")
				return
			}
			n, err := io.Copy(io.Discard, z)
			_ = z.Close()
			if err != nil {
				refuse(400, "invalid_gzip")
				return
			}
			// Site confirm bounds the prep object by its declared rawBytes
			// exactly: one byte more or less retires the attempt.
			if part == f.manifest.PartCount && n != f.manifest.Prep.RawBytes {
				f.generation[part]++
				f.keys[part] = f.key(part)
				refuse(400, "raw_part_size_mismatch")
				return
			}
			f.confirmed = append(f.confirmed, part)
			reply(w, 200, f.summary())
			return
		}
		if len(body) != 1 {
			refuse(400, "invalid_control")
			return
		}
		if len(f.confirmed) != len(f.keys) {
			refuse(409, "parts_pending")
			return
		}
		f.finishes++
		f.finishTimes = append(f.finishTimes, time.Now())
		if f.finishes > f.finishYields {
			end := f.manifest.PartCount
			if f.finishPartBudget > 0 && f.finishVerified+f.finishPartBudget < end {
				end = f.finishVerified + f.finishPartBudget
			}
			for f.finishVerified < end {
				i := f.finishVerified
				d := f.manifest.Parts[i]
				z, err := gzip.NewReader(bytes.NewReader(f.objects[f.keys[i]]))
				if err != nil {
					refuse(400, "invalid_gzip")
					return
				}
				raw, err := io.ReadAll(io.LimitReader(z, d.RawBytes+1))
				_ = z.Close()
				code := ""
				if err != nil {
					code = "invalid_gzip"
				} else if int64(len(raw)) != d.RawBytes {
					code = "raw_part_size_mismatch"
				} else if sum(raw) != d.RawSHA256 {
					code = "raw_part_hash_mismatch"
				}
				if code != "" {
					// Retire only the rejected attempt; keep Storage and checkpoints.
					f.generation[i]++
					f.keys[i] = f.key(i)
					kept := f.confirmed[:0]
					for _, part := range f.confirmed {
						if part != i {
							kept = append(kept, part)
						}
					}
					f.confirmed = kept
					refuse(400, code)
					return
				}
				f.finishVerified++
			}
		}
		if f.finishes <= f.finishYields || f.finishVerified < f.manifest.PartCount {
			v := map[string]any{"error": "try_again", "retry": true, "message": "try again"}
			if !f.omitProgress {
				var verifiedBytes int64
				for _, d := range f.manifest.Parts[:f.finishVerified] {
					verifiedBytes += d.RawBytes
				}
				v["progress"] = map[string]any{"verifiedParts": f.finishVerified, "totalParts": f.manifest.PartCount, "verifiedRawBytes": verifiedBytes}
			}
			reply(w, 503, v)
			return
		}
		// The synthetic worker can hold completion after every part is verified.
		if f.wholeFileYields > 0 {
			f.wholeFileYields--
			f.verifying = true
			reply(w, 503, map[string]any{"error": "try_again", "retry": true, "message": "try again",
				"progress": map[string]any{"verifiedParts": f.manifest.PartCount, "totalParts": f.manifest.PartCount, "verifiedRawBytes": f.manifest.RawBytes, "wholeFile": "pending"}})
			return
		}
		f.verifying = false
		if f.rejectWholeFile {
			f.mismatched = true
			f.confirmed = nil
			f.finishVerified = 0
			refuse(400, "raw_hash_mismatch")
			return
		}
		f.complete = true
		reply(w, 200, f.summary())
	default:
		f.t.Errorf("unexpected route %s", r.URL.Path)
		refuse(404, "not_found")
	}
}
func TestRawContractInterruptedBodyIsNotStored(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing=%t", missing), func(t *testing.T) {
			f := &rawContractFake{t: t, keys: []string{"part-0"}, objects: map[string][]byte{},
				interrupt: 0, corrupt: -1, missingInterruption: missing}
			body := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
			r := httptest.NewRequest(http.MethodPut, "/storage/part-0", body)
			r.Header.Set("Content-Type", "application/gzip")
			r.Header.Set("x-upsert", "false")
			w := httptest.NewRecorder()
			f.serve(w, r)
			if w.Code != http.StatusServiceUnavailable || !f.interrupted || len(f.objects) != 0 || !reflect.DeepEqual(f.puts, []int{0}) {
				t.Fatalf("interrupted PUT: status=%d interrupted=%v objects=%v puts=%v", w.Code, f.interrupted, f.objects, f.puts)
			}
		})
	}
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
func twoParts(t *testing.T) (RawInput, *Prepared) {
	t.Helper()
	in := rawInput(t, []byte("one\ntwo\n"))
	p, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	p.parts = nil
	p.Manifest.Parts = nil
	for i, b := range [][]byte{[]byte("one\n"), []byte("two\n")} {
		gz := gzipBytes(t, b)
		name := filepath.Join(p.dir, fmt.Sprintf("two-%d.gz", i))
		if err = os.WriteFile(name, gz, 0600); err != nil {
			t.Fatal(err)
		}
		p.parts = append(p.parts, name)
		p.Manifest.Parts = append(p.Manifest.Parts, fixturePartDigest(b, gz))
	}
	p.Manifest.PartCount = 2
	p.Manifest.PartsDigest = orderedPartsDigest(p.Manifest.Parts)
	return in, p
}
func TestRawHTTPResumeAndMismatchExactContract(t *testing.T) {
	for _, mode := range []string{"uploaded", "missing", "mismatch"} {
		t.Run(mode, func(t *testing.T) {
			in, p := twoParts(t)
			before, _ := os.ReadFile(in.Path)
			c, f := newRawContract(t)
			_ = c.saveToken(testToken)
			if mode == "mismatch" {
				f.corrupt = 1
			} else {
				f.interrupt = 1
				f.missingInterruption = mode == "missing"
			}
			remote := rawWire{c}
			err := c.transfer(context.Background(), p, remote)
			if mode != "mismatch" {
				if err == nil {
					t.Fatal("interruption hidden")
				}
				fresh, e := NewClient(c.base, c.dir)
				if e != nil {
					t.Fatal(e)
				}
				fresh.backoff = time.Millisecond
				if err = fresh.transfer(context.Background(), p, rawWire{fresh}); err != nil {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			want := []int{0, 1, 1}
			if mode == "uploaded" {
				want = []int{0, 1}
			}
			if !reflect.DeepEqual(f.puts, want) || !f.complete {
				t.Fatalf("puts=%v complete=%v", f.puts, f.complete)
			}
			if mode == "mismatch" && len(f.objects) != 3 {
				t.Fatal("old attempt deleted or reused")
			}
			after, _ := os.ReadFile(in.Path)
			if sum(before) != sum(after) {
				t.Fatal("source altered")
			}
			// Completed start still includes every confirmed object, and sends no PUT.
			n := len(f.puts)
			if err = c.transfer(context.Background(), p, remote); err != nil || len(f.puts) != n {
				t.Fatalf("completed resume: %v", err)
			}
			_, err = remote.confirm(context.Background(), p.Manifest.RawHash, 99, "")
			var r *Refusal
			if !AsRefusal(err, &r) || r.Status != 400 || r.Code != "invalid_part" {
				t.Fatalf("ordinal status: %v", err)
			}
		})
	}
}
func TestRawNeverResendsRejectedKey(t *testing.T) {
	_, p := twoParts(t)
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.corrupt = 1
	original := ""
	f.patchStart = func(v map[string]any) {
		parts := v["uploads"].([]map[string]any)
		if f.starts == 1 {
			original = parts[1]["path"].(string)
			return
		}
		// Deliberately violate the server contract: a stale capability must not
		// make the client upload to a key it just saw rejected.
		parts[1]["path"] = original
		parts[1]["state"] = "missing"
		parts[1]["signedUrl"] = f.url + "/storage/" + original
	}
	err := c.transfer(context.Background(), p, rawWire{c})
	var refusal *Refusal
	if !AsRefusal(err, &refusal) || refusal.Code != "unexpected_response" {
		t.Fatalf("reissued attempt not refused: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, call := range f.calls {
		if call == "PUT /storage/"+original {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("rejected key received %d PUTs", count)
	}
}

func TestRawMixedStateResumeAndCompleteStart(t *testing.T) {
	chunks := [][]byte{[]byte("one\n"), []byte("two\n"), []byte("three\n")}
	in := rawInput(t, bytes.Join(chunks, nil))
	p, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.parts, p.Manifest.Parts = nil, nil
	for i, raw := range chunks {
		gz := gzipBytes(t, raw)
		name := filepath.Join(p.dir, fmt.Sprintf("mixed-%d.gz", i))
		if err = os.WriteFile(name, gz, 0600); err != nil {
			t.Fatal(err)
		}
		p.parts = append(p.parts, name)
		p.Manifest.Parts = append(p.Manifest.Parts, fixturePartDigest(raw, gz))
	}
	p.Manifest.PartCount = len(chunks)
	p.Manifest.PartsDigest = orderedPartsDigest(p.Manifest.Parts)
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	f.interrupt = 1
	if err = c.transfer(context.Background(), p, rawWire{c}); err == nil {
		t.Fatal("accepted interruption hidden")
	}
	state, err := (rawWire{c}).start(context.Background(), p.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	states := []string{}
	for _, part := range state.Parts {
		states = append(states, part.State)
		if part.State != "missing" && part.URL != "" {
			t.Fatal("URL on existing object")
		}
	}
	if !reflect.DeepEqual(states, []string{"confirmed", "uploaded", "missing"}) {
		t.Fatal(states)
	}
	if err = c.transfer(context.Background(), p, rawWire{c}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.puts, []int{0, 1, 2}) || !reflect.DeepEqual(f.confirms, []int{0, 1, 2}) {
		t.Fatalf("PUTs %v confirms %v", f.puts, f.confirms)
	}
	state, err = (rawWire{c}).start(context.Background(), p.Manifest)
	if err != nil || state.Status != "complete" || len(state.Parts) != 3 {
		t.Fatalf("completed start %+v %v", state, err)
	}
	for _, part := range state.Parts {
		if part.State != "confirmed" || part.URL != "" {
			t.Fatal(part)
		}
	}
	after, err := os.ReadFile(in.Path)
	if err != nil || sum(after) != p.Manifest.RawHash {
		t.Fatal("source changed")
	}
}

func TestUploadRawPublicSeamAndNoNightNoNetwork(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	no := in
	no.Nights = nil
	if err := c.UploadRaw(context.Background(), no); err == nil || len(f.calls) != 0 {
		t.Fatal("missing night sent")
	}
	no.Nights = append([]NightFile(nil), in.Nights...)
	no.Nights[0].Bytes = bytes.ReplaceAll(no.Nights[0].Bytes, []byte(strings.Repeat("a", 64)), []byte(EmptyHash))
	if err := c.UploadRaw(context.Background(), no); err == nil || len(f.calls) != 0 {
		t.Fatal("empty night identity sent")
	}
	if err := c.UploadRaw(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if !f.complete || f.manifest.RawHash != sum([]byte("synthetic whole log\r\n")) {
		t.Fatal("not completed")
	}
}
func TestMemberHTTPDefaultAndQuietNoCallGates(t *testing.T) {
	for _, mode := range []string{"member", "off", "unlinked"} {
		t.Run(mode, func(t *testing.T) {
			c, f := newRawContract(t)
			if mode != "unlinked" {
				_ = c.saveToken(testToken)
			}
			m, err := NewManager(c.dir, c)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if mode == "off" {
				if err = m.SetEnabled(false); err != nil {
					t.Fatal(err)
				}
			}
			in := rawInput(t, []byte("synthetic log\n"))
			_ = m.Enqueue(in)
			m.Start()
			if mode == "member" {
				s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && strings.Contains(s.Message, "Raw combat log uploaded") })
				if !s.Enabled || s.IsOfficer || !strings.Contains(s.Message, "does not allow") {
					t.Fatal(s)
				}
			} else {
				time.Sleep(40 * time.Millisecond)
				f.mu.Lock()
				calls := len(f.calls)
				f.mu.Unlock()
				if calls != 0 {
					t.Fatal("network while " + mode)
				}
			}
		})
	}
}
