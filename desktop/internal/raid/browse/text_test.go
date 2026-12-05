package browse

import (
	"strings"
	"testing"
)

func TestTextBoundsMatchJavaScriptUTF16(t *testing.T) {
	in := sample(t)
	in.Engine = strings.Repeat("🧪", 128)
	if _, err := Encode(in); err != nil {
		t.Fatal("256 UTF-16 code units must fit", err)
	}
	in.Engine += "🧪"
	if p, err := Encode(in); err == nil || len(p.Parts) != 0 {
		t.Fatal("site rejects text above 256 UTF-16 units; writer must refuse atomically")
	}
	if validText(strings.Repeat("é", 257)) || !validText(strings.Repeat("é", 256)) {
		t.Fatal("BMP boundary mismatch")
	}
}
