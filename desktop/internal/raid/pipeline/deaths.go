package pipeline

import (
	"slices"
	"sort"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// DeathView is one death row of the page.
type DeathView struct {
	Time, Fight, Player, KilledBy, Cause, Filter, Confidence, Suggestion, OwnerKind string
	Owners                                                                          []string
	Evidence                                                                        []int64
	// The killing hit and the player's max health from the log's advanced
	// block; not serialized. Zero when the log does not carry them.
	killAmount, killMaxHP int64
	// fightID is the death's fight (not serialized): a death in a pull left
	// out of the scores is not counted.
	fightID string
	// timeMs is the death's log time (not serialized): the card's death
	// sentence (COMPILED D32).
	timeMs int64
}

// WipeView is one wipe of the page.
type WipeView struct {
	HasFirst                bool
	Number                  int
	Fight, Window, Duration string
	First                   DeathView
	Following               []DeathView
	fightID                 string // not serialized; joins E4's dropped pulls
}

// DeathRows are a fight's death rows for display.
func DeathRows(f model.Fight, deaths []model.Death, c cfg.Config) []DeathView {
	events := append([]model.Event{}, f.Events...)
	sort.SliceStable(events, func(i, j int) bool { return events[i].TimeMs < events[j].TimeMs })
	ordered := f
	ordered.Events = events
	spirit, open := cfg.PriestDeaths(ordered)
	used := map[int]bool{}
	out := []DeathView{}
	for _, d := range deaths {
		v := DeathView{fightID: f.ID, Time: time.UnixMilli(d.TimeMs).UTC().Format("15:04:05.000"), Fight: f.Name, Player: d.Player.Name, KilledBy: "unknown", Cause: d.Cause, Filter: "other", Confidence: d.Confidence, Suggestion: d.SuggestedCause, OwnerKind: d.OwnerKind, Owners: d.Owners, Evidence: d.Evidence, timeMs: d.TimeMs}
		if !f.Boss {
			v.Fight = "trash"
		}
		if d.Cause == model.CauseUnresolved || d.Cause == "" {
			v.Cause = "unknown"
			v.Filter = "unknown"
		}
		if d.Cause == model.CauseAvoidable {
			v.Filter = "avoidable"
		}
		end := -1
		for i, e := range events {
			if used[i] || !e.IsDeath() && !open[i] || e.Dst.ID != d.Player.ID {
				continue
			}
			if e.TimeMs == d.TimeMs {
				end = i
				if open[i] {
					end = i + 1 // the killing hit is the death itself
				}
			} else if j, ok := spirit[i]; ok && j >= 0 && events[j].TimeMs == d.TimeMs {
				end = j + 1 // his death stands at the hit that killed him
			} else {
				continue
			}
			used[i] = true
			break
		}
		for i := end - 1; i >= 0; i-- {
			e := events[i]
			if e.TimeMs < d.TimeMs-c.Scoring.Death.WindowMs {
				break
			}
			if e.Dst.ID != d.Player.ID {
				continue
			}
			if e.IsDeath() {
				break
			}
			if e.Kind != model.Damage || e.Stream == model.SwingSource {
				continue
			}
			v.KilledBy = e.SpellName
			v.killAmount, v.killMaxHP = 0, 0
			if e.Amount.Present {
				v.killAmount = e.Amount.V
			}
			if e.InfoUnit == d.Player.ID && e.HPMax.Present {
				v.killMaxHP = e.HPMax.V
			}
			if e.Stream == model.SwingLanded {
				v.KilledBy = "melee"
			}
			if v.KilledBy == "" {
				v.KilledBy = e.Src.Name
			}
			if v.KilledBy == "" {
				v.KilledBy = "unknown"
			}
			// A missing inferred role is not evidence that the player is a
			// non-tank. Keep unknown/trash deaths unknown, even with a unit hint.
			role := f.Roles[d.Player.ID]
			if f.Boss && d.Cause == model.CauseUnresolved && d.SuggestedCause == "" && (role == "dps" || role == "healer") && e.Stream == model.SwingLanded && slices.Contains(f.BossUnits, e.Src.ID) {
				v.Cause = "aggro: puller or tank"
			}
			break
		}
		out = append(out, v)
	}
	return out
}
