package browse

import (
	"sync"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

var parseShippedRules = sync.OnceValues(func() (*cfg.Config, error) {
	return cfg.Load("../../../../rules/raid")
})

// shippedRules parses the unchanged shipped rules once per test binary; every
// caller still owns a detached Snapshot, so test-local edits cannot leak into
// another case.
func shippedRules() (*cfg.Config, error) {
	c, err := parseShippedRules()
	if err != nil {
		return nil, err
	}
	own := c.Snapshot()
	return &own, nil
}
