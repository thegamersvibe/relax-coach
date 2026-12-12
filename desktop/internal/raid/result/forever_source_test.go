package result

import (
	"bytes"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestWarcraftLogsNightBaseline(t *testing.T) {
	in := example()
	in.IncludeSpecs = true
	p := &in.Scores[0].Fights[0].Parts[0]
	p.Name = "output"
	p.Baseline = "external:warcraft-logs:2026-01-02"
	p.BaselineEntries = model.Some(15)
	f, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(f.Bytes, []byte(`"baseline":"external:warcraft-logs:2026-01-02"`)) || !bytes.Contains(f.Bytes, []byte(`"baselineEntries":15`)) {
		t.Fatal("warcraftlogs attribution lost")
	}
	for _, change := range []func(*model.Part){
		func(p *model.Part) { p.Baseline = "external:warcraft-logs:2026-02-30" },
		func(p *model.Part) { p.Baseline = "external:warcraftlogs:2026-01-02" },
		func(p *model.Part) { p.Name = "activity" },
		func(p *model.Part) { p.BaselineEntries = model.Opt{} },
	} {
		in := example()
		p := &in.Scores[0].Fights[0].Parts[0]
		p.Name = "output"
		p.Baseline = "external:warcraft-logs:2026-01-02"
		p.BaselineEntries = model.Some(15)
		change(p)
		if f, err := Encode(in); err == nil || f.Bytes != nil {
			t.Fatal("invalid warcraftlogs baseline published")
		}
	}
}
