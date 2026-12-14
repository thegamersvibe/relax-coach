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

The app encodes the same snapshot used by its officer page. Eligible complete
boss runs save canonical `.json` and standalone `.html` files in `raids/` beside
its configuration file. Re-scoring replaces the same names. A listed raid or
dungeon without a complete boss saves only its officer page, with "no completed
boss fight: not uploaded". Truly unlisted runs remain display-only; empty visits
have no page. A night-file validation or cleanup refusal keeps the local page
and saves its HTML with a plain notice, without publishing the refused JSON.
The old writer could leave `night-YYYYMMDD-e3b0c442.json` (or `dungeon-...`)
there: the app removes only that exact regular sidecar for the first fight's
local date, recognized by its version, kind, empty boss identity and intact raw
content hash, in its own `raids/` directory. It keeps the matching HTML name.
It never sweeps other dates, hashes, kinds or directories, and refuses cleanup
of linked/reparse artifact directories or files, and any target that is the
selected combat log (by file identity, including hardlinks). Linked profile
ancestors and alternate spellings of the same directory are allowed. A prior
complete-boss file has a different identity and is not removed just because a
later log is cut off. If the HTML target or `raids/` directory is unsafe or
unavailable, only the HTML is saved in the separately checked `raid-pages/`
sibling directory and its location is shown. No refused path is followed.
Each file is staged, synced and renamed; the two-file pair is not a transaction.
If neither page location can be written, viewing still works and the failure is
shown, never reported as a successful save. Nothing is uploaded and the raw log
is not changed. Officer comparison input remains ephemeral.

## Coverage metadata

Scoring content 1.6.0 distinguishes **not built** (no configured non-core
measures; excluded from the role denominator) from **not measured** (built but
no usable evidence; retained in coverage). Optional player/fight `excludedParts`
arrays list the exclusions; optional raid `night.unrankedReason` explains the
core-part, lone-tank or coverage guard. Core parts come from `core_parts` in
scoring.json, never from a UI fallback. Part values stay null when unavailable;
format version stays 1. See `docs/raid/NIGHT-FILE.md` for exact semantics.

**Reader gate:** `Input.IncludeCoverageDetail` defaults to false. The shared
production switch `result.CoverageDetailReady` is on from 1.9.4, after both
site readers and their card/trend projections accepted the additions. A
writer with the flag off omits every new key; scoring and local detail are
always enabled. The shared constant drives all production night/browse callers.
Existing saved files are not rewritten automatically.

## Known limits

- Legacy cleanup accepts a crafted self-hashed file that passes its ownership projection; this is unchanged by the ruling, since anyone who can write into the user's own app folder already controls it.

## Phase-one metadata

- Pass `InstanceName` as segmentation gives it: the last zone-change name the
  log wrote for the run's instance id, exact, a later named line (a repeat or
  an accepted re-entry) replacing an earlier one. Missing logged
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
