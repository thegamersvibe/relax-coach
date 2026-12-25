package score

import "testing"

// Both a cooldown after a cast and an unanswered window reopen at expiry.
func TestA05UtilityExpiry(t *testing.T) {
	for _, used := range []bool{true, false} {
		for _, at := range []int64{1499, 1500, 1501} {
			s := newSpans(0, 500)
			s.trigger(1000)
			if used && !s.use(1000) {
				t.Fatal("first opportunity was not answered")
			}
			s.trigger(at)
			want := int64(1)
			if at >= 1500 {
				want = 2
			}
			if s.opportunities != want {
				t.Errorf("used=%t at %d: got %d opportunities, want %d", used, at, s.opportunities, want)
			}
		}
	}
}
