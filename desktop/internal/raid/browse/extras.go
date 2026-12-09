package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"log"
	"reflect"
	"sort"
	"sync"
)

// Night is the immutable identity and player-number mapping given to extensions.
// Players are ordered exactly as browse.players. Do not mutate it or the fights.
type Night struct {
	ID, Revision string
	Players      []model.Actor
}

// Extra is implemented by the events, auras, positions and gear lanes. Write must
// be deterministic and read-only, and safe for concurrent Encode calls. Fights
// are in night-file order, including pulls whose base slice was not selected.
// A Write error omits this lane (including partial results), not the whole pack.
type Extra interface {
	Kind() string
	Write(night Night, fights []model.Fight) ([]ExtraObject, error)
}

// ExtraObject owns one canonical JSON value. Empty FightID means night-level.
// Seq is 0..999; it need not be contiguous (retained first/last event chunks).
// Value uses result.Canonical's types; it must carry kind, and any fightId/seq
// fields it carries must agree with this descriptor. No path is supplied here.
//
// Lean, when not nil, is Value without the additions of this app version
// that an earlier one did not write (the auras extra's snapshot-only rows),
// in the same descriptor. A pack commits a lane's lean objects instead
// whenever its full objects would leave out a lane the lean ones leave room
// for, so those additions never cost an extra the earlier version kept.
type ExtraObject struct {
	FightID string
	Seq     int
	Value   map[string]any
	Lean    map[string]any
}
type ExtraDigest struct {
	Kind    string  `json:"kind"`
	FightID *string `json:"fightId"`
	Seq     int     `json:"seq"`
	Digest
}
type registeredExtra struct {
	kind   string
	writer Extra
}

// Registry is caller-owned: register each enabled lane at composition time.
// Its zero value is ready. It must not be copied after first use. Registration
// and encoding are synchronized; a call uses a fixed snapshot of registrations.
type Registry struct {
	mu      sync.RWMutex
	writers map[string]Extra
}

func (r *Registry) Register(extra Extra) error {
	if extra == nil {
		return fmt.Errorf("browse: nil extra")
	}
	v := reflect.ValueOf(extra)
	if v.Kind() == reflect.Pointer && v.IsNil() {
		return fmt.Errorf("browse: nil extra")
	}
	kind := extra.Kind()
	switch kind {
	case "events", "auras", "positions", "gear":
	default:
		return fmt.Errorf("browse: unknown extra kind")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.writers == nil {
		r.writers = map[string]Extra{}
	}
	if _, ok := r.writers[kind]; ok {
		return fmt.Errorf("browse: duplicate extra kind")
	}
	r.writers[kind] = extra
	return nil
}

// Encode defaults to format 2; explicit format 1 does not call extensions. Adding extras leaves base browse/fight JSON
// and gzip bytes unchanged; an empty registry emits an empty extras list.
// Kinds returns the registered kinds, sorted. It only reads the registry.
func (r *Registry) Kinds() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	kinds := make([]string, 0, len(r.writers))
	for kind := range r.writers {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	return kinds
}

func (r *Registry) Encode(in Input) (Pack, error) {
	r.mu.RLock()
	extras := make([]registeredExtra, 0, len(r.writers))
	for k, w := range r.writers {
		extras = append(extras, registeredExtra{k, w})
	}
	r.mu.RUnlock()
	sort.Slice(extras, func(i, j int) bool { return extras[i].kind < extras[j].kind })
	return encode(in, limits, extras...)
}

// StreamExtra is an Extra that writes one fight at a time. Encode prefers it
// to Write: Begin once per Encode (per-call state stays out of the shared
// writer), then Fight once per fight in night-file order (including pulls
// whose base slice was not selected) from the same replay pass that builds
// the base slices, then Finish once after the last fight. The fight is
// borrowed for the call: a stream must not retain it or any slice or map of
// it, so only one detailed fight is resident at a time. A stream's objects
// must equal what Write returns for the whole night (writeStreamed).
type StreamExtra interface {
	Extra
	Begin(night Night) FightStream
}

// FightStream is one Encode's state for a StreamExtra. Any error omits the
// lane exactly as a Write error does; no further calls are made after it.
type FightStream interface {
	Fight(f model.Fight) ([]ExtraObject, error)
	Finish() ([]ExtraObject, error)
}

// writeStreamed is Write for a StreamExtra: the whole-night API and the
// per-fight stream share one implementation, so their objects are identical.
func writeStreamed(x StreamExtra, night Night, fights []model.Fight) ([]ExtraObject, error) {
	s := x.Begin(night)
	out := []ExtraObject{}
	for _, f := range fights {
		objects, err := s.Fight(f)
		if err != nil {
			return nil, err
		}
		out = append(out, objects...)
	}
	objects, err := s.Finish()
	if err != nil {
		return nil, err
	}
	return append(out, objects...), nil
}

// extraRun is one registered lane during one Encode. Each object is checked
// and serialized as soon as the writer returns it, so a stream holds only its
// finished parts (which the pack publishes anyway), never the fights.
type extraRun struct {
	registeredExtra
	stream   FightStream // nil: a whole-night writer, called once at the end
	seen     map[string]bool
	prepared []preparedExtra
	gzip     int
	err      error
	// leaner: some object carried a Lean value. prepared then holds both
	// forms; part (and gzip, err) are the lean form's, which the earlier
	// version wrote, and full the Value's. fullOver: the full form broke a
	// limit the lean form keeps, so only the lean form can be committed.
	leaner, fullOver bool
	fullGzip         int
}
type preparedExtra struct {
	fightID    string
	seq        int
	part       Part
	digest     Digest
	full       Part // equal to part unless the object carried a Lean value
	fullDigest Digest
}

func beginExtras(night Night, extras []registeredExtra) (runs []*extraRun, wholeNight bool) {
	for _, x := range extras {
		run := &extraRun{registeredExtra: x, seen: map[string]bool{}}
		if s, ok := x.writer.(StreamExtra); ok {
			run.stream = s.Begin(night)
		} else {
			wholeNight = true
		}
		runs = append(runs, run)
	}
	return runs, wholeNight
}

// feedExtras hands one replayed fight to every streaming lane still healthy.
func feedExtras(runs []*extraRun, doc document, order map[string]int, f model.Fight, bounds budgets) {
	for _, run := range runs {
		if run.stream == nil || run.err != nil {
			continue
		}
		objects, err := run.stream.Fight(f)
		if err != nil {
			run.fail(fmt.Errorf("browse: %s writer failed: %w", run.kind, err))
			continue
		}
		run.prepare(objects, doc, order, bounds)
	}
}

func (run *extraRun) fail(err error) {
	run.err, run.prepared = err, nil
}

// prepare applies appendExtra's per-object contract checks and serialization.
// Refusals that can only grow (object count, one part's size, the lane's own
// gzip total) fail early; each would refuse the lane at commit anyway. For an
// object with a Lean value both forms are checked and serialized: the lean
// form decides the lane exactly as the earlier version's object did, and a
// full form over a limit only marks the lane fullOver.
func (run *extraRun) prepare(objects []ExtraObject, doc document, order map[string]int, bounds budgets) {
	if run.err != nil {
		return
	}
	for _, x := range objects {
		_, known := order[x.FightID]
		key := fmt.Sprintf("%s/%d", x.FightID, x.Seq)
		if !known || x.Seq < 0 || x.Seq > 999 || run.seen[key] || x.Value["kind"] != run.kind || (x.Lean != nil && x.Lean["kind"] != run.kind) {
			run.fail(fmt.Errorf("browse: invalid extra descriptor"))
			return
		}
		run.seen[key] = true
		value, err := extraEnvelope(x.Value, x)
		if err != nil {
			run.fail(err)
			return
		}
		lean := value
		if x.Lean != nil {
			if lean, err = extraEnvelope(x.Lean, x); err != nil {
				run.fail(err)
				return
			}
		}
		target := x.FightID
		if target == "" {
			target = "night"
		}
		name := fmt.Sprintf("x/%s/%s/%03d.json.gz", run.kind, target, x.Seq)
		part, digest, err := makePart(doc, name, lean)
		if err != nil {
			run.fail(err)
			return
		}
		full, fullDigest := part, digest
		if x.Lean != nil {
			run.leaner = true
			if full, fullDigest, err = makePart(doc, name, value); err != nil {
				run.fullOver = true
			}
		}
		run.gzip += len(part.Gzip)
		run.fullGzip += len(full.Gzip)
		if len(run.prepared) >= bounds.MaxExtras || len(run.prepared) >= bounds.MaxObjects || len(part.JSON) > bounds.ExtraJSONBytes || len(part.Gzip) > bounds.SliceBytes || run.gzip > bounds.Format2Bytes {
			run.fail(ErrLimit)
			return
		}
		if len(full.JSON) > bounds.ExtraJSONBytes || len(full.Gzip) > bounds.SliceBytes || run.fullGzip > bounds.Format2Bytes {
			run.fullOver = true
		}
		run.prepared = append(run.prepared, preparedExtra{x.FightID, x.Seq, part, digest, full, fullDigest})
	}
}

// extraEnvelope checks a value's fightId and seq fields against its
// descriptor and returns it with seq normalized to the descriptor's integer.
func extraEnvelope(v map[string]any, x ExtraObject) (map[string]any, error) {
	if id, ok := v["fightId"]; ok && id != x.FightID && !(id == nil && x.FightID == "") {
		return nil, ErrBinding
	}
	if seq, ok := v["seq"]; ok {
		n, integer := wireInteger(seq)
		if !integer || n != int64(x.Seq) {
			return nil, ErrBinding
		}
		// Normalize only the envelope field, without mutating the writer's
		// map or expanding result.Canonical's supported payload types.
		value := make(object, len(v))
		for k, f := range v {
			value[k] = f
		}
		value["seq"] = n
		return value, nil
	}
	return v, nil
}

// appendExtras finishes each lane, then commits the lanes in kind order, each
// as one optional transaction on a candidate copy. On failure the candidate,
// including any already-built prefix, is discarded: base and other-lane bytes
// stay unchanged, and no payload or error text is logged.
//
// The pack the earlier version wrote is the commit of every lane's lean form.
// A lane with a Lean value is committed in its full form only when that
// still commits every lane the all-lean commit keeps; otherwise its lean
// form is, so the additions never cost an extra the earlier version kept.
func appendExtras(out *Pack, doc document, order map[string]int, night Night, runs []*extraRun, fights func() []model.Fight, bounds budgets) {
	for _, run := range runs {
		if run.err == nil {
			var objects []ExtraObject
			var err error
			if run.stream != nil {
				objects, err = run.stream.Finish()
			} else {
				objects, err = run.writer.Write(night, fights())
			}
			if err != nil {
				run.fail(fmt.Errorf("browse: %s writer failed: %w", run.kind, err))
			}
			run.prepare(objects, doc, order, bounds)
		}
	}
	full := make([]bool, len(runs))
	pack, kept := commitExtras(*out, order, runs, full, bounds)
	for i, run := range runs {
		if !run.leaner || run.fullOver || run.err != nil {
			continue
		}
		full[i] = true
		p, k := commitExtras(*out, order, runs, full, bounds)
		covers := true
		for j := range runs {
			covers = covers && (k[j] || !kept[j])
		}
		if !covers {
			full[i] = false
			continue
		}
		pack, kept = p, k
	}
	for i, run := range runs {
		if !kept[i] {
			// One fixed wording for Write errors and contract refusals alike.
			log.Printf("browse: %s extra omitted after writer failure", run.kind)
		}
	}
	*out = pack
}

// commitExtras commits the lanes in kind order on a copy of out, each in its
// full form where full says so, else its lean form, and reports which were kept.
func commitExtras(out Pack, order map[string]int, runs []*extraRun, full []bool, bounds budgets) (Pack, []bool) {
	kept := make([]bool, len(runs))
	for i, run := range runs {
		candidate := out
		candidate.Parts = append([]Part(nil), out.Parts...)
		candidate.Manifest.Extras = append([]ExtraDigest{}, out.Manifest.Extras...)
		if run.err != nil || commitExtra(&candidate, order, run, full[i], bounds) != nil {
			continue
		}
		out, kept[i] = candidate, true
	}
	return out, kept
}

func commitExtra(out *Pack, order map[string]int, run *extraRun, full bool, bounds budgets) error {
	objects := run.prepared
	if len(out.Manifest.Extras)+len(objects) > bounds.MaxExtras || len(out.Parts)+len(objects) > bounds.MaxObjects {
		return ErrLimit
	}
	sort.Slice(objects, func(i, j int) bool {
		a, b := objects[i], objects[j]
		if order[a.fightID] != order[b.fightID] {
			return order[a.fightID] < order[b.fightID]
		}
		return a.seq < b.seq
	})
	for _, x := range objects {
		part, digest := x.part, x.digest
		if full {
			part, digest = x.full, x.fullDigest
		}
		if out.Manifest.TotalBytes+len(part.Gzip) > bounds.Format2Bytes {
			return ErrLimit
		}
		var id *string
		if x.fightID != "" {
			copyID := x.fightID
			id = &copyID
		}
		part.Number = len(out.Parts)
		out.Parts = append(out.Parts, part)
		out.Manifest.Extras = append(out.Manifest.Extras, ExtraDigest{Kind: run.kind, FightID: id, Seq: x.seq, Digest: digest})
		out.Manifest.TotalBytes += len(part.Gzip)
	}
	return nil
}
