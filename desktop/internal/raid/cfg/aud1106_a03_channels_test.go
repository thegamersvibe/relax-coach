package cfg_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestA03ChannelCatalogue(t *testing.T) {
	t.Parallel()
	// Evocation (12051, REVIEW-A03 REQUIRED-2, COMPILED D18): the mage's
	// channel, cast with a same-ID aura on the caster and its removal. It is
	// listed in the shipped file and in the app's embedded twin, which stay
	// byte-identical.
	shipped, err := os.ReadFile(filepath.Join(seedDir, "class-spells.json"))
	if err != nil {
		t.Fatal(err)
	}
	twin, err := os.ReadFile("../../../raidrules/raid_rules/class-spells.json")
	if err != nil || !bytes.Equal(shipped, twin) {
		t.Fatalf("class-spells.json twin differs: %v", err)
	}
	loaded, err := cfg.Load(seedDir)
	if err != nil || !slices.Contains(loaded.Snapshot().ClassSpells.ActivityChannels, 12051) {
		t.Fatalf("Evocation (12051) is not an activity channel: %v", err)
	}
	dir := copyData(t)
	path := filepath.Join(dir, "class-spells.json")
	for _, tc := range []struct {
		ids   string
		valid bool
	}{{"[42,43]", true}, {"[42,42]", false}, {"[0]", false}, {"[-2]", false}, {"null", false}, {"[]", true}, {"", true}} {
		data := `{"schema":1,"version":"1.1.0","source":"synthetic","spells":[{"id":71,"class":"WARRIOR","source":"synthetic"}]`
		if tc.ids != "" {
			data += `,"activity_channels":` + tc.ids
		}
		if err := os.WriteFile(path, []byte(data+"}"), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := cfg.Load(dir)
		if (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.ids, err)
			continue
		}
		if c == nil || tc.ids != "[42,43]" {
			continue
		}
		if c.ClassSpellLookup()(42) != "" {
			t.Fatal("channels are not class evidence")
		}
		// Changing a caller's list must not change the validated configuration.
		s := c.Snapshot()
		if err := json.Unmarshal([]byte(`{"activity_channels":[99]}`), &s.ClassSpells); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(c.Snapshot().ClassSpells)
		var got struct {
			IDs []int64 `json:"activity_channels"`
		}
		if err != nil || json.Unmarshal(b, &got) != nil || !reflect.DeepEqual(got.IDs, []int64{42, 43}) {
			t.Fatal(string(b), err)
		}
	}
}
