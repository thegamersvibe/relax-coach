// Package result writes format-version-1 night files without retaining raw events.
package result

import (
	"fmt"
	"sort"
	"strconv"
	"unicode/utf8"
)

type object = map[string]any

// Canonical encodes the night-file canonical form for sibling publication writers.
// Values may be nil, bool, int, int64, string, []any, map[string]any or
// FixedDecimal. Floating point is deliberately unsupported.
func Canonical(value any) ([]byte, error) { return canonical(value) }

// Scores are already integer tenths; coverage is already floored hundredths.
// No floating point or second rounding step belongs at the publication boundary.
type decimal struct{ value, scale int64 }

func canonical(value any) ([]byte, error) {
	out, err := appendValue(nil, value)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func appendValue(out []byte, value any) ([]byte, error) {
	switch v := value.(type) {
	case nil:
		return append(out, "null"...), nil
	case bool:
		return strconv.AppendBool(out, v), nil
	case int:
		return strconv.AppendInt(out, int64(v), 10), nil
	case int64:
		return strconv.AppendInt(out, v, 10), nil
	case string:
		return appendString(out, v)
	case FixedDecimal:
		return appendFixed(out, v)
	case decimal:
		if (v.scale != 10 && v.scale != 100) || v.value < 0 {
			return nil, fmt.Errorf("result: invalid fixed decimal")
		}
		out = strconv.AppendInt(out, v.value/v.scale, 10)
		out = append(out, '.')
		fraction := v.value % v.scale
		if v.scale == 100 && fraction < 10 {
			out = append(out, '0')
		}
		return strconv.AppendInt(out, fraction, 10), nil
	case []any:
		out = append(out, '[')
		for i, item := range v {
			if i > 0 {
				out = append(out, ',')
			}
			var err error
			out, err = appendValue(out, item)
			if err != nil {
				return nil, err
			}
		}
		return append(out, ']'), nil
	case object:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys) // Go strings compare their UTF-8 bytes, not locale order.
		out = append(out, '{')
		for i, k := range keys {
			if i > 0 {
				out = append(out, ',')
			}
			var err error
			out, err = appendString(out, k)
			if err != nil {
				return nil, err
			}
			out = append(out, ':')
			out, err = appendValue(out, v[k])
			if err != nil {
				return nil, err
			}
		}
		return append(out, '}'), nil
	default:
		return nil, fmt.Errorf("result: unsupported canonical value %T", value)
	}
}

func appendString(out []byte, value string) ([]byte, error) {
	if !utf8.ValidString(value) {
		return nil, fmt.Errorf("result: invalid UTF-8")
	}
	const hex = "0123456789abcdef"
	out = append(out, '"')
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c == '"' || c == '\\':
			out = append(out, '\\', c)
		case c < ' ':
			out = append(out, '\\', 'u', '0', '0', hex[c>>4], hex[c&15])
		default:
			out = append(out, c)
		}
	}
	return append(out, '"'), nil
}
