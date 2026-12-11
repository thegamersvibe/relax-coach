package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func TestTrimmedNightRequiresExactlyOneRun(t *testing.T) {
	runs, err := Analyze(context.Background(), bytes.NewReader(syntheticLog(t, true, false)), rules(t))
	if err != nil || len(runs) != 1 {
		t.Fatal(err)
	}
	if err := trimmedNightEquivalent(runs[0], runs); err != nil {
		t.Fatal("control", err)
	}
	if err := trimmedNightEquivalent(runs[0], append(runs, runs[0])); err != ErrNightIdentity {
		t.Fatal("multiple scored nights admitted", err)
	}
}

func TestTrimEquivalenceChecksEveryCanonicalField(t *testing.T) {
	runs, err := Analyze(context.Background(), bytes.NewReader(preludePetLog(t)), rules(t))
	if err != nil || len(runs) != 1 {
		t.Fatal(err)
	}
	original := runs[0]
	var doc map[string]any
	decoder := json.NewDecoder(bytes.NewReader(original.Night.Bytes))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	mutations := 0
	check := func() {
		t.Helper()
		candidate := original
		candidate.Night.Bytes, err = json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		err = trimmedNightEquivalent(original, []Analysis{candidate})
		var difference *trimDifference
		if !errors.As(err, &difference) || !validDifferenceField(difference.Field) {
			t.Fatalf("whole-document mutation escaped named guard: %v", err)
		}
		mutations++
	}
	// Mutate values, empty containers, and each map's key membership separately.
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for key := range x {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				old := x[key]
				if key == "contentHash" || key == "sourceLog" {
					continue
				}
				x[key] = "changed synthetic value"
				check()
				x[key] = old
				delete(x, key)
				check()
				x[key] = old
				walk(old)
			}
		case []any:
			for i, old := range x {
				x[i] = "changed synthetic value"
				check()
				x[i] = old
				walk(old)
			}
		}
	}
	walk(doc)
	if mutations < 100 {
		t.Fatal("insufficient whole-document exercise", mutations)
	}
	doc["contentHash"], doc["sourceLog"] = "new digest", map[string]any{"sha256": "new raw identity", "bytes": 123}
	candidate := original
	candidate.Night.Bytes, _ = json.Marshal(doc)
	if err := trimmedNightEquivalent(original, []Analysis{candidate}); err != nil {
		t.Fatal("allowed byte-identity differences refused", err)
	}
	t.Logf("canonical field mutations refused=%d", mutations)
}

func TestResumeRequiresExactRebuiltHash(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	c := mergeConfig(t, f)
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	wrong := sum([]byte("different output intent"))
	st.pending[wrong] = publication{NightID: f.night}
	if err = st.save(); err != nil {
		t.Fatal(err)
	}
	var s Summary
	err = newClient(c, testToken).mergePublication(context.Background(), c, st, f.night, &s, wrong, false)
	if err != ErrChanged || f.starts != 0 || f.puts != 0 || s.Merged != 0 {
		t.Fatal("rebuilt different bytes allocated under resumed intent", err)
	}
	st, err = openState(c.StateDir)
	if err != nil || len(st.pending) != 1 || st.pending[wrong].NightID != f.night {
		t.Fatal("mismatching rebuild rewrote journal", err)
	}
}

func TestGoodMergeClearsPersistedFailure(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	c := mergeConfig(t, f)
	st, err := openState(c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	failure, err := st.failNight(f.night, ErrMembership, nil)
	if err != nil {
		t.Fatal(err)
	}
	failure.NextRetry = time.Now().Add(-time.Second)
	st.failures[f.night] = failure
	if err = st.saveFailures(); err != nil {
		t.Fatal(err)
	}
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 {
		t.Fatal("merge control failed", err)
	}
	st, err = openState(c.StateDir)
	if err != nil || len(st.failures) != 0 {
		t.Fatal("successful waiting night retained failure (pruning cannot mask clear)", err)
	}
}

func TestStateRejectsUnknownFailureReason(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	st, err := openState(dir)
	if err != nil {
		t.Fatal(err)
	}
	id := sum([]byte("synthetic state night"))
	st.failures[id] = NightFailure{NightID: id, Reason: "arbitrary external text", Attempts: 1, NextRetry: time.Now().Add(time.Minute)}
	if err = st.saveFailures(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "failures.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = openState(dir); err != ErrLocal {
		t.Fatal("unknown failure reason admitted", err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "failures.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("invalid-state read rewrote evidence")
	}
}

func TestPendingErrorRequiresConflictStatus(t *testing.T) {
	for _, code := range []string{"parts_pending", "object_missing"} {
		for _, status := range []int{400, 404, 409, 500, 503} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(map[string]string{"error": code})
			}))
			cl := newClient(configFor(t, srv.URL), testToken)
			err := cl.call(context.Background(), "upload", map[string]string{"action": "finish"}, nil)
			srv.Close()
			want := ErrProtocol
			if status == 409 {
				want = errPartsPending
			}
			if status >= 500 {
				want = ErrRetry
			}
			if err != want {
				t.Fatalf("%s status=%d got=%v want=%v", code, status, err, want)
			}
		}
	}
}
