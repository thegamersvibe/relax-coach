package raidworker

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// #163 (c): the app's find pass marks a night exactly when the worker cannot
// score the log. Two players sharing one name: the worker's Encode refuses the
// night and Analyze fails the whole log, so upload-only must not queue any of
// it; the find pass says so through NightRef.Refused.
func TestWorkerRefusesTheLogTheFindPassMarks(t *testing.T) {
	c := rules(t)
	raw := syntheticLog(t, true, true, false)
	// A second player id under the member's name casts in the first pull.
	var dup []byte
	added := false
	for _, l := range bytes.SplitAfter(raw, []byte("\n")) {
		dup = append(dup, l...)
		if !added && bytes.Contains(l, []byte("SPELL_CAST_SUCCESS")) {
			dup = append(dup, bytes.ReplaceAll(l, []byte("Player-999-FA001ABC"), []byte("Player-999-FA009ABC"))...)
			added = true
		}
	}
	if !added {
		t.Fatal("control: no member cast to copy")
	}
	if _, err := Analyze(context.Background(), bytes.NewReader(raw), c); err != nil {
		t.Fatalf("control: worker refused the clean log: %v", err)
	}
	if _, err := Analyze(context.Background(), bytes.NewReader(dup), c); !errors.Is(err, ErrProtocol) {
		t.Fatalf("worker on a duplicate roster name: %v, want ErrProtocol", err)
	}
	refs, err := pipeline.NightIDs(bytes.NewReader(dup), c, pipeline.Options{})
	if err != nil || len(refs) == 0 {
		t.Fatalf("find pass: %d refs, %v", len(refs), err)
	}
	marked := false
	for _, r := range refs {
		marked = marked || strings.Contains(r.Refused, "duplicate roster identity")
	}
	if !marked {
		t.Fatal("find pass did not mark the log the worker refuses")
	}
	clean, err := pipeline.NightIDs(bytes.NewReader(raw), c, pipeline.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range clean {
		if r.Refused != "" {
			t.Fatalf("find pass marked a night the worker scores: %q", r.Refused)
		}
	}
}
