package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPackSnapshotSizeAndDigestBoundaries(t *testing.T) {
	in := queuedPackInput(t)
	data, err := json.Marshal(in.Nights[0].Packs[0])
	if err != nil {
		t.Fatal(err)
	}
	original := packLimits.Stored
	defer func() { packLimits.Stored = original }()
	// Scale only the independent disk envelope ceiling, retaining valid pack bytes.
	for _, delta := range []int64{0, -1} {
		m, err := NewManager(t.TempDir(), &packTransport{})
		if err != nil {
			t.Fatal(err)
		}
		next := RawInput{Nights: []NightFile{in.Nights[0]}}
		packLimits.Stored = int64(len(data)) + delta
		m.stagePacks(in, &next)
		if delta == -1 {
			if len(next.Nights[0].PackRefs) != 0 || next.Nights[0].PackError != ErrPackLimit.Error() {
				t.Fatal("over-limit snapshot staged", next.Nights[0].PackError)
			}
		} else {
			if len(next.Nights[0].PackRefs) != 1 {
				t.Fatal("exact-limit snapshot refused")
			}
			ref := next.Nights[0].PackRefs[0]
			if _, err = m.readPack(ref); err != nil {
				t.Fatal(err)
			}
			// Valid JSON with a changed byte must fail its content-addressed checkpoint.
			changed := bytes.Replace(data, []byte("NightID"), []byte("NightId"), 1)
			if bytes.Equal(changed, data) {
				t.Fatal("fixture not changed")
			}
			if err = os.WriteFile(filepath.Join(m.dir, "pack-"+ref.ID+".json"), changed, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = m.readPack(ref); !errors.Is(err, errPackInvalid) {
				t.Fatal("tampered snapshot accepted", err)
			}
		}
		m.Close()
	}
}

func TestPackCompressedSliceAndManifestBoundaries(t *testing.T) {
	t.Run("compressed-only-overflow", func(t *testing.T) {
		p := syntheticPack(t, 1)
		var b bytes.Buffer
		z, err := gzip.NewWriterLevel(&b, gzip.NoCompression)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = z.Write(bytes.Repeat([]byte("x"), int(packLimits.Slice))); err != nil {
			t.Fatal(err)
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		p.Parts[0].Gzip = b.Bytes()
		var m map[string]any
		if err = json.Unmarshal(p.Manifest, &m); err != nil {
			t.Fatal(err)
		}
		m["browse"] = Digest{SHA256: nightContentHash(b.Bytes()), Bytes: int64(b.Len())}
		m["totalBytes"] = b.Len() + len(p.Parts[1].Gzip)
		p.Manifest, _ = json.Marshal(m)
		if int64(b.Len()) <= packLimits.Slice {
			t.Fatal("fixture lacks compressed overflow")
		}
		if _, err = validatePack(p); !errors.Is(err, ErrPackLimit) {
			t.Fatal("compressed slice over limit accepted", err)
		}
	})
	for _, field := range []string{"digest", "legacy-extras"} {
		t.Run(field, func(t *testing.T) {
			p := syntheticPack(t, 1)
			if _, err := validatePack(p); err != nil {
				t.Fatal("control", err)
			}
			var m map[string]any
			_ = json.Unmarshal(p.Manifest, &m)
			if field == "digest" {
				m["browse"].(map[string]any)["sha256"] = strings.Repeat("e", 64)
			} else {
				m["extras"] = []any{}
			}
			p.Manifest, _ = json.Marshal(m)
			if _, err := validatePack(p); !errors.Is(err, errPackInvalid) {
				t.Fatal("invalid manifest accepted", field, err)
			}
		})
	}
}

func TestPackResumeAndFinishReplyBoundaries(t *testing.T) {
	for _, mode := range []string{"resume", "start-revision", "finish-revision", "unconfirmed-finish", "pending-last"} {
		t.Run(mode, func(t *testing.T) {
			p := syntheticPack(t, 1)
			var finishes []int
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				revision := strings.Repeat("b", 64)
				if strings.HasSuffix(r.URL.Path, "/start") {
					confirmed := []int{}
					if mode == "resume" {
						confirmed = []int{0}
					}
					uploads := []any{}
					for i, part := range p.Parts {
						state := "uploaded"
						if contains(confirmed, i) {
							state = "confirmed"
						}
						uploads = append(uploads, map[string]any{"part": i, "path": strings.TrimSuffix(part.Path, ".gz") + "-00000000-0000-4000-8000-000000000001.gz", "sha256": nightContentHash(part.Gzip), "bytes": len(part.Gzip), "state": state})
					}
					if mode == "start-revision" {
						revision = strings.Repeat("e", 64)
					}
					reply(w, 200, map[string]any{"revision": revision, "status": "pending", "confirmed": confirmed, "uploads": uploads})
					return
				}
				if !strings.HasSuffix(r.URL.Path, "/finish") {
					t.Error("unexpected PUT/control request")
					reply(w, 404, map[string]any{})
					return
				}
				var v struct{ Part int }
				if json.NewDecoder(r.Body).Decode(&v) != nil {
					t.Error("bad finish body")
				}
				finishes = append(finishes, v.Part)
				status := "pending"
				confirmed := []int{0}
				if v.Part == 1 {
					confirmed = []int{0, 1}
					status = "complete"
				}
				switch mode {
				case "finish-revision":
					revision = strings.Repeat("e", 64)
				case "unconfirmed-finish":
					if v.Part == 0 {
						confirmed = []int{}
					}
				case "pending-last":
					status = "pending"
				}
				reply(w, 200, map[string]any{"revision": revision, "status": status, "confirmed": confirmed})
			})
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			err := c.UploadPack(context.Background(), p)
			if mode == "resume" {
				if err != nil || !reflect.DeepEqual(finishes, []int{1}) {
					t.Fatal("confirmed part resent", finishes, err)
				}
			} else {
				if err == nil {
					t.Fatal("invalid response accepted", mode)
				}
				want := "unexpected_response"
				if mode == "pending-last" {
					want = "parts_pending"
				}
				var refusal *Refusal
				if !errors.As(err, &refusal) || refusal.Code != want {
					t.Fatal("wrong refusal", err)
				}
				if mode == "start-revision" && len(finishes) != 0 {
					t.Fatal("wrong revision reached finish")
				}
				if mode == "unconfirmed-finish" && len(finishes) != 1 {
					t.Fatal("missing confirmation did not stop transfer")
				}
			}
		})
	}
}

func TestPackDoneCheckpointSurvivesRawRetry(t *testing.T) {
	f := &rawPendingPackTransport{revisionTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true}}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(queuedPackInput(t)); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "pack") })
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Count(f.seen(), "raw") == 2 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.packCalls != 1 {
		t.Fatal("accepted pack resent", f.packCalls)
	}
}

func TestPackOnlyRetryIgnoresChangedSourceQuietTime(t *testing.T) {
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 503, Code: "unavailable"}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in := queuedPackInput(t)
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "pack") })
	if err = os.Chtimes(in.Path, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	due := m.state.Jobs[0].RetryAfter
	m.now = func() time.Time { return due }
	m.mu.Unlock()
	f.mu.Lock()
	f.packErr = nil
	f.mu.Unlock()
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if got := f.seen(); got != "night,raw,pack,pack" {
		t.Fatal("pack-only work revisited source", got)
	}
}

type packObserverTransport struct {
	packTransport
	before func(PackInput) error
}

func (f *packObserverTransport) UploadPack(ctx context.Context, p PackInput) error {
	if f.before != nil {
		if err := f.before(p); err != nil {
			return err
		}
	}
	return f.packTransport.UploadPack(ctx, p)
}

func TestPackFormatCheckpointPrecedesAttempt(t *testing.T) {
	f := &packObserverTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true}}
	dir := t.TempDir()
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in := formatInput(t)
	f.before = func(p PackInput) error {
		s, _ := readFormatState(t, dir)
		if len(s.Jobs) != 1 || s.Jobs[0].PackFormats[nightKey(in.Nights[0])] != 2 {
			t.Error("first format not checkpointed before attempt")
		}
		return nil
	}
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.packCalls != 1 {
		t.Fatal("attempt not exercised")
	}
}

func TestPackFormatFallbackQuietAndLegacyTerminal(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprint(legacy), func(t *testing.T) {
			f := &packObserverTransport{packTransport: packTransport{testTransport: testTransport{linked: true}, officer: true}}
			m, err := NewManager(t.TempDir(), f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			var formats []int
			f.before = func(p PackInput) error {
				var manifest packManifest
				_ = json.Unmarshal(p.Manifest, &manifest)
				formats = append(formats, manifest.FormatVersion)
				if len(formats) > 2 {
					return errors.New("synthetic loop bound")
				}
				if manifest.FormatVersion == 2 || legacy {
					return &packFormatRefusal{error: &Refusal{Status: 409, Code: "pack_format_unavailable"}}
				}
				if m.Status().PackMessage != "" {
					t.Error("fallback emitted user notice", m.Status().PackMessage)
				}
				return nil
			}
			in := formatInput(t)
			if legacy {
				in.Nights[0].Packs = in.Nights[0].Packs[:1]
			}
			if err = m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			m.Close()
			want := []int{2, 1}
			if legacy {
				want = []int{1}
			}
			if !reflect.DeepEqual(formats, want) {
				t.Fatal("fallback attempts", formats, want)
			}
		})
	}
}

func TestPackMemoHitsDoNotRenewExpiry(t *testing.T) {
	m, err := NewManager(t.TempDir(), &packTransport{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	deadline := now.Add(time.Hour)
	m.now = func() time.Time { return now }
	m.state.PackFormatOneUntil = map[string]time.Time{"": deadline}
	n := NightFile{PackRefs: []PackRef{{Format: 1}, {Format: 2}}}
	if m.packFormat(&queued{}, n) != 1 || m.state.PackFormatOneUntil[""] != deadline {
		t.Fatal("memo hit moved deadline")
	}
	now = deadline
	if m.packFormat(&queued{}, n) != 2 {
		t.Fatal("memo remained active at expiry")
	}
}

func TestPackPinnedLegacyAndNightFormats(t *testing.T) {
	m, err := NewManager(t.TempDir(), &packTransport{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	n := NightFile{Bytes: []byte("synthetic"), PackRefs: []PackRef{{Format: 1}, {Format: 2}}}
	for _, tc := range []struct{ legacy, night, want int }{{1, 0, 1}, {2, 1, 1}, {1, 2, 2}} {
		t.Run(fmt.Sprintf("%d-%d", tc.legacy, tc.night), func(t *testing.T) {
			j := queued{PackFormat: tc.legacy, PackFormats: map[string]int{nightKey(n): tc.night}}
			if got := m.packFormat(&j, n); got != tc.want {
				t.Fatal("attempted format lost", got, tc.want)
			}
		})
	}
}
