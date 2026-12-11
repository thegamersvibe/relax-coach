package raidworker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// The reason is fixed; only the schema path is diagnostic, never either value.
type trimDifference struct{ Field string }

func (e *trimDifference) Error() string { return ErrTrimDifference.Error() + ": " + e.Field }
func (e *trimDifference) Unwrap() error { return ErrTrimDifference }

// Dictionary keys (player names, fight IDs, evidence labels) use sorted ordinal
// positions. Unknown future fields still compare, but cannot leak into a log.
const nightFields = " formatVersion kind nightId configVersion gameBuild raid instanceId name start timeMs offsetH partial loggers fights players assignments wipes id type encounterId durationMs outcome class flags night run deaths fightId cause confidence ownerKind owners suggestedCause firstDeath following player specId role score coverage parts output activity mechanics utility preparation rank baseline provisional evidence text counts atMs excludedParts unrankedReason "

var fieldPathPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(\[[0-9]+\])*(\.[A-Za-z][A-Za-z0-9]*(\[[0-9]+\])*)*$`)
var fieldNamePattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*`)

func validDifferenceField(path string) bool {
	if len(path) > 256 || !fieldPathPattern.MatchString(path) {
		return false
	}
	for _, key := range fieldNamePattern.FindAllString(path, -1) {
		if !strings.Contains(nightFields, " "+key+" ") {
			return false
		}
	}
	return true
}

// An ambiguous run in the trimmed output is never accepted.
func trimmedNightEquivalent(source Analysis, runs []Analysis) error {
	runs = unambiguous(runs)
	if len(runs) != 1 || !runs[0].matches(source.NightID) {
		return ErrNightIdentity
	}
	var a, b map[string]any
	for _, item := range []struct {
		raw []byte
		out *map[string]any
	}{{source.Night.Bytes, &a}, {runs[0].Night.Bytes, &b}} {
		decoder := json.NewDecoder(bytes.NewReader(item.raw))
		decoder.UseNumber()
		if decoder.Decode(item.out) != nil || *item.out == nil {
			return ErrProtocol
		}
	}
	for _, key := range []string{"contentHash", "sourceLog"} {
		delete(a, key)
		delete(b, key)
	}
	if field := firstNightDifference("", a, b, false); field != "" {
		return &trimDifference{field}
	}
	return nil
}

func firstNightDifference(path string, a, b any, dictionary bool) string {
	if reflect.DeepEqual(a, b) {
		return ""
	}
	switch left := a.(type) {
	case map[string]any:
		right, ok := b.(map[string]any)
		if !ok {
			return path
		}
		keys := make([]string, 0, len(left)+len(right))
		for k := range left {
			keys = append(keys, k)
		}
		for k := range right {
			if _, ok := left[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for i, key := range keys {
			next := fmt.Sprintf("%s[%d]", path, i)
			if !dictionary && strings.Contains(nightFields, " "+key+" ") {
				next = key
				if path != "" {
					next = path + "." + key
				}
			} else if path == "" {
				// Only future, unknown root fields use this fixed schema label.
				next = fmt.Sprintf("formatVersion[%d]", i)
			}
			av, aok := left[key]
			bv, bok := right[key]
			if aok != bok {
				return next
			}
			if field := firstNightDifference(next, av, bv, key == "players" || key == "fights" || key == "counts"); field != "" {
				return field
			}
		}
	case []any:
		right, ok := b.([]any)
		if !ok {
			return path
		}
		for i := 0; i < min(len(left), len(right)); i++ {
			if field := firstNightDifference(fmt.Sprintf("%s[%d]", path, i), left[i], right[i], false); field != "" {
				return field
			}
		}
		return fmt.Sprintf("%s[%d]", path, min(len(left), len(right)))
	}
	return path
}
