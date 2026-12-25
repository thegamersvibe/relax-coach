package result

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// CoverageDetailReady is the shared production reader-readiness switch for the
// optional coverage detail (excludedParts, unrankedReason). On from 1.9.4, after
// both strict site readers accept it.
const CoverageDetailReady = true

// SpecsReaderReady is the shared production switch for the identity fields:
// night baselineEntries (Input.IncludeSpecs) and format-2 browse specs, fight
// spec, outputBaseline and baselineEntries (browse.Input.IncludeSpecs). Every
// production night and pack writer reads it, so both inputs stay consistent.
// On from 1.9.4, after the site reader for these fields shipped.
const SpecsReaderReady = true

// NightFileSchema at site 2e607f1 refused either key, including a null mana
// part; site main 1080824 (#127) accepts both, so 1.10.6 publishes them
// (COMPILED D10). These gates control publication only, never score inputs.
const ManaReaderReady = true
const NightModeReaderReady = true

// Explanation contains the exact live EXPLAIN lines, in display order.
type Explanation struct {
	Why  []string
	Next []string
}

// Input is the scored run plus logged metadata. The caller retains score.Validate
// before publication; result imports model only and does not run scoring.
type Input struct {
	// Explain is keyed by actor ID, never a display-name lookup.
	Explain map[string]Explanation
	// IncludeBreakdown publishes the night table keyed by actor ID.
	IncludeBreakdown bool
	Breakdowns       map[string]Breakdown
	// IncludeSpecs is the same reader-readiness gate as browse.Input.IncludeSpecs.
	// Only the new optional baselineEntries field is gated; baseline already exists.
	IncludeSpecs bool
	// IncludeCoverageDetail is an explicit reader gate, off by default. It never
	// changes scoring, coverage or ranking, only optional publication fields.
	IncludeCoverageDetail bool
	// IncludePartReasons is the reader gate for partReasons and noRankCause
	// (production: PartReasonsReady). Off by default; it never changes scores.
	IncludePartReasons                 bool
	Kind                               model.RunKind
	ConfigVersion, Build, InstanceName string
	IncludeMana, IncludeNightMode      bool
	// NightMode: "killsOnly" when the officers' Kills only night score is on
	// (scoring 1.10.5 section 12), written on raid nights only; "" writes
	// nothing.
	NightMode  string
	InstanceID model.Opt
	OffsetH    int8 // Run offset, also used for fights without retained events.
	Partial    bool
	Fights     []model.Fight
	Roster     []model.Actor
	Loggers    []string
	Scores     []model.NightScore
	Deaths     []model.Death
	Wipes      []model.Wipe
	Source     model.Source
}

// File contains the canonical bytes and the contract's deterministic base name.
type File struct {
	Name  string
	Bytes []byte
}

// ErrNoBossFight means no complete boss fight can identify this run.
// A complete wipe counts; trash and partial bosses do not.
var ErrNoBossFight = errors.New("result: no complete boss fight")

// keptFights are the fights a night file keeps, in start order: a raid keeps
// only fights with players.
func keptFights(kind model.RunKind, all []model.Fight) []model.Fight {
	fights := []model.Fight{}
	for _, f := range all {
		if kind != model.RunRaid || len(f.Players) > 0 {
			fights = append(fights, f)
		}
	}
	sort.SliceStable(fights, func(i, j int) bool { return fights[i].StartMs < fights[j].StartMs })
	return fights
}

// NightID is the nightId Encode writes for a run of this kind and these
// fights: the sha256 of the sorted IDs of the complete boss pulls the night
// file keeps, newline joined. ok is false when it keeps none (Encode's
// ErrNoBossFight). The app's find pass calls it and the worker names nights
// through Encode, so neither can drift from the night file.
func NightID(kind model.RunKind, all []model.Fight) (string, bool) {
	return nightIDOf(keptFights(kind, all))
}

func nightIDOf(fights []model.Fight) (string, bool) {
	ids := []string{}
	for _, f := range fights {
		if f.Boss && !f.Partial {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return "", false
	}
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	return hex.EncodeToString(sum[:]), true
}

// Encode returns a detached, deterministic file. It never changes scores, ranks,
// nonempty names or source metadata and never writes to disk. With no complete boss fight
// it returns an empty File and ErrNoBossFight, never the empty-set night identity.
func Encode(in Input) (File, error) {
	in = withoutInAppFlags(in)
	if err := validate(in); err != nil {
		return File{}, err
	}
	if len(in.Fights) == 0 {
		return File{}, ErrNoBossFight
	}
	if in.Kind != model.RunRaid && in.Kind != model.RunDungeon {
		return File{}, fmt.Errorf("result: unknown run kind")
	}
	fights := keptFights(in.Kind, in.Fights)
	fightRows := []any{}
	for _, f := range fights {
		fightRows = append(fightRows, fightObject(f, in.OffsetH))
	}
	nightID, ok := nightIDOf(fights)
	if !ok {
		return File{}, ErrNoBossFight
	}
	players := object{}
	for _, p := range in.NightRoster() {
		if in.Kind == model.RunRaid && in.IncludeBreakdown {
			b, ok := in.Breakdowns[p.ID]
			if !ok {
				return File{}, fmt.Errorf("result: missing breakdown")
			}
			if err := b.validate(); err != nil {
				return File{}, err
			}
		}
		players[p.Name] = playerObject(p, in, fights)
	}
	kind, prefix := "raid", "night"
	root := object{"formatVersion": 1, "nightId": nightID, "contentHash": strings.Repeat("0", 64), "configVersion": in.ConfigVersion, "gameBuild": text(in.Build), "start": timePair(fights[0], in.OffsetH), "loggers": stringsArray(in.Loggers), "fights": fightRows, "players": players}
	if in.Kind == model.RunRaid {
		root["raid"] = object{"name": text(in.InstanceName), "instanceId": optional(in.InstanceID)}
		if in.IncludeNightMode && in.NightMode != "" {
			root["nightMode"] = in.NightMode
		}
		root["wipes"] = []any{}
		root["assignments"] = []any{}
	} else {
		kind, prefix = "dungeon", "dungeon"
		if !in.InstanceID.Present {
			return File{}, fmt.Errorf("result: missing dungeon instanceId")
		}
		root["instanceId"] = in.InstanceID.V
		root["name"] = text(in.InstanceName)
		root["partial"] = in.Partial
	}
	root["kind"] = kind
	if in.Source.SHA256 != "" && in.Source.Bytes > 0 {
		root["sourceLog"] = object{"sha256": in.Source.SHA256, "bytes": in.Source.Bytes}
	}
	if err := attachDeaths(root, in, fights); err != nil {
		return File{}, err
	}
	raw, err := canonical(root)
	if err != nil {
		return File{}, err
	}
	sum := sha256.Sum256(raw)
	// Replace only the root value's 64 characters, not another occurrence of the
	// hash/zeros in a logged string. Keys and strings have already been encoded.
	marker := []byte(`"contentHash":"`)
	at := bytes.Index(raw, marker) + len(marker)
	copy(raw[at:at+64], hex.EncodeToString(sum[:]))
	date := time.UnixMilli(fights[0].StartMs).UTC().Format("20060102")
	return File{Name: prefix + "-" + date + "-" + nightID[:8] + ".json", Bytes: raw}, nil
}

// withoutInAppFlags drops the fight flags that live only in the app (1.9.11
// R2 offTank) before the night file is validated or built: the file keeps
// its closed fight-flag list, and validate still refuses any other flag. The
// caller's scores are not changed.
func withoutInAppFlags(in Input) Input {
	scores := slices.Clone(in.Scores)
	for i := range scores {
		fights := slices.Clone(scores[i].Fights)
		for j := range fights {
			if slices.Contains(fights[j].Flags, model.FlagOffTank) {
				fights[j].Flags = slices.DeleteFunc(slices.Clone(fights[j].Flags), func(f string) bool { return f == model.FlagOffTank })
			}
		}
		scores[i].Fights = fights
	}
	in.Scores = scores
	return in
}
