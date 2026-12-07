# Positions extra

Enable this caller-owned extension with `registry.Register(browse.Positions{})`.
There is no global registration or upload wiring in this package.

One seq-0 object is written per fight with usable positions. The unchanged
40-player base fixture has none; the positions size test overlays seeded,
synthetic 60-track movement on that fixture (40 players and 20 foes).

- `InfoUnit`, never source/target guessing, determines the coordinate owner.
- Units. Model `X`/`Y` are signed integers in hundredths of a yard. The wire
  `origin` is `[x, y]` in yards, written as an exact decimal: the model value
  divided by 100 (model X=10025 is wire `100.25`). `xy`, `bounds` and death
  x/y are signed integers counting half-yard steps from `origin`: yards =
  value × `unit`, and `unit` is always `0.5`. Each offset is the model delta
  divided by 50, rounded to nearest with ties away from zero (at most 0.25 yd
  error per axis).
- Each second keeps its last positioned event. `from` is the first observed
  second; `gaps` contains absolute step indexes. Unobserved seconds after `from`
  repeat the last value. No sample is invented before the first observation.
- Use the latest retained event offset (`spanMs`), including the tail and
  backward file clocks. Server duration still labels encounter length, not an
  event cutoff. The known-duration tail cap is 60 seconds, matching the base
  writer. An event exactly at the span endpoint goes in the last second; a
  zero span with a real position keeps one step. Gaps stop at the retained span.
  Death age uses the precise prior event, not the final sample in the death's
  second. Only real `IsDeath()` events produce markers.
- Keep at most 200 pets, 30 bosses and 30 other enemies, ranked by **observed
  one-second samples**, then earliest observation, then ID. Unknown player IDs
  are not mislabeled enemies. Missing coordinates, blank InfoUnit and (0,0)
  are absent. Keep the earliest 2,000 deaths linked to retained player tracks.
- A pet is a unit the engine resolved to a player owner (`Owners`), a unit with
  pet-type evidence but no known owner (`Unowned`), or a `Pet-` GUID. An NPC
  owner or summoner alone is no pet evidence: without `Unowned` evidence or boss
  precedence, such a unit is an enemy and uses the enemy cap.
- Steps and total points are each capped at 1,048,576 before repeated sample
  allocation. Overlong timelines retain the earliest prefix: a late-only track
  beyond that prefix is unrepresentable, never shifted to an invented time.
  Coordinates at or past the clipped endpoint are dropped; a death exactly at
  the endpoint is kept with the last retained observation, a later one is not.
- Exact 4 MiB raw / 1 MiB gzip checks clip lower-ranked tracks, then shorten the
  earliest prefix of a remaining track. Retry sizes halve to bound the work.
  Every clipped object sets `truncated: true`; the site displays a short note.
- No-position fights emit no object, even when their span exceeds the step cap.
  If eligible positions existed but clipping leaves none, the writer returns an
  error to the shared dispatcher in `extras.go`. Only that
  optional writer batch is omitted, with a fixed log line; the base pack and
  other extras remain uploadable. Format 2 is the default (`FormatVersion` 0
  or 2) and is written even without extras. An explicit `FormatVersion: 1`
  writes a legacy format-1 pack: no writer is called and no extra is emitted.

## Upstream limitation: facing

The current `model.Event` has X/Y but no facing value. The advanced-block
parser does not retain that field. Boss-only `facing` arrays therefore contain
`null` (unknown), not zero and not a direction inferred from movement. The site
contract supports nullable integer hundredths of a radian, ready for a separate
model/parser change. **Actual boss-facing capture is not complete in this lane.**
Those shared files are outside this writer's ownership.

The writer is read-only and concurrency-safe. A small canonical Go-generated
fixture is pinned at `testdata/positions-small.json` and shared byte-for-byte
with the site schema tests. Regenerate explicitly using
`UPDATE_POSITIONS_GOLDEN=1 go test -run TestPositionsGolden ./internal/raid/browse`
from `desktop`; `POSITIONS_FIXTURE_OUT` optionally exports the same bytes.
