package fights

import (
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// SpiritRule is what this package needs to know of a priest's death (package
// cfg, spirit.go). The zero value knows no spirit.
type SpiritRule struct {
	MaxMs      int64                                // the longest a spirit holds his death line back
	KillingHit func(model.Event) bool               // a hit that shows its target at 0 health
	OpenKills  func(f model.Fight) map[string]int64 // deaths of the pull that have no death line yet
}

const (
	// signMs: health, a cast, a swing or a buff sooner than this after the death line
	// can still belong to the life that just ended.
	signMs = 500
	// hitLineMs: an ordinary death line follows its hit within this.
	hitLineMs = int64(time.Second / time.Millisecond)
)

// life is a player's last death in the run and what the log showed of him
// since. A run's lines fill it; flush forgets it, so no death reaches the next
// raid (the worker reads that raid without this one).
type life struct {
	dead   bool
	lineMs int64 // his last death line
	diedMs int64 // that death: its killing hit when the line only ended a spirit
	pull   int
	over   bool // the line ended his spirit: health after it is a new life
	alive  bool // proven since
	seen   bool // health, a cast or a buff since, which a spirit shows too
	acted  bool // the same from a weak line, see sign

	hit    bool // a hit took him to 0 since that line
	hitMs  int64
	open   bool // an earlier pull counts openMs as his death; no line yet
	openMs int64
}

type lives map[string]*life

func (l lives) of(id string) *life {
	if l[id] == nil {
		l[id] = &life{}
	}
	return l[id]
}

// sign reads one line of the run for what it shows of the dead. A line held
// for a /reload's zone line is weak, as a cast he only started and his swing
// are: in a spirit's time none of them makes a later hit on the corpse a death.
func (l lives) sign(e model.Event, rule SpiritRule, held bool) {
	if s := l[e.Dst.ID]; s != nil && e.Kind == model.Resurrect {
		s.alive, s.open, s.hit = true, false, false
	}
	show := func(id string, weak bool) {
		s := l[id]
		if s == nil || !s.dead || e.TimeMs-s.lineMs < signMs {
			return
		}
		s.seen, s.acted = s.seen || !weak, s.acted || weak
		s.alive = s.alive || s.over || e.TimeMs-s.diedMs > rule.MaxMs
	}
	if e.HP.Present && e.HP.V > 0 {
		show(e.InfoUnit, held)
	}
	if e.Kind == model.CastSuccess {
		show(e.Src.ID, held)
	}
	// A log without advanced logging has no health: there a cast he only
	// started and his own swing can be all he shows.
	swing := e.Kind == model.Damage && e.Stream == model.SwingSource
	if e.Kind == model.CastStart || swing {
		show(e.Src.ID, true)
	}
	if e.Kind == model.AuraApplied && e.AuraType == "BUFF" {
		show(e.Dst.ID, held)
	}
}

// hit notes a hit, in the run's pull number pull, that shows a player at 0
// health, and marks it when an earlier pull left him dead.
func (l lives) hit(e *model.Event, pull int, rule SpiritRule) {
	if rule.KillingHit == nil || !player(e.Dst.ID) || !rule.KillingHit(*e) {
		return
	}
	s := l.of(e.Dst.ID)
	if s.open && e.TimeMs-s.openMs <= rule.MaxMs ||
		s.dead && s.pull != pull && !s.alive && (!s.seen || e.TimeMs-s.diedMs <= rule.MaxMs) {
		e.Again |= model.Corpse
	}
	s.hit, s.hitMs = true, e.TimeMs
}

// death notes a player's death line in the run's pull number pull and marks it
// when it may not be a death of its own.
func (l lives) death(e *model.Event, pull int, rule SpiritRule) {
	s, at := l.of(e.Dst.ID), e.TimeMs
	since := at - s.hitMs
	atHit := s.hit && since > -hitLineMs && since < hitLineMs
	next := life{dead: true, lineMs: at, diedMs: at, pull: pull}
	again := s.dead && !s.alive
	if s.hit && s.hitMs > s.lineMs+hitLineMs && (atHit || at-s.lineMs > rule.MaxMs && since >= 0 && since <= rule.MaxMs) {
		again = false // the hit that took him to 0 ended a new life
	}
	switch {
	case s.open && at >= s.openMs && at-s.openMs <= rule.MaxMs && !(atHit && s.hitMs > s.openMs+hitLineMs):
		e.Again |= model.InSpirit
		next.diedMs, next.over = s.openMs, true
	case again:
		if s.seen || s.acted {
			e.Again |= model.SpiritOnly
		} else {
			e.Again |= model.NoLife
		}
		if at >= s.diedMs && at-s.diedMs <= rule.MaxMs {
			e.Again |= model.InSpirit
			next.diedMs, next.over = s.diedMs, true
		}
	case s.hit && since >= hitLineMs && since <= rule.MaxMs:
		next.diedMs, next.over = s.hitMs, true
	}
	*s = next
}

// endPull keeps the deaths the pull counts at a hit, their line still missing.
func (l lives) endPull(f model.Fight, rule SpiritRule) {
	if rule.OpenKills == nil {
		return
	}
	for id, at := range rule.OpenKills(f) {
		if s := l[id]; s != nil && s.hit {
			s.open, s.openMs = true, at
		}
	}
}
