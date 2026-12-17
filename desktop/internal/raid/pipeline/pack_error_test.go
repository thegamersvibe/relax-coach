package pipeline

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// tailDeathRaid is syntheticRaid with the player killed by the boss half a
// second after the kill (ENCOUNTER_END at 61 s): a death in the fight's
// retained tail, past its logged duration. Format 1 refuses such a fight;
// format 2 carries it.
func tailDeathRaid(t *testing.T) []byte {
	t.Helper()
	raw := syntheticRaid(t)
	cut := bytes.LastIndex(raw, []byte("  ZONE_CHANGE,"))
	cut = bytes.LastIndexByte(raw[:cut], '\n') + 1
	var tail bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&tail, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	swing := append(fixture.Actor(boss), fixture.Actor(p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	line(61500, "SWING_DAMAGE_LANDED", swing...)
	died := append(fixture.Actor(model.Actor{}), fixture.Actor(p)...)
	line(61550, "UNIT_DIED", append(died, "0")...)
	out := append([]byte{}, raw[:cut]...)
	out = append(out, tail.Bytes()...)
	return append(out, raw[cut:]...)
}

// The page's browse error is the reason no pack was built. A format that
// fails before a later one builds leaves no error: a night with a tail death
// (format 1 refuses it, format 2 builds) shows no "Browse pack not built". The
// error stays when every format fails, and when the last format fails after an
// earlier one built (the site's current format is missing).
func TestBuildPackErrorOnlyWithoutPack(t *testing.T) {
	failAll := func(*browse.Registry, browse.Input) (browse.Pack, error) {
		return browse.Pack{}, errors.New("synthetic failure")
	}
	failTwo := func(r *browse.Registry, in browse.Input) (browse.Pack, error) {
		if in.FormatVersion == 2 {
			return browse.Pack{}, errors.New("synthetic format-2 failure")
		}
		return r.Encode(in)
	}
	for _, tc := range []struct {
		name      string
		formats   []int
		encode    func(*browse.Registry, browse.Input) (browse.Pack, error)
		want      []int
		packError string // substring; "" means no error at all
	}{
		{"app_default_tail_death", nil, nil, []int{2}, ""},
		{"format_two_only_tail_death", []int{2}, nil, []int{2}, ""},
		{"format_one_only_tail_death", []int{1}, nil, []int{}, "tail deaths require site pack format 2"},
		{"app_default_every_format_fails", nil, failAll, []int{}, "synthetic failure"},
		{"app_default_tail_death_format_two_fails", nil, failTwo, []int{}, "synthetic format-2 failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.encode != nil {
				old := encodePack
				encodePack = tc.encode
				t.Cleanup(func() { encodePack = old })
			}
			nights, err := Build(bytes.NewReader(tailDeathRaid(t)), nil, testConfig(t), Options{Engine: "test-engine", PackFormats: tc.formats})
			if err != nil {
				t.Fatal(err)
			}
			n := onePublished(t, nights)
			got := packFormats(t, n)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("formats=%v, want %v (packError=%q)", got, tc.want, n.PackError)
			}
			if tc.packError == "" && n.PackError != "" {
				t.Fatalf("packError=%q with a built pack", n.PackError)
			}
			if tc.packError != "" && !strings.Contains(n.PackError, tc.packError) {
				t.Fatalf("packError=%q, want it to name %q", n.PackError, tc.packError)
			}
		})
	}
}
