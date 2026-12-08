package result

import (
	"bytes"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestForeverNightBaselineReaderGate(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		in := example()
		in.IncludeSpecs = enabled
		p := &in.Scores[0].Fights[0].Parts[0]
		p.Name = "output"
		p.Baseline = "external:forever-logs:2026-01-02"
		p.BaselineEntries = model.Some(15)
		f, err := Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(f.Bytes, []byte(`"baseline":"external:forever-logs:2026-01-02"`)) {
			t.Fatal("baseline lost")
		}
		if bytes.Contains(f.Bytes, []byte(`"baselineEntries":15`)) != enabled {
			t.Fatal("reader gate ignored")
		}
		p.Baseline = "role"
		p.BaselineEntries = model.Opt{}
		f, err = Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(f.Bytes, []byte(`"baselineEntries"`)) {
			t.Fatal("role count invented")
		}
	}
}
func TestForeverInvalidPublication(t *testing.T) {
	for _, change := range []func(*model.Part){
		func(p *model.Part) { p.Baseline = "external:forever-logs:2026-02-30" },
		func(p *model.Part) { p.Baseline = "external:other:2026-01-02" },
		func(p *model.Part) { p.Name = "activity" },
		func(p *model.Part) { p.BaselineEntries = model.Opt{} },
		func(p *model.Part) { p.BaselineEntries = model.Some(0) },
		func(p *model.Part) { p.Baseline = "role" },
	} {
		in := example()
		p := &in.Scores[0].Fights[0].Parts[0]
		p.Name = "output"
		p.Baseline = "external:forever-logs:2026-01-02"
		p.BaselineEntries = model.Some(15)
		change(p)
		if f, err := Encode(in); err == nil || f.Bytes != nil {
			t.Fatal("invalid baseline published")
		}
	}
}
