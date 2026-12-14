package score_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// #187: the night's contributing-fight set (which fights carry the score,
// at which weight, under which farm-wipe cap) is produced once, in night.go,
// and the readers that show it read that set: NightContributing (EXPLAIN)
// and NightRoleParts (the night table and comparison). Neither walks the
// night again to pick fights or weigh them, so neither can drift from the
// score.
func TestContributingReadersShareTheNightSelection(t *testing.T) {
	for file, fn := range map[string]string{"contributing.go": "NightContributing", "night_parts.go": "NightRoleParts"} {
		if err := sharesSelection(file, fn); err != nil {
			t.Errorf("%s %s: %v", file, fn, err)
		}
	}
	if t.Failed() {
		return
	}
	// Controls: a re-derived selection, weight or cap is refused.
	for _, bad := range []string{
		"w := fightWeight(f, fs, farm, runKind, c)",
		"scale := farmScale(&t.boss.weight, &t.farm.weight, c)",
		"farm := FarmWipes(runKind, fights, c)",
		"t.include(f, fs, integer(0), false, runKind, c)",
		"if fs.UnrankedReason != \"\" && !coreless { return }",
		"coreless := t.rankReason(role, c) != \"\"",
	} {
		src := "package score\nfunc NightContributing() {\n\tset := countedRole()\n\t_ = set\n\t" + bad + "\n}\n"
		if err := sharesSelectionSrc(src, "NightContributing"); err == nil {
			t.Fatalf("guard accepted %q", bad)
		}
	}
	if err := sharesSelectionSrc("package score\nfunc NightContributing() {}\n", "NightContributing"); err == nil {
		t.Fatal("guard accepted a reader that does not read the night's set")
	}
}

func sharesSelection(file, fn string) error {
	src, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return sharesSelectionSrc(string(src), fn)
}

// forbidden are the night.go internals that pick and weigh the contributing
// fights; only night.go's countedRole may call them for a reader.
var forbidden = map[string]bool{"fightWeight": true, "farmScale": true, "scoreFarmScale": true, "FarmWipes": true, "include": true, "rankReason": true, "UnrankedReason": true}

func sharesSelectionSrc(src, fn string) error {
	f, err := parser.ParseFile(token.NewFileSet(), "src.go", src, 0)
	if err != nil {
		return err
	}
	var body *ast.FuncDecl
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == fn {
			body = fd
		}
	}
	if body == nil {
		return errNotFound(fn)
	}
	var bad []string
	reads := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident: // selectors are walked down to their Sel ident
			if forbidden[x.Name] && !slices.Contains(bad, x.Name) {
				bad = append(bad, x.Name)
			}
			if x.Name == "countedRole" {
				reads = true
			}
		}
		return true
	})
	if len(bad) > 0 {
		return errString("re-derives the selection: " + strings.Join(bad, ", "))
	}
	if !reads {
		return errString("does not read countedRole")
	}
	return nil
}

type errString string

func (e errString) Error() string { return string(e) }

func errNotFound(fn string) error { return errString(fn + " not found") }
