package raidrules

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// The baseline cache's read limit is a copy of the download cap: a smaller
// copy would ignore a cache this app stored itself.
func TestBaselineCacheLimitIsTheDownloadCap(t *testing.T) {
	if hostedBaselineMaxBytes != upload.BaselineMaxBytes {
		t.Fatalf("baseline cache read limit %d, download cap %d", hostedBaselineMaxBytes, upload.BaselineMaxBytes)
	}
}
