package raidrules

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"io/fs"
)

// Auras constructs the display-only writer from this release's embedded
// candidates. The upload composition opts in with registry.Register(writer).
// Nothing in the prep or score pipeline reads these candidates.
//
// The pull-snapshot id set takes the catalogue of the EMBEDDED prep rules
// (cfg.LoadFS on the embedded files alone: no baseline file, no hosted
// revision), so the same app version writes the same buff rows for the same
// night on every PC, whichever hosted rules revision scored it.
func Auras() (browse.Auras, error) {
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		return browse.Auras{}, err
	}
	config, err := browse.LoadAuraConfig(root)
	if err != nil {
		return browse.Auras{}, err
	}
	rules, err := cfg.LoadFS(root)
	if err != nil {
		return browse.Auras{}, err
	}
	config.Catalogue = rules.PrepRules.Catalogue
	return browse.NewAuras(config)
}
