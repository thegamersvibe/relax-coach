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
Production uses `result.CoverageDetailReady` (on from 1.9.4), the same switch
as the night writer; scoring itself is always enabled. The identity fields
follow `result.SpecsReaderReady` (on from 1.9.4) in the same way.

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
- A fight holds at most `fightDeaths` (500) deaths, the site's
  `BROWSE_MAX_FIGHT_DEATHS` for both the fight slice and the browse index
  summary. More deaths in any fight, with or without a stored slice, refuse the
  whole pack with `ErrLimit` (night and raw uploads are kept); deaths are never
  trimmed and scoring is unchanged. Refusing the whole pack is accepted only
  because it is unreachable in practice: a 40-player raid needs every player
  dead 12+ times in one fight. The only measurement at hand is small: two
  private runs of a 5-to-10-player instance, at most 2 deaths in one fight; no
  40-player log was measured. A softer alternative is a per-fight omission
  note, never a silent cut. The writer's check reads `fightDeaths` from
  `limits.json` and runs before `validateWire`, so an over-cap fight refuses
  with `ErrLimit`. Since the repin to site main `494507b`, `schema.json` also
  mirrors the site's cap (max 500 on `summary.deaths` and `fight.deaths`).
- Base slices are at most 1 MiB JSON and gzip; the base pack is at most 20 MiB
  JSON and gzip. Overlarge fight slices first double the player bucket width
  once, then omit the player damage-taken series, then refuse. Summaries and
  ability totals never change. Errors return a zero `Pack`, not partial output.
- Players use UTF-8 name order. Class is the published class. Role is the most
  frequent non-null published role in the player's boss fights; ties are null.
  Only players with no boss rows fall back to all their fights. Per-fight roles
  are unchanged. Spec remains the consensus of non-null published fight values,
  null when they differ. The site's strict player schema does not yet accept
  `roleVaries`, so it is not emitted in either pack format. Raid size is the first
  complete boss's positive logged group size, otherwise null.
- Effective amounts subtract nonnegative overkill/overheal; only the landed swing
  stream counts. Owned pets fold into their owner, unowned pets into one null
  player row. Pets never become enemies. Enemy rows group by logged name.
- Ability ties use spell ID, name, then source. Other rows retain total hits,
  crits, maximum hit and overheal, not just damage. Unknown overheal is null.
- Active time is an independent fact for every participant, including lone roles,
  unknown roles and observed zero activity. `score.ActiveTimes` reuses the activity
  measure's completed casts/GCDs/melee union and alive clipping with `Input.Config`,
  the same config snapshot used for scoring. Unknown boss duration is null; a
  known zero duration is zero. Missing timing configuration refuses the pack rather
  than guessing. The unowned-pet aggregate is not a participant and stays null.

## Counting rules

`rules.go` holds the counting rules in one place:

- Friendly or enemy is the unit's side, decided once per unit per fight in one
  place (`friendlySide`), never from "credits a row" and never from the
  pet/guardian type bits alone. Friendly: a fight player (the night roster in
  a raid night); a `Pet-` GUID (always a player's pet: its owner is the
  run-wide one, even with no ownership evidence or a neutral or hostile
  sighting in the fight); a `Creature-`/`Vehicle-` pet or guardian, never one
  of the fight's boss units (a boss with owner evidence, e.g. a possession
  phase, stays an enemy unless its flags make it friendly), whose owner
  resolves to a fight player from that fight's own ownership evidence
  (advanced-log owner > the unit's owner field > a summon, chains included,
  cycles stop), not the run-wide owner map, so a creature mind-controlled in an
  earlier fight is an enemy in later ones; or a unit carrying
  `REACTION_FRIENDLY` (0x10) on every event that targets or is sourced by it
  in the fight (e.g. an escort; as in the auras rule, one hostile or zero-flag
  event keeps it an enemy for the whole fight). Everything else is an enemy,
  including a pet or guardian the type bits list as unowned: player hits on it
  are Damage Done, its hits on players are Damage Taken, and it is an enemy
  row. Enemy rows use the same decision. The shield caster of a
  `SPELL_ABSORBED` line is a source like any other here (its flags and owner
  field count the same way), so a unit seen only as an absorb caster has a
  side too.
- Credit asks the same decision first. A friendly unit is credited to its
  player row; for a `Creature-`/`Vehicle-` unit, the owner the side decision
  resolved from that fight's evidence (so a creature charmed by one player
  earlier and by another now is credited to the second), else its run-wide
  owner (a unit friendly by its flags alone); for a `Pet-` GUID, its run-wide
  owner (nobody when that owner is not a player of the fight); or, for an
  unowned pet or guardian or an owner-less `Pet-` GUID, the unknown-owner pet
  row. An enemy is credited to nobody, for damage
  and healing alike (a side-switching creature, a hostile guardian, a
  run-wide-owned creature hostile in this fight): it only has its enemy row.
- Damage Done never counts damage to a friendly target: self-hits and hits on
  own pets, other players or escorts are left out.
- Damage Taken counts damage from non-friendly sources only; environmental
  damage (no source) counts. The single decision point is
  `friendlyFireTaken`: flipping it to true counts friendly fire once in the
  victim's Damage Taken (never in Damage Done).
- On a kill, damage done, damage taken and the enemy rows stop at the boss
  death line: the last boss of a configured multi-boss encounter
  (`segments.json`), else the last first-death of the fight's boss units. A
  death line just after ENCOUNTER_END still counts the rows before it. The
  retained tail after it keeps feeding deaths and `spanMs`. Wipes, trash and
  kills without a retained death line count the whole retained fight's damage.
- Healing and absorbs stop when combat ends (scoring 1.7.0), not at a boss
  death: every heal or absorb row up to `score.HealingCreditEndMs` counts (a
  boss fight's ENCOUNTER_END line, else the fight's own end; trash at its own
  end), a row exactly at it included, a later one not. So a kill keeps the
  healing between the boss death line and ENCOUNTER_END, a multi-boss
  encounter keeps the healing after its first boss dies, and the 2.5 s tail
  after ENCOUNTER_END credits no healing on any fight. The score uses the
  same function, so the pack and the score agree.
- `FightTimeMs` is the fight time under these rules (start to death line on a
  kill, else the logged duration). The wire `durationMs` stays the encounter's:
  the site binds packs to the night file by it.
- Optional summary field `fightTimeMs` (format 2 only): `FightTimeMs` on a kill
  whose totals stop at a death line; omitted on wipes, trash and kills without
  a retained death line (their fight time is `durationMs`). Per-second values
  use it when present. It is emitted only with `Input.IncludeFightTime`, a
  reader-readiness gate that production leaves off (the desktop pack builder
  never sets it). The pinned site schema reads `fightTimeMs` as an optional
  integer of at least 1 on browse fights (site #27); `TestFightTimeSiteReaderGate`
  checks a gate-on summary against that rule. Gate off, packs are byte-identical.
- `Segments` returns a fight's views with the same totals: one per boss of a
  configured multi-boss encounter, split at each boss's death line by log
  order (encounter 3063: Gyth, then Rend), else the whole fight. Healing
  logged after the last death line, up to the end of combat, goes to the last
  view. The fight list keeps one fight.
- `TestRaidReferenceParity` (desktop) compares these rules with a reference
  report on a private log (damage done, healing and damage taken per player). It skips unless `RELAX_PARITY_LOG` and
  `RELAX_PARITY_EXPECTED` name the log and the reference table; neither is in
  the repository.

## Shield absorbs (opt-in, format 2)

`Input.IncludeAbsorbs` (default false, ignored for format 1) adds shield-absorb
credit to each fight slice. It is a reader-readiness gate like `IncludeSpecs`.
Producers set it from `score.AbsorbsReaderReady`, the single release switch
that also turns on the night file's `compared_absorbs_excluded` evidence
(`score.Night.IncludeAbsorbEvidence`); it stays false until the site reader
accepting these fields is merged and deployed, and flipping that one constant
is the release step. With the switch off, every byte is unchanged (night file,
revision and every pack file), so stored packs and current uploads never carry
the new keys. Format 1 never gains the absorb fields, but it has no separate
night revision. Once the switch is on, a night file that gains the new
evidence (`compared_absorbs_excluded`) gets a new content hash, and its
format-1 pack keeps its schema but inherits that new revision and the new
storage paths built from it.

- Each `SPELL_ABSORBED` line credits its amount to the shield's **caster**
  (`Event.Caster`), never the attacker (`Src`) nor the shielded unit (`Dst`).
  Owned pets fold into their owner and unowned pets into the null player row,
  as heals do (with the gate on, an absorb alone can open that row).
- A caster outside the fight's rows (an NPC, an outsider) adds to the fight's
  `unattributedAbsorbs` total.
- Absorbs stop when combat ends, like healing (Counting rules): a
  `SPELL_ABSORBED` line after `score.HealingCreditEndMs` is dropped, not
  credited, not unattributed and not counted in `skippedAbsorbs`.
- `SWING_MISSED`/`SPELL_MISSED` with miss type `ABSORB` are the target's view
  of the same shield and carry no caster; they are never credited.
- A `SPELL_ABSORBED` line outside the usable fight clock (before the fight
  start, e.g. an opening line logged just before `ENCOUNTER_START`, or any
  line of a zero-length fight) is
  skipped: it is credited nowhere (no player `absorbs`, `abilities.absorbs` or
  `unattributedAbsorbs`) and never refuses the fight. Fight `skippedAbsorbs` is
  the integer count of such lines (0 when none). Damage and heals at
  the start of a fight with no length are skipped too, without a count: that
  fight's totals stay 0. After its start, or before the start of any fight,
  they still refuse the pack.
  Skipped lines still count in the event amount sum guard, so that normal
  guard can still refuse the pack for a pre-start line whose amount overflows
  the sum (`TestAbsorbsPreStartAmountStillGuarded`).
- A `SPELL_ABSORBED` line with no logged amount is skipped the same way and
  counted in `skippedAbsorbs`: never a 0 hit, never a refusal, and it adds
  nothing to the sum guard. An explicit amount of 0 is a logged amount and is
  credited as a 0 hit; a negative amount is credited as 0 (a hit).
- Player row `absorbs` is an integer, or null when the fight has no credited
  `SPELL_ABSORBED` line; `unattributedAbsorbs` follows the same rule.
- Player row `abilities.absorbs` lists shield rows keyed by the shield spell
  (`ExtraSpellID`), top 20 plus `Other`, each with `kind: "absorb"`. The name is
  the first retained primary SpellName for this ID in the fight that is valid
  reader text (nonempty, at most 256 UTF-16 units), otherwise `Spell <id>`.
  A line without a shield id and one with shield id 0 share one row:
  `spellId: 0`, name `Unknown`. So does a shield id outside the reader's
  `spellId` range (negative, or above 2^53-1): its amount is credited to that
  row and the pack is never refused for it. 2^53-1 keeps its own row.
- Absorbs are never added to `healing`, its series or the raid totals
  (foreverlogs' default excludes them; the Healing tab's switch adds them).

The base schema mirror and site snapshot are unchanged; opted-in fields are
validated separately before compression. Repin the snapshot and move these
fields into `schema.json` once the site reader is on the pinned site main.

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
output (sample, R10, an external-baseline night, a multi-spec night, a kill
with a boss death line and 64 randomized seeds), and fails on any path the pinned snapshot does not know. The
upload manifest and the night file stay strict on the site: their unknown keys
always fail and cannot be declared. Extra parts are not key-checked here: the
snapshot holds only their count projections, not their wire shape. The snapshot
and the declaration file are required; either missing fails the package.

Keys behind a reader-readiness gate are appended after `validateWire`, so
`schema.json` never carries them. The walked corpus therefore encodes every
input with gates off, with each gate on and with all gates on, in format 2, and
every input but the seeds and the kill in format 1 too (they carry tail deaths,
which format 1 refuses); gate-on format-2 output is also value-checked against the
snapshot. `writerReadinessGates` lists every gate (`IncludeSpecs` and
`IncludeCoverageDetail`, each with its `result.Input` night flag,
`IncludeFightTime` and `IncludeAbsorbs`) and exactly the key paths it adds. The package fails if a gate adds no key or
other keys than its row records (`TestReadinessGatesAddWalkedKeys`), if an
`Include*` switch of `browse.Input` or `result.Input` has no row
(`TestEveryReadinessGateIsWalked`), or if a production switch such as
`result.CoverageDetailReady` flips without updating the row's `shipped` value
(`TestProductionReadinessGatesAreRecorded`; a gate on in production may only add
keys the snapshot knows). `TestEveryReadinessGateIsWalked` finds gates by
reflection on the bool fields whose name starts with `Include`, so a gate with
another name or type is not found. A row added by hand is not enough: the same
test fails it with "gate row sets no Include* switch", because it counts only
`Include*` bool switches. Change the discovery in `TestEveryReadinessGateIsWalked`
to the new switch's name or type in the same change.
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

   A key in the fight slices or browse summaries also changes the pinned
   whole-night digests of `TestExtrasPackBytesPinned`; regenerate
   `testdata/extras-stream/digests.json` with
   `BROWSE_EXTRAS_STREAM_UPDATE=1 go test ./internal/raid/browse -run '^TestExtrasPackBytesPinned$'`.

   `TestSiteSchemaKnowsEveryEmittedKey`, the snapshot pack checker in
   the writer tests, `TestFightTimeSiteReaderGate` (browse summary keys), and
   the mirror comparison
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
control steps green; `TestRouteTestsIgnoreRealDeclaredFields` runs them, and
`TestFightTimeSiteReaderGate` and `TestFightTimeSiteReaderGateStaysStrict` on
fresh writer summaries, against in-test copies that carry one (a fight-raid key,
a browse-player key or a browse-summary key, the last under two names).
Both fight-time tests honour the validated declarations except any covering
`browse.fights[].fightTimeMs`, so they stay strict on that field; the
strictness test adds its synthetic summary key to those declarations, never
replaces them.

A literal key holding `.`, `[` or `]` is reported with its literal text and can
never be declared: the path notation would otherwise read `{"raid.damage": 7}`
at the fight root as the known `fight.raid.damage`. Inside a declared subtree
such a key is accepted unchecked like any other key.

`TestRandomizedWriterSiteContract` checks 64 seeded valid workloads against the
snapshot using a separate Go checker over the actual serialized JSON (exact
integers, no float conversion). `TestSchemaPackFixtures` does the same for six
reproducible packs (four boundary cases, two randomized cases) in
`testdata/schema-packs`, also checking every JSON/gzip byte. Regeneration of those
pack fixtures, only when intended, from `desktop`:

```sh
go test ./internal/raid/browse -run '^TestSchemaPackFixtures$' -update-browse-schema-fixtures
```

The snapshot is pinned to site main `494507be6b9c882adbe5b5cbf6d45b44d0b145a0`,
which contains the gear reader (#15), its optional `truncated` flag (#20), the
positions (#13) and auras (#14) readers, the readers for the 1.9.4
identity/coverage fields (#22), realm-qualified card links (#21), the optional
`fightTimeMs` (#27) and the fight players' `baselineEntries` and
`outputBaseline` (#29). Those later PRs add optional base fields that
`schema.json` does not carry: `specs`, `excludedParts`, `unrankedReason` and
`roleVaries` on browse players, `spec`, `baselineEntries` and `outputBaseline`
on fight players and `fightTimeMs` on browse fights. They are listed in
`siteFieldsBeyondMirror`. The pinned commit also caps deaths at 500 per fight
on browse fights and fight slices, which `schema.json` mirrors. It carries the
gear, positions, auras and events count projections; `siteExtraProjections`
lists them, and a listed root is compared exactly once its writer's mirror is
in `schema.json` (skipped and logged before then). The events writer has no
`schema.json` mirror; it reads its limits from `limits.json`, so `eventsLimits`
is skipped and logged there, and `TestEventsLimitsMatchSiteSnapshot` instead
pins each `eventsLimits` field's maximum to its `limits.json` value (a site field
without a mapping fails). Any other site root must match the encoder.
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
still perform the snapshot checks. With it, the live mirror
(`testdata/validate-schema.mjs`, run by `TestSiteSchemaMirror`) compares field
lists exactly except the differences the snapshot comparison also excuses:
`siteFieldsBeyondMirror` (each must be present and optional on the site) and
the validated declarations. Extra payload semantics remain the individual
extension writer's responsibility; base objects, descriptors and the real Zod
`*LimitsSchema` count/scalar projections are covered. The generator discovers
those projections from the pinned commit. The gear writer uses the mirrored
`schema.json` limits when projecting snapshots, and `validate.go` applies them to
the positions and auras writers' retained output; dynamic limits (such as
change-slot count versus first gear length) and contextual relationships are
separately checked and boundary-tested.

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
death exactly at the clipped endpoint is kept. A fight with no eligible
position emits no object, even past the step cap, and never drops other fights.
A fight whose only eligible coordinates lie at or past the clipped endpoint is
different: the writer refuses, and `extras.go` omits the whole positions batch
for the night (the base pack and other extras remain).
Pet tracks come only from the engine's resolved ownership (`Owners`, `Unowned`)
or a `Pet-` GUID. An NPC owner or summoner alone is no pet evidence: such a unit
is an enemy unless `Unowned` pet-type evidence or boss precedence applies.

Auras allow at most 2,000 spells, 30 enemies, 40 players, 2,000 auras per player
(and no more than the spell table), 320 consumable cells, 64 raid-buff rows and
40 missing-player indices per row. Forty players is a per-fight render budget,
not a new limit on the night roster or base pack. Each enemy retains at most 2,000
auras, and each aura at most 1,000 stored intervals. Old nullable interval detail
remains readable; newly overfull interval lists retain useful spans instead.

Aura evidence: a buff of the pull id set listed in a fight member's
`COMBATANT_INFO` pull snapshot is present from the snapshot's own timestamp on
(open at start, logged stacks, no counted application), even with no later
transition; a snapshot logged after `StartMs` starts there, not at 0. The id
set is every row of the two browse lists, ticked or not, plus the aura ids of
every item of the EMBEDDED prep rules' catalogue (`AuraConfig.Catalogue`, set
by `raidrules.Auras` at construction; never the hosted revision that scored the
night, so one app version writes the same rows on every PC) that is neither
retired nor a weapon buff, so flasks and food, which the lists do not carry,
come from the catalogue. A row no event names takes the list's name,
else the catalogue item's name when every item listing that aura has one name,
else a neutral name for the items' category ("Food buff", "Elixir buff",
"Flask buff", "Potion buff", "Scroll buff", "Other buff"; "Consumable buff"
across categories), so a shared Well Fed aura never names a food the player
did not eat. Snapshot ids outside the set write
nothing. The consumable and raid-buff cells still read the ticked rows only.

Retention: the wider id set only ADDS rows. A ticked id's snapshot builds its
row as in 1.9.5. Any other id-set buff a snapshot lists becomes a
snapshot-only row: only for a member with no row of that spell from an aura
event or a ticked snapshot (it never changes a row 1.9.5 writes), and only in
the room the 1.9.5 object leaves. The writer first builds and clips the fight
exactly as 1.9.5 did (every cap and the byte ceilings), then adds
snapshot-only rows in a fixed order (uptime, applications, first interval,
then night player order, spell id and kind), skipping any row that would go over
playerAuras, totalAuras, spells, auraIntervals or totalIntervals or whose
member was clipped, and halving them while the part is over the byte caps.
A skipped row marks the fight `truncated`. The extra hands the 1.9.5 object
to the pack as `ExtraObject.Lean`; the pack commits the full objects only
when every extra the all-lean commit keeps still fits, so a bigger auras part
never pushes out the gear, positions or events extra.

Consumable and raid-buff coverage need positive overlap with the combat window
(`StartMs`..`EndMs`); a buff seen only in the retained tail stays in the
timeline but is not fight evidence. Friendliness is decided once per unit
("only friendly"): an unowned creature is excluded as `REACTION_FRIENDLY`
(0x10), such as an escort, only when every eligible enemy-debuff event on it
in the fight carries 0x10 (a DEBUFF with no event owner on a `Creature-` or
`Vehicle-` unit that is not a member or resolved pet; owner-tagged and BUFF
events never decide the side). One hostile or zero-flag eligible event keeps
it an enemy for the whole fight, so a mind-controlled or charmed creature keeps
one unsplit debuff uptime. Its friendly events carry TYPE_PET, so
`fights.Build` lists it in `Unowned`; such a creature still keeps its row when
one of its eligible events is hostile NPC evidence: all three of NPC type
(`flags & 0xfc00 == 0x800`, no pet, guardian or object bit), NPC control
(`flags & 0x300 == 0x200`, not player control) and hostile reaction
(`flags & 0xf0 == 0x40`). TYPE_NPC alone says what the unit is, not who
controls it, so a player-controlled, neutral or friendly observation is no
evidence. Resolved pets, `Pet-` GUIDs and unresolved pet-only or guardian-only
units stay excluded. When the spell table is clipped, a ticked consumable cell's
`(id, BUFF)` entry is reserved: it ranks with the best entry sharing its ID and
ahead of it on ties, so it survives whenever any entry with that ID survives.
Only if none survives is the cell reset to `spell: null, state: unknown` with
`droppedSpellId` (rendered "? unavailable"); a ticked cell is never left in the
"? not configured" shape. Config keys are case-sensitive: `LoadAuraConfig` refuses any key that
is not an exact field name (e.g. `TICKED`).

Each auras payload also allows at most **8,000 total aura rows across all
players and enemies combined** and **20,000 stored interval pairs across all
players and enemies combined**. With no enemy rows, the row budget allows a
40-player raid to average 200 distinct auras per player; the existing 2,000
per-player and per-enemy maxima still allow uneven distributions. The
interval budget allows two spans per average player aura (16,000), with another
4,000 for enemies, repeated applications and retained tails. These are generous
synthetic capacity budgets, not measured production raid distributions. They
bound the fully expanded view rather than relying on the 4 MiB byte ceiling.
The site only builds a section's rows/bars while it is open, and removes them
on close (including enemy sections).

Overfull aura output is **clipped before any omission**, with optional
`truncated: true`. Rows/groups/spells rank by observed uptime, application count,
then earliest interval. For equally ranked spells, referenced consumable BUFFs
come first; stable wire order breaks remaining ties. Intervals rank by
length, then earliest time, and retained spans return to chronological order.
Measured uptime/application totals are preserved even when detail is partial.
Spell references, consumable cells and raid coverage are rebound to the retained
spell/player sets. The site permits roster subsets and partial interval sums
only with the flag; foreign references, overlap and all count caps still fail.
Its notice reads "Some auras not shown"; omitted observations are not called absent.

The raw/gzip byte ceilings remain additional caps: if needed, halve retained
rows by the same usefulness order, then spell/coverage metadata, then empty
player/enemy groups until the payload fits. `validateAuraCounts` checks the final
stored output against `schema.json`; null detail contributes zero bars. Exact
caps retain every eligible item without a flag; cap+1 retains bounded data and
the flag. Tests cover player-only, enemy-only and mixed totals, deterministic
priority, coverage rebinding and independent byte ceilings. A separate live-site
check validates and renders the actual clipped Go output.

Only irreparable output errors reach the shared `extras.go` dispatcher. It drops
that writer's optional extras atomically, logs the kind without private error
text, and continues with unchanged base bytes and all other successful writers.
Descriptor, canonicalization and transport-budget failures follow this same
single path. Base-pack failures still return a zero pack and an error. The local
HTTP seam test receives the surviving manifest and numbered parts byte-for-byte;
this is not authenticated Storage or new production upload wiring.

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
// Optional per-fight form; Encode prefers it to Write.
type StreamExtra interface {
    Extra
    Begin(night Night) FightStream
}
type FightStream interface {
    Fight(f model.Fight) ([]ExtraObject, error) // once per fight, night order
    Finish() ([]ExtraObject, error)              // once, after the last fight
}
```

**One fight at a time.** A `StreamExtra` is fed each fight from the same replay
pass that builds the base slices (`Input.LoadFight`), right after its base slice,
and must not retain the borrowed fight; each returned object is checked and
serialized at once. So registering streaming lanes keeps the encoder's memory at
one detailed fight plus the finished parts, as for a base-only pack. `GearExtra`,
`Positions` and `Auras` are streaming; their `Write` runs the same stream over a
fight list (`writeStreamed`), so both paths produce identical objects. A plain
`Extra` (whole-night `Write` only) still works, but while one is registered the
encoder keeps every replayed fight until the end: give any new lane (events
included) a `StreamExtra` form before it is registered in the app.
`TestExtrasEncodeHoldsOneFightAtATime` and the desktop's `TestRaidMemoryCeiling`
(the three lanes the app registers at start) guard this; `TestExtrasPackBytesPinned`
pins the pack bytes of each lane alone and together.

The caller composes a zero-value `Registry`, calls `Register(Extra)` for each
enabled lane, then `registry.Encode(input)`. Kinds are `events`, `auras`,
`positions`, `gear`; duplicate/unknown registrations are refused. Each extension
can live in its own Go file; no shared dispatch switch needs editing.
Registration is synchronized and Encode takes a fixed registration snapshot.
Writers must be deterministic, read-only and concurrency-safe. The events are
borrowed, not deep-copied; the writer must not retain/mutate them. Writers clip
supported overflows first. If a writer or its output still fails, `extras.go`
drops that writer's entire optional batch (including any built prefix: the batch
is built on a candidate copy with its own backing arrays, discarded whole, so its
buffers are not retained) and logs only the kind and a fixed reason. Base parts and other writers remain uploadable;
no raw error, identity or payload is logged.

**Format 2 is the default** (`Input.FormatVersion` 0 or 2), including the
browse/fight payloads. An explicit `FormatVersion: 1` still writes a legacy
format-1 pack; registered writers are then not called and no extra is emitted.
In format 2, no emitted extras produces `extras: []`, including registered
writers returning no objects; a format-1 manifest omits the field. Adding
extras leaves base JSON and gzip byte-identical to the no-extras format-2 pack.
Site format 2 must be deployed before any new pack is uploaded; legacy format-1
packs remain readable under their original duration rule.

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
the dropped batch; `Encode` returns `ErrBinding` only for base input: a result
that is not a raid, or one that does not match the night file (including a
`LoadFight` replay of a different fight).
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

**Room left in the 64 MiB pack.** Each extra is charged against the room left
in the format-2 pack: `format2Bytes` minus the gzip bytes already in it, that is
the base parts plus every part of the extras committed before it. This is the
same sum the manifest's `totalBytes` reports and the upload check compares with
the site total. An extra whose parts would go over is dropped alone through the
writer-failure path above (no part, no manifest entry, the one log line naming
its kind); the pack is still written, and the room it would have used stays for
later extras. Extras are committed in kind order (`auras`, `events`, `gear`,
`positions`), not registration order, so an earlier kind gets room first. The
base is not charged here: it stays bounded by `packBytes` and is refused whole
above that, as before.

The events lane (`events.go`, schema in `docs/raid/EVENT-PART.md`) splits each
fight into parts of at most `eventPartRows` rows, caps a fight at
`eventFightBytes` gzip and at the per-fight counts the site reader shares
(`eventFightRows`, `eventFightParts`, `eventUnits`, `eventSpells`,
`eventMissTypes`, `eventBossDeaths`), and charges the night's bosses to `eventBossBytes` and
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
