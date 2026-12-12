package pipeline

import (
	"bytes"
	"strings"
	"testing"
)

// #163 (c): a night id is not proof the night is publishable. Two players who
// share one name with different player ids: the find pass names the night,
// but the night file refuses it ("missing or duplicate roster identity"), so
// the worker, which runs the same encoder, would never publish it. The find
// pass marks such a night with the night file's own refusal.
func TestNightIDsMarkANightTheNightFileRefuses(t *testing.T) {
	raw := syntheticNightLog(t, 0, []pullSpec{{555, 700001, 40, 1000, true, true}})
	dup := bytes.ReplaceAll(raw, []byte(nightPlayerB.Name), []byte(nightPlayerA.Name))
	if bytes.Equal(dup, raw) {
		t.Fatal("control: the second player's name is not in the log")
	}
	if got := declaredByNightFiles(t, dup); len(got) != 0 {
		t.Fatalf("control: the full scoring path wrote a night file for a duplicate roster name: %+v", got)
	}
	refs, err := NightIDs(bytes.NewReader(dup), testConfig(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 {
		t.Fatalf("find pass refs %d, want the one night marked", len(refs))
	}
	if !strings.Contains(refs[0].Refused, "duplicate roster identity") {
		t.Fatalf("find pass did not mark the night the night file refuses: %q", refs[0].Refused)
	}
}

// Every night the night file publishes is unmarked: the check never refuses a
// night the full path writes.
func TestNightIDsNeverMarkAPublishedNight(t *testing.T) {
	for name, raw := range nightLogCases(t) {
		refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range refs {
			if r.Refused != "" {
				t.Errorf("%s: published night marked %q", name, r.Refused)
			}
		}
	}
}
