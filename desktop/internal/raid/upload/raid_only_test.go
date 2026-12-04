package upload

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func nightKind(t *testing.T, file NightFile, name, kind, id string) NightFile {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(file.Bytes, &body); err != nil {
		t.Fatal(err)
	}
	body["kind"] = kind
	body["nightId"] = id
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return NightFile{Name: name, Bytes: data}
}

func TestNonRaidNightAndRawMakeNoNetworkCalls(t *testing.T) {
	for _, tc := range []struct{ name, kind string }{
		{"dungeon-20260101-aaaaaaaa.json", "dungeon"},
		{"raid-20260101-aaaaaaaa.json", "dungeon"},
		{"dungeon-20260101-aaaaaaaa.json", "raid"},
		{"raid-20260101-aaaaaaaa.json", ""},
	} {
		t.Run(tc.name+"-"+tc.kind, func(t *testing.T) {
			in := rawInput(t, []byte("synthetic dungeon log\n"))
			in.Nights[0] = nightKind(t, in.Nights[0], tc.name, tc.kind, strings.Repeat("a", 64))
			var calls atomic.Int32
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				reply(w, 401, map[string]string{"error": "unauthorized"})
			})
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			if _, err := c.UploadNight(context.Background(), in.Nights[0]); err == nil {
				t.Error("non-raid night accepted")
			}
			if err := c.UploadRaw(context.Background(), in); err == nil {
				t.Error("raw accepted without a raid night")
			}
			m, err := NewManager(t.TempDir(), c)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err := m.Enqueue(in); err == nil || m.Status().Pending != 0 {
				t.Error("non-raid queued")
			}
			if calls.Load() != 0 {
				t.Fatalf("non-raid input caused %d network calls", calls.Load())
			}
		})
	}
}

func TestWriterNightBasenameUsesJSONKind(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		allowed    bool
	}{
		{"night-example.json", "raid", true}, {"raid-example.json", "raid", true},
		{"night-example.json", "dungeon", false}, {"night-example.json", "other", false}, {"random.json", "raid", false},
	} {
		t.Run(tc.name+tc.kind, func(t *testing.T) {
			f := &testTransport{linked: true}
			m, err := NewManager(t.TempDir(), f)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			in := rawInput(t, []byte("synthetic writer log\n"))
			in.Nights[0] = nightKind(t, in.Nights[0], tc.name, tc.kind, strings.Repeat("a", 64))
			err = m.Enqueue(in)
			if (err == nil) != tc.allowed {
				t.Fatalf("admission=%v allowed=%v", err, tc.allowed)
			}
			if !tc.allowed {
				if m.Status().Pending != 0 || f.seen() != "" {
					t.Fatal("refused file caused work")
				}
				return
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy })
			if f.seen() != "me,night,raw" {
				t.Fatal(f.seen())
			}
		})
	}
}

func TestDungeonSkippedByRunningManager(t *testing.T) {
	f := &testTransport{linked: true}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.Role == "member" && !s.Busy })
	before := f.seen() // the independent startup identity lookup has settled
	in := rawInput(t, []byte("synthetic dungeon log\n"))
	in.Nights[0] = nightKind(t, in.Nights[0], "dungeon-20260101-aaaaaaaa.json", "dungeon", strings.Repeat("a", 64))
	if err := m.Enqueue(in); err == nil {
		t.Error("dungeon was not skipped")
	}
	time.Sleep(30 * time.Millisecond)
	if m.Status().Pending != 0 || f.seen() != before {
		t.Fatalf("dungeon caused work: %+v calls=%s", m.Status(), f.seen())
	}
}

func TestMixedRaidDungeonInputUploadsOnlyRaid(t *testing.T) {
	in := rawInput(t, []byte("synthetic mixed log\n"))
	raid := nightKind(t, in.Nights[0], "raid-20260101-aaaaaaaa.json", "raid", strings.Repeat("a", 64))
	dungeon := nightKind(t, in.Nights[0], "dungeon-20260101-cccccccc.json", "dungeon", strings.Repeat("c", 64))
	in.Nights = []NightFile{dungeon, raid}
	before, err := os.ReadFile(in.Path)
	if err != nil {
		t.Fatal(err)
	}
	c, f := newRawContract(t)
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	if err := c.UploadRaw(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if !f.complete || !reflect.DeepEqual(f.manifest.NightIDs, []string{strings.Repeat("a", 64)}) {
		t.Fatalf("manifest includes dungeon or raw incomplete: %+v", f.manifest)
	}
	transport := &testTransport{linked: true}
	m, err := NewManager(t.TempDir(), transport)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy })
	if transport.seen() != "me,night,raw" {
		t.Fatal("dungeon night reached transport: " + transport.seen())
	}
	after, err := os.ReadFile(in.Path)
	if err != nil || sum(before) != sum(after) {
		t.Fatal("source modified")
	}
}

func TestRestoredQueueDropsDungeonSnapshots(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(map[bool]string{false: "dungeon-only", true: "mixed"}[mixed], func(t *testing.T) {
			in := rawInput(t, []byte("synthetic restored log\n"))
			raid := nightKind(t, in.Nights[0], "raid-20260101-aaaaaaaa.json", "raid", strings.Repeat("a", 64))
			in.Nights = []NightFile{nightKind(t, raid, "dungeon-20260101-cccccccc.json", "dungeon", strings.Repeat("c", 64))}
			if mixed {
				in.Nights = append(in.Nights, raid)
			}
			dir := t.TempDir()
			data, _ := json.Marshal(uploadState{Jobs: []queued{{ID: "old-snapshot", Input: in}}})
			if err := privateWrite(dir, "upload-state.json", data); err != nil {
				t.Fatal(err)
			}
			f := &testTransport{linked: true}
			m, err := NewManager(dir, f)
			if err != nil {
				t.Fatal(err)
			}
			m.Close()
			data, err = os.ReadFile(filepath.Join(dir, "upload-state.json"))
			if err != nil {
				t.Fatal(err)
			}
			var state uploadState
			if err := json.Unmarshal(data, &state); err != nil {
				t.Fatal(err)
			}
			if !mixed && len(state.Jobs) != 0 {
				t.Fatal("restored dungeon job retained")
			}
			if mixed && (len(state.Jobs) != 1 || len(state.Jobs[0].Input.Nights) != 1 || state.Jobs[0].Input.Nights[0].Name != raid.Name) {
				t.Fatal("restored mixed job not filtered")
			}
			if f.seen() != "" {
				t.Fatal("restoring queue performed network work")
			}
		})
	}
}
