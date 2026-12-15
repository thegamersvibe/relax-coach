package pipeline

import (
	"errors"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/prepread"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// PrepResult is the prep store matched to one run's night window.
type PrepResult struct {
	WindowStartS, WindowEndS int64
	Reports                  []model.PrepReport
	Matched                  map[string][]model.PrepReport
	Unmatched                []model.PrepReport
	Diagnostics              prepread.Report
	Scores                   []model.NightScore
}

// Prep matches the prep store to a run's night window. offsetH reports fight i's
// first decoded event's clock offset, so index-only fights can be used.
func Prep(data []byte, fights []model.Fight, offsetH func(int) (int8, bool)) (PrepResult, error) {
	firstS, lastS, err := prepWindow(fights, offsetH)
	if err != nil {
		return PrepResult{}, err
	}
	// Parse owns the two-hour lookback. Passing WindowStartS here would apply it
	// twice. These arguments yield [floor(first UTC - 2h), ceil(last UTC)].
	reports, diagnostics := prepread.Parse(data, firstS, lastS)
	names := []string{}
	for _, f := range fights {
		for _, p := range f.Players {
			names = append(names, p.Name)
		}
	}
	matched, unmatched := score.MatchPrep(reports, names)
	return PrepResult{WindowStartS: firstS - 2*int64(time.Hour/time.Second), WindowEndS: lastS, Reports: reports, Matched: matched, Unmatched: unmatched, Diagnostics: diagnostics}, nil
}

// prepWindow is the run's prep window as Prep and the excerpt scope (PrepScope)
// both use it: each fight's UTC milliseconds are its wall-clock milliseconds
// minus its first event's offset hours; firstS floors the earliest start and
// lastS ceils the latest end, in seconds, without the lookback.
func prepWindow(fights []model.Fight, offsetH func(int) (int8, bool)) (int64, int64, error) {
	const msPerSecond = int64(time.Second / time.Millisecond)
	const msPerHour = int64(time.Hour / time.Millisecond)
	if len(fights) == 0 {
		return 0, 0, errors.New("prep requires at least one fight")
	}
	var firstUTC, lastUTC int64
	for i, f := range fights {
		hours, ok := offsetH(i)
		if !ok {
			return 0, 0, errors.New("prep requires the first event's clock offset")
		}
		offset := int64(hours) * msPerHour
		start, end := f.StartMs-offset, f.EndMs-offset
		if start < 0 || end < start {
			return 0, 0, errors.New("invalid prep fight bounds")
		}
		if i == 0 || start < firstUTC {
			firstUTC = start
		}
		if i == 0 || end > lastUTC {
			lastUTC = end
		}
	}
	return firstUTC / msPerSecond, (lastUTC + msPerSecond - 1) / msPerSecond, nil
}
