package raidworker

import (
	"bytes"
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// The app's find pass names the same nights the worker scores: the worker's
// analysis ids (through result.Encode) equal pipeline.NightIDs for the same log.
func TestWorkerNightIDsEqualTheAppFindPass(t *testing.T) {
	c := rules(t)
	logs := map[string][]byte{
		"damage, extra boss":    syntheticLog(t, true, true, false),
		"later damage":          syntheticLog(t, false, true, true),
		"shifted":               shiftedLog(t, syntheticLog(t, true, true, true), 2*time.Second),
		"damage, no extra boss": syntheticLog(t, true, false, true),
	}
	checked := 0
	for name, raw := range logs {
		runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		worker := []string{}
		for _, a := range runs {
			if a.NightID != "" {
				worker = append(worker, a.NightID)
			}
		}
		refs, err := pipeline.NightIDs(bytes.NewReader(raw), c, pipeline.Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		app := []string{}
		for _, r := range refs {
			app = append(app, r.ID)
		}
		sort.Strings(worker)
		sort.Strings(app)
		if !reflect.DeepEqual(worker, app) {
			t.Errorf("%s: worker %d ids, app %d ids, or they differ", name, len(worker), len(app))
		}
		checked += len(app)
	}
	if checked < 3 {
		t.Fatalf("only %d nights compared", checked)
	}
}
