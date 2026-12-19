package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Exercise the worker's three paths without a socket: no endpoint, no
// settings, and both a hosted baseline and an officer document.
func checkA05Worker(t *testing.T, file string, edit func(map[string]any)) {
	t.Helper()
	dir := rulesDirWithBaseline(t, fixtureBytes(t, "baseline-body.json"))
	path := filepath.Join(dir, file)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err = json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(d)
	}
	b, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status int
		body   []byte
	}{
		{404, nil}, {200, []byte(`{"rules":null,"baseline":null}`)}, {200, fixtureBytes(t, "response-both.json")},
	} {
		transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(bytes.NewReader(tc.body))}, nil
		})
		c := client{http: &http.Client{Transport: transport}, timeout: time.Minute, base: "https://unused.invalid"}
		got, _, _, err := c.readScoreConfig(context.Background(), Config{RulesDir: dir}, &state{dir: t.TempDir()})
		if edit == nil {
			if err != nil || got == nil {
				t.Fatalf("valid bundle: %v", err)
			}
		} else if err != ErrConfig || got != nil {
			t.Errorf("status %d, body length %d: want ErrConfig, got %v", tc.status, len(tc.body), err)
		}
	}
}

func TestA05WorkerUtility(t *testing.T) {
	checkA05Worker(t, "scoring.json", nil)
	for _, role := range []string{"healer", "tank", "dps"} {
		t.Run(role, func(t *testing.T) {
			checkA05Worker(t, "scoring.json", func(d map[string]any) {
				parts := d["core_parts"].(map[string]any)
				parts[role] = append(parts[role].([]any), "utility")
			})
		})
	}
	t.Run("generic", func(t *testing.T) {
		checkA05Worker(t, "scoring.json", func(d map[string]any) {
			d["measure_weights"].(map[string]any)["utility"] = map[string]int{"dispels": 100}
		})
	})
}
