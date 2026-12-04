package main

// Synthetic 40-player raid night generator for memory and equivalence tests.
// Deterministic, no real log data or identities. Output size is approximate:
// generation stops at the first fight boundary after the requested bytes.
import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

type syntheticNight struct {
	w       *bufio.Writer
	counted *countingWriter
	at      time.Time
	seed    uint64
	err     error
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += int64(n)
	return n, err
}

func (s *syntheticNight) rand(n uint64) uint64 {
	s.seed = s.seed*6364136223846793005 + 1442695040888963407
	return (s.seed >> 33) % n
}

func (s *syntheticNight) write(after time.Duration, event string, fields ...fixture.Field) {
	if s.err != nil {
		return
	}
	s.at = s.at.Add(after)
	s.err = fixture.Write(s.w, s.at, 3, event, fields...)
}

func (s *syntheticNight) bytes() int64 {
	return s.counted.n + int64(s.w.Buffered())
}

// writeSyntheticNight writes a raid night of roughly target bytes: 40 players
// (8 healers, 2 tanks, 30 dps, 6 hunters with pets), trash packs between
// bosses, boss kills and every third pull a wipe, deaths, heals, casts and
// advanced unit info. A 300-second pull is about 5 MiB of log. A positive
// longestSeconds makes the second boss pull that long (a worst-case fight).
func writeSyntheticNight(w io.Writer, target int64, bossSeconds, longestSeconds int) (int64, error) {
	counted := &countingWriter{w: w}
	s := &syntheticNight{w: bufio.NewWriterSize(counted, 1<<20), counted: counted, at: time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC), seed: 78}
	players := make([]model.Actor, 40)
	pets := make([]model.Actor, 6)
	for i := range players {
		flags := uint32(0x514)
		if i == 0 {
			flags = 0x511
		}
		players[i] = model.Actor{ID: fmt.Sprintf("Player-9999-%08X", i+1), Name: fmt.Sprintf("Synthetic%02d-Example", i+1), Flags: flags}
	}
	for i := range pets {
		pets[i] = model.Actor{ID: fmt.Sprintf("Pet-0-1-99-1-4242-%010X", i+1), Name: fmt.Sprintf("SyntheticPet%d", i+1), Flags: 0x1114}
	}
	healer := func(i int) bool { return i >= 2 && i < 10 }
	hunter := func(i int) int { return i - 34 } // players 34..39 own pets 0..5
	spell := func(id int64, name string) []fixture.Field {
		return []fixture.Field{fixture.Number(id), fixture.Text(name), "0x4"}
	}
	adv := func(unit model.Actor, owner string, hp, max int64) []fixture.Field {
		return fixture.Advanced(model.Event{InfoUnit: unit.ID, InfoOwnerID: owner, HP: model.Some(hp), HPMax: model.Some(max), Power: model.Some(800), PowerMax: model.Some(1000), PowerType: model.Some(0), X: model.Some(int64(s.rand(400))), Y: model.Some(int64(s.rand(400)))})
	}
	nums := func(v ...int64) []fixture.Field {
		out := make([]fixture.Field, len(v))
		for i, n := range v {
			out[i] = fixture.Number(n)
		}
		return out
	}
	pair := func(src, dst model.Actor) []fixture.Field {
		return append(fixture.Actor(src), fixture.Actor(dst)...)
	}
	hp := make([]int64, len(players))
	alive := make([]bool, len(players))
	combat := func(enemy model.Actor, enemyMax int64, seconds int, deaths bool) {
		enemyHP := enemyMax
		for i := range players {
			hp[i], alive[i] = 9000, true
		}
		for sec := 0; sec < seconds && s.err == nil; sec++ {
			for i, p := range players {
				if !alive[i] {
					continue
				}
				switch {
				case i < 2: // tanks: swings in and out
					enemyHP -= 300
					f := append(pair(p, enemy), adv(p, "0", hp[i], 10000)...)
					s.write(37*time.Millisecond, "SWING_DAMAGE_LANDED", append(f, nums(300, 300, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
					hit := int64(400 + s.rand(600))
					hp[i] -= hit
					f = append(pair(enemy, p), adv(enemy, "0", max(enemyHP, 1), enemyMax)...)
					s.write(11*time.Millisecond, "SWING_DAMAGE_LANDED", append(f, nums(hit, hit, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
				case healer(i):
					target := int(s.rand(uint64(len(players))))
					if !alive[target] {
						target = i
					}
					amount := int64(500 + s.rand(1500))
					over := int64(0)
					if hp[target]+amount > 10000 {
						over = hp[target] + amount - 10000
						amount -= over
					}
					hp[target] += amount
					f := append(append(pair(p, players[target]), spell(900100+int64(i), "Synthetic Mend")...), adv(players[target], "0", hp[target], 10000)...)
					s.write(13*time.Millisecond, "SPELL_HEAL", append(f, nums(amount+over, over, 0, 0, int64(s.rand(4)/3))...)...)
					f = append(append(pair(p, model.Actor{}), spell(900100+int64(i), "Synthetic Mend")...), adv(p, "0", hp[i], 10000)...)
					s.write(5*time.Millisecond, "SPELL_CAST_SUCCESS", f...)
				default:
					amount := int64(800 + s.rand(1200))
					enemyHP -= amount
					f := append(append(pair(p, enemy), spell(900200+int64(i%7), "Synthetic Bolt")...), adv(enemy, "0", max(enemyHP, 1), enemyMax)...)
					s.write(17*time.Millisecond, "SPELL_DAMAGE", append(append(f, nums(amount, -1, 4, 0, 0, 0, int64(s.rand(5)/4), 0, 0, 0)...), "ST")...)
					if s.rand(3) == 0 {
						f = append(append(pair(p, model.Actor{}), spell(900200+int64(i%7), "Synthetic Bolt")...), adv(p, "0", hp[i], 10000)...)
						s.write(3*time.Millisecond, "SPELL_CAST_SUCCESS", f...)
					}
					if h := hunter(i); h >= 0 {
						f = append(pair(pets[h], enemy), adv(pets[h], p.ID, 5000, 5000)...)
						s.write(9*time.Millisecond, "SWING_DAMAGE_LANDED", append(f, nums(150, 150, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
					}
				}
			}
			if deaths && sec%40 == 39 {
				victim := 10 + int(s.rand(30))
				if alive[victim] {
					hit := hp[victim] + 500
					f := append(append(pair(enemy, players[victim]), spell(900300, "Synthetic Cleave")...), adv(enemy, "0", max(enemyHP, 1), enemyMax)...)
					s.write(7*time.Millisecond, "SPELL_DAMAGE", append(append(f, nums(hit, 500, 1, 0, 0, 0, 0, 0, 0, 0)...), "ST")...)
					hp[victim], alive[victim] = 0, false
					s.write(2*time.Millisecond, "UNIT_DIED", append(pair(model.Actor{}, players[victim]), fixture.Number(0))...)
				}
			}
			s.at = s.at.Truncate(time.Second).Add(time.Second)
		}
	}
	s.write(0, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Synthetic Instance"), fixture.Number(1))
	// A quiet lead-in keeps the first pull complete (not cut by the log start).
	s.write(time.Second, "SPELL_AURA_APPLIED", append(pair(players[0], players[0]), append(spell(900400, "Synthetic Rest"), "BUFF")...)...)
	s.at = s.at.Add(2 * time.Minute)
	for boss := 0; s.err == nil && (boss == 0 || s.bytes() < target); boss++ {
		trash := model.Actor{ID: fmt.Sprintf("Creature-0-1-99-1-77%03d-%08X", boss%13, boss+1), Name: "Synthetic Trash", Flags: 0xa48}
		combat(trash, 400000, max(bossSeconds/6, 5), false)
		s.write(time.Minute, "UNIT_DIED", append(pair(model.Actor{}, trash), fixture.Number(0))...)
		encounter := int64(424200 + boss%13)
		name := fmt.Sprintf("Synthetic Boss %d", boss%13)
		unit := model.Actor{ID: fmt.Sprintf("Creature-0-1-99-1-%d-%08X", encounter, boss+1), Name: name, Flags: 0xa48}
		s.write(30*time.Second, "ENCOUNTER_START", fixture.Number(encounter), fixture.Text(name), fixture.Number(1), fixture.Number(40), fixture.Number(99))
		for i := range players {
			s.write(0, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: players[i].ID})...)
		}
		for h, pet := range pets {
			s.write(time.Millisecond, "SPELL_SUMMON", append(pair(players[34+h], pet), spell(883, "Call Pet")...)...)
		}
		success := int64(1)
		if boss%3 == 2 {
			success = 0
		}
		seconds := bossSeconds
		if boss == 1 && longestSeconds > 0 {
			seconds = longestSeconds
		}
		combat(unit, 6000000, seconds, true)
		s.write(time.Second, "ENCOUNTER_END", fixture.Number(encounter), fixture.Text(name), fixture.Number(1), fixture.Number(40), fixture.Number(success), fixture.Number(int64(seconds)*1000))
		s.write(2*time.Minute, "SPELL_AURA_APPLIED", append(pair(players[2], players[2]), append(spell(900400, "Synthetic Rest"), "BUFF")...)...)
	}
	s.write(time.Minute, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	if s.err != nil {
		return 0, s.err
	}
	if err := s.w.Flush(); err != nil {
		return 0, err
	}
	return counted.n, nil
}

func syntheticNightFile(t testing.TB, target int64, bossSeconds, longestSeconds int) (string, int64) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "WoWCombatLog-synthetic.txt")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	n, err := writeSyntheticNight(f, target, bossSeconds, longestSeconds)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
	return path, n
}
