package score

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// NoRolePeer is the evidence count (1) on a role-relative part that does not
// apply on a pull because its comparison group is empty: no other player of
// the role on the pull to compare with (scoring 1.9.0, 1.9.11 C2). Such a
// part leaves the coverage denominator (share 0, the mechanism of an absent
// preparation measure): it is not a score of 0 and not missing. One peer or
// more keeps today's rule, including Provisional below min_baseline_players.
// An outside baseline cell that scores the part (output on a kill) makes it
// applicable. Raid runs only; a dungeon keeps its rule.
const NoRolePeer = "no_role_peer"

// hasRolePeer reports another player of v's role alive and observed on the
// pull. A peer whose own value is unknown still counts: the part is then not
// measurable (missing, as before), not without a peer. An off-tank (1.9.11
// R2) is not a dps peer: roleRatio leaves him out of the median too.
func hasRolePeer(v *playerView, all map[string]*playerView) bool {
	for _, p := range all {
		if p != v && p.role == v.role && p.aliveMs > 0 && p.observed && !p.offTank {
			return true
		}
	}
	return false
}

// withoutPeer marks an unmeasured role-relative part not applicable when the
// player, alive on a raid pull, has no other player of the role to compare
// with.
func withoutPeer(p partResult, v *playerView, all map[string]*playerView, raid bool) partResult {
	if !raid || p.Tenths.Present || p.NotBuilt || v.aliveMs <= 0 || hasRolePeer(v, all) {
		return p
	}
	p.share = integer(0)
	p.coverage, p.Coverage, p.Tenths = integer(0), 0, model.Opt{}
	p.Provisional, p.Baseline = false, ""
	p.Evidence.Counts[NoRolePeer] = 1
	return p
}
