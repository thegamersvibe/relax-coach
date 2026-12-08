package score

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// HealingCreditEndMs is the last moment a fight credits healing and shield
// absorbs: healing stops when combat ends, not at a boss death (owner ruling,
// scoring 1.7.0). A boss fight ends at its ENCOUNTER_END line when the log has
// it; without one, and for trash (which never holds an ENCOUNTER_END line), at
// the fight's own end, EndMs. A heal or absorb row at this time is credited, a
// later row is not, so the tail fights keeps after ENCOUNTER_END (for deaths
// and the span) credits nothing. Multi-boss encounters keep crediting after the
// first boss dies. Every healing/absorb consumer (role and external healer
// output, the browse pack totals) uses this one function; damage keeps its own
// windows.
func HealingCreditEndMs(f model.Fight) int64 {
	for _, e := range f.Events {
		if e.Kind == model.EncounterEnd {
			return e.TimeMs
		}
	}
	return f.EndMs
}
