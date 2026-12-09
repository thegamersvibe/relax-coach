package browse

import (
	"fmt"
	"reflect"
	"testing"
)

// pullRankBase is a 1.9.5 object for two members with no rows and spells
// filler spells entries (ids from 100000), so a cap leaves room for
// 2000-spells new spells.
func pullRankBase(spells int) object {
	list := []any{}
	for i := 0; i < spells; i++ {
		list = append(list, []any{int64(100000 + i), "Synthetic Filler", "BUFF"})
	}
	return object{
		"kind": "auras", "fightId": "start:1", "durationMs": int64(10000), "spanMs": int64(10000),
		"spells":      list,
		"players":     []any{object{"player": 0, "auras": []any{}}, object{"player": 1, "auras": []any{}}},
		"enemies":     []any{},
		"consumables": []any{},
		"raidBuffs":   []any{},
	}
}

// pullRankRow is a snapshot-only row of member player: present from first
// for uptime ms, with apps applications.
func pullRankRow(player int, id int64, kind string, uptime int64, apps int, first int64) pullRow {
	return pullRow{player: player, key: auraKey{id, kind}, name: fmt.Sprintf("Synthetic %d", id), row: object{
		"spell": 0, "uptimeMs": uptime, "applications": apps, "maxStacks": 1, "openAtStart": first == 0,
		"intervals": []any{first, first + uptime},
	}}
}

// pullRankKept lists the (member, id, kind) of every row out carries that
// pullRankBase does not.
func pullRankKept(out object) []string {
	kept := []string{}
	spells := out["spells"].([]any)
	for _, g := range out["players"].([]any) {
		group := g.(object)
		for _, a := range group["auras"].([]any) {
			s := spells[a.(object)["spell"].(int)].([]any)
			kept = append(kept, fmt.Sprintf("p%d/%d/%s", group["player"].(int), s[0].(int64), s[2].(string)))
		}
	}
	return kept
}

// With room for one new spell only (the spells cap), exactly the better of
// two snapshot-only rows is kept, for each ranking key in turn: uptime, then
// applications, then the first interval, then night player order, spell id
// and kind. In each case the better row loses on every later key, so a
// flipped or skipped comparison keeps the other row.
func TestAurasPullRowsRankEachKey(t *testing.T) {
	cases := []struct {
		name          string
		worse, better pullRow
		want          string
	}{
		{"uptime", pullRankRow(0, 200, "BUFF", 5000, 5, 0), pullRankRow(1, 300, "DEBUFF", 6000, 0, 4000), "p1/300/DEBUFF"},
		{"applications", pullRankRow(0, 200, "BUFF", 5000, 1, 0), pullRankRow(1, 300, "DEBUFF", 5000, 3, 4000), "p1/300/DEBUFF"},
		{"first interval", pullRankRow(0, 200, "BUFF", 5000, 1, 2000), pullRankRow(1, 300, "DEBUFF", 5000, 1, 1000), "p1/300/DEBUFF"},
		{"player order", pullRankRow(1, 200, "BUFF", 5000, 1, 1000), pullRankRow(0, 300, "DEBUFF", 5000, 1, 1000), "p0/300/DEBUFF"},
		{"spell id", pullRankRow(0, 300, "BUFF", 5000, 1, 1000), pullRankRow(0, 200, "DEBUFF", 5000, 1, 1000), "p0/200/DEBUFF"},
		{"kind", pullRankRow(0, 200, "DEBUFF", 5000, 1, 1000), pullRankRow(0, 200, "BUFF", 5000, 1, 1000), "p0/200/BUFF"},
	}
	for _, c := range cases {
		for _, swapped := range []bool{false, true} {
			rows := []pullRow{c.worse, c.better}
			if swapped {
				rows = []pullRow{c.better, c.worse}
			}
			v := pullRankBase(auraCap("spells") - 1)
			out, err := addPullRows(v, rows, 1<<30, 1<<30)
			if err != nil {
				t.Fatal(err)
			}
			if got := pullRankKept(out); !reflect.DeepEqual(got, []string{c.want}) || out["truncated"] != true {
				t.Errorf("%s (swapped=%v): kept %v truncated=%v; want [%s] truncated", c.name, swapped, got, out["truncated"], c.want)
			}
			if len(out["spells"].([]any)) != auraCap("spells") {
				t.Errorf("%s: %d spells; want the cap %d", c.name, len(out["spells"].([]any)), auraCap("spells"))
			}
		}
	}
}

// pullRankTimed is eight snapshot-only rows of member 0 from snapshots at
// 0s, 1s, .. 7s of a 10s fight, best (earliest) first; ids fall as rank
// falls, so id order is not rank order.
func pullRankTimed() []pullRow {
	rows := []pullRow{}
	for k := int64(0); k < 8; k++ {
		rows = append(rows, pullRankRow(0, 400-k, "BUFF", 10000-k*1000, 0, k*1000))
	}
	return rows
}

// While the part is over a byte cap, the lower-ranked half of the remaining
// rows is left out: with a raw or gzip cap that fits exactly the best keep
// rows (and not the best 2*keep), the result is v plus those rows, marked
// truncated, and its part fits both caps.
func TestAurasPullRowsByteCapKeepsBetterHalf(t *testing.T) {
	v := pullRankBase(0)
	for _, gzip := range []bool{false, true} {
		for _, keep := range []int{4, 2, 1} {
			size := func(n int) int {
				out := withPullRows(v, pullRankTimed()[:n])
				out["truncated"] = true
				part, _, err := makePart(document{}, "", out)
				if err != nil {
					t.Fatal(err)
				}
				if gzip {
					return len(part.Gzip)
				}
				return len(part.JSON)
			}
			rawCap, gzipCap := 1<<30, 1<<30
			if gzip {
				gzipCap = size(keep)
			} else {
				rawCap = size(keep)
			}
			if size(2*keep) <= size(keep) {
				t.Fatalf("fixture: %d rows are no larger than %d (gzip=%v)", 2*keep, keep, gzip)
			}
			want := withPullRows(v, pullRankTimed()[:keep])
			want["truncated"] = true
			out, err := addPullRows(v, pullRankTimed(), rawCap, gzipCap)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(out, want) {
				t.Fatalf("gzip=%v keep=%d: kept %v; want the best %d %v", gzip, keep, pullRankKept(out), keep, pullRankKept(want))
			}
			part, _, err := makePart(document{}, "", out)
			if err != nil || len(part.JSON) > rawCap || len(part.Gzip) > gzipCap {
				t.Errorf("gzip=%v keep=%d: part %d/%d bytes over caps %d/%d (%v)", gzip, keep, len(part.JSON), len(part.Gzip), rawCap, gzipCap, err)
			}
		}
	}
}
