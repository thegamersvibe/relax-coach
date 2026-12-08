package fights

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Every Build with details in this package's tests is replayed through Stream,
// which must hand over the same detailed fights and return the same Result
// minus fight events and timelines.
// Replays run after all tests, so counting callbacks in a test see one read.
type parityCase struct {
	events  []model.Event
	p       Params
	want    Result
	wantErr error
	test    string
}

// deepCopy snapshots events: some tests edit an event's pointed-to fields
// after building, which must not leak into the replay.
func deepCopy[T any](v T) T {
	return copyValue(reflect.ValueOf(v)).Interface().(T)
}

func copyValue(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Elem().Type())
		out.Elem().Set(copyValue(v.Elem()))
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			out.Index(i).Set(copyValue(v.Index(i)))
		}
		return out
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		for it := v.MapRange(); it.Next(); {
			out.SetMapIndex(it.Key(), copyValue(it.Value()))
		}
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		out.Set(v) // unexported fields stay shallow
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				out.Field(i).Set(copyValue(v.Field(i)))
			}
		}
		return out
	}
	return v
}

// caller names the test function that called Build.
func caller() string {
	pc := make([]uintptr, 32)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	for {
		f, more := frames.Next()
		if i := strings.LastIndex(f.Function, ".Test"); i >= 0 {
			return f.Function[i+1:]
		}
		if !more {
			return "?"
		}
	}
}

var (
	parityMu    sync.Mutex
	parityCases []parityCase
)

func init() {
	buildObserver = func(events []model.Event, p Params, want Result, wantErr error) {
		if p.DetailsFor == nil || p.stream != nil {
			return
		}
		parityMu.Lock()
		parityCases = append(parityCases, parityCase{deepCopy(events), p, deepCopy(want), wantErr, caller()})
		parityMu.Unlock()
	}
}

func replayParity() (checked int, failures []string) {
	for i, c := range parityCases {
		msg := func() (msg string) {
			defer func() {
				if r := recover(); r != nil {
					msg = fmt.Sprintf("panic: %v", r)
				}
			}()
			return streamParity(c.events, c.p, c.want, c.wantErr)
		}()
		if msg != "" {
			failures = append(failures, fmt.Sprintf("build #%d in %s: %s", i, c.test, msg))
		}
		checked++
	}
	return checked, failures
}

func streamParity(events []model.Event, p Params, want Result, wantErr error) string {
	decode := func(_ io.Reader, emit func(model.Event)) error {
		for _, e := range events {
			emit(e)
		}
		return nil
	}
	var seen []model.Fight
	got, err := Stream(bytes.NewReader(nil), decode, p, func(s StreamedFight) error {
		if s.FightIndex >= len(s.Run.Fights) {
			return fmt.Errorf("fight index %d outside run of %d", s.FightIndex, len(s.Run.Fights))
		}
		seen = append(seen, s.Fight)
		return nil
	})
	if (err == nil) != (wantErr == nil) {
		return fmt.Sprintf("error mismatch: Build %v, Stream %v", wantErr, err)
	}
	if err != nil {
		return ""
	}
	var detailed []model.Fight
	for ri := range want.Runs {
		r := &want.Runs[ri]
		for fi := range r.Fights {
			if p.DetailsFor(r.Fights[fi]) || len(r.Fights[fi].Events) > 0 {
				detailed = append(detailed, r.Fights[fi])
			}
		}
	}
	if len(seen) != len(detailed) {
		return fmt.Sprintf("streamed %d fights, Build detailed %d", len(seen), len(detailed))
	}
	for i := range seen {
		if d := diff("fight", reflect.ValueOf(seen[i]), reflect.ValueOf(detailed[i])); d != "" {
			return fmt.Sprintf("streamed fight %d: %s", i, d)
		}
	}
	stripped := want
	stripped.Runs = slices.Clone(want.Runs)
	for ri := range stripped.Runs {
		r := &stripped.Runs[ri]
		r.Fights, r.Details = slices.Clone(r.Fights), slices.Clone(r.Details)
		for fi := range r.Fights {
			r.Fights[fi].Events = nil
		}
		for di := range r.Details {
			r.Details[di].Timelines = nil
		}
	}
	for ri := range got.Runs {
		for di := range got.Runs[ri].Details {
			got.Runs[ri].Details[di].Timelines = nil // index-mode details keep an empty map
		}
	}
	// Read hashes its input; Build has none. Everything else must match.
	got.Source, stripped.Source = Source{}, Source{}
	for ri := range got.Runs {
		got.Runs[ri].Source = Source{}
		stripped.Runs[ri].Source = Source{}
	}
	return diff("result", reflect.ValueOf(got), reflect.ValueOf(stripped))
}

// diff names the first differing path, descending structs and slices.
func diff(path string, a, b reflect.Value) string {
	if reflect.DeepEqual(a.Interface(), b.Interface()) {
		return ""
	}
	switch a.Kind() {
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			if !a.Type().Field(i).IsExported() {
				continue
			}
			if d := diff(path+"."+a.Type().Field(i).Name, a.Field(i), b.Field(i)); d != "" {
				return d
			}
		}
	case reflect.Slice:
		if a.Len() == b.Len() {
			for i := 0; i < a.Len(); i++ {
				if d := diff(fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i)); d != "" {
					return d
				}
			}
		}
	}
	return fmt.Sprintf("%s: stream %.300v, build %.300v", path, a.Interface(), b.Interface())
}

// TestMain fails the package when any replayed Build disagreed with Stream.
func TestMain(m *testing.M) {
	code := runIsolatedConfig(m)
	checked, failures := replayParity()
	for i, f := range failures {
		if i < 12 {
			fmt.Fprintln(os.Stderr, "Stream parity:", f)
		}
	}
	if len(failures) > 0 {
		fmt.Fprintf(os.Stderr, "Stream parity: %d of %d detailed Builds differ\n", len(failures), checked)
		code = 1
	} else if testing.Verbose() {
		fmt.Printf("Stream matched %d detailed Builds\n", checked)
	}
	os.Exit(code)
}
