package result

import (
	"bytes"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// With coverage detail on, the night writer publishes only the scorer's
// closed reason list; any other text is refused before a file exists.
func TestUnrankedReasonClosedListAtWriter(t *testing.T) {
	unranked := func(in Input) Input {
		for i := range in.Scores {
			in.Scores[i].Rank = model.Opt{}
		}
		return in
	}
	for _, reason := range model.UnrankedReasons() {
		in := unranked(syntheticNight(t))
		in.IncludeCoverageDetail = true
		in.Scores[0].UnrankedReason = reason
		file, err := Encode(in)
		if err != nil || !bytes.Contains(file.Bytes, []byte(`"unrankedReason":"`+reason+`"`)) {
			t.Fatalf("known reason %q refused or dropped: %v", reason, err)
		}
	}
	for _, reason := range []string{"bad", "Role varies", "role varies ", strings.Repeat("x", 300), "Alia-Stone-PvP-EU is lone", "core part not measured: armor"} {
		in := unranked(syntheticNight(t))
		in.IncludeCoverageDetail = true
		in.Scores[0].UnrankedReason = reason
		if file, err := Encode(in); err == nil || len(file.Bytes) != 0 {
			t.Fatalf("unknown reason %q published", reason)
		}
		// Not written with the flag off or for a dungeon run, so not judged there.
		in.IncludeCoverageDetail = false
		if file, err := Encode(in); err != nil || bytes.Contains(file.Bytes, []byte("unrankedReason")) {
			t.Fatalf("flag off: %v", err)
		}
		in.IncludeCoverageDetail, in.Kind = true, model.RunDungeon
		if file, err := Encode(in); err != nil || bytes.Contains(file.Bytes, []byte("unrankedReason")) {
			t.Fatalf("dungeon run: %v", err)
		}
	}
}

// A ranked row has no reason: even a known reason on a ranked row is refused
// by the opted-in night writer. The same row unranked is written.
func TestUnrankedReasonRefusedOnRankedRowAtWriter(t *testing.T) {
	for _, reason := range model.UnrankedReasons() {
		in := syntheticNight(t)
		i := -1
		for j, s := range in.Scores {
			if s.Rank.Present {
				i = j
				break
			}
		}
		if i < 0 {
			t.Fatal("fixture has no ranked row")
		}
		in.IncludeCoverageDetail = true
		in.Scores[i].UnrankedReason = reason
		if file, err := Encode(in); err == nil || len(file.Bytes) != 0 {
			t.Fatalf("ranked row with reason %q published", reason)
		}
		// Not written with the flag off, so not judged there.
		in.IncludeCoverageDetail = false
		if file, err := Encode(in); err != nil || bytes.Contains(file.Bytes, []byte("unrankedReason")) {
			t.Fatalf("flag off: %v", err)
		}
		in.IncludeCoverageDetail = true
		in.Scores[i].Rank = model.Opt{}
		if file, err := Encode(in); err != nil || !bytes.Contains(file.Bytes, []byte(`"unrankedReason":"`+reason+`"`)) {
			t.Fatalf("unranked row with reason %q refused or dropped: %v", reason, err)
		}
	}
}
