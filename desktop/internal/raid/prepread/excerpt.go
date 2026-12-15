package prepread

import (
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Excerpt omission reasons and per-body omission counters. They are local
// diagnostics only: never a body, a name, a path or a rank.
const (
	ExcerptNoReports          = "prep_no_reports"
	ExcerptStoreInvalid       = "prep_store_invalid"
	ExcerptScopeInvalid       = "prep_scope_invalid"
	ExcerptProjectionMismatch = "prep_projection_mismatch"
	ExcerptAmbiguousRun       = "prep_ambiguous_run"
	ExcerptChronology         = "prep_chronology_outside_scope"
)

// ExcerptRun is one run of the raw log being uploaded, read from the same
// bytes (EXTRACTION-CONTRACT v1 section 3.1). FirstS and LastS are exactly
// the arguments pipeline.Prep passes to Parse: floor(first fight UTC start)
// and ceil(last fight UTC end) in server seconds, without the lookback. Names
// are the run's logged player names as pipeline.Prep collects them. Refused
// names are logged names that map to two or more GUIDs in the run: a report
// matching one is never selected. Declared marks a raid run whose night id
// the upload names; only declared runs receive reports, the others are used
// to detect a report that could belong to two runs.
type ExcerptRun struct {
	Declared      bool
	FirstS, LastS int64
	Names         []string
	Refused       []string
}

// ExcerptReport counts what an excerpt kept or left out. Reason is set when
// no excerpt is produced; Omitted counts bodies left out of an excerpt.
type ExcerptReport struct {
	Reason                  string
	Nights, Windows, Bodies int
	Omitted                 map[string]int
}

type bodyID struct {
	day   int64
	key   string
	index int
}

type selected struct {
	run    int
	report model.PrepReport
}

// Excerpt builds a NEW RelaxRaidDB literal holding only the stored prep
// bodies that match exactly one run of the upload, that run being declared,
// with only their receipts inside that run's interval. It never copies the
// source bytes or any key outside the contract's allowlist. Any structural
// problem, invalid scope or a reparse that differs from the selection yields
// no excerpt (nil): never a partial or salvaged one. The caller bounds the
// result's size.
func Excerpt(data []byte, runs []ExcerptRun) ([]byte, ExcerptReport) {
	rep := ExcerptReport{Omitted: map[string]int{}}
	declared := false
	for _, r := range runs {
		if r.FirstS < 0 || r.LastS < r.FirstS || r.LastS > limits.MaxStamp {
			rep.Reason = ExcerptScopeInvalid
			return nil, rep
		}
		declared = declared || r.Declared
	}
	if !declared {
		rep.Reason = ExcerptScopeInvalid
		return nil, rep
	}
	root, err := parseLiteral(data)
	if err != nil {
		rep.Reason = ExcerptStoreInvalid
		return nil, rep
	}
	bodies, why := scanStore(root)
	if why != "" {
		rep.Reason = ExcerptStoreInvalid
		return nil, rep
	}
	pick := map[bodyID]selected{}
	for _, b := range bodies {
		r, why := decodeBody(b.body)
		if why != "" || nameKey(r.Name) != b.key {
			continue // the reader skips it too; it never travels
		}
		qualify := -1
		count := 0
		for j, run := range runs {
			if !anyIn(b.receipts, run) {
				continue
			}
			name, ok := matchRoster(r.Name, run.Names)
			if !ok || contains(run.Refused, name) {
				continue
			}
			qualify = j
			count++
		}
		if count == 0 || !runs[qualify].Declared && count == 1 {
			continue
		}
		if count > 1 {
			rep.Omitted[ExcerptAmbiguousRun]++
			continue
		}
		r.Stamped = b.receipts[0]
		for _, at := range b.receipts {
			if at < r.Stamped {
				r.Stamped = at
			}
		}
		if !inside(r.Stamped, runs[qualify]) {
			rep.Omitted[ExcerptChronology]++
			continue
		}
		pick[bodyID{b.day, b.key, b.index}] = selected{qualify, r}
	}
	if len(pick) == 0 {
		rep.Reason = ExcerptNoReports
		return nil, rep
	}
	out := project(root, pick, runs, &rep)
	if !reparses(out, bodies, pick, runs) {
		return nil, ExcerptReport{Reason: ExcerptProjectionMismatch, Omitted: map[string]int{}}
	}
	return out, rep
}

func inside(at int64, run ExcerptRun) bool {
	return at >= run.FirstS-limits.LookbackSeconds && at <= run.LastS
}

func anyIn(receipts []int64, run ExcerptRun) bool {
	for _, at := range receipts {
		if inside(at, run) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// matchRoster is score.MatchPrep for one report: the whole logged name
// exactly, else the unique ASCII-lowercase match. It returns the logged name.
func matchRoster(name string, roster []string) (string, bool) {
	folded := map[string]string{}
	ambiguous := map[string]bool{}
	exact := map[string]bool{}
	for _, n := range roster {
		if exact[n] {
			continue
		}
		exact[n] = true
		k := asciiLower(n)
		if _, ok := folded[k]; ok {
			ambiguous[k] = true
		}
		folded[k] = n
	}
	if exact[name] {
		return name, true
	}
	k := asciiLower(name)
	n, ok := folded[k]
	if !ok || ambiguous[k] {
		return "", false
	}
	return n, true
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// project walks the already validated store and emits the allowlisted tree:
// retained nights, windows and bodies in original order, indices compacted.
func project(root table, pick map[bodyID]selected, runs []ExcerptRun, rep *ExcerptReport) []byte {
	var w strings.Builder
	w.WriteString("RelaxRaidDB = {version=1,prep={version=2,nights={")
	nights, _ := array(root["prep"].(table)["nights"], maxNights)
	kept := 0
	for _, value := range nights {
		n := value.(table)
		day, _ := integer(n["day"], -1, limits.MaxDay)
		reports := n["reports"].(table)
		names, _ := keys(reports)
		index := map[string]map[int]int{}
		var bodyText strings.Builder
		keptNames := 0
		for _, key := range names {
			list, _ := array(reports[key], maxWindows)
			next := 0
			var items strings.Builder
			for i, v := range list {
				if _, ok := pick[bodyID{day, key, i + 1}]; !ok {
					continue
				}
				next++
				if index[key] == nil {
					index[key] = map[int]int{}
				}
				index[key][i+1] = next
				items.WriteString("[" + strconv.Itoa(next) + "]=" + quote(v.(string)) + ",")
				rep.Bodies++
			}
			if next == 0 {
				continue
			}
			keptNames++
			bodyText.WriteString("[" + quote(key) + "]={" + strings.TrimSuffix(items.String(), ",") + "},")
		}
		if keptNames == 0 {
			continue
		}
		windows, _ := array(n["windows"], maxWindows)
		var winText strings.Builder
		keptWindows := 0
		for _, wv := range windows {
			win := wv.(table)
			opened, _ := integer(win["openedAt"], 0, limits.MaxStamp)
			rows := win["reports"].(table)
			rowNames, _ := keys(rows)
			var rowText strings.Builder
			keptRows := 0
			for _, key := range rowNames {
				row := rows[key].(table)
				at, _ := integer(row["receivedAt"], 0, limits.MaxStamp)
				ref, _ := integer(row["report"], 1, int64(maxWindows))
				s, ok := pick[bodyID{day, key, int(ref)}]
				if !ok || !inside(at, runs[s.run]) {
					continue
				}
				keptRows++
				rowText.WriteString("[" + quote(key) + "]={receivedAt=" + fmtNumber(at) + ",report=" + strconv.Itoa(index[key][int(ref)]) + "},")
			}
			if keptRows == 0 {
				continue
			}
			keptWindows++
			winText.WriteString("[" + strconv.Itoa(keptWindows) + "]={openedAt=" + fmtNumber(opened) + ",reports={" + strings.TrimSuffix(rowText.String(), ",") + "}},")
		}
		kept++
		rep.Windows += keptWindows
		w.WriteString("[" + strconv.Itoa(kept) + "]={day=" + fmtNumber(day) + ",windows={" + strings.TrimSuffix(winText.String(), ",") + "},reports={" + strings.TrimSuffix(bodyText.String(), ",") + "}},")
	}
	rep.Nights = kept
	s := strings.TrimSuffix(w.String(), ",") + "}}}\n"
	return []byte(s)
}

// quote writes a Lua string the literal parser reads back byte for byte.
// Control bytes use three-digit escapes so a following digit is never read
// as part of the escape; bytes from 128 up (UTF-8) are kept as they are.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c == '\t':
			b.WriteString(`\t`)
		case c < 32 || c == 127:
			b.WriteString("\\" + leftPad3(int(c)))
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func leftPad3(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 3 {
		s = "0" + s
	}
	return s
}

// reparses checks the emitted literal with the unchanged reader: for each
// declared run, the reports Parse returns that match the run's roster are
// exactly the bodies selected for it, in the reader's order, with the same
// fields and stamps. Anything else (an extra, missing or retimed report, a
// refused store) fails the whole excerpt.
func reparses(out []byte, bodies []storedBody, pick map[bodyID]selected, runs []ExcerptRun) bool {
	for j, run := range runs {
		if !run.Declared {
			continue
		}
		var want []model.PrepReport
		for _, b := range bodies {
			if s, ok := pick[bodyID{b.day, b.key, b.index}]; ok && s.run == j {
				want = append(want, s.report)
			}
		}
		sort.SliceStable(want, func(a, b int) bool {
			if want[a].Stamped != want[b].Stamped {
				return want[a].Stamped < want[b].Stamped
			}
			return want[a].Name < want[b].Name
		})
		got, diag := Parse(out, run.FirstS, run.LastS)
		if len(diag.Warnings) != 0 {
			return false
		}
		var matched []model.PrepReport
		for _, r := range got {
			if _, ok := matchRoster(r.Name, run.Names); ok {
				matched = append(matched, r)
			}
		}
		if !reflect.DeepEqual(want, matched) {
			return false
		}
	}
	return true
}
