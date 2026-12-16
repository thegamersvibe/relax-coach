package raidworker

import (
	"context"
	"testing"
)

// #177: the fake's score/publish checks sourceSnapshot as the live site does
// (CONTRACT.md score_publish): a publish whose sourceSnapshot is missing or is
// not the one score/source issued for the lease is 409 sources_changed, with
// nothing stored. The request is otherwise the contract fixture with valid
// sourceResults, so the snapshot is the only reason to refuse; the control
// sends the issued value and is stored.
func TestFakeSiteRefusesMissingOrMismatchedSourceSnapshot(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false))
	z := withScore(f, 1)
	z.publishEnabled = true
	c, j := leaseScoreJob(t, f)
	issued := issuedSnapshot(t, c, j)
	results := reported(f.sources[0].Manifest.RawHash, "verified")
	ctx := context.Background()
	for name, snapshot := range map[string]*string{"missing": nil, "mismatched": ptr(digest([]byte("another snapshot")))} {
		body := contractPublish(t, j, issued, results)
		if snapshot == nil {
			delete(body, "sourceSnapshot")
		} else {
			body["sourceSnapshot"] = []byte(`"` + *snapshot + `"`)
		}
		if err := c.scoreRequest(ctx, "publish", body, nil, 1<<20); err != ErrChanged {
			t.Fatalf("%s sourceSnapshot: publish answered %v, want 409 sources_changed", name, err)
		}
		if len(z.publishBodies) != 0 || len(z.publishes) != 0 {
			t.Fatalf("%s sourceSnapshot: the fake recorded the refused publish", name)
		}
	}
	if err := c.scoreRequest(ctx, "publish", contractPublish(t, j, issued, results), nil, 1<<20); err != nil {
		t.Fatalf("control: publish with the issued sourceSnapshot answered %v", err)
	}
	if len(z.publishBodies) != 1 {
		t.Fatalf("control publish not recorded: %d bodies", len(z.publishBodies))
	}
}

func ptr(s string) *string { return &s }
