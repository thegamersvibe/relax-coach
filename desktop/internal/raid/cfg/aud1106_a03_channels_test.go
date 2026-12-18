package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestA03ChannelCatalogue(t *testing.T) {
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
