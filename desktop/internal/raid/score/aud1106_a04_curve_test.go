package score

import (
	"math"
	"math/big"
	"os"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestA04Effective(t *testing.T) {
	for _, tc := range []struct {
		amount, excess model.Opt
		want           int64
	}{
		{model.Opt{}, model.Some(1), 0}, {model.Some(-1), model.Some(-1), 0},
		{model.Some(100), model.Opt{}, 100}, {model.Some(100), model.Some(-1), 100},
		{model.Some(100), model.Some(0), 100}, {model.Some(100), model.Some(11), 89},
		{model.Some(100), model.Some(101), 0}, {model.Some(math.MinInt64), model.Some(math.MaxInt64), 0},
	} {
		if got := effective(tc.amount, tc.excess); got != tc.want {
			t.Errorf("%+v: %d", tc, got)
		}
	}
}

func TestA04RatioCurve(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadFS(os.DirFS("../../../../rules/raid"))
	if err != nil {
		t.Fatal(err)
	}
	ps := c.Scoring.RatioPoints
	// Walk the curve exactly, including both ends of each segment.
	prev := ratioPoints(integer(math.MinInt64), *c)
	if prev.Cmp(decimal(ps[0].Score)) != 0 {
		t.Fatal("low clamp", prev)
	}
	for i := 1; i < len(ps); i++ {
		lo, hi := ps[i-1], ps[i]
		for j := int64(0); j <= 100; j++ {
			blend := func(a, b float64) *big.Rat {
				return div(add(mul(integer(100-j), decimal(a)), mul(integer(j), decimal(b))), integer(100))
			}
			got := ratioPoints(blend(lo.Ratio, hi.Ratio), *c)
			if got.Cmp(prev) < 0 || got.Sign() < 0 || got.Cmp(integer(100)) > 0 || got.Cmp(blend(lo.Score, hi.Score)) != 0 {
				t.Fatalf("segment %d step %d: %s after %s", i, j, got, prev)
			}
			prev = got
		}
	}
	if ratioPoints(integer(math.MaxInt64), *c).Cmp(prev) != 0 {
		t.Fatal("high clamp")
	}
}
