# Revision-bound browser packs

`Encode(Input)` consumes the same scored `result.Input` as the night writer and
its exact `result.File`. It re-encodes and compares that file before doing any
work. The caller retains `score.Validate`, a validated scoring configuration,
and the fights' detailed events. A no-complete-boss night is refused by R10;
index-only fights are refused rather than publishing fabricated zero totals.
There is no filesystem, network, UI, upload queue or registration side effect,
apart from a sanitized log line when an optional extra batch is omitted.

## Coverage metadata and reader dependency

The player row optionally copies `excludedParts` (sorted unique part names)
and `unrankedReason` from the bound scoring input, without recomputing scoring.
`Input.IncludeCoverageDetail` gates them, off by default, independently of the
night-file gate. Opt-in works for both pack versions; formatVersion is unchanged.
Display **not built: utility** beside the score, not the generic **not measured**
used for configured parts with missing evidence.

Reader checked read-only: `Echo3326/wow-forever-hub` main
`499355f3e4469b38c705b15120804de43b05718c`. `nightFile.ts` and `browsePack.ts`
use strict objects and reject these additive fields. A companion site PR must
accept the night/player/fight exclusions and reason, preserve them through
`ownCard.ts` and trends, and add the wording before enabling the reader flag.
`schema.json` remains the strict shipped base mirror. The opt-in extension is
validated separately in `coverage.go`, following the IncludeSpecs pattern.
Both Encode and Registry.Encode share this gate. The default pack passes the
unchanged site-compatibility tests; no site snapshot or reader is modified.
Production uses `result.CoverageDetailReady`, the same one-line switch as the
night writer; scoring itself is always enabled.

## Output contract

- `Pack.Parts[0]` is browse; the remaining base parts are selected fights in the
  night file's order. `Number` is the pack-local upload/link ordinal. `Path` is a
  logical Storage key, **not a Windows filename**: fight IDs can contain colons.
- JSON uses R10's canonical encoder. Gzip uses BestCompression, no filename or
  modification time. Manifest hashes and byte counts describe the **gzip bytes**.
- The revision is exactly the published `contentHash`; IDs and death attribution
  are read from that file. No scores, roles or causes are recomputed.
- All bosses (including partial bosses) keep slices. Pulls are selected by
  descending duration, stable file order for ties, up to 400 total fight slices.
  Other pulls remain in browse with `hasSlice: false`. More than 400 bosses refuses.
- Base slices are at most 1 MiB JSON and gzip; the base pack is at most 20 MiB
  JSON and gzip. Overlarge fight slices first double the player bucket width
  once, then omit the player damage-taken series, then refuse. Summaries and
  ability totals never change. Errors return a zero `Pack`, not partial output.
- Players use UTF-8 name order. Class is the published class; role/spec are the
  consensus of non-null published fight values, null when they differ. Raid size
  is the first complete boss's positive logged group size, otherwise null.
- Effective amounts subtract nonnegative overkill/overheal; only the landed swing
  stream counts. Owned pets fold into their owner, unowned pets into one null
  player row. Pets never become enemies. Enemy rows group by logged name.
- Ability ties use spell ID, name, then source. Other rows retain total hits,
  crits, maximum hit and overheal, not just damage. Unknown overheal is null.
- Activity is copied only from measured `activity` part `active_ms` evidence.
  It is null when not measured, including the unowned-pet row.

## Reader-schema validation

Before canonical encoding, `schema.go` checks each base summary, fight slice,
browse index and manifest against `schema.json`. This field-by-field mirror is
pinned to site main `499355f3e4469b38c705b15120804de43b05718c`
(`browsePack.ts`, `raidLogManifest.ts`, `nightVocabulary.ts`). Input checks also
bound clocks before subtraction and amounts before aggregation. Any violation
returns a zero pack and `ErrSchema` naming the field; no invalid number is clamped
into the reader's range. Existing combat-log sentinel interpretation (for example
`overkill = -1` means no overkill) and missing/foreign-unit HP semantics are unchanged.

All wire integers are within JavaScript's safe-integer range. Durations, relative
times, IDs, counts and totals are nonnegative; the start's absolute clock/offset
are signed, and recap `dMs` is nonpositive. Raid size follows the pinned site's
actual `[0, 2^53-1]` integer bound, **not** an invented 40-player schema ceiling;
zero logged group size still means unknown/null. Negative or unsafe logged group
sizes refuse even when a different fight supplied the displayed raid size.

Default `go test` needs neither Node nor a site checkout. The checked-in
`testdata/site-schema.snapshot.json` is generated from the pinned site's actual
Zod schemas, independently of `schema.json`; it records the source commit, source
SHA-256 hashes and locked Zod version. `TestSiteSchemaSnapshotMatchesEncoder` and
`TestSiteSchemaMirror` compare base schemas and the enabled extra count projections, exact
fields, enums, text/array bounds, patterns and optional/nullable flags with the
encoder. A disagreement fails, rather than silently skipping the reader check.

The site's browse and fight readers ignore unknown keys, so a misspelt or
undeclared key there would be dropped without an error. The app fails closed
instead: `TestSiteSchemaKnowsEveryEmittedKey` walks every key path in the
committed `testdata/r10` and `testdata/schema-packs` packs and in fresh writer
output (sample, R10, an external-baseline night, a multi-spec night and 64
randomized seeds), and fails on any path the pinned snapshot does not know. The
upload manifest and the night file stay strict on the site: their unknown keys
always fail and cannot be declared. Extra parts are not key-checked here: the
snapshot holds only their count projections, not their wire shape. The snapshot
and the declaration file are required; either missing fails the package.

Keys behind a reader-readiness gate are appended after `validateWire`, so
`schema.json` never carries them. The walked corpus therefore encodes every
input with gates off, with each gate on and with all gates on, in format 2, and
every input but the seeds in format 1 too (the seeds carry tail deaths, which
format 1 refuses); gate-on format-2 output is also value-checked against the
snapshot. `writerReadinessGates` lists every gate (`IncludeSpecs`,
`IncludeCoverageDetail`, each with its `result.Input` night flag) and exactly
the key paths it adds. The package fails if a gate adds no key or
other keys than its row records (`TestReadinessGatesAddWalkedKeys`), if an
`Include*` switch of `browse.Input` or `result.Input` has no row
(`TestEveryReadinessGateIsWalked`), or if a production switch such as
`result.CoverageDetailReady` flips without updating the row's `shipped` value
(`TestProductionReadinessGatesAreRecorded`; a gate on in production may only add
keys the snapshot knows). `TestEveryReadinessGateIsWalked` finds gates by
reflection on the bool fields whose name starts with `Include`, so a gate with
another name or type is not found: add its `writerReadinessGates` row by hand.
Site fields that `schema.json` does not carry are
listed in `siteFieldsBeyondMirror` with the gate that emits them, or as not
emitted; each must be optional on the site, and the mirror comparison skips
exactly those.

A new optional browse or fight field that the site does not read yet follows
this route, which `TestSiteSchemaDeclarationRouteEndToEnd` drives with a
synthetic key:

1. Add the key to the writer and to `schema.json` (`validateWire` refuses keys
   it lacks). An integer path also goes into the covered-path list of
   `TestWireNumericLimits` (`schema_limits_test.go`), which pins every numeric
   `schema.json` path. Regenerate the goldens and schema-pack fixtures from
   `desktop`:

   ```sh
   go test ./internal/raid/browse -run '^(TestR10GoldenPack|TestSchemaPackFixtures)$' -update-browse-goldens -update-browse-schema-fixtures
   ```

   `TestSiteSchemaKnowsEveryEmittedKey`, the snapshot pack checker in
   the writer tests, and the mirror comparison
   (`TestSiteSchemaSnapshotMatchesEncoder`, `TestSiteSchemaMirror` and the
   gear/positions count-projection tests) all fail, naming the path.
2. Declare it in `testdata/site-schema/new-optional-fields.json` as
   `{path, kind, sinceAppVersion, note}`: the outermost unknown key only, `kind`
   `browse` or `fight`, `path` in snapshot notation (`browse.players[].key` for a
   key of an array item). All of those checks pass: each ignores exactly the
   declared paths the snapshot lacks, and everything below them, nothing else.
3. Once the site ships the field, repin the snapshot (below) and remove the
   declaration. While it stays, `TestSiteSchemaKnowsEveryEmittedKey` fails it as
   stale; it also fails as stale when the writer stops emitting the key.

A declaration accepts its whole subtree unchecked: any value type and any nested
key, so a typo inside a declared field is not caught until the site snapshot
knows that field. Keys beside the declared field are still checked. Only
validated declarations relax anything: a duplicated, malformed (missing version
or note, kind not matching the path, bare root), stale (known or not emitted),
nested (parent not a snapshot object) or strict-file (manifest, night) entry
relaxes no check, and `TestSiteSchemaKnowsEveryEmittedKey` reports it.

The guard and route tests start from `schema.json` and the R10 golden with the
validated real declarations stripped, so a real declared field leaves their
control steps green; `TestRouteTestsIgnoreRealDeclaredFields` runs them against
in-test copies that carry one.

`TestRandomizedWriterSiteContract` checks 64 seeded valid workloads against the
snapshot using a separate Go checker over the actual serialized JSON (exact
integers, no float conversion). `TestSchemaPackFixtures` does the same for six
reproducible packs (four boundary cases, two randomized cases) in
`testdata/schema-packs`, also checking every JSON/gzip byte. Regeneration of those
pack fixtures, only when intended, from `desktop`:

```sh
go test ./internal/raid/browse -run '^TestSchemaPackFixtures$' -update-browse-schema-fixtures
```

The snapshot is pinned to site main `e4ed214f94e8914ed3ebf10944c7df2438224637`
(the squash merge of site #27), which contains the gear reader (#15), its
optional `truncated` flag (#20), the positions (#13) and auras (#14) readers,
the readers for the 1.9.4 identity/coverage fields (#22), realm-qualified card
links (#21) and the optional `fightTimeMs` (#27). Those later PRs add only
optional base fields, none of which `schema.json` carries: `specs`,
`excludedParts`, `unrankedReason` and `roleVaries` on browse players, `spec` on
fight players and `fightTimeMs` on browse fights. They are listed in
`siteFieldsBeyondMirror`. The pinned commit carries the gear,
positions and auras count projections; `siteExtraProjections` lists them, and a
listed root is compared exactly once its writer's mirror is in `schema.json`
(skipped and logged before then). Any other site root must match the encoder.
To repin, regenerate from the **site main commit containing the paired squash
merge**, never a superseded branch hash. Use Node 26 and a read-only site checkout
with its locked dependencies installed. From `desktop`, set `SITE_COMMIT` to that
full main commit, then update the expected provenance in `site_snapshot_test.go`:

```sh
node internal/raid/browse/testdata/snapshot-site-schema.mjs "$SITE_CHECKOUT" "${SITE_COMMIT:?Set the merged site main commit}" > internal/raid/browse/testdata/site-schema.snapshot.json
go test ./internal/raid/browse -run '^TestSiteSchemaSnapshotMatchesEncoder$'
```

The generator reads the pinned source only through `git show`, imports it from a
temporary directory, verifies Zod's version against that revision's lockfile,
and leaves the site checkout unchanged. It never reads the encoder's mirror.
The snapshot captures field shape/limits, **not** custom Zod refinements or
`parseBrowse`/`parseFight` cross-object semantic checks. Set `BROWSE_SITE_ROOT` to
a read-only tree of the pinned source with its existing Zod dependency to run
those real-reader checks as well. Without it, tests log the live-reader skip and
still perform the snapshot checks. Extra payload semantics remain the individual
extension writer's responsibility; base objects, descriptors and the real Zod
`*LimitsSchema` count/scalar projections are covered. The generator discovers
those projections from the pinned commit. The gear writer uses the mirrored
`schema.json` limits when projecting snapshots, and `validate.go` applies them to
the positions writer's retained output; dynamic limits (such as change-slot
count versus first gear length) are separately checked and boundary-tested.

Gear allows 200 talent triples, 40 gear entries, at most 40 changed slots and no
more changed slots than the first snapshot's gear-list length. Item IDs must be
0..1,000,000 and item levels 0..1,000. These are defensive format ceilings with
headroom for custom items, not claims about equipped slots or talent meanings.
Every snapshot is clipped before comparison, including later snapshots omitted
from the payload. Keep the earliest 200 talent triples and earliest 40 valid gear
entries; drop out-of-range items individually, without clamping their values.
Retained gear positions are compacted to the site's contiguous list contract.
Changed slots are sorted and clipped to the first retained gear-list length,
prioritizing its slots; this also bounds them to 40. Empty changes are omitted
unless talents changed. Any clip sets the optional `truncated: true` flag that
site #20 admits and discloses, and logs one payload-free line; unclipped output
omits the flag.

Positions permit at most 200 pet tracks, 30 boss tracks, 30 other enemy tracks,
2,000 deaths, 1,048,576 steps and 1,048,576 total points per fight. These are
render budgets, not game-engine maxima. Excess tracks are clipped by observed
sample count, earliest observation and ID; deaths retain earliest timestamps.
Exact raw/gzip limits further clip the least useful tracks, then the earliest
prefix of a remaining track. Clipping sets `truncated: true`; the site shows a
short note. Future observations are never moved earlier to fit a step cap; a
death exactly at the clipped endpoint is kept. A fight with no placeable
position emits no object, even past the step cap, and never drops other fights.
Pet tracks come only from the engine's resolved ownership (`Owners`, `Unowned`)
or a `Pet-` GUID: a unit owned or summoned by an NPC is an enemy.

## Death selection and current format limitations

The base revision has a private death recap selector, not an exported app recap
builder. This change exposes `death.Recaps`, sharing `Review`'s life-bounded
window and last-ten-event selector. Supply the scored snapshot's
`cfg.Scoring.Death.WindowMs`; no new window or scoring default is introduced.
The ten-row engine limit is below W10's 25-row ceiling. Presentation never runs
classification. Recaps retain log order, not an independently sorted life window.

The format admits only damage/heal recap rows. Engine-selected Absorb rows are
not mislabeled as either. HP is emitted only when the header flag permits it and
the advanced block actually describes the victim, with a valid HP pair. Otherwise
both HP fields are null. Missing actor/spell names use `Unknown` / `Spell <id>`;
melee is always spell 0, `Melee`. Existing published fight-name fallbacks are kept.

Every fight summary and slice carries `spanMs`: the greatest nonnegative offset
of a retained event from the fight start, including all event kinds and the tail.
It is independent of the published server `durationMs`; neither R10 nor the night
file changes. Deaths must lie within the retained span. When duration is known,
`maxTailMs` (60,000 ms) caps span growth; this is a clock sanity cap, not grace added
to a death's time bound. Invalid packs refuse atomically, never move/drop a death.
Tail totals stay in the existing final bucket. The site draws an extended axis
with an encounter-end mark. Raw expansion and absorb recap rows remain later work.

## Extras interface (W10c app groundwork)

```go
type Night struct {
    ID, Revision string
    Players []model.Actor // same indexes as browse.players
}
type Extra interface {
    Kind() string
    Write(night Night, fights []model.Fight) ([]ExtraObject, error)
}
type ExtraObject struct {
    FightID string       // empty -> manifest null / path "night"
    Seq int              // 0..999, gaps allowed
    Value map[string]any // result.Canonical types; writer owns semantic schema
}
```

The caller composes a zero-value `Registry`, calls `Register(Extra)` for each
enabled lane, then `registry.Encode(input)`. Kinds are `events`, `auras`,
`positions`, `gear`; duplicate/unknown registrations are refused. Each extension
can live in its own Go file; no shared dispatch switch needs editing.
Registration is synchronized and Encode takes a fixed registration snapshot.
Writers must be deterministic, read-only and concurrency-safe. The events are
borrowed, not deep-copied; the writer must not retain/mutate them. Writers clip
supported overflows first. If a writer or its output still fails, `extras.go`
drops that writer's entire optional batch (including any built prefix, whose
slots are cleared so its buffers are not retained) and logs only the kind and a
fixed reason. Base parts and other writers remain uploadable;
no raw error, identity or payload is logged.

**Format 2 is the default** (`Input.FormatVersion` 0 or 2), including the
browse/fight payloads. An explicit `FormatVersion: 1` still writes a legacy
format-1 pack; registered writers are then not called and no extra is emitted.
No emitted extras produces `extras: []`, including registered writers returning no
objects. Adding extras leaves base JSON and gzip byte-identical to the no-extras
format-2 pack. Site format 2 must be deployed before any new pack is uploaded;
legacy format-1 packs remain readable under their original duration rule.

Writers receive all fights in night-file order, even omitted base pull slices.
Objects sort by kind (UTF-8), then night-level before fight-file order, then Seq.
Parts append after fights. Paths are
`nights/<nightId>/<revision>/x/<kind>/<fightId-or-night>/<seq-3-digits>.json.gz`.
Descriptors contain exactly `kind`, nullable `fightId`, `seq`, `sha256`, `bytes`.
Payload `kind` is required; optional payload `fightId` and `seq` must agree.
Payload `seq` accepts every Go integer kind (including named integer types),
compares numerically, then encodes a normalized integer in a detached map.
A payload `fightId` or `seq` that disagrees with its descriptor (including float,
string, decimal and unsafe/negative sequences) drops that writer's whole batch,
exactly like a Write error: one fixed log line, and `Registry.Encode` returns the
base pack plus the other extras with `err == nil`. The binding error stays inside
the dropped batch; `Encode` returns `ErrBinding` only for base input that does
not match the night file (including a `LoadFight` replay of a different fight).
`Extra`, `Night` and `ExtraObject` signatures are unchanged.
For exact fractional coordinates use `result.FixedDecimal{Value: 5, Scale: 10}`
for `0.5`, or signed hundredths with `Scale: 100`. Ordinary floats are rejected;
no second float-rounding algorithm is introduced.

Each extra is capped at 4 MiB JSON and 1 MiB gzip; at most 3,000 extras and
3,400 **total objects including browse**. Thus 400 base fights allow 2,999 extras.
The entire format-2 gzip pack is capped at 64 MiB. Base JSON/gzip limits still
apply. Extra payloads are not subjected to a 64 MiB *aggregate JSON* cap (the
planned event lane exceeds that before compression). Numeric wire limits live
in embedded `limits.json`, not exceptions to the package architecture tests.

The events lane (`events.go`, schema in `docs/raid/EVENT-PART.md`) splits each
fight into parts of at most `eventPartRows` rows, caps a fight at
`eventFightBytes` gzip, and charges the night's bosses to `eventBossBytes` and
its trash to `eventTrashBytes` (separate totals, in night order). A fight it
cannot store whole gets one `omitted` note, never a truncated part. Its per-fight work is a pure function
(`EventFightParts`); `Events.Stream` returns the one-fight-at-a-time stream and
`Write` is that stream over the night. It is not registered in production.

No uploader is wired. A future caller confirms the night first, submits
`ManifestJSON`, and transports each numbered `Part.Gzip` as `application/gzip`.
Upload retries, device auth and independent pack failure belong at that seam.

## Tests and portable fixtures

Run `go test ./internal/raid/browse ./internal/raid/result ./internal/raid` from
`desktop`. The R10 producer must still match its untouched reviewed night golden;
this package then pins browse, both fights and compressed-byte manifest hashes.
Intentional regeneration uses `-update-browse-goldens` only on `TestR10GoldenPack`.

`BROWSE_SITE_ROOT` optionally points to a **read-only** site checkout with its
existing Node and Zod installation. In addition to the always-on snapshot check,
`TestSiteSchemas` dynamically imports the actual site validators and checks
manifest, semantic slices, cross-references, paths, sizes and gzip hashes.
`BROWSE_SITE_V2=1` also checks the extra envelope. `TestFortyPlayerSizes` checks
its whole generated pack against the snapshot and, when configured, the real
reader. No npm install or new dependency is needed for the default tests.
`TestGearClippedPackReviewRegressions` also checks the three r1 boundary packs
against the real gear schema when `BROWSE_SITE_ROOT` points to site #15.

`BROWSE_PACK_OUT` optionally exports test packs under `r10`, `r10-v2` and
`forty-player`; `TestTailDeathSitePack` exports `tail-death`. Physical fixture names use numeric parts for Windows portability;
`paths.json` carries the real logical keys. The forty-player test reports exact
JSON/gzip sizes and fixture counts. It is synthetic shape coverage, not a
production-size forecast or a real combat-log benchmark.
