package browse

import (
	"errors"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestActivityCacheMeasuresOncePerFight(t *testing.T) {
	in := sample(t)
	first := in.Result.Fights[0]
	second := first
	second.ID += ":1"
	second.Events = nil
	cache := ActivityCache{}
	calls := 0
	measure := func(f model.Fight, c cfg.Config) (map[string]model.Opt, error) {
		calls++
		return score.ActiveTimes(f, c)
	}
	for range []int{1, 2} {
		for _, f := range []model.Fight{first, second} {
			got, err := cache.measure(f, in.Config, measure)
			want, wantErr := score.ActiveTimes(f, in.Config)
			if err != nil || wantErr != nil || !reflect.DeepEqual(got, want) {
				t.Fatal("cached measurement changed activity facts", err, wantErr)
			}
		}
	}
	if calls != 2 || len(cache) != 2 {
		t.Fatalf("activity recomputed across formats: calls=%d entries=%d", calls, len(cache))
	}
	// A new build owns a fresh cache, even when a fight ID is reused.
	fresh := ActivityCache{}
	if _, err := fresh.measure(first, in.Config, measure); err != nil || calls != 3 {
		t.Fatal("activity cache leaked into another build", err)
	}
}

func TestCachedActivityFormatsMatchFresh(t *testing.T) {
	in := sample(t)
	in.Activity = ActivityCache{}
	for _, version := range []int{1, 2, 1} {
		in.FormatVersion = version
		got, err := Encode(in)
		fresh := in
		fresh.Activity = nil
		want, freshErr := Encode(fresh)
		if err != nil || freshErr != nil || !reflect.DeepEqual(got, want) || len(in.Activity) != len(in.Result.Fights) {
			t.Fatalf("format %d differs with cached activity: %v %v", version, err, freshErr)
		}
	}
}

func TestActivityCacheDoesNotCacheRefusals(t *testing.T) {
	in := sample(t)
	cache := ActivityCache{}
	failure := errors.New("measurement refused")
	if _, err := cache.measure(in.Result.Fights[0], in.Config, func(model.Fight, cfg.Config) (map[string]model.Opt, error) { return nil, failure }); !errors.Is(err, failure) || len(cache) != 0 {
		t.Fatal("measurement refusal was hidden or cached", err)
	}
	if _, err := cache.measure(in.Result.Fights[0], in.Config, score.ActiveTimes); err != nil || len(cache) != 1 {
		t.Fatal("fresh successful measurement was not retained", err)
	}
}
