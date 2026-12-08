package cfg

import (
	"fmt"
	"reflect"
	"testing"
)

// The checks are stopped, not only their output trimmed: the 51st refusal is
// the last check that runs (the site's collectRefusals).
func TestHostedRulesStopAtTheFirstRefusalPastTheLimit(t *testing.T) {
	listed := func(n int) []HostedRefusal {
		out := make([]HostedRefusal, 0, n)
		for i := range n {
			out = append(out, HostedRefusal{"unknown_group", fmt.Sprintf("$.x[%d]", i)})
		}
		return out
	}
	calls := 0
	flood := collectHostedRefusals(func(no func(reason, path string)) {
		for i := range 1000 {
			calls++
			no("unknown_group", fmt.Sprintf("$.x[%d]", i))
		}
	})
	if want := append(listed(50), HostedRefusal{"too_many_refusals", "$"}); calls != 51 || !reflect.DeepEqual(flood, want) {
		t.Fatalf("flood: %d checks ran, %d refusals; want 51 and 50 + the marker", calls, len(flood))
	}
	calls = 0
	finished := false
	exactly := collectHostedRefusals(func(no func(reason, path string)) {
		for i := range 50 {
			calls++
			no("unknown_group", fmt.Sprintf("$.x[%d]", i))
		}
		finished = true
	})
	if calls != 50 || !finished || !reflect.DeepEqual(exactly, listed(50)) {
		t.Fatalf("exactly 50: %d checks ran, finished %v, %d refusals", calls, finished, len(exactly))
	}
	if got := collectHostedRefusals(func(func(reason, path string)) {}); got != nil {
		t.Fatalf("no refusals: %+v", got)
	}
	// Any other failure inside the checks is not turned into a list.
	defer func() {
		if r := recover(); r != "boom" {
			t.Fatalf("recovered %v, want the checks' own panic", r)
		}
	}()
	collectHostedRefusals(func(no func(reason, path string)) {
		no("penalty", "$.p")
		panic("boom")
	})
	t.Fatal("the checks' own panic was swallowed")
}
