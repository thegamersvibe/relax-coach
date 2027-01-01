package cfg_test

import (
	"maps"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func markedHit(at, hp int64, m model.Again) model.Event {
	e := hitEvent(at, 900, "a")
	e.InfoUnit, e.HP, e.HPMax, e.Again = "a", model.Some(hp), model.Some(1000), m
	return e
}

func markedDeath(at int64, m model.Again) model.Event {
	return model.Event{TimeMs: at, Kind: model.UnitDied, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0), Again: m}
}

// What the run remembers of a priest goes before what the pull shows.
func TestPriestDeathsReadsTheRunsMarks(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name, class, spec string
		events            []model.Event
		late              map[int]int
		open              map[int]bool
	}{
		{"line ends his spirit", "PRIEST", "", []model.Event{markedDeath(9000, model.InSpirit)}, map[int]int{0: -1}, nil},
		{"by his spec", "", "PRIEST.holy", []model.Event{markedDeath(9000, model.InSpirit)}, map[int]int{0: -1}, nil},
		{"another class", "MAGE", "", []model.Event{markedDeath(9000, model.InSpirit)}, nil, nil},
		{"another mark", "PRIEST", "", []model.Event{markedDeath(9000, model.NoLife|model.SpiritOnly)}, nil, nil},
		{"the mark goes before a hit in the pull", "PRIEST", "", []model.Event{markedHit(10000, 0, 0), markedDeath(20000, model.InSpirit)}, map[int]int{1: -1}, nil},
		{"clock stepped back", "PRIEST", "", []model.Event{markedDeath(9000, model.InSpirit), markedHit(8000, 500, 0)}, map[int]int{0: -1}, nil},
		{"open hit", "PRIEST", "", []model.Event{markedHit(35000, 0, 0)}, nil, map[int]bool{0: true}},
		{"hit on a corpse", "PRIEST", "", []model.Event{markedHit(35000, 0, model.Corpse)}, nil, nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			f := model.Fight{StartMs: 1000, EndMs: 40000, DurationMs: model.Some(39000), Events: x.events,
				Classes: map[string]string{"a": x.class}, Specs: map[string]string{"a": x.spec}}
			late, open := cfg.PriestDeaths(f)
			if !maps.Equal(late, x.late) || !maps.Equal(open, x.open) {
				t.Errorf("late %v open %v, want %v %v", late, open, x.late, x.open)
			}
		})
	}
}

// Issue 274: his hit is open when his spirit could last past the pull's end.
// The END's own stamp bounds the pull, not a length it carries past it.
func TestOpenHitEndsAtTheEndsStamp(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		end, duration, hit int64
		open               bool
	}{
		{61000, 60000, 45500, true},
		{61000, 60000, 45499, false},
		{61000, 61000, 45500, true},
		{61000, 61000, 45499, false},
		{61000, 50000, 45499, true}, // a shorter length still ends the pull
		{61000, 50000, 35499, false},
		{0, 60000, 45500, true}, // no stamp
		{0, 60000, 45499, false},
	} {
		f := model.Fight{Boss: true, StartMs: 1000, EndMs: x.end, DurationMs: model.Some(x.duration), Events: []model.Event{markedHit(x.hit, 0, 0)}, Classes: map[string]string{"a": "PRIEST"}}
		if _, open := cfg.PriestDeaths(f); open[0] != x.open {
			t.Errorf("end %d, length %d, hit %d: open %v, want %v", x.end, x.duration, x.hit, open[0], x.open)
		}
	}
}

// OpenKills asks before the classes are known: everybody reads as a priest,
// and the fight it is given keeps its own.
func TestOpenKillsReadsEverybodyAsAPriest(t *testing.T) {
	t.Parallel()
	f := model.Fight{StartMs: 1000, EndMs: 40000, DurationMs: model.Some(39000), Classes: map[string]string{"a": "MAGE"}, Specs: map[string]string{"a": "MAGE.frost"}}
	for _, x := range []struct {
		name   string
		events []model.Event
		want   map[string]int64
	}{
		{"none", []model.Event{markedHit(30000, 1, 0)}, nil},
		{"open", []model.Event{markedHit(30000, 0, 0)}, map[string]int64{"a": 30000}},
		{"closed by his line", []model.Event{markedHit(30000, 0, 0), markedDeath(30010, 0)}, nil},
		{"the last of two", []model.Event{markedHit(26000, 0, 0), {TimeMs: 27000, Kind: model.Resurrect, Dst: model.Actor{ID: "a"}}, markedHit(30000, 0, 0)}, map[string]int64{"a": 30000}},
	} {
		f.Events = x.events
		if got := cfg.OpenKills(f); !maps.Equal(got, x.want) {
			t.Errorf("%s: %v, want %v", x.name, got, x.want)
		}
	}
	if f.Classes["a"] != "MAGE" || len(f.Specs) != 1 || f.Priests != nil {
		t.Error("the fight's classes changed")
	}
}

// The run says who is a priest; a pull's own classes speak only without a run.
func TestPriestIsTheRunsWord(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		name, class string
		priests     map[string]bool
		want        bool
	}{
		{"no run, priest", "PRIEST", nil, true},
		{"no run, mage", "MAGE", nil, false},
		{"run, class not known in this pull", "", map[string]bool{"a": true}, true},
		{"run, the prep report alone says priest", "PRIEST", map[string]bool{}, false},
	} {
		f := model.Fight{StartMs: 1000, EndMs: 40000, DurationMs: model.Some(39000), Events: []model.Event{markedHit(35000, 0, 0)},
			Classes: map[string]string{"a": x.class}, Priests: x.priests}
		if _, open := cfg.PriestDeaths(f); open[0] != x.want {
			t.Errorf("%s: open %v, want %v", x.name, open[0], x.want)
		}
	}
}

func TestUnproven(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		mark         model.Again
		mage, priest bool
	}{
		{0, false, false},
		{model.NoLife, true, true},
		{model.SpiritOnly, false, true},
		{model.NoLife | model.InSpirit, true, false}, // for a priest the line ends his spirit
		{model.SpiritOnly | model.InSpirit, false, false},
		{model.InSpirit, false, false},
	} {
		for class, want := range map[string]bool{"MAGE": x.mage, "": x.mage, "PRIEST": x.priest} {
			f := model.Fight{Classes: map[string]string{"a": class}}
			if got := cfg.Unproven(f, markedDeath(1, x.mark)); got != want {
				t.Errorf("marks %04b, class %q: %v, want %v", x.mark, class, got, want)
			}
		}
		if cfg.Unproven(model.Fight{}, markedHit(1, 0, x.mark)) {
			t.Errorf("marks %04b: a hit is no death", x.mark)
		}
	}
}
