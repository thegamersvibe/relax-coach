# Night-file writer

`Encode(Input) (File, error)` is a pure projection of one scored raid or dungeon
run. `File.Name` is the deterministic base name; `File.Bytes` is UTF-8 canonical
format-version-1 JSON, with no final newline. The application owns file I/O.

- Pass the actual `model.NightScore` values. Scores are integer tenths and
  coverage is already floored hundredths: neither is recalculated here. The
  application retains `score.Validate` before encoding; this package also checks
  publication metadata without importing the scorer.
- Pass the complete roster, logged names, fights and source metadata from the
  same read. No event lists, GUIDs, raw byte ranges, prep-store records, local
  paths or officer predictions are serialized. Event data is used only to read
  each fight's clock offset.
- `Deaths` may concatenate multiple fights' reviewed deaths, but must preserve
  the per-fight order returned by R6. Each `Wipe` indexes only its own fight's
  original death slice. Player deaths are independently sorted for presentation.
- `Source` identifies the entire raw log, not the selected fight or run.
  Incomplete source metadata is omitted; supplied invalid hashes/lengths fail.
- Dungeon output uses `run` without rank, `instanceId`/`name` instead of `raid`,
  and no wipes or assignments. Unknown runs and empty visits have no file.
- `Encode` returns an empty `File` and exported sentinel `ErrNoBossFight` when
  no boss is complete (`Boss && !Partial`). Callers use `errors.Is`; complete
  wipes count just like kills. No fallback identity or JSON is emitted.

The app encodes the same snapshot used by its officer page and saves both a
`.json` file and a standalone `.html` page in `raids/` beside its configuration
file, on every successful scoring action with a complete boss. Re-scoring
replaces the same names. Without a complete boss only the officer page is saved,
with "no completed boss fight: not uploaded"; no file is available for upload.
The old writer could leave `night-YYYYMMDD-e3b0c442.json` (or `dungeon-...`)
there: the app removes only that exact regular sidecar for the first fight's
local date, recognized by its version, kind, empty boss identity and intact raw
content hash, in its own `raids/` directory. It keeps the matching HTML name.
It never sweeps other dates, hashes, kinds or directories, and refuses cleanup
of linked/reparse directories or files, and any target that is the selected
combat log (by path or file identity). A prior complete-boss file has a different identity
and is not removed just because a later log is cut off.
Each file is staged, synced and renamed; the two-file pair is not a transaction.
A save failure is shown, never reported as success. Nothing is uploaded and the
raw log is not changed. Officer comparison input remains ephemeral.

## Phase-one metadata

- Pass `InstanceName` from the zone-change line that opened the segmented run.
  Preserve it exactly, including across an accepted re-entry. Missing logged
  names yield `raid.name: null` (or dungeon `name: null`); never substitute a
  configured instance label.
- R6 provides death evidence timestamps, but no sentence/count summary. The
  file keeps relative `atMs` (at most 20), writes `text: null` and `counts: {}`.
  Part evidence still requires its existing string text and counts object.
- Player flags contain `uncalibratedSpec`, then `differentBuild`, without
  duplicates, when any of that player's counting fights carries the flag.
  Counting reads the scorer's present fight score, including measured zero;
  an unscored fight does not promote flags. Per-fight flags are unchanged.
  `lowConfidenceFight` and `partialFight` are fight-only, and no `newAt60` or
  history state is inferred in phase one.
- Assignments are empty; `dataVersion` and `softReserve` are absent. Source
  provenance/count and overall coverage are site concerns, not extra fields.

These pre-first-use rulings amend format version 1, without changing scores or
admission.

`testdata/night-golden-v1.json` is generated only from invented modeltest events
through the real fight, death and scoring engines. It intentionally has no raw
`sourceLog`: no raw log exists for this model-built fixture. Whole-source hashing
is covered separately through the real app reader. Regenerate intentionally:

```sh
go test -count=1 ./internal/raid/result -update-night-golden
```

Run that command from `desktop/`; an ordinary test run compares the committed
bytes and never rewrites the golden.
