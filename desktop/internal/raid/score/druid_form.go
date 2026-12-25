package score

import (
	"math/big"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// 1.9.12 bear lookup (SPEC-1.9.12-bear-lookup B1-B5). The feral talent tree
// has a single spec id, so a bear tank and a cat are both DRUID.feral. On a
// boss kill such a player's outside cell is picked from his form time on the
// pull: DRUID.bear on a bear pull, DRUID.feral on a cat pull, none ("") when
// the form is unclear, never the cat cell. Every other spec keeps f.Specs.

const feralSpec = "DRUID.feral"

type druidFormState uint8

const (
	formUnknown druidFormState = iota
	formNone
	formBear
	formCat
)

// druidFormResult is one pull's form time for one druid and the B3 decision.
type druidFormResult struct {
	bearMs, catMs, unknownMs int64
	profile                  string // "DRUID.bear", "DRUID.feral" or "" (unclear)
	// bearSpans are the pull's bear time as [from, to) ms, back-fill
	// included; the last one ends one ms past the pull end (1.9.11 R2).
	bearSpans [][2]int64
}

func (r druidFormResult) counts(into map[string]int64) {
	into["druid_form_bear_ms"] = r.bearMs
	into["druid_form_cat_ms"] = r.catMs
	into["druid_form_unknown_ms"] = r.unknownMs
	if r.profile == "" {
		into["druid_form_unclear"] = 1
	}
}

// druidForm returns the pull's form result for a DRUID.feral player on a boss
// kill when a snapshot is loaded; false for everyone else, whose lookup and
// evidence stay exactly as before.
func druidForm(f model.Fight, id string, c cfg.Config) (druidFormResult, bool) {
	if !f.Boss || f.Success != model.Some(1) || f.Specs[id] != feralSpec || c.Forever == nil {
		return druidFormResult{}, false
	}
	return druidFormTimeline(f, id, c), true
}

// lookupProfile is the outside-cell profile for id on f (B4).
func lookupProfile(f model.Fight, id string, form druidFormResult, isDruid bool) string {
	if !isDruid {
		return f.Specs[id]
	}
	return form.profile
}

func formOfAura(forms *cfg.DruidForms, id int64) druidFormState {
	switch {
	case slices.Contains(forms.Bear.Auras, id):
		return formBear
	case slices.Contains(forms.Cat.Auras, id):
		return formCat
	}
	return formUnknown
}

func formOfAbility(forms *cfg.DruidForms, id int64) druidFormState {
	switch {
	case slices.Contains(forms.Bear.Abilities, id):
		return formBear
	case slices.Contains(forms.Cat.Abilities, id):
		return formCat
	}
	return formUnknown
}

// druidFormTimeline walks the pull's ordered events for id (B1) and decides
// (B3). Window: [StartMs, StartMs+DurationMs]. Form auras on the player
// (Dst) move the state; on the first one while the state is unknown,
// [start, t) is back-filled as X for Removed X (he was in X at the pull) and
// as none for Applied X. A form-only cast by the player (Src, matched by id)
// back-fills an unknown state as its form and marks the pull a conflict when
// a known state differs. Whatever is still unknown at the end stays unknown.
func druidFormTimeline(f model.Fight, id string, c cfg.Config) druidFormResult {
	forms, policy := c.Specs.DruidForms, c.Scoring.DruidForm
	if !f.DurationMs.Present || f.DurationMs.V <= 0 {
		return druidFormResult{}
	}
	start, end := f.StartMs, f.StartMs+f.DurationMs.V
	var spent [4]int64
	state, last, conflict := formUnknown, start, false
	var bear [][2]int64
	clip := func(t int64) int64 { return min(max(t, start), end) }
	move := func(t int64, fill druidFormState) {
		// Log order (FU1): a line stamped before the last one counts at
		// the last stamp, so the time between keeps the old form.
		t = max(clip(t), last)
		if t > last {
			spent[fill] += t - last
			if fill == formBear {
				bear = append(bear, [2]int64{last, t})
			}
			last = t
		}
	}
	if forms != nil {
		for _, e := range f.Events {
			if e.TimeMs > end {
				continue // log order, not time order: a later line can be in the window
			}
			switch {
			case (e.Kind == model.AuraApplied || e.Kind == model.AuraRemoved) && e.Dst.ID == id:
				x := formOfAura(forms, e.SpellID)
				if x == formUnknown {
					continue
				}
				if e.Kind == model.AuraRemoved && state != formUnknown && state != x {
					continue // the shift's Applied came first: he is in the new form
				}
				fill := state
				if state == formUnknown {
					fill = formNone
					if e.Kind == model.AuraRemoved {
						fill = x
					}
				}
				move(e.TimeMs, fill)
				state = formNone
				if e.Kind == model.AuraApplied {
					state = x
				}
			case e.Kind == model.CastSuccess && e.Src.ID == id:
				x := formOfAbility(forms, e.SpellID)
				if x == formUnknown {
					continue
				}
				if state == formUnknown {
					move(e.TimeMs, x)
					state = x
				} else if state != x {
					conflict = true
				}
			}
		}
	}
	move(end, state)
	if n := len(bear); n > 0 && bear[n-1][1] == end {
		bear[n-1][1] = end + 1 // a hit at the pull's last ms is inside
	}
	r := druidFormResult{bearMs: spent[formBear], catMs: spent[formCat], bearSpans: bear}
	r.unknownMs = f.DurationMs.V - r.bearMs - r.catMs
	if forms == nil || policy == nil || conflict {
		return r
	}
	formed := r.bearMs + r.catMs
	if formed == 0 || new(big.Rat).SetFrac64(formed, f.DurationMs.V).Cmp(decimal(policy.MinFormShare)) < 0 {
		return r
	}
	bearShare := new(big.Rat).SetFrac64(r.bearMs, formed)
	dominant := decimal(policy.DominantShare)
	switch {
	case bearShare.Cmp(dominant) >= 0:
		r.profile = "DRUID.bear"
	case bearShare.Cmp(sub(integer(1), dominant)) <= 0:
		r.profile = feralSpec
	}
	return r
}
