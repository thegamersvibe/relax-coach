package browse

import (
	"bytes"
	"math/rand"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestPositionsRegistryCapsDeterminismAndLoggingOff(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	f.EndMs, f.DurationMs = f.StartMs+300000, model.Some(300000)
	rng := rand.New(rand.NewSource(73))
	actors := append([]model.Actor{}, f.Players...)
	for _, id := range []string{"Creature-01", "Creature-02", "Creature-03", "Creature-04", "Creature-05", "Creature-06", "Creature-07", "Creature-08"} {
		actors = append(actors, model.Actor{ID: id, Name: "Synthetic Target"})
	}
	for step := int64(0); step < 300; step++ {
		for _, a := range actors {
			f.Events = append(f.Events, positionEvent(f.StartMs+step*1000+500, a, a, a.ID, rng.Int63n(1000000), rng.Int63n(1000000)))
		}
	}
	rebind(t, &in)
	x := registeredExtra{"positions", Positions{}}
	p, err := encode(in, limits, x)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Manifest.Extras) != 1 {
		t.Fatal("registration absent")
	}
	part := p.Parts[len(p.Parts)-1]
	for i := 0; i < 3; i++ {
		in.AdvancedLogging = i%2 == 0
		again, err := encode(in, limits, x)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(part, again.Parts[len(again.Parts)-1]) || !reflect.DeepEqual(p.Manifest.Extras, again.Manifest.Extras) {
			t.Fatal("positions depend on logging flag or nondeterministic gzip/hash")
		}
	}
	if !bytes.Equal(part.Gzip[4:8], []byte{0, 0, 0, 0}) {
		t.Fatal("gzip time is not deterministic")
	}
	if limits.SliceBytes != 1<<20 || limits.ExtraJSONBytes != 4<<20 || limits.MaxExtras != 3000 || limits.Format2Bytes != 64<<20 {
		t.Fatal("hard caps changed")
	}
	cap := limits
	cap.ExtraJSONBytes, cap.Format2Bytes, cap.MaxExtras, cap.MaxObjects = len(part.JSON), p.Manifest.TotalBytes, 1, len(p.Parts)
	// Ensure the compressed limit can be challenged without a base slice
	// masking it. This synthetic random track is larger than both base parts.
	for _, base := range p.Parts[:len(p.Parts)-1] {
		if len(base.JSON) >= len(part.Gzip) {
			t.Fatal("gzip cap control masked by base slice")
		}
	}
	cap.SliceBytes = len(part.Gzip)
	// At every exact cap the extra must still be emitted, byte-identical to the
	// unlimited control; a nil error alone would also fit a dropped batch.
	got, err := encode(in, cap, x)
	assertExtraKept(t, p, got, err)
	for _, mutate := range []func(*budgets){
		func(b *budgets) { b.SliceBytes-- },
		func(b *budgets) { b.ExtraJSONBytes-- },
		func(b *budgets) { b.Format2Bytes-- },
		func(b *budgets) { b.MaxExtras-- },
		func(b *budgets) { b.MaxObjects-- },
	} {
		b := cap
		mutate(&b)
		got, err := encode(in, b, x)
		assertExtraDropped(t, in, got, err)
	}
}
