package browse

import (
	"slices"
	"testing"
)

// Kinds lists what is registered, sorted, and reading it registers nothing.
func TestRegistryKindsSortedAndReadOnly(t *testing.T) {
	var r Registry
	if got := r.Kinds(); len(got) != 0 {
		t.Fatalf("empty registry lists %v", got)
	}
	for _, x := range []Extra{Positions{}, GearExtra{}, Auras{}} {
		if err := r.Register(x); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"auras", "gear", "positions"}
	if got := r.Kinds(); !slices.Equal(got, want) {
		t.Fatalf("kinds %v, want %v", got, want)
	}
	if err := r.Register(Events{}); err != nil {
		t.Fatalf("reading the kinds registered events: %v", err)
	}
	if got := r.Kinds(); !slices.Equal(got, []string{"auras", "events", "gear", "positions"}) {
		t.Fatalf("kinds %v after registering events", got)
	}
}
