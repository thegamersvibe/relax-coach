package fights

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestA02BossEligibility(t *testing.T) {
	first := model.Actor{ID: "Creature-0-0-0-0-31-a", Name: "Ivory Warden", Flags: 0xa48}
	second := model.Actor{ID: "Vehicle-0-0-0-0-31-b", Name: "Cobalt Warden", Flags: 0xa48}
	hit := func(src, dst model.Actor, hp int64) model.Event {
		e := mt.At(1010).Src(src).Dst(dst).Damage(1, -1).Build()
		e.InfoUnit, e.HPMax = dst.ID, model.Some(hp)
		return e
	}
	rule := func(int64) []CreatureSelector { return []CreatureSelector{{ID: 31}} }
	for _, tc := range []struct {
		name  string
		flags uint32
		owned bool
	}{
		{"friendly", 0x10, false}, {"player controlled", 0x140, false}, {"guardian", 0x2040, false}, {"pet", 0x1040, false}, {"owner only", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := model.Actor{ID: "Creature-0-0-0-0-31-c", Name: "Glass Double", Flags: tc.flags}
			bare := model.Actor{ID: fake.ID}
			outsider := mt.Creature("Timber Golem", 32)
			mc := alia
			mc.Flags = 0x1240
			es := []model.Event{hit(alia, first, 500), hit(alia, second, 500), hit(alia, fake, 800), hit(alia, mc, 900), hit(outsider, giant, 999), {Kind: model.AuraApplied, Dst: bare}}
			if tc.owned {
				es = append(es, model.Event{Kind: model.Summon, Src: alia, Dst: fake})
			}
			for range 2 {
				for _, mode := range []string{"fallback", "boss", "melee"} {
					p := params()
					want := []string{first.ID}
					var melee []string
					switch mode {
					case "boss":
						p.BossUnits = rule
						want = []string{first.ID, second.ID}
					case "melee":
						p.MeleeUnits = rule
						want = nil
						melee = []string{first.ID, second.ID}
					}
					events := boss(7, 1000)
					events = append(events[:3:3], append(slices.Clone(es), events[4])...)
					f := only(t, build(t, events, p)).Fights[0]
					if !slices.Equal(f.BossUnits, want) || !slices.Equal(f.MeleeUnits, melee) {
						t.Errorf("%s: boss=%v melee=%v want %v %v", mode, f.BossUnits, f.MeleeUnits, want, melee)
					}
				}
				slices.Reverse(es)
			}
		})
	}
}

// The type bit arrives after the pull has been released. The compact
// first pass must repair its pick, not just the detailed timeline.
func TestA02LateGuardianReselectsBoss(t *testing.T) {
	guard := mt.Creature("Tin Echo", 39)
	guard.Flags = 0x40
	es := boss(7, 1000)
	es[3].InfoUnit, es[3].HPMax = giant.ID, model.Some(400)
	hit := mt.At(1010).Src(alia).Dst(guard).Damage(1, -1).Build()
	hit.InfoUnit, hit.HPMax = guard.ID, model.Some(900)
	guard.Flags = 0x2040
	es = append(es[:4], hit, mt.At(1020).Src(giant).Dst(bram).Damage(3, -1).Landed().Build(), es[4], model.Event{TimeMs: 60000}, model.Event{TimeMs: 60001, Src: guard})
	check := func(where string, f model.Fight) {
		if !slices.Contains(f.Unowned, guard.ID) || !slices.Equal(f.BossUnits, []string{giant.ID}) {
			t.Errorf("%s: unowned=%v boss=%v", where, f.Unowned, f.BossUnits)
		}
	}
	p := params()
	check("detail", only(t, build(t, es, p)).Fights[0])
	p.DetailsFor = nil
	check("index", only(t, build(t, es, p)).Fights[0])
	seen := false
	_, err := Stream(strings.NewReader("invented"), func(_ io.Reader, emit func(model.Event)) error {
		for _, e := range es {
			emit(e)
		}
		return nil
	}, params(), func(sf StreamedFight) error {
		if sf.Fight.Boss {
			seen = true
			check("callback", sf.Fight)
		}
		return nil
	})
	if err != nil || !seen {
		t.Fatalf("stream err=%v seen=%t", err, seen)
	}
}
