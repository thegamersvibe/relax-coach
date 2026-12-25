package cfg_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestTalentNodesValidation(t *testing.T) {
	t.Parallel()
	const valid = `{"schema":1,"version":"1.0.0","source":"synthetic client data","build":"synthetic","derived":"synthetic","minimum_points":31,"trees":{"7":{"class":"WARRIOR","skillLineId":26,"tabs":[{"tab":"arms","groupId":1,"nodes":[11,12]},{"tab":"fury","groupId":2,"nodes":[13]},{"tab":"protection","groupId":3,"nodes":[14]}]}},"maxRanks":{"11":5,"12":5,"13":5,"14":5}}`
	for _, tc := range []struct{ name, old, replacement string }{
		{"duplicate node", "[11,12]", "[11,11]"},
		{"node in two tabs", "[13]", "[12]"},
		{"unknown class", "WARRIOR", "UNKNOWN"},
		{"unknown tab", "arms", "missing"},
		{"missing source", "synthetic client data", ""},
		{"invalid threshold", "31", "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyValidationData(t)
			if err := os.WriteFile(filepath.Join(dir, "talent-nodes.json"), []byte(strings.Replace(valid, tc.old, tc.replacement, 1)), 0600); err != nil {
				t.Fatal(err)
			}
			if c, err := cfg.Load(dir); err == nil || c != nil {
				t.Fatal("invalid talent nodes accepted")
			}
		})
	}
}
