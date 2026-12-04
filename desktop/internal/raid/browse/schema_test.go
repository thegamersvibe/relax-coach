package browse

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func activity(in *Input, value int64) {
	f := in.Result.Fights[0]
	p := f.Players[0]
	in.Result.Scores = []model.NightScore{{PlayerID: p.ID, Fights: []model.FightScore{{PlayerID: p.ID, FightID: f.ID, Parts: []model.Part{{Name: "activity", Tenths: model.Some(800), Coverage: 100, Baseline: "role", Evidence: model.Evidence{Text: "Synthetic activity", Counts: map[string]int64{"active_ms": value}}}}}}}}
}

func TestEncodedNumericRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		mutate      func(*Input)
	}{
		{"negative duration", "durationMs", func(in *Input) { in.Result.Fights[0].DurationMs = model.Some(-1) }},
		{"unsafe duration", "durationMs", func(in *Input) { in.Result.Fights[0].DurationMs = model.Some(maxSafe + 1) }},
		{"negative encounter", "encounterId", func(in *Input) { in.Result.Fights[0].EncounterID = -1 }},
		{"unsafe encounter", "encounterId", func(in *Input) { in.Result.Fights[0].EncounterID = maxSafe + 1 }},
		{"negative instance", "instanceId", func(in *Input) { in.Result.InstanceID = model.Some(-1) }},
		{"unsafe instance", "instanceId", func(in *Input) { in.Result.InstanceID = model.Some(maxSafe + 1) }},
		{"unsafe negative clock", "timeMs", func(in *Input) { in.Result.Fights[0].StartMs = -maxSafe - 1 }},
		{"unsafe positive clock", "endMs", func(in *Input) { in.Result.Fights[0].EndMs = maxSafe + 1 }},
		{"unsafe event clock", "event.timeMs", func(in *Input) { in.Result.Fights[0].Events[0].TimeMs = maxSafe + 1 }},
		{"unsafe event offset", "event.offsetMs", func(in *Input) {
			f := &in.Result.Fights[0]
			f.StartMs, f.EndMs = -maxSafe, -maxSafe+10000
			f.Events[0].TimeMs = 1
		}},
		{"unsafe spell", "spellId", func(in *Input) { in.Result.Fights[0].Events[0].SpellID = maxSafe + 1 }},
		{"negative heal amount on source stream", "amount", func(in *Input) {
			e := &in.Result.Fights[0].Events[0]
			e.Kind, e.Stream, e.Amount = model.Heal, model.SwingSource, model.Some(-1)
		}},
		{"negative amount", "amount", func(in *Input) { in.Result.Fights[0].Events[0].Amount = model.Some(-1) }},
		{"unsafe hp", "hp", func(in *Input) { in.Result.Fights[0].Events[0].HP = model.Some(maxSafe + 1) }},
		{"negative activity", "activeMs", func(in *Input) { activity(in, -1) }},
		{"unsafe activity", "activeMs", func(in *Input) { activity(in, maxSafe+1) }},
		{"negative group", "raid.size", func(in *Input) { in.Result.Fights[0].GroupSize = -1 }},
		{"unsafe group", "raid.size", func(in *Input) { in.Result.Fights[0].GroupSize = int(maxSafe + 1) }},
		{"unsafe relative start", "startMs", func(in *Input) {
			f := in.Result.Fights[0]
			f.StartMs, f.EndMs = -maxSafe, -maxSafe+10000
			f.Events = append([]model.Event(nil), f.Events...)
			f.Events[0].TimeMs = -maxSafe + 1000
			in.Result.Fights[0] = f
			f.ID = strings.Repeat("b", 64)
			f.StartMs, f.EndMs = 1, 10001
			f.Events = append([]model.Event(nil), f.Events...)
			f.Events[0].TimeMs = 1001
			in.Result.Fights = append(in.Result.Fights, f)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := sample(t)
			tc.mutate(&in)
			rebind(t, &in)
			p, err := Encode(in)
			if !errors.Is(err, ErrSchema) || !strings.Contains(err.Error(), tc.field) || !reflect.DeepEqual(p, Pack{}) {
				t.Fatalf("want named %s refusal and zero pack; error=%v parts=%d", tc.field, err, len(p.Parts))
			}
		})
	}
}
