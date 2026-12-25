package fights

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// StreamedFight is one detailed fight exactly as Read would return it, still
// holding its events. Run is the final run metadata from the index pass: its
// fights carry no events and no roles, but bounds, players and admission are
// final. Fight and its events are valid only during the callback.
type StreamedFight struct {
	Run        *Run
	RunIndex   int // index in Result.Runs
	FightIndex int // index in Run.Fights
	Fight      model.Fight
}

// FightTooLargeError refuses a log whose single fight would not fit the
// memory budget. It is returned instead of reading on toward exhaustion.
type FightTooLargeError struct {
	StartMs int64
	Name    string
	Limit   int64
}

func (e *FightTooLargeError) Error() string {
	name := e.Name
	if name == "" {
		name = "an unnamed fight"
	}
	return fmt.Sprintf("fights: refused: the fight %q starting %s spans more than %d MiB of log text, above this build's memory budget; nothing was scored", name, time.UnixMilli(e.StartMs).UTC().Format("2 Jan 2006 15:04:05"), e.Limit>>20)
}

var errChangedBetweenPasses = errors.New("fights: the log changed while it was being read; read it again once WoW has finished writing")

// Stream reads raw twice so that no fight outlives its own scoring. The first
// pass indexes the log (no per-fight events, no timelines) and records each
// run's final actor ownership and boss-proven night membership. The second
// pass projects every fight with those final facts, handing it to each as soon
// as it ends; its events and timelines are dropped right after. The returned
// Result equals Read's with DetailsFor, minus Fight.Events and Detail.Timelines.
// An error from each stops the read and is returned unchanged.
func Stream(raw io.ReadSeeker, decode Decoder, p Params, each func(StreamedFight) error) (Result, error) {
	if raw == nil || decode == nil || each == nil || p.DetailsFor == nil {
		return Result{}, errors.New("fights: reader, decoder, callback and DetailsFor required")
	}
	start, err := raw.Seek(0, io.SeekCurrent)
	if err != nil {
		return Result{}, err
	}
	st := &streamState{}
	index := p
	index.DetailsFor, index.stream = nil, st
	first, err := Read(raw, decode, index)
	if err != nil {
		return Result{}, err
	}
	if _, err := raw.Seek(start, io.SeekStart); err != nil {
		return Result{}, err
	}
	st.first, st.each = first, each
	p.stream = st
	// Bound the detail pass to exactly the bytes the index pass read: a log WoW
	// is still appending to must not fail the read; truncation or rewriting of
	// the bytes already read still changes the hash and is refused below.
	second, err := Read(io.LimitReader(raw, first.Source.Bytes), decode, p)
	if err != nil {
		return Result{}, err
	}
	if second.Source != first.Source || len(second.Runs) != len(first.Runs) {
		return Result{}, errChangedBetweenPasses
	}
	return second, nil
}

type streamState struct {
	actors []*actorIndex // index pass: final ownership per flushed run
	kept   []int         // flushed run -> Result.Runs index, -1 when dropped
	first  Result
	each   func(StreamedFight) error
	err    error
}

func (s *streamState) streaming() bool { return s != nil && s.each != nil }

// owners returns the ownership a fight in flushed run n is projected with: the
// index pass's final state when streaming, otherwise the live state.
func (s *streamState) owners(n int, live *actorIndex) *actorIndex {
	if !s.streaming() {
		return live
	}
	if n >= len(s.actors) {
		s.fail(errChangedBetweenPasses)
		return live
	}
	return s.actors[n]
}

func (s *streamState) record(n, kept int, a *actorIndex) {
	if s == nil || s.streaming() {
		return
	}
	s.actors = append(s.actors, a)
	s.kept = append(s.kept, kept)
}

func (s *streamState) emit(n, fight int, f model.Fight, d Detail, p Params) {
	if s.err != nil {
		return
	}
	if n >= len(s.kept) || s.kept[n] < 0 || fight >= len(s.first.Runs[s.kept[n]].Fights) {
		s.fail(errChangedBetweenPasses)
		return
	}
	run := &s.first.Runs[s.kept[n]]
	f.RunContext = true
	f.RunInstanceID = runInstance(run)     // set at run end by Read; final in the index pass
	settleMeasuredRoles(f, d, run.Kind, p) // the index pass fixed the kind and classes
	applyTrashNightRole(f, run, p)
	if err := s.each(StreamedFight{Run: run, RunIndex: s.kept[n], FightIndex: fight, Fight: f}); err != nil {
		s.fail(err)
	}
}

func (s *streamState) fail(err error) {
	if s.err == nil {
		s.err = err
	}
}

func (s *streamState) failed() error {
	if s == nil {
		return nil
	}
	return s.err
}
