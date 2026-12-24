package death

import (
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func init() { Register(4, lostBoss) }

func lostBoss(c *context) verdict {
	killing := bossMelee(c)
	if killing == nil || pulledAggro(c).cause != "" {
		return verdict{}
	}
	evidence := []int64{} // boss swings on the victim, not on his corpse (c.view.corpse, cfg.CorpseHits)
	for i := c.start; i <= c.end; i++ {
		e := c.view.events[i]
		if damage(e) && e.Stream == model.SwingLanded && slices.Contains(c.view.f.BossUnits, e.Src.ID) && e.Dst.ID == c.victim.ID && !c.view.corpse[i] {
			evidence = append(evidence, e.TimeMs)
			if len(evidence) > 10 {
				evidence = evidence[1:]
			}
		}
	}
	// An unresolved aggro recap is a terminal fallback, not proof of a cause.
	unknown := verdict{cause: Unresolved, owner: model.OwnerUndecided, evidence: evidence, terminal: true}
	turn := lethalTurn(c, killing.Src.ID)
	at := c.view.events[turn].TimeMs
	holder := ""
	for i := turn - 1; i >= 0; i-- {
		e := c.view.events[i]
		if melee(e) && e.Src.ID == killing.Src.ID && !c.view.corpse[i] { // a swing on a corpse holds no boss (cfg.CorpseHits)
			if e.TimeMs > at || at-e.TimeMs > c.params.WindowMs {
				return unknown
			}
			holder = e.Dst.ID
			break
		}
	}
	if c.params.LostBossGapMs == nil || c.view.f.Roles[holder] != "tank" || !c.view.aliveBefore(holder, turn) || threatReset(c, turn) {
		return unknown
	}
	var last model.Opt
	for i, e := range c.view.events[:c.end+1] {
		// The holder's damage at the turn millisecond counts as engagement;
		// no later timestamp (or line after this death) repairs the gap.
		if e.TimeMs > at {
			continue
		}
		// The time he was dead is no gap: it starts again at his revival.
		if slices.Contains(c.view.revive[i], holder) {
			last = model.Some(e.TimeMs)
		}
		if damage(e) && e.Dst.ID == killing.Src.ID && c.view.owner(e.Src.ID) == holder {
			last = model.Some(e.TimeMs)
		}
	}
	if !last.Present || at-last.V > *c.params.LostBossGapMs {
		return verdict{cause: TankLostBoss, owner: model.OwnerPlayer, owners: []string{c.view.players[holder].Name}, evidence: evidence}
	}
	return unknown
}

// lethalTurn is the boss's turn that killed the victim: his first landed
// swing after the boss's last melee on a tank in the window. When the boss
// went back to a tank after an earlier visit, that visit is not the turn
// that killed him; a boss bouncing between non-tanks keeps the first turn.
// The scan starts at the killing hit: boss lines logged after it (before the
// death line) cannot make a later turn. Misses before it stay eligible.
// The killing hit is the boss's landed swing on the victim, so the turn is
// set before any other target is read.
func lethalTurn(c *context, bossID string) int {
	first := killingRun(c, bossID)
	turn := -1
	for i := killingHit(c); i > first; i-- {
		e := c.view.events[i]
		if !melee(e) || e.Src.ID != bossID || c.view.corpse[i] { // a corpse is no target (cfg.CorpseHits)
			continue
		}
		if e.Dst.ID == c.victim.ID {
			turn = i
		} else if c.view.f.Roles[e.Dst.ID] == "tank" {
			return turn
		}
	}
	return first
}

// killingHit is the event index of the victim's last damage in the window,
// the hit candidates reads as the killing blow.
func killingHit(c *context) int {
	for i := c.end; i > c.start; i-- {
		if e := c.view.events[i]; damage(e) && e.Dst.ID == c.victim.ID {
			return i
		}
	}
	return c.start
}

// threatReset: one of the encounter's threat-reset spells (any event of its
// id, as the aggro measure reads it) at most threat_reset_ms before the
// boss's turn, in log order up to the turn. The boss dropped its threat, so
// the turn is not the tank's lost boss.
func threatReset(c *context, turn int) bool {
	if len(c.threatReset) == 0 || c.threatResetMs == nil {
		return false
	}
	at := c.view.events[turn].TimeMs
	for _, e := range c.view.events[:turn+1] {
		if e.SpellID != 0 && slices.Contains(c.threatReset, e.SpellID) && at-e.TimeMs <= *c.threatResetMs {
			return true
		}
	}
	return false
}
