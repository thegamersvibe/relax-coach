package result

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCanonicalRules(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{"objects use UTF-8 byte order", object{"😀": 3, "z": object{"b": 2, "a": 1}, "é": 4, "A": 0}, `{"A":0,"z":{"a":1,"b":2},"é":4,"😀":3}`},
		{"array order and lowercase literals", []any{true, false, nil, 3, -2, 0}, `[true,false,null,3,-2,0]`},
		{"integer boundaries", []any{int64(-9223372036854775808), int64(9223372036854775807)}, `[-9223372036854775808,9223372036854775807]`},
		{"fixed decimals no exponent", []any{decimal{870, 10}, decimal{0, 10}, decimal{1000, 10}, decimal{0, 100}, decimal{75, 100}, decimal{100, 100}}, `[87.0,0.0,100.0,0.00,0.75,1.00]`},
		{"only mandatory escapes", "\"\\\b\t\n\f\r\x00\x1f<> &é e\u0301\u2028\u2029", `"\"\\\u0008\u0009\u000a\u000c\u000d\u0000\u001f<> &é é` + "\u2028\u2029" + `"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := canonical(tt.value)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Fatalf("got %q; want %q", got, tt.want)
			}
			if !json.Valid(got) || bytes.HasPrefix(got, []byte{0xef, 0xbb, 0xbf}) || bytes.HasSuffix(got, []byte("\n")) {
				t.Fatalf("not canonical JSON: %q", got)
			}
		})
	}
}

func TestCanonicalRejectsInvalidUTF8AndUnsupportedValues(t *testing.T) {
	for _, value := range []any{string([]byte{0xff}), object{string([]byte{0xff}): 1}, 1.5, decimal{1, 3}} {
		if got, err := canonical(value); err == nil || got != nil {
			t.Fatalf("accepted %T: %q, %v", value, got, err)
		}
	}
	// Every control uses the long lowercase escape, not Go's short JSON escapes.
	var raw, want strings.Builder
	want.WriteByte('"')
	const hex = "0123456789abcdef"
	for i := 0; i < 32; i++ {
		raw.WriteByte(byte(i))
		want.WriteString(`\u00`)
		want.WriteByte(hex[i>>4])
		want.WriteByte(hex[i&15])
	}
	want.WriteByte('"')
	got, err := canonical(raw.String())
	if err != nil || string(got) != want.String() {
		t.Fatalf("controls: %q, %v", got, err)
	}
}
