package score

import (
	"math/big"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// NightContributing lists the fights of a player's night role that carry the
// night score, with each fight's weight as scored (the kind's weight, the
// short-pull factor, and the farm-wipe cap). It is the score's own selection
// (night.go include and result): a fight that measured parts but not its
// role's core part is left out unless no fight of the role measured that
// part, and a fight with no score adds nothing. capped reports whether the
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
	farm := FarmWipes(runKind, fights, c)
	var t nightTotals
	for _, fs := range night.Fights {
		if fs.Role == role {
			t.include(byID[fs.FightID], fs, integer(0), farm[fs.FightID], runKind, c)
		}
	}
	coreless := t.rankReason(role, c) != ""
	scale := farmScale(&t.boss.weight, &t.farm.weight, c)
	if coreless {
		scale = farmScale(&t.allBoss.weight, &t.allFarm.weight, c)
	}
	weights = map[string]*big.Rat{}
	for _, fs := range night.Fights {
		if fs.Role != role || !fs.Tenths.Present || fs.UnrankedReason != "" && !coreless {
			continue
		}
		f := byID[fs.FightID]
		w := fightWeight(f, fs, farm[f.ID], runKind, c)
		if farm[f.ID] {
			w = mul(w, scale)
			capped = capped || scale.Cmp(integer(1)) < 0
		}
		weights[fs.FightID] = w
	}
	return weights, capped
}
