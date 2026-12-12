package death

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// CarrierHit is one landed hit of a carrier mechanic's damage ids on a fight
// player (red stub: not built yet).
type CarrierHit struct {
	Index               int
	Victim              string
	Own                 bool
	Carrier             string
	AfterGrace, Charged bool
}

// CarrierHits is a red stub: no hit is attributed yet.
func CarrierHits(events []model.Event, m cfg.Mechanic, players map[string]bool, owners map[string]string) []CarrierHit {
	return nil
}
