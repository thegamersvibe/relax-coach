package result

import (
	"fmt"
	"strconv"
)

// FixedDecimal is an exact signed decimal for extension payloads (for example,
// positions' half-yard unit and hundredth-yard origin). Value is the scaled
// integer; Scale must be 10 or 100. Unlike scores, coordinates may be negative.
// This does not relax result's private nonnegative score/coverage validation.
type FixedDecimal struct{ Value, Scale int64 }

func appendFixed(out []byte, v FixedDecimal) ([]byte, error) {
	if v.Scale != 10 && v.Scale != 100 {
		return nil, fmt.Errorf("result: invalid fixed decimal scale")
	}
	whole, fraction := v.Value/v.Scale, v.Value%v.Scale
	if v.Value < 0 {
		out = append(out, '-')
		whole = -whole
		fraction = -fraction
	}
	out = strconv.AppendInt(out, whole, 10)
	out = append(out, '.')
	if v.Scale == 100 && fraction < 10 {
		out = append(out, '0')
	}
	return strconv.AppendInt(out, fraction, 10), nil
}
