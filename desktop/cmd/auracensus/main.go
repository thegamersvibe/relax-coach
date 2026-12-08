// Command auracensus reads one private Forever log and writes aggregate aura
// candidates, never actor names, IDs or raw lines. Output files must be outside
// Git repositories; stdout is private and must not be redirected into a repo.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string, stdout io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("usage: auracensus <log> [private-output.json]")
	}
	if len(args) == 2 {
		parent, err := filepath.EvalSymlinks(filepath.Dir(args[1]))
		if err != nil {
			return errors.New("census: output directory unavailable")
		}
		parent, err = filepath.Abs(parent)
		if err != nil {
			return errors.New("census: output directory unavailable")
		}
		for d := parent; ; d = filepath.Dir(d) {
			if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
				return errors.New("census: output must be outside a repository")
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	input, err := os.Open(args[0])
	if err != nil {
		return errors.New("census: input unavailable")
	}
	defer input.Close()
	var out bytes.Buffer
	if err := census(input, &out); err != nil {
		return err
	}
	if len(args) == 1 {
		_, err = io.Copy(stdout, &out)
		return err
	}
	output, err := os.OpenFile(args[1], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("census: output unavailable or already exists")
	}
	_, writeErr := io.Copy(output, &out)
	closeErr := output.Close()
	if writeErr != nil || closeErr != nil {
		return errors.New("census: output write failed")
	}
	return nil
}

type spellKey struct {
	id   int64
	kind string
}
type activeKey struct {
	spell          spellKey
	player, caster string
}
type activeAura struct {
	on, seen bool
	from     int64
}
type censusRow struct {
	SpellID          int64  `json:"spellId"`
	Name             string `json:"name"`
	AuraType         string `json:"auraType"`
	Players          int    `json:"players"`
	MedianDurationMs *int64 `json:"medianDurationMs"`
	Intervals        int    `json:"intervals"`
	Observations     int    `json:"observations"`
	Applications     int    `json:"applications"`
	OpenAtStart      int    `json:"openAtStart"`
	OpenAtEnd        int    `json:"openAtEnd"`
	durations        []int64
	players          map[string]bool
}

func census(input io.Reader, output io.Writer) error {
	rows := map[spellKey]*censusRow{}
	active := map[activeKey]*activeAura{}
	var first, last int64
	started := false
	closeAura := func(k activeKey, a *activeAura, at int64) {
		if a.on {
			rows[k.spell].durations = append(rows[k.spell].durations, max(int64(0), at-a.from))
			a.on = false
		}
	}
	finish := func() {
		for k, a := range active {
			if a.on {
				rows[k.spell].OpenAtEnd++
				closeAura(k, a, last)
			}
		}
		active = map[activeKey]*activeAura{}
	}
	var report logfmt.ParseReport
	for e := range logfmt.Decode(input, &report) {
		if e.Kind == model.Header {
			if started {
				finish()
			}
			first = e.TimeMs
			last = e.TimeMs
			started = true
			continue
		}
		if !started {
			first = e.TimeMs
			last = e.TimeMs
			started = true
		}
		last = max(last, e.TimeMs)
		if !strings.HasPrefix(e.Dst.ID, "Player-") || (e.AuraType != "BUFF" && e.AuraType != "DEBUFF") || e.SpellID <= 0 {
			continue
		}
		if e.Kind != model.AuraApplied && e.Kind != model.AuraRemoved && e.Kind != model.AuraRefresh && e.Kind != model.AuraDose && e.Kind != model.AuraBroken {
			continue
		}
		k := spellKey{e.SpellID, e.AuraType}
		r := rows[k]
		if r == nil {
			r = &censusRow{SpellID: e.SpellID, Name: e.SpellName, AuraType: e.AuraType, players: map[string]bool{}}
			rows[k] = r
		}
		if e.SpellName < r.Name {
			r.Name = e.SpellName
		}
		r.players[e.Dst.ID] = true
		r.Observations++
		key := activeKey{k, e.Dst.ID, e.Src.ID}
		a := active[key]
		if a == nil {
			a = &activeAura{}
			active[key] = a
		}
		if !a.seen && e.Kind != model.AuraApplied {
			a.on = true
			a.from = first
			r.OpenAtStart++
		}
		a.seen = true
		switch e.Kind {
		case model.AuraApplied:
			r.Applications++
			if !a.on {
				a.on = true
				a.from = e.TimeMs
			}
		case model.AuraRefresh, model.AuraDose:
			if e.Kind == model.AuraDose && e.Amount.Present && e.Amount.V == 0 {
				closeAura(key, a, e.TimeMs)
			} else if !a.on {
				a.on = true
				a.from = e.TimeMs
			}
		case model.AuraRemoved, model.AuraBroken:
			closeAura(key, a, e.TimeMs)
		}
	}
	if report.ReadError != nil {
		return errors.New("census: input read failed")
	}
	finish()
	list := []censusRow{}
	for _, r := range rows {
		r.Players = len(r.players)
		r.Intervals = len(r.durations)
		sort.Slice(r.durations, func(i, j int) bool { return r.durations[i] < r.durations[j] })
		if len(r.durations) > 0 {
			m := len(r.durations) / 2
			v := r.durations[m]
			if len(r.durations)%2 == 0 {
				lo := r.durations[m-1]
				v = lo + (v-lo)/2
			}
			r.MedianDurationMs = &v
		}
		list = append(list, *r)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].SpellID != list[j].SpellID {
			return list[i].SpellID < list[j].SpellID
		}
		return list[i].AuraType < list[j].AuraType
	})
	skipped := int64(0)
	for _, n := range report.Skipped {
		skipped += n
	}
	doc := struct {
		LinesRead int64       `json:"linesRead"`
		Skipped   int64       `json:"skipped"`
		Note      string      `json:"note"`
		Auras     []censusRow `json:"auras"`
	}{report.LinesRead, skipped, "Observed durations include inferred open-at-start and right-censored open-at-end spans; median rounded down to whole milliseconds. Candidates require officer review.", list}
	enc := json.NewEncoder(output)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}
