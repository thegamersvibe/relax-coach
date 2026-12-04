package browse

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"strings"
	"testing"
)

func TestPositionsExtensionExactDecimals(t *testing.T) {
	in := sample(t)
	var r Registry
	err := r.Register(extension("positions", ExtraObject{FightID: in.Result.Fights[0].ID, Value: object{
		"kind": "positions", "unit": result.FixedDecimal{Value: 5, Scale: 10},
		"origin": []any{result.FixedDecimal{Value: -125, Scale: 100}, result.FixedDecimal{Value: 1, Scale: 100}},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(p.Parts[2].JSON)
	if !strings.Contains(raw, `"unit":0.5`) || !strings.Contains(raw, `"origin":[-1.25,0.01]`) {
		t.Fatal("fractional extension unavailable", raw)
	}
}
