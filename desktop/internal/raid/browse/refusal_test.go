package browse

import (
	"bytes"
	"math"
	"math/rand"
	"strings"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestMalformedMeasurementsRefuseWithoutPartialPack(t *testing.T) {
	for name, mutate := range map[string]func(*Input){
		"missing events": func(in *Input) { in.Result.Fights[0].Events = nil },
		"missing amount": func(in *Input) { in.Result.Fights[0].Events[0].Amount = model.Opt{} },
		"overflow":       func(in *Input) { in.Result.Fights[0].Events[0].Amount = model.Some(math.MaxInt64) },
		"negative spell": func(in *Input) { in.Result.Fights[0].Events[0].SpellID = -1 },
		"long spell": func(in *Input) {
			in.Result.Fights[0].Events[0].SpellID = 1
			in.Result.Fights[0].Events[0].SpellName = strings.Repeat("x", 257)
		},
		"missing pet owner":      func(in *Input) { in.Result.Fights[0].Owners = map[string]string{"Pet-one": "Player-absent"} },
		"duplicate fight player": func(in *Input) { f := &in.Result.Fights[0]; f.Players = append(f.Players, f.Players[0]) },
		"complete boss suffix":   func(in *Input) { in.Result.Fights[0].ID += ":1" },
	} {
		t.Run(name, func(t *testing.T) {
			in := sample(t)
			mutate(&in)
			rebind(t, &in)
			p, err := Encode(in)
			if err == nil || len(p.Parts) != 0 || len(p.ManifestJSON) != 0 {
				t.Fatal("invalid measurements admitted")
			}
		})
	}
}
func TestExtraBudgetsAndConcurrentRegistry(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	x := registeredExtra{"gear", extension("gear", ExtraObject{Value: object{"kind": "gear", "data": "synthetic"}})}
	p, err := encode(in, limits, x)
	if err != nil {
		t.Fatal(err)
	}
	exact := limits
	exact.Format2Bytes = p.Manifest.TotalBytes
	exact.ExtraJSONBytes = len(p.Parts[2].JSON)
	exact.MaxObjects = 3
	exact.MaxExtras = 1
	if _, err := encode(in, exact, x); err != nil {
		t.Fatal("exact v2 cap", err)
	}
	for _, mutate := range []func(*budgets){func(b *budgets) { b.Format2Bytes-- }, func(b *budgets) { b.ExtraJSONBytes-- }, func(b *budgets) { b.MaxObjects-- }, func(b *budgets) { b.MaxExtras-- }} {
		cap := exact
		mutate(&cap)
		if p, err := encode(in, cap, x); err != nil || !bytes.Equal(p.ManifestJSON, base.ManifestJSON) {
			t.Fatal("extra budget overflow did not preserve base", err)
		}
	}
	rng := rand.New(rand.NewSource(72))
	alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	noise := make([]byte, 1500000)
	for i := range noise {
		noise[i] = alphabet[rng.Intn(len(alphabet))]
	}
	large := registeredExtra{"gear", extension("gear", ExtraObject{Value: object{"kind": "gear", "data": string(noise)}})}
	if p, err := encode(in, limits, large); err != nil || !bytes.Equal(p.ManifestJSON, base.ManifestJSON) {
		t.Fatal("compressed overflow did not preserve base", err)
	}
	var r Registry
	if err := r.Register(x.writer); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.Encode(in); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
