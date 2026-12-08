package browse

import (
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Independent of schema.json: every integer leaf in the site's three exported
// schemas is inventoried. Adding/removing a numeric leaf requires updating this
// contract, not just passing tests generated from the validator's own limits.
func TestWireNumericLimits(t *testing.T) {
	const safe int64 = 9007199254740991
	cases := []struct {
		paths    string
		min, max int64
	}{
		{"browse.formatVersion fight.formatVersion manifest.formatVersion", 2, 2},
		{"browse.start.timeMs browse.start.offsetH", -safe, safe},
		{"fight.deaths[].recap[].dMs", -safe, 0},
		{"fight.bucketMs", 1000, safe},
		{"fight.playerBucketMs", 5000, safe},
		{"fight.buckets", 0, 300},
		{"manifest.browse.bytes manifest.fights[].bytes manifest.extras[].bytes", 1, 1048576},
		{"manifest.totalBytes", 1, 67108864},
		{"manifest.extras[].seq", 0, 999},
		{"browse.fights[].deaths", 0, 500},
		{`browse.raid.instanceId browse.raid.size
		browse.fights[].encounterId browse.fights[].startMs browse.fights[].durationMs browse.fights[].spanMs
		browse.fights[].players browse.fights[].damage browse.fights[].healing browse.fights[].damageTaken
		fight.spanMs fight.raid.damage[] fight.raid.healing[] fight.raid.damageTaken[]
		fight.players[].player fight.players[].damage fight.players[].healing fight.players[].damageTaken
		fight.players[].overheal fight.players[].deaths fight.players[].activeMs
		fight.players[].series.damage[] fight.players[].series.healing[] fight.players[].series.damageTaken[]
		fight.players[].abilities.damage[].spellId fight.players[].abilities.damage[].total
		fight.players[].abilities.damage[].hits fight.players[].abilities.damage[].crits fight.players[].abilities.damage[].max
		fight.players[].abilities.healing[].spellId fight.players[].abilities.healing[].total
		fight.players[].abilities.healing[].hits fight.players[].abilities.healing[].crits fight.players[].abilities.healing[].max
		fight.players[].abilities.healing[].overheal fight.players[].abilities.damageTaken[].spellId
		fight.players[].abilities.damageTaken[].total fight.players[].abilities.damageTaken[].hits
		fight.players[].abilities.damageTaken[].crits fight.players[].abilities.damageTaken[].max
		fight.enemies[].damageTaken fight.enemies[].damageDone
		fight.deaths[].player fight.deaths[].atMs fight.deaths[].owners[]
		fight.deaths[].recap[].spellId fight.deaths[].recap[].amount fight.deaths[].recap[].overkill
		fight.deaths[].recap[].hp fight.deaths[].recap[].hpMax`, 0, safe},
	}
	covered := map[string]bool{}
	for _, tc := range cases {
		for _, path := range strings.Fields(tc.paths) {
			covered[path] = true
			t.Run(path, func(t *testing.T) {
				rule := ruleAt(t, path)
				for _, n := range []int64{tc.min, tc.max} {
					if err := validateRule(rule, n, path); err != nil {
						t.Fatalf("boundary %d: %v", n, err)
					}
				}
				for _, n := range []any{tc.min - 1, tc.max + 1, float64(tc.min), "0"} {
					if err := validateRule(rule, n, path); !errors.Is(err, ErrSchema) || !strings.Contains(err.Error(), path) {
						t.Fatalf("invalid %v (%T) not refused by named schema error: %v", n, n, err)
					}
				}
			})
		}
	}
	actual := map[string]bool{}
	var walk func(wireRule, string)
	walk = func(rule wireRule, path string) {
		rule = deref(rule)
		switch rule.Kind {
		case "integer":
			actual[path] = true
		case "array":
			walk(*rule.Items, path+"[]")
		case "object":
			for key, child := range rule.Fields {
				walk(child, path+"."+key)
			}
		}
	}
	for _, root := range []string{"browse", "fight", "manifest"} {
		walk(wireSchema[root], root)
	}
	if !reflect.DeepEqual(actual, covered) {
		t.Fatalf("numeric inventory drift: actual=%v expected=%v", actual, covered)
	}
	t.Logf("pinned %d numeric field paths", len(covered))
}

func deref(rule wireRule) wireRule {
	for rule.Ref != "" {
		rule = wireSchema[rule.Ref]
	}
	return rule
}
func ruleAt(t *testing.T, path string) wireRule {
	t.Helper()
	parts := strings.Split(path, ".")
	rule := wireSchema[parts[0]]
	for _, part := range parts[1:] {
		rule = deref(rule)
		array := strings.HasSuffix(part, "[]")
		var ok bool
		rule, ok = rule.Fields[strings.TrimSuffix(part, "[]")]
		if !ok {
			t.Fatalf("missing schema field %s", path)
		}
		if array {
			rule = *deref(rule).Items
		}
	}
	return rule
}

func ruleValue(rule wireRule) any {
	if rule.Nullable {
		return nil
	}
	rule = deref(rule)
	switch rule.Kind {
	case "integer":
		if rule.Min != nil {
			return *rule.Min
		}
		return int64(0)
	case "string":
		if len(rule.Enum) > 0 {
			return rule.Enum[0]
		}
		return "Synthetic"
	case "hash", "fightId":
		return strings.Repeat("a", 64)
	case "boolean":
		return false
	case "array":
		return []any{}
	case "object":
		v := object{}
		for key, child := range rule.Fields {
			if !child.Optional {
				v[key] = ruleValue(child)
			}
		}
		return v
	}
	panic("unknown fixture rule")
}

func TestWireArrayLimits(t *testing.T) {
	for _, tc := range []struct {
		paths string
		max   int
	}{
		{"browse.fights", -1}, // No total-summary cap; the 400 limit applies only to slices.
		{"fight.raid.damage fight.raid.healing fight.raid.damageTaken", 300},
		{"fight.players[].series.damage fight.players[].series.healing fight.players[].series.damageTaken", 240},
		{"fight.players[].abilities.damage fight.players[].abilities.healing", 21},
		{"fight.players[].abilities.damageTaken", 11},
		{"fight.enemies", 30}, {"fight.deaths[].recap", 25},
		{"manifest.fights", 400}, {"manifest.extras", 3000},
	} {
		for _, path := range strings.Fields(tc.paths) {
			t.Run(path, func(t *testing.T) {
				rule := deref(ruleAt(t, path))
				if tc.max < 0 {
					if rule.Max != nil {
						t.Fatal("unexpected summary cap")
					}
					return
				}
				rows := make([]any, tc.max+1)
				for i := range rows {
					rows[i] = ruleValue(*rule.Items)
				}
				if err := validateRule(rule, rows[:tc.max], path); err != nil {
					t.Fatal(err)
				}
				if err := validateRule(rule, rows, path); !errors.Is(err, ErrSchema) {
					t.Fatal("array overflow admitted", err)
				}
			})
		}
	}
}

func TestWireSchemaShapeAndText(t *testing.T) {
	for _, name := range []string{"browse", "fight", "manifest"} {
		v := ruleValue(wireSchema[name]).(object)
		if err := validateWire(name, v); err != nil {
			t.Fatal(err)
		}
		v["unexpected"] = 0
		if !errors.Is(validateWire(name, v), ErrSchema) {
			t.Fatal("unknown field admitted")
		}
		delete(v, "unexpected")
		delete(v, "formatVersion")
		if !errors.Is(validateWire(name, v), ErrSchema) {
			t.Fatal("required field absent")
		}
	}
	for _, s := range []string{strings.Repeat("x", 256), strings.Repeat("\U0001f600", 128)} {
		if err := validateRule(wireSchema["text"], s, "text"); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{"", strings.Repeat("x", 257), strings.Repeat("\U0001f600", 129), string([]byte{255})} {
		if !errors.Is(validateRule(wireSchema["text"], s, "text"), ErrSchema) {
			t.Fatal("invalid text admitted")
		}
	}
	keys := []string{"class", "spec", "role", "outcome", "cause", "suggestedCause", "extraKind"}
	sort.Strings(keys)
	for _, key := range keys {
		if !errors.Is(validateRule(wireSchema[key], "unknown", key), ErrSchema) {
			t.Fatal("unknown enum admitted", key)
		}
	}
}
