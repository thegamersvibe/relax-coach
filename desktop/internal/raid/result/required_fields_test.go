package result

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestFightNameFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		boss      bool
		encounter int64
		want      string
	}{
		{"boss", true, 42, "Encounter 42"},
		{"pull_with_encounter", false, 42, "Encounter 42"},
		{"pull_without_encounter", false, 0, "Unnamed fight"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := example()
			f := in.Fights[0]
			f.ID += ":1"
			f.Name, f.Boss, f.EncounterID = "", tc.boss, tc.encounter
			f.StartMs++
			in.Fights = append(in.Fights, f)
			file, err := Encode(in)
			v := decodeFile(t, file, err)
			if got := obj(v["fights"].([]any)[1])["name"]; got != tc.want {
				t.Fatalf("empty fight name: got %#v, want %q", got, tc.want)
			}
			if in.Fights[1].Name != "" {
				t.Fatal("writer mutated the model name")
			}
		})
	}
}

func TestNoEventsUsesRunOffset(t *testing.T) {
	for _, offset := range []int8{-7, 0, 4} {
		t.Run(fmt.Sprint(offset), func(t *testing.T) {
			in := example()
			in.OffsetH = offset
			in.Fights[0].Events = nil
			in.Fights[0].Name = ""
			in.Scores = nil
			file, err := Encode(in)
			v := decodeFile(t, file, err)
			if got := obj(v["start"])["offsetH"]; got != float64(offset) {
				t.Errorf("night offset: got %#v, want %d", got, offset)
			}
			if got := obj(obj(v["fights"].([]any)[0])["start"])["offsetH"]; got != float64(offset) {
				t.Errorf("eventless fight offset: got %#v, want %d", got, offset)
			}
			if dir := os.Getenv("RAID_RESULT_TEST_OUT"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("no-events-%d.json", offset)), file.Bytes, 0600); err != nil {
					t.Fatal(err)
				}
			}
			// A retained first event, including UTC, overrides the run fallback.
			in.Fights[0].Events = []model.Event{{OffsetH: 0}}
			file, err = Encode(in)
			v = decodeFile(t, file, err)
			if obj(v["start"])["offsetH"] != float64(0) || obj(obj(v["fights"].([]any)[0])["start"])["offsetH"] != float64(0) {
				t.Fatal("first event did not override run offset")
			}
		})
	}
}

func TestCompleteBossRequiresEndFields(t *testing.T) {
	for _, field := range []string{"encounter", "duration", "outcome"} {
		t.Run(field, func(t *testing.T) {
			in := example()
			switch field {
			case "encounter":
				in.Fights[0].EncounterID = 0
			case "duration":
				in.Fights[0].DurationMs = model.Opt{}
			case "outcome":
				in.Fights[0].Success = model.Opt{}
			}
			file, err := Encode(in)
			if err == nil || file.Name != "" || file.Bytes != nil {
				t.Fatal("incomplete required boss fields published")
			}
		})
	}
}

// A dungeon has a required instance integer, unlike raid.instanceId.
func TestDungeonRequiresInstanceID(t *testing.T) {
	in := example()
	in.Kind, in.InstanceID = model.RunDungeon, model.Opt{}
	file, err := Encode(in)
	if err == nil || file.Name != "" || file.Bytes != nil {
		t.Fatal("missing dungeon instance must refuse publication, not write null")
	}
}
