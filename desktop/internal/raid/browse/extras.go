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
type ExtraObject struct {
	FightID string
	Seq     int
	Value   map[string]any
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
func appendExtras(out *Pack, in Input, doc document, roster []model.Actor, byID map[string]model.Fight, extras []registeredExtra, bounds budgets) error {
	fights := make([]model.Fight, 0, len(doc.Fights))
	order := map[string]int{"": 0}
	for i, f := range doc.Fights {
		fights = append(fights, byID[f.ID])
		order[f.ID] = i + 1
	}
	night := Night{ID: doc.NightID, Revision: doc.ContentHash, Players: roster}
	for _, writer := range extras {
		parts, descriptors, total := len(out.Parts), len(out.Manifest.Extras), out.Manifest.TotalBytes
		if err := appendExtra(out, night, fights, doc, order, writer, bounds); err != nil {
			// A writer is one optional transaction. Discard even an already-built
			// prefix, keep all base/other-lane bytes, and never log payload/error text.
			// Clear the dropped tail first: the backing arrays outlive the
			// reslice, and would otherwise keep the batch's buffers alive.
			clear(out.Parts[parts:])
			clear(out.Manifest.Extras[descriptors:])
			out.Parts = out.Parts[:parts]
			out.Manifest.Extras = out.Manifest.Extras[:descriptors]
			out.Manifest.TotalBytes = total
			// One fixed wording for Write errors and contract refusals alike.
			log.Printf("browse: %s extra omitted after writer failure", writer.kind)
		}
	}
	return nil
}

func appendExtra(out *Pack, night Night, fights []model.Fight, doc document, order map[string]int, writer registeredExtra, bounds budgets) error {
	objects, err := writer.writer.Write(night, fights)
	if err != nil {
		return fmt.Errorf("browse: %s writer failed: %w", writer.kind, err)
	}
	if len(out.Manifest.Extras)+len(objects) > bounds.MaxExtras || len(out.Parts)+len(objects) > bounds.MaxObjects {
		return ErrLimit
	}
	objects = append([]ExtraObject(nil), objects...)
	sort.Slice(objects, func(i, j int) bool {
		a, b := objects[i], objects[j]
		if order[a.FightID] != order[b.FightID] {
			return order[a.FightID] < order[b.FightID]
		}
		return a.Seq < b.Seq
	})
	seen := map[string]bool{}
	for _, x := range objects {
		_, known := order[x.FightID]
		key := fmt.Sprintf("%s/%d", x.FightID, x.Seq)
		if !known || x.Seq < 0 || x.Seq > 999 || seen[key] || x.Value["kind"] != writer.kind {
			return fmt.Errorf("browse: invalid extra descriptor")
		}
		seen[key] = true
		if id, ok := x.Value["fightId"]; ok && id != x.FightID && !(id == nil && x.FightID == "") {
			return ErrBinding
		}
		if seq, ok := x.Value["seq"]; ok {
			n, integer := wireInteger(seq)
			if !integer || n != int64(x.Seq) {
				return ErrBinding
			}
			// Normalize only the envelope field, without mutating the writer's
			// map or expanding result.Canonical's supported payload types.
			value := make(object, len(x.Value))
			for k, v := range x.Value {
				value[k] = v
			}
			value["seq"] = n
			x.Value = value
		}
		target := x.FightID
		var id *string
		if target == "" {
			target = "night"
		} else {
			copyID := target
			id = &copyID
		}
		part, digest, err := makePart(doc, fmt.Sprintf("x/%s/%s/%03d.json.gz", writer.kind, target, x.Seq), x.Value)
		if err != nil {
			return err
		}
		if len(part.JSON) > bounds.ExtraJSONBytes || len(part.Gzip) > bounds.SliceBytes || out.Manifest.TotalBytes+len(part.Gzip) > bounds.Format2Bytes {
			return ErrLimit
		}
		part.Number = len(out.Parts)
		out.Parts = append(out.Parts, part)
		out.Manifest.Extras = append(out.Manifest.Extras, ExtraDigest{Kind: writer.kind, FightID: id, Seq: x.Seq, Digest: digest})
		out.Manifest.TotalBytes += len(part.Gzip)
	}
	return nil
}
