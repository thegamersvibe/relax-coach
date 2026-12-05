package model_test

import (
	"reflect"
	"testing"
	"unsafe"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestUnknownSubevent(t *testing.T) {
	if model.SubUnknown != 0 || (model.Event{}).Sub != model.SubUnknown {
		t.Fatal("zero must mean unknown subevent")
	}
	if got := model.SubName(model.SubUnknown); got != "" || model.SubUnknown.IsPeriodic() {
		t.Fatalf("unknown subevent: name=%q periodic=%v", got, model.SubUnknown.IsPeriodic())
	}
	for i := int(model.SubEnvironmentalDamage) + 1; i <= 255; i++ {
		sub := model.Sub(i)
		if got := model.SubName(sub); got != "" || sub.IsPeriodic() {
			t.Errorf("invalid subevent %d: name=%q periodic=%v", sub, got, sub.IsPeriodic())
		}
	}
}

func TestSubeventBuilderPreservesFamily(t *testing.T) {
	e := modeltest.At(1).Damage(10, -1).Sub(model.SubSpellPeriodicDamage).Build()
	if e.Sub != model.SubSpellPeriodicDamage || e.Kind != model.Damage || e.Amount != model.Some(10) {
		t.Fatalf("builder changed event semantics: %+v", e)
	}
}

func TestEventSize(t *testing.T) {
	// Measured before adding Sub on the supported amd64 desktop target.
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the desktop Event size pin is for 64-bit targets")
	}
	const want = 568
	if got := unsafe.Sizeof(model.Event{}); got != want {
		t.Fatalf("Event size=%d, want %d; nights retain millions of events", got, want)
	}
}

func TestEventSubIsOneByteBesideKind(t *testing.T) {
	typ := reflect.TypeOf(model.Event{})
	sub, ok := typ.FieldByName("Sub")
	if !ok {
		t.Fatal("Event is missing the original log subevent")
	}
	kind, _ := typ.FieldByName("Kind")
	if sub.Type.Kind() != reflect.Uint8 || sub.Type.Size() != 1 || sub.Offset != kind.Offset+1 {
		t.Fatalf("Sub must be a uint8 beside Kind: type=%v size=%d offset=%d Kind=%d", sub.Type, sub.Type.Size(), sub.Offset, kind.Offset)
	}
	if _, stored := typ.FieldByName("Periodic"); stored {
		t.Fatal("periodic must be derived from Sub, not stored in Event")
	}
}
