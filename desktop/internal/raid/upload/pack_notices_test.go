package upload

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestPackRefusalNoticesNameThePackProblem(t *testing.T) {
	for _, tc := range []struct {
		code, notice string
		status       int
	}{
		{"invalid_pack", "pack manifest", 400},
		{"pack_format_unavailable", "pack format", 503},
		{"not_found", "pack is no longer available", 404},
		{"forbidden", "officer permission", 403},
		{"revision_mismatch", "revision mismatch", 409},
		{"upload_conflict", "different pack", 409},
	} {
		t.Run(tc.code, func(t *testing.T) {
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { reply(w, tc.status, map[string]string{"error": tc.code}) })
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			err := c.UploadPack(context.Background(), syntheticPack(t, 1))
			if err == nil || !strings.Contains(packFailureText(err), tc.notice) {
				t.Fatal("pack refusal is not specific", err)
			}
		})
	}
}
