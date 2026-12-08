package browse

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// ActivityCache retains only activity facts, never detailed fights. Initialize
// one per serial multi-format build, with unchanged fights and configuration.
// Values are read-only; a nil cache keeps standalone Encode calls uncached.
type ActivityCache map[string]map[string]model.Opt

func (cache ActivityCache) measure(f model.Fight, c cfg.Config, measure func(model.Fight, cfg.Config) (map[string]model.Opt, error)) (map[string]model.Opt, error) {
	if active, ok := cache[f.ID]; ok {
		return active, nil
	}
	active, err := measure(f, c)
	if err == nil && cache != nil {
		cache[f.ID] = active
	}
	return active, err
}
