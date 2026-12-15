package score

import (
	"math/big"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// NightContributing lists the fights of a player's night role that carry the
// night score, with each fight's weight as scored (the kind's weight, the
// short-pull factor, and the farm-wipe cap). It reads the score's own
// contributing-fight set (night.go countedRole): a fight that measured parts
// but not its role's core part is left out unless no fight of the role
// measured that part, and a fight with no score adds nothing. capped reports whether the
// farm-wipe cap scaled the farm wipes down. runKind and c are read as given
// (the run kind and config the night was scored with). Display only: it
// never scores.
func NightContributing(runKind model.RunKind, fights []model.Fight, night model.NightScore, role string, c cfg.Config) (weights map[string]*big.Rat, capped bool) {
	if role == "" {
		return nil, false
	}
	byID := map[string]model.Fight{}
	for _, f := range fights {
		byID[f.ID] = f
	}
	set := countedRole(runKind, fights, byID, night, role, c)
	weights = map[string]*big.Rat{}
	for _, cf := range set.Fights {
		if !cf.Score.Tenths.Present {
			continue // a fight with no score adds nothing
		}
		weights[cf.Score.FightID] = cf.Weight
		capped = capped || cf.Farm && set.FarmScale.Cmp(integer(1)) < 0
	}
	return weights, capped
}
