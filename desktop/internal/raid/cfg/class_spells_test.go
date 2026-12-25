package cfg_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassSpellsValidation(t *testing.T) {
	t.Parallel()
	const row = `{"id":71,"class":"WARRIOR","source":"synthetic public spell data"}`
	for _, tc := range []struct{ name, rows string }{
		{"unknown class", strings.Replace(row, "WARRIOR", "UNKNOWN", 1)},
		{"duplicate id", row + "," + row},
		{"missing source", strings.Replace(row, `,"source":"synthetic public spell data"`, "", 1)},
		{"empty source", strings.Replace(row, "synthetic public spell data", " ", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyValidationData(t)
			b := []byte(`{"schema":1,"version":"1.0.0","source":"synthetic","spells":[` + tc.rows + `]}`)
			if err := os.WriteFile(filepath.Join(dir, "class-spells.json"), b, 0600); err != nil {
				t.Fatal(err)
			}
			if c, err := cfg.Load(dir); err == nil || c != nil {
				t.Fatal("invalid class spells accepted")
			}
		})
	}
}
