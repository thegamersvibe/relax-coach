package browse

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func requireSchemaRefusal(t *testing.T, p Pack, err error, field string) {
	t.Helper()
	if !errors.Is(err, ErrSchema) || !strings.Contains(err.Error(), ": "+field+" ") || !reflect.DeepEqual(p, Pack{}) {
		t.Fatalf("want %s refusal and zero pack; error=%v parts=%d", field, err, len(p.Parts))
	}
}

func TestSummaryValidationPrecedesSliceValidation(t *testing.T) {
	in := boundarySchemaInput(t, "relative-start")
	if _, err := Encode(in); err != nil {
		t.Fatal("valid boundary control", err)
	}
	// Both absolute clocks are safe; their relative difference is not. Refuse
	// this summary before constructing/validating its slice or the final index.
	in.Result.Fights[1].StartMs = 1
	in.Result.Fights[1].EndMs = 1
	in.Result.Fights[1].Events[0].TimeMs = 1
	activity(&in, -1)
	in.Result.Scores[0].Fights[0].FightID = in.Result.Fights[1].ID
	rebind(t, &in)
	p, err := Encode(in)
	requireSchemaRefusal(t, p, err, "summary.startMs")
}

func TestBrowseValidationRejectsUnknownClass(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	f.Classes = map[string]string{f.Players[0].ID: "MAGE"}
	rebind(t, &in)
	if _, err := Encode(in); err != nil {
		t.Fatal("known class control", err)
	}
	f.Classes[f.Players[0].ID] = "UNKNOWN_CLASS"
	rebind(t, &in)
	p, err := Encode(in)
	requireSchemaRefusal(t, p, err, "browse.players[0].class")
}

func TestManifestValidationUsesSchemaBudget(t *testing.T) {
	in := sample(t)
	control, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	// Budgets currently prevent invalid manifests by construction. Tighten the
	// reader rule alone to prove the final validation remains independent of
	// those budgets. Use a detached map and restore it; this test is not parallel.
	saved := wireSchema
	t.Cleanup(func() { wireSchema = saved })
	var rules map[string]wireRule
	if err := json.Unmarshal(schemaData, &rules); err != nil {
		t.Fatal(err)
	}
	wireSchema = rules
	rule := rules["manifest"].Fields["totalBytes"]
	ceiling := int64(control.Manifest.TotalBytes)
	rule.Max = &ceiling
	rules["manifest"].Fields["totalBytes"] = rule
	if p, err := Encode(in); err != nil || !reflect.DeepEqual(p, control) {
		t.Fatal("exact schema budget control", err)
	}
	ceiling--
	p, err := Encode(in)
	requireSchemaRefusal(t, p, err, "manifest.totalBytes")
}

func TestWireIntegerUnsignedBounds(t *testing.T) {
	type namedUint uint64
	for _, v := range []any{uint64(0), uint64(maxSafe), namedUint(maxSafe), uint(maxSafe), uintptr(maxSafe)} {
		if n, ok := wireInteger(v); !ok || n < 0 || n > maxSafe {
			t.Fatalf("safe %T rejected: %d, %v", v, n, ok)
		}
	}
	for _, v := range []any{uint64(maxSafe + 1), ^uint64(0), namedUint(maxSafe + 1), namedUint(^uint64(0)), uint(maxSafe + 1), uintptr(maxSafe + 1)} {
		if n, ok := wireInteger(v); ok {
			t.Fatalf("unsafe %T accepted as %d", v, n)
		}
	}
}

func TestValidateInputDeathWindowBounds(t *testing.T) {
	in := sample(t)
	var doc document
	if err := json.Unmarshal(in.NightFile.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	// Call the preflight itself: Encode's separate missing-input guard must
	// not mask a zero-accepting lower bound here.
	for _, n := range []int64{1, maxSafe} {
		in.DeathWindowMs = n
		if err := validateInput(in, doc); err != nil {
			t.Fatal("valid death-window boundary", err)
		}
	}
	for _, n := range []int64{-1, 0, maxSafe + 1} {
		in.DeathWindowMs = n
		err := validateInput(in, doc)
		if !errors.Is(err, ErrSchema) || !strings.Contains(err.Error(), ": deathWindowMs ") {
			t.Fatalf("death window %d did not return named schema error: %v", n, err)
		}
	}
}
