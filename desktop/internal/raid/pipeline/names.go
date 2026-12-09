package pipeline

import (
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// NoBossNightName retains the pre-rule page name without creating a night
// identity or uploadable File. Its matching JSON may exist from an older app.
func NoBossNightName(run fights.Run) string {
	if len(run.Fights) == 0 {
		return ""
	}
	start := run.Fights[0].StartMs
	for _, f := range run.Fights[1:] {
		if f.StartMs < start {
			start = f.StartMs
		}
	}
	prefix := "night"
	if run.Kind == model.RunDungeon {
		prefix = "dungeon"
	}
	empty := sha256.Sum256(nil)
	return fmt.Sprintf("%s-%s-%x.json", prefix, time.UnixMilli(start).UTC().Format("20060102"), empty[:4])
}
