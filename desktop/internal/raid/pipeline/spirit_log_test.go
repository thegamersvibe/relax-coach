package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// spiritLine is one line on the priest: a hit leaving hp of max health (no
// health data when max is negative), his death line, or a resurrection.
type spiritLine struct {
	at, hp, max int64
	kind        string // "hit", "died" or "rez"
}

// spiritLog is one 60 s raid wipe; times are after the pull. The healer is a
// priest, or a mage.
func spiritLog(t *testing.T, priest bool, lines []spiritLine) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	pair := func(a, b model.Actor) []fixture.Field { return append(fixture.Actor(a), fixture.Actor(b)...) }
	boss := model.Actor{ID: "Creature-0-0-0-0-250300-00000031", Name: "Invented Unit", Flags: 0xa48}
	hit := func(ms int64, src, dst model.Actor, hp, max int64, spell bool) {
		event, f := "SWING_DAMAGE_LANDED", pair(src, dst)
		if spell {
			event, f = "SPELL_DAMAGE", append(f, fixture.Number(900401), fixture.Text("Invented Bolt"), "0x1")
		}
		info := model.Event{InfoUnit: dst.ID}
		if max >= 0 {
			info.HP, info.HPMax = model.Some(hp), model.Some(max)
		} else {
			info = model.Event{}
		}
		f = append(f, fixture.Advanced(info)...)
		for _, n := range []int64{100, 100, -1, 1, 0, 0, 0, 0, 0, 0} {
			f = append(f, fixture.Number(n))
		}
		if spell {
			f = append(f, "ST")
		}
		line(ms, event, f...)
	}
	cast := func(ms int64, a model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(pair(a, model.Actor{}), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Summit"), "242")
	line(1000, "ENCOUNTER_START", "3486", fixture.Text("Invented Encounter"), "242", "20", "2981")
	cast(1500, multiTankA, 20569)
	class := int64(10917)
	if !priest {
		class = 10202
	}
	cast(1500, multiRelief, class)
	cast(1500, multiDps, 75)
	hit(2000, multiDps, boss, 800000, 900000, true)
	for ms := int64(2100); ms < 2700; ms += 100 {
		hit(ms, boss, multiTankA, 5000, 6000, false)
	}
	ended := false
	end := func() {
		ended = true
		line(61000, "ENCOUNTER_END", "3486", fixture.Text("Invented Encounter"), "242", "20", "0", "60000")
	}
	for _, l := range lines {
		if l.at > 60000 && !ended {
			end()
		}
		switch l.kind {
		case "hit":
			hit(1000+l.at, boss, multiRelief, l.hp, l.max, true)
		case "died":
			line(1000+l.at, "UNIT_DIED", append(pair(model.Actor{}, multiRelief), "0")...)
		case "rez":
			line(1000+l.at, "SPELL_RESURRECT", append(pair(multiDps, multiRelief), fixture.Number(20484), fixture.Text("Invented Rebirth"), "0x8")...)
		}
	}
	if !ended {
		end()
	}
	line(500000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// A priest dies at the hit that kills him, whether his spirit's death line
// comes late, early, after the pull or never (scoring 1.14.0, case 2).
func TestSpiritDeathsFromTheLog(t *testing.T) {
	kill := func(at int64) spiritLine { return spiritLine{at, 0, 5000, "hit"} }
	alive := func(at int64) spiritLine { return spiritLine{at, 5000, 5000, "hit"} }
	died := func(at int64) spiritLine { return spiritLine{at: at, kind: "died"} }
	rez := func(at int64) spiritLine { return spiritLine{at: at, kind: "rez"} }
	for _, tc := range []struct {
		name  string
		mage  bool
		lines []spiritLine
		want  []int64
	}{
		{"line after 15 s", false, []spiritLine{kill(20000), alive(25000), died(35000)}, []int64{20000}},
		{"line after 3 s", false, []spiritLine{kill(20000), alive(21000), died(23000)}, []int64{20000}},
		{"line after 0.999 s", false, []spiritLine{kill(20000), died(20999)}, []int64{20999}},
		{"line after 1 s", false, []spiritLine{kill(20000), died(21000)}, []int64{20000}},
		{"pull ends first", false, []spiritLine{kill(50000), alive(52000)}, []int64{50000}},
		{"line after the pull", false, []spiritLine{kill(50000), alive(52000), died(65000)}, []int64{50000}},
		{"revived before a line", false, []spiritLine{kill(20000), alive(22000), rez(25000), alive(26000)}, []int64{20000}},
		{"revived, then dead again", false, []spiritLine{kill(20000), rez(25000), alive(26000), kill(40000), died(40020)}, []int64{20000, 40020}},
		{"no spirit", false, []spiritLine{kill(20000), died(20020)}, []int64{20020}},
		{"at 0 health, no death near", false, []spiritLine{kill(20000), alive(40000)}, nil},
		{"another class, 15 s", true, []spiritLine{kill(20000), alive(25000), died(35000)}, []int64{35000}},
		{"another class, no line", true, []spiritLine{kill(50000)}, nil},
		// 0 of 0 health says nothing about him: he died at 25 s.
		{"0 of 0 health", false, []spiritLine{{10000, 0, 0, "hit"}, alive(15000), {25000, 0, -1, "hit"}, died(25000)}, []int64{25000}},
		{"0 of 0 health at the end", false, []spiritLine{{55000, 0, 0, "hit"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, night := listedNight(t, spiritLog(t, !tc.mage, tc.lines), testConfig(t))
			p := night["players"].(map[string]any)[multiRelief.Name].(map[string]any)
			if want := map[bool]string{false: "PRIEST", true: "MAGE"}[tc.mage]; p["class"] != want {
				t.Fatalf("fixture: class %v, want %s", p["class"], want)
			}
			var got []int64
			for _, d := range p["deaths"].([]any) {
				got = append(got, int64(d.(map[string]any)["atMs"].(float64)))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("deaths at %v, want %v", got, tc.want)
			}
		})
	}
}

// One death stays one: a hit on the dead priest adds none, and a line after
// the pull takes none away.
func TestOneSpiritDeathFromTheLog(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []spiritLine
		want  int64
	}{
		{"hit when dead, then revived", []spiritLine{{10000, 0, 5000, "hit"}, {at: 10001, kind: "died"}, {11000, 0, 5000, "hit"}, {at: 13000, kind: "rez"}, {13100, 5000, 5000, "hit"}}, 10001},
		{"hit when dead, pull ends", []spiritLine{{50000, 0, 5000, "hit"}, {at: 50001, kind: "died"}, {51000, 0, 5000, "hit"}}, 50001},
		{"line after the pull", []spiritLine{{45000, 0, 5000, "hit"}, {45500, 5000, 5000, "hit"}, {60900, 5000, 5000, "hit"}}, 45000},
	} {
		_, night := listedNight(t, spiritLog(t, true, tc.lines), testConfig(t))
		deaths := night["players"].(map[string]any)[multiRelief.Name].(map[string]any)["deaths"].([]any)
		if len(deaths) != 1 || int64(deaths[0].(map[string]any)["atMs"].(float64)) != tc.want {
			t.Errorf("%s: %v, want one death at %d", tc.name, deaths, tc.want)
		}
	}
}

// Back without a resurrection line after his spirit ended, and killed again
// soon: both deaths are listed, each at its killing hit.
func TestSecondSpiritDeathFromTheLog(t *testing.T) {
	lines := []spiritLine{{20000, 0, 5000, "hit"}, {21000, 5000, 5000, "hit"}, {at: 35000, kind: "died"}, {38000, 2100, 5000, "hit"}, {49000, 100, 5000, "hit"}, {50000, 0, 5000, "hit"}}
	for name, more := range map[string][]spiritLine{"pull ends": nil, "second line": {{at: 55000, kind: "died"}}} {
		_, night := listedNight(t, spiritLog(t, true, append(slices.Clone(lines), more...)), testConfig(t))
		var got []int64
		for _, d := range night["players"].(map[string]any)[multiRelief.Name].(map[string]any)["deaths"].([]any) {
			got = append(got, int64(d.(map[string]any)["atMs"].(float64)))
		}
		if want := []int64{20000, 50000}; !slices.Equal(got, want) {
			t.Errorf("%s: deaths at %v, want %v", name, got, want)
		}
	}
}
