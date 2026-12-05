package browse

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"unicode/utf16"
)

// ErrSchema means a field cannot be read by the site's browse schema. Refusals
// identify the field, never include player names or silently clamp a value.
var ErrSchema = errors.New("browse: site schema violation")

// The field-by-field format-2 mirror is pinned in schema.json. Its coverage
// metadata additions require the companion site PR described in README.md; the
// independent site snapshot still guards that unresolved compatibility gap. Keep numeric
// bounds here, not in result.Canonical: other publications have other schemas.
//
//go:embed schema.json
var schemaData []byte

type wireRule struct {
	Ref                string
	Kind               string
	Nullable, Optional bool
	Min, Max           *int64
	Enum               []string
	Fields             map[string]wireRule
	Items              *wireRule
}

var wireSchema = func() map[string]wireRule {
	var rules map[string]wireRule
	if err := json.Unmarshal(schemaData, &rules); err != nil {
		panic(err)
	}
	return rules
}()

func schemaError(path, reason string) error {
	return fmt.Errorf("%w: %s %s", ErrSchema, path, reason)
}

// wireInteger normalizes every Go integer kind, including named types, without
// a float round trip or unsigned overflow. Floats/strings/decimals are not ints.
func wireInteger(value any) (int64, bool) {
	v := reflect.ValueOf(value)
	if !v.IsValid() {
		return 0, false
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n := v.Int()
		return n, n >= -maxSafe && n <= maxSafe
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		n := v.Uint()
		return int64(n), n <= maxSafe
	}
	return 0, false
}

func schemaNumber(path string, value any, lo, hi int64) error {
	n, ok := wireInteger(value)
	if !ok || n < lo || n > hi {
		return schemaError(path, fmt.Sprintf("must be an integer in [%d, %d]", lo, hi))
	}
	return nil
}

func validateWire(name string, value object) error {
	rule, ok := wireSchema[name]
	if !ok {
		return schemaError(name, "has no schema")
	}
	return validateRule(rule, value, name)
}

func validateRule(rule wireRule, value any, path string) error {
	if value == nil && rule.Nullable {
		return nil
	}
	if rule.Ref != "" {
		next, ok := wireSchema[rule.Ref]
		if !ok {
			return schemaError(path, "has an unknown schema reference")
		}
		return validateRule(next, value, path)
	}
	lo, hi := int64(0), int64(maxSafe)
	if rule.Min != nil {
		lo = *rule.Min
	}
	if rule.Max != nil {
		hi = *rule.Max
	}
	switch rule.Kind {
	case "integer":
		return schemaNumber(path, value, lo, hi)
	case "string", "hash", "fightId":
		s, ok := value.(string)
		if !ok || !validText(s) {
			return schemaError(path, "must be nonempty UTF-16 text of at most 256 units")
		}
		n := int64(len(utf16.Encode([]rune(s))))
		if n < lo || n > hi {
			return schemaError(path, "has invalid text length")
		}
		if rule.Kind == "fightId" && !fightIDPattern.MatchString(s) {
			return schemaError(path, "has invalid fight identity")
		}
		if rule.Kind == "hash" {
			if len(s) != 64 {
				return schemaError(path, "must be a lowercase SHA-256")
			}
			for _, c := range s {
				if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
					return schemaError(path, "must be a lowercase SHA-256")
				}
			}
		}
		if len(rule.Enum) > 0 {
			for _, allowed := range rule.Enum {
				if s == allowed {
					return nil
				}
			}
			return schemaError(path, "has an unknown enum value")
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return schemaError(path, "must be boolean")
		}
	case "array":
		items, ok := value.([]any)
		if !ok || int64(len(items)) < lo || int64(len(items)) > hi {
			return schemaError(path, "has invalid array length or type")
		}
		for i, item := range items {
			if err := validateRule(*rule.Items, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "object":
		fields, ok := value.(object)
		if !ok {
			return schemaError(path, "must be an object")
		}
		for key := range fields {
			if _, ok := rule.Fields[key]; !ok {
				return schemaError(path+"."+key, "is not a schema field")
			}
		}
		keys := make([]string, 0, len(rule.Fields))
		for key := range rule.Fields {
			keys = append(keys, key)
		}
		sort.Strings(keys) // Stable diagnostics if more than one field is invalid.
		for _, key := range keys {
			child := rule.Fields[key]
			v, present := fields[key]
			if !present && child.Optional {
				continue
			}
			if !present {
				return schemaError(path+"."+key, "is missing")
			}
			if err := validateRule(child, v, path+"."+key); err != nil {
				return err
			}
		}
	default:
		return schemaError(path, "has an unknown schema kind")
	}
	return nil
}
