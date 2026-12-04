# Positions extra

Enable this caller-owned extension with `registry.Register(browse.Positions{})`.
There is no global registration or upload wiring in this package.

One seq-0 object is written per fight with usable positions. The unchanged
40-player base fixture has none; the positions size test overlays seeded,
synthetic 60-track movement on that fixture (40 players and 20 foes).

- `InfoUnit`, never source/target guessing, determines the coordinate owner.
- Model coordinates and origin are hundredths of yards. `xy`, `bounds` and
  death x/y are signed integer offsets from origin, at `unit: 0.5` yards.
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
- Bosses and pets are retained; other enemies are the top 30 by **observed
  one-second samples**, with ID ties deterministic. Unknown player IDs are not
  mislabeled enemies. Missing coordinates, blank InfoUnit and (0,0) are absent.
- No-position fights emit no object; A always emits a format-2 envelope, even
  without extras. The registry enforces the existing per-object/night caps;
  oversized data is refused,
  never silently thinned. A lower-bound check prevents impossible repetition
  allocations before encoding.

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
