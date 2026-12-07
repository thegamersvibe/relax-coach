package browse

import (
	"testing"
)

// buiden r1 #3/#7: every override can only lower its limit, Rows is at least 1,
// and caps passed straight to EventFightParts are clamped the same way.
func TestEventCapsOnlyLower(t *testing.T) {
	def := (Events{}).Caps()
	up := (Events{PartEvents: def.Rows + 1, PartGzipBytes: 1 << 30, PartJSONBytes: 1 << 30, FightGzipBytes: 1 << 30, TrashGzipBytes: 1 << 30, BossGzipBytes: 1 << 30}).Caps()
	if up != def {
		t.Fatalf("overrides raised limits: %+v, default %+v", up, def)
	}
	for _, w := range []Events{{PartEvents: -1}, {PartEvents: 0}} {
		if c := w.Caps(); c.Rows != limits.EventPartRows {
			t.Fatalf("%+v: rows %d", w, c.Rows)
		}
	}
	low := (Events{PartEvents: 7, PartGzipBytes: 6, PartJSONBytes: 5, FightGzipBytes: 4, TrashGzipBytes: 3, BossGzipBytes: 2}).Caps()
	if low != (EventCaps{Rows: 7, PartGzip: 6, PartJSON: 5, FightGzip: 4, TrashGzip: 3, BossGzip: 2}) {
		t.Fatalf("lowering refused: %+v", low)
	}
	// 25,001 rows with a raised stride still split at 25,000.
	night, f := rowsFight("a", false, limits.EventPartRows+1)
	got := partsOf(t, Events{PartEvents: limits.EventPartRows + 1}, night, f)
	if len(got.Objects) != 2 || got.Objects[0].Value["count"] != limits.EventPartRows || got.Objects[1].Value["first"] != limits.EventPartRows {
		t.Fatalf("raised stride: %d parts", len(got.Objects))
	}
	direct, err := EventFightParts(night, f, EventCaps{Rows: 1 << 30, PartGzip: 1 << 30, PartJSON: 1 << 30, FightGzip: 1 << 30, TrashGzip: 1 << 30, BossGzip: 1 << 30})
	if err != nil || len(direct.Objects) != 2 || direct.Objects[0].Value["count"] != limits.EventPartRows {
		t.Fatalf("direct caps not clamped: err=%v parts=%d", err, len(direct.Objects))
	}
	for _, rows := range []int{0, -1} {
		if _, err := EventFightParts(night, f, EventCaps{Rows: rows, PartGzip: 1, PartJSON: 1, FightGzip: 1, TrashGzip: 1, BossGzip: 1}); err == nil {
			t.Fatalf("rows %d accepted", rows)
		}
	}
	huge := EventCaps{Rows: 1 << 30, PartGzip: 1 << 30, PartJSON: 1 << 30, FightGzip: 1 << 30, TrashGzip: 1 << 30, BossGzip: 1 << 30}
	if c, err := huge.clamped(); err != nil || c != def {
		t.Fatalf("clamped %+v err=%v, want %+v", c, err, def)
	}
	if c, err := (EventCaps{Rows: 1, PartGzip: 2, PartJSON: 3, FightGzip: 4, TrashGzip: 5, BossGzip: 6}).clamped(); err != nil || c != (EventCaps{Rows: 1, PartGzip: 2, PartJSON: 3, FightGzip: 4, TrashGzip: 5, BossGzip: 6}) {
		t.Fatalf("clamped raised or refused low caps: %+v err=%v", c, err)
	}
}
