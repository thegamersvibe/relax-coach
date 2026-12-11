package raidworker

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// Review r6 item 2: two independent sessions, each a kill of encounter
// 700001 with one death, the second 5 min after the first's header with
// another logging player (no player in common) and another boss spawn. The
// first has no exit, so the second's header and zone line read like a
// /reload. Concatenated, they keep the night IDs each has read alone, and
// the pipeline builds both nights. Control: with the first's exit the same.
func TestIndependentSessionsKeepTheirNights(t *testing.T) {
	for _, exit := range []bool{false, true} {
		t.Run(fmt.Sprint("exit=", exit), func(t *testing.T) {
			base := tailDeathLog(t, true)
			e := zoneExitLine(t, base, "Synthetic Town")
			a := bytes.TrimSuffix(base, e)
			if exit {
				a = append(append([]byte{}, a...), shiftedLog(t, e, -338*time.Second)...)
			}
			b := shiftedLog(t, base, 5*time.Minute)
			b = bytes.ReplaceAll(b, []byte("Player-999-FA001ABC"), []byte("Player-999-FA002ABC"))
			b = bytes.ReplaceAll(b, []byte("SampleA-TestRealm"), []byte("SampleB-OtherRealm"))
			b = bytes.ReplaceAll(b, []byte("Creature-0-0-0-0-700001-00000001"), []byte("Creature-0-0-0-9-700001-00000002"))
			var alone []string
			for _, s := range [][]byte{a, b} {
				rr, err := Analyze(context.Background(), bytes.NewReader(s), rules(t))
				if err != nil || len(rr) != 1 {
					t.Fatalf("fixture: runs=%d err=%v", len(rr), err)
				}
				alone = append(alone, rr[0].NightID)
			}
			raw := bytes.Join([][]byte{a, b}, nil)
			rr, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, r := range rr {
				ids = append(ids, r.NightID)
			}
			nights, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
			if err != nil || len(nights) != 2 || !slices.Equal(ids, alone) {
				t.Fatalf("combined=%v pipeline nights=%d err=%v want each session's night as read alone %v", ids, len(nights), err, alone)
			}
		})
	}
}
