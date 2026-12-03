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

The app encodes the same snapshot used by its officer page and saves both a
`.json` file and a standalone `.html` page in `raids/` beside its configuration
file, on every successful scoring action. Re-scoring replaces the same names.
Each file is staged, synced and renamed; the two-file pair is not a transaction.
A save failure is shown, never reported as success. Nothing is uploaded and the
raw log is not changed. Officer comparison input remains ephemeral.

## Unavailable model metadata

The format's general unknown-null rule is used rather than inventing data:

- The app's segmented run does not retain the instance's logged name. It sends
  no `InstanceName`, yielding `raid.name: null` (or dungeon `name: null`). A caller
  that retained that string can supply it without normalization. Configured
  instance labels are not substituted for logged names.
- R6 provides death evidence timestamps, but not `text` or `counts`. The file
  keeps relative `atMs` and emits null for those two missing children. Their
  required-type table entries need clarification against the general null rule
  before a stricter site schema can assume these children are always non-null.
- No night-level flag aggregation rule is supplied by `NightScore`; player
  flags stay empty while per-fight flags are retained. No `newAt60` or history
  flags are guessed. Assignments are empty; `dataVersion` and `softReserve` are
  absent. Source provenance/count and overall coverage are site concerns, not
  additional fields in this file.

`testdata/night-golden-v1.json` is generated only from invented modeltest events
through the real fight, death and scoring engines. It intentionally has no raw
`sourceLog`: no raw log exists for this model-built fixture. Whole-source hashing
is covered separately through the real app reader. Regenerate intentionally:

```sh
go test -count=1 ./internal/raid/result -update-night-golden
```

Run that command from `desktop/`; an ordinary test run compares the committed
bytes and never rewrites the golden.
