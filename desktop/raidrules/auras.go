package raidrules

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"io/fs"
)

// Auras constructs the display-only writer from this release's embedded
// candidates. The upload composition opts in with registry.Register(writer).
// Nothing in the prep or score pipeline reads these candidates.
func Auras() (browse.Auras, error) {
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		return browse.Auras{}, err
	}
	config, err := browse.LoadAuraConfig(root)
	if err != nil {
		return browse.Auras{}, err
	}
	return browse.NewAuras(config)
}
