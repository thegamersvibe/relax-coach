package browse

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

//go:embed limits.json
var limitData []byte

type budgets struct {
	SliceBytes, PackBytes, ExtraJSONBytes, Format2Bytes, MaxExtras, MaxObjects int
	BucketMs, PlayerBucketMs                                                   int64
	MaxTailMs                                                                  int64 `json:"maxTailMs"`
	EventTrashBytes                                                            int   `json:"eventTrashBytes"` // W10c: trash event parts per night, gzip
	EventPartRows                                                              int   `json:"eventPartRows"`   // P0: rows per numbered event part
	EventFightBytes                                                            int   `json:"eventFightBytes"` // P0: event parts per fight, gzip
	EventBossBytes                                                             int   `json:"eventBossBytes"`  // P0: boss event parts per night, gzip
	EventFightRows                                                             int   `json:"eventFightRows"`  // events: rows per fight, all parts
	EventFightParts                                                            int   `json:"eventFightParts"` // events: numbered parts per fight
	EventUnits                                                                 int   `json:"eventUnits"`      // events: header units per fight
	EventSpells                                                                int   `json:"eventSpells"`     // events: header spells per fight
	EventMissTypes                                                             int   `json:"eventMissTypes"`  // events: header miss words per fight
	EventBossDeaths                                                            int   `json:"eventBossDeaths"` // events: header boss deaths per fight
	FightDeaths                                                                int   `json:"fightDeaths"`     // base: deaths per fight slice and index summary
}

var limits = func() (v budgets) {
	if err := json.Unmarshal(limitData, &v); err != nil {
		panic(err)
	}
	return
}()
var ErrLimit = errors.New("browse: pack limit exceeded")
var ErrBinding = errors.New("browse: input differs from night file")

type timePair struct {
	TimeMs  int64 `json:"timeMs"`
	OffsetH int   `json:"offsetH"`
}
type publishedFight struct {
	ID, Type, Name string
	EncounterID    *int64 `json:"encounterId"`
	Start          timePair
	DurationMs     *int64 `json:"durationMs"`
	Outcome        *string
	Partial        bool
}
type publishedPlayer struct {
	Class         *string
	ExcludedParts []string
	Night         struct{ UnrankedReason string }
	Fights        map[string]struct {
		SpecID, Role *string
		Parts        struct {
			Output *struct {
				Baseline        *string
				BaselineEntries *int64
			}
		}
	}
	Deaths []struct {
		FightID                      string
		AtMs                         int64
		Cause, Confidence, OwnerKind string
		Owners                       []string
		SuggestedCause               *string
	}
}
type document struct {
	NightID, ContentHash string
	Raid                 struct {
		Name       *string
		InstanceID *int64
	}
	Start   timePair
	Fights  []publishedFight
	Players map[string]publishedPlayer
}

// Encode defaults to format 2; an explicit format 1 omits extras and spans. Any refusal returns the
// zero Pack, never a partial manifest. The caller retains score.Validate before publication.
func Encode(in Input) (Pack, error) {
	return encode(in, limits)
}
func encode(in Input, bounds budgets, extras ...registeredExtra) (Pack, error) {
	version := in.FormatVersion
	if version == 0 {
		version = 2
	}
	if version != 1 && version != 2 {
		return Pack{}, fmt.Errorf("browse: unsupported pack format")
	}
	if version == 1 {
		extras = nil
	}

	expected, err := result.Encode(in.Result)
	if err != nil {
		return Pack{}, err
	}
	if in.Result.Kind != model.RunRaid || !bytes.Equal(expected.Bytes, in.NightFile.Bytes) {
		return Pack{}, ErrBinding
	}
	if in.Engine == "" || in.DeathWindowMs <= 0 {
		return Pack{}, fmt.Errorf("browse: missing engine or death window")
	}
	var doc document
	if err := json.Unmarshal(in.NightFile.Bytes, &doc); err != nil {
		return Pack{}, ErrBinding
	}
	validation := in
	if in.LoadFight != nil {
		validation.Result.Fights = nil
	}
	if err := validateInput(validation, doc); err != nil {
		return Pack{}, err
	}
	selected, err := selectFights(doc.Fights)
	if err != nil {
		return Pack{}, err
	}
	roster := in.Result.NightRoster()
	sort.Slice(roster, func(i, j int) bool { return roster[i].Name < roster[j].Name })
	index := map[string]int{}
	players := []any{}
	for i, p := range roster {
		index[p.ID] = i
		row := doc.Players[p.Name]
		player := object{"name": p.Name, "class": ptr(row.Class), "role": majorityRole(row, doc.Fights), "spec": consensus(row, true)}
		players = append(players, player)
	}
	byID := map[string]model.Fight{}
	for _, f := range in.Result.Fights {
		byID[f.ID] = f
	}
	order := map[string]int{"": 0}
	for i, f := range doc.Fights {
		order[f.ID] = i + 1
	}
	night := Night{ID: doc.NightID, Revision: doc.ContentHash, Players: roster, Catalogue: slices.Clone(in.Config.PrepRules.Catalogue)}
	runs, wholeNight := beginExtras(night, extras)
	out := Pack{Manifest: Manifest{FormatVersion: 2, Revision: doc.ContentHash, Fights: []FightDigest{}, Extras: []ExtraDigest{}}, Parts: []Part{{}}}
	summaries := []any{}
	fightTimes := map[int]int64{} // summary index -> optional fightTimeMs (reader gate)
	var size any
	jsonTotal, gzipTotal := 0, 0
	for _, f := range doc.Fights {
		original := byID[f.ID]
		if in.LoadFight != nil {
			original, err = in.LoadFight(f.ID)
			if err != nil {
				return Pack{}, fmt.Errorf("browse: could not replay scored fight")
			}
			if original.ID != f.ID || original.StartMs != f.Start.TimeMs {
				return Pack{}, ErrBinding
			}
			validation.Result.Fights = []model.Fight{original}
			if err := validateInput(validation, doc); err != nil {
				return Pack{}, err
			}
			// Base and streaming extras hold one detailed fight at a time. Only a
			// registered whole-night writer (Extra without StreamExtra) needs
			// every replayed fight kept until the end.
			if wholeNight {
				byID[f.ID] = original
			}
		}
		if size == nil && original.Boss && !original.Partial && original.GroupSize > 0 {
			size = original.GroupSize
		}
		slice, summary, absorbs, err := fightParts(in, doc, f, original, roster, index)
		if err != nil {
			return Pack{}, err
		}
		// The site refuses a slice or index summary over this many deaths whole;
		// so does the writer (every fight has a summary, slice or not). Never trimmed.
		// Refusing the whole pack is accepted only because it is unreachable in
		// practice: a 40-player raid needs every player dead 12+ times in ONE fight.
		// The only measurement at hand is small: two private runs of a 5-to-10-player
		// instance, at most 2 deaths in one fight; no 40-player log was measured. A
		// softer alternative is a per-fight omission note, never a silent cut.
		if summary["deaths"].(int) > bounds.FightDeaths {
			return Pack{}, fmt.Errorf("%w: more than %d deaths in one fight", ErrLimit, bounds.FightDeaths)
		}
		if err := validateWire("summary", summary); err != nil {
			return Pack{}, err
		}
		if err := validateWire("fight", slice); err != nil {
			return Pack{}, err
		}
		if version == 2 && in.IncludeFightTime {
			if t := wireFightTimeMs(original); t != nil {
				fightTimes[len(summaries)] = *t
			}
		}
		if version == 2 && in.IncludeSpecs {
			if err := appendFightSpecs(slice, doc, f.ID, roster); err != nil {
				return Pack{}, err
			}
		}
		if version == 2 && in.IncludeAbsorbs {
			if err := appendFightAbsorbs(slice, absorbs); err != nil {
				return Pack{}, err
			}
		}
		if version == 1 {
			duration := original.EndMs - original.StartMs
			if f.DurationMs != nil {
				duration = *f.DurationMs
			}
			for _, d := range slice["deaths"].([]any) {
				if d.(object)["atMs"].(int64) > duration {
					return Pack{}, fmt.Errorf("browse: tail deaths require site pack format 2")
				}
			}
			delete(slice, "spanMs")
			slice["formatVersion"] = 1
		}
		summary["hasSlice"] = selected[f.ID]
		summaries = append(summaries, summary)
		// Streaming extras see this fight now, from the same replay, after the
		// base slice read it (the order the whole-night API saw it in).
		feedExtras(runs, doc, order, original, bounds)
		if !selected[f.ID] {
			continue
		}
		part, digest, err := boundedPart(doc, "fight-"+f.ID+".json.gz", slice, true, bounds)
		if err != nil {
			return Pack{}, err
		}
		jsonTotal += len(part.JSON)
		gzipTotal += len(part.Gzip)
		if jsonTotal > bounds.PackBytes || gzipTotal > bounds.PackBytes {
			return Pack{}, ErrLimit
		}
		part.Number = len(out.Parts)
		out.Parts = append(out.Parts, part)
		out.Manifest.Fights = append(out.Manifest.Fights, FightDigest{ID: f.ID, Digest: digest})
	}
	b := object{"formatVersion": 2, "kind": "browseNight", "nightId": doc.NightID, "revision": doc.ContentHash, "engine": in.Engine,
		"raid":  object{"name": ptr(doc.Raid.Name), "instanceId": ptr(doc.Raid.InstanceID), "size": size},
		"start": object{"timeMs": doc.Start.TimeMs, "offsetH": doc.Start.OffsetH}, "advancedLogging": in.AdvancedLogging, "players": players, "fights": summaries}
	if err := validateWire("browse", b); err != nil {
		return Pack{}, err
	}
	if version == 2 && in.IncludeSpecs {
		if err := appendNightSpecs(b, doc, roster); err != nil {
			return Pack{}, err
		}
	}
	if err := appendFightTimes(summaries, fightTimes); err != nil {
		return Pack{}, err
	}
	if in.IncludeCoverageDetail {
		if err := appendCoverageDetail(b, in.Result.Scores, roster); err != nil {
			return Pack{}, err
		}
	}
	if version == 1 {
		b["formatVersion"] = 1
		for _, s := range summaries {
			delete(s.(object), "spanMs")
		}
	}
	part, digest, err := boundedPart(doc, "browse.json.gz", b, false, bounds)
	if err != nil {
		return Pack{}, err
	}
	if jsonTotal+len(part.JSON) > bounds.PackBytes || gzipTotal+len(part.Gzip) > bounds.PackBytes {
		return Pack{}, ErrLimit
	}
	out.Parts[0] = part
	out.Manifest.Browse = digest
	fights := []any{}
	for _, f := range out.Manifest.Fights {
		fights = append(fights, object{"id": f.ID, "sha256": f.SHA256, "bytes": f.Bytes})
	}
	for _, p := range out.Parts {
		out.Manifest.TotalBytes += len(p.Gzip)
	}
	appendExtras(&out, doc, order, night, runs, func() []model.Fight {
		fights := make([]model.Fight, 0, len(doc.Fights))
		for _, f := range doc.Fights {
			fights = append(fights, byID[f.ID])
		}
		return fights
	}, bounds)
	manifest := object{"formatVersion": out.Manifest.FormatVersion, "revision": doc.ContentHash, "browse": object{"sha256": digest.SHA256, "bytes": digest.Bytes}, "fights": fights, "totalBytes": out.Manifest.TotalBytes}
	if out.Manifest.FormatVersion == 2 {
		xs := []any{}
		for _, x := range out.Manifest.Extras {
			xs = append(xs, object{"kind": x.Kind, "fightId": ptr(x.FightID), "seq": x.Seq, "sha256": x.SHA256, "bytes": x.Bytes})
		}
		manifest["extras"] = xs
	}
	if err := validateWire("manifest", manifest); err != nil {
		return Pack{}, err
	}
	if version == 1 {
		out.Manifest.FormatVersion = 1
		out.Manifest.Extras = nil
		manifest["formatVersion"] = 1
		delete(manifest, "extras")
	}
	out.ManifestJSON, err = result.Canonical(manifest)
	if err != nil {
		return Pack{}, err
	}
	return out, nil
}
func makePart(doc document, name string, value any) (Part, Digest, error) {
	raw, compressed, err := encodePart(value)
	if err != nil {
		return Part{}, Digest{}, err
	}
	sum := sha256.Sum256(compressed)
	return Part{Path: "nights/" + doc.NightID + "/" + doc.ContentHash + "/" + name, JSON: raw, Gzip: compressed}, Digest{SHA256: hex.EncodeToString(sum[:]), Bytes: len(compressed)}, nil
}

// encodePart is the one canonical JSON + gzip encoder for every stored part
// (makePart, and the events writer's size check via EventPartSize).
func encodePart(value any) ([]byte, []byte, error) {
	raw, err := result.Canonical(value)
	if err != nil {
		return nil, nil, err
	}
	var buf bytes.Buffer
	z, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, nil, err
	}
	if _, err = z.Write(raw); err != nil {
		return nil, nil, err
	}
	if err = z.Close(); err != nil {
		return nil, nil, err
	}
	return raw, buf.Bytes(), nil
}
func ptr[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}
func consensus(p publishedPlayer, spec bool) any {
	var value *string
	for _, f := range p.Fights {
		next := f.Role
		if spec {
			next = f.SpecID
		}
		if next == nil {
			continue
		}
		if value != nil && *next != *value {
			return nil
		}
		value = next
	}
	return ptr(value)
}
