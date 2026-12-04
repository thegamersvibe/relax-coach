# Revision-bound browser packs

`Encode(Input)` consumes the same scored `result.Input` as the night writer and
its exact `result.File`. It re-encodes and compares that file before doing any
work. The caller retains `score.Validate`, a validated scoring configuration,
and the fights' detailed events. A no-complete-boss night is refused by R10;
index-only fights are refused rather than publishing fabricated zero totals.
There is no filesystem, network, UI, upload queue or registration side effect.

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
borrowed, not deep-copied; the writer must not retain/mutate them.

**All newly written packs use format 2**, including the browse/fight payloads.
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
For exact fractional coordinates use `result.FixedDecimal{Value: 5, Scale: 10}`
for `0.5`, or signed hundredths with `Scale: 100`. Ordinary floats are rejected;
no second float-rounding algorithm is introduced.

Each extra is capped at 4 MiB JSON and 1 MiB gzip; at most 3,000 extras and
3,400 **total objects including browse**. Thus 400 base fights allow 2,999 extras.
The entire format-2 gzip pack is capped at 64 MiB. Base JSON/gzip limits still
apply. Extra payloads are not subjected to a 64 MiB *aggregate JSON* cap (the
planned event lane exceeds that before compression). Numeric wire limits live
in embedded `limits.json`, not exceptions to the package architecture tests.

No uploader is wired. A future caller confirms the night first, submits
`ManifestJSON`, and transports each numbered `Part.Gzip` as `application/gzip`.
Upload retries, device auth and independent pack failure belong at that seam.

## Tests and portable fixtures

Run `go test ./internal/raid/browse ./internal/raid/result ./internal/raid` from
`desktop`. The R10 producer must still match its untouched reviewed night golden;
this package then pins browse, both fights and compressed-byte manifest hashes.
Intentional regeneration uses `-update-browse-goldens` only on `TestR10GoldenPack`.

`BROWSE_SITE_ROOT` points to a **read-only** site checkout with its existing Node
and zod installation. `TestSiteSchemas` dynamically imports the actual site
validators and checks manifest, semantic slices, cross-references, paths, sizes
and gzip hashes. `BROWSE_SITE_V2=1` also checks the extra envelope.
`TestFortyPlayerSizes` validates its whole generated pack too when the site root
is set. No npm install, new dependency or copied schema is needed.

`BROWSE_PACK_OUT` optionally exports test packs under `r10`, `r10-v2` and
`forty-player`; `TestTailDeathSitePack` exports `tail-death`. Physical fixture names use numeric parts for Windows portability;
`paths.json` carries the real logical keys. The forty-player test reports exact
JSON/gzip sizes and fixture counts. It is synthetic shape coverage, not a
production-size forecast or a real combat-log benchmark.
