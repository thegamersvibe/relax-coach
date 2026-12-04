package death

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"testing"
)

func TestRecapsReuseLifeWindowAndLastTen(t *testing.T) {
	p := mt.Player("Sample-One")
	f := model.Fight{ID: "synthetic", Players: []model.Actor{p}}
	f.Events = append(f.Events, mt.At(10).Dst(p).Damage(1, -1).Build(), mt.At(11).Dst(p).Died(0).Build())
	for i := int64(12); i < 30; i++ {
		f.Events = append(f.Events, mt.At(i).Dst(p).Damage(i, -1).Build())
	}
	f.Events = append(f.Events, mt.At(30).Dst(p).Damage(99, -1).Build(), mt.At(30).Dst(p).Died(0).Build(), mt.At(30).Dst(p).Damage(100, -1).Build())
	got := Recaps(f, 100)
	if len(got) != 2 || len(got[1].Events) != 10 || got[1].Events[0].TimeMs != 21 || got[1].Events[9].Amount.V != 99 {
		t.Fatalf("recaps: %+v", got)
	}
	if got[1].PlayerID != p.ID || got[1].TimeMs != 30 {
		t.Fatal("identity lost")
	}
	narrow := Recaps(f, 2)
	if len(narrow[1].Events) != 3 {
		t.Fatal("window ignored")
	}
	if len(Recaps(f, 0)) != 0 {
		t.Fatal("invalid window admitted")
	}
}
