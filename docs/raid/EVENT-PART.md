# Event part (W-PARITY P0)

One compact, columnar event list per fight, written by the engine through the
format-2 extras seam (`desktop/internal/raid/browse/extras.go`) as one or more
numbered parts. The site builds its tables (damage, healing, taken, casts,
auras, deaths, compare, timeline) from it. The writer is `browse.Events`; it is
not registered in production (registration is a release decision, after the
site's strict reader ships and the per-fight stream is wired into the pack
builder).

## Path and envelope

- Path: `nights/<nightId>/<revision>/x/events/<fightId>/<seq>.json.gz` (kind
  `events`, seq `000`, `001`, ...). No night-level object.
- A fight's rows are split in log order into parts of at most 25,000 rows
  (`eventPartRows` in `browse/limits.json`). Every part of a fight carries the
  same header and the same full `units`, `spells` and `missTypes` tables, so
  indices mean the same thing in every part.
- A fight whose events are not stored (see Caps) has exactly one object, a
  **note**: seq 0, `omitted` set, `count` 0, empty tables and columns. The fight
  and its base slice stay. The site shows "events not stored: <reason>".
- A fight with no events object at all is a fight the writer did not see
  (the lane is off or failed); the site treats it like a note.
- Top-level keys (all always present, in parts and notes):

| key | value |
|---|---|
| `kind` | `"events"` |
| `formatVersion` | `1` |
| `fightId` | the fight id (as in the manifest descriptor) |
| `seq` | this part's number (0-based, as in the path) |
| `parts` | number of objects for this fight (1 for a note) |
| `first` | index of this part's first row within the fight (`seq * 25000`) |
| `count` | rows in this part; every column has exactly this length |
| `total` | rows of the whole fight (for a note: the rows not stored) |
| `durationMs` | as the fight summary: the encounter length for a boss (null when unknown), end minus start for a pull |
| `spanMs` | as the fight slice: the latest event offset (retained tail included) |
| `bossDeaths` | `[{unit, t}]`: each configured boss unit's first death, unit index and ms from the fight start, in log order; empty on a wipe and in a note |
| `advanced` | `true` when any row of the fight carries an advanced-logging block (as decoded; the block may name a zero unit GUID) |
| `kinds` | the closed kind list below, in code order |
| `missTypes` | miss words as logged, numbered by first appearance in the fight |
| `units` | unit table |
| `spells` | spell table |
| `events` | object of columns |
| `omitted` | `null` in a part; `{"reason": r}` in a note, r one of the closed list `partBytes`, `fightBytes`, `trashBudget`, `bossBudget`, `invalidText` (the site reader, wow-forever-hub#26, must accept `invalidText` too) |

Window: rows run from the fight start (`t` = 0) to `spanMs`; a row logged
before the fight start is not written. B can cut at the game's end line
(`durationMs`) or at the boss death line (`bossDeaths`).

## Kinds (closed list, column `k`)

| code | kind | from |
|---|---|---|
| 0 | `damage` | `SWING_DAMAGE_LANDED`, `SPELL_DAMAGE`, `SPELL_PERIODIC_DAMAGE`, `RANGE_DAMAGE`, `DAMAGE_SHIELD`, `DAMAGE_SPLIT`, `ENVIRONMENTAL_DAMAGE` |
| 1 | `miss` | `*_MISSED` |
| 2 | `heal` | `SPELL_HEAL`, `SPELL_PERIODIC_HEAL` |
| 3 | `absorb` | `SPELL_ABSORBED` |
| 4 | `castStart` | `SPELL_CAST_START` |
| 5 | `castSuccess` | `SPELL_CAST_SUCCESS` |
| 6 | `auraApplied` | `SPELL_AURA_APPLIED` |
| 7 | `auraRemoved` | `SPELL_AURA_REMOVED` |
| 8 | `auraStack` | `SPELL_AURA_APPLIED_DOSE`, `SPELL_AURA_REMOVED_DOSE` (amount = stacks as logged) |
| 9 | `dispel` | `SPELL_DISPEL` |
| 10 | `interrupt` | `SPELL_INTERRUPT` |
| 11 | `energize` | `SPELL_ENERGIZE`, `SPELL_PERIODIC_ENERGIZE`, `SPELL_DRAIN`, `SPELL_PERIODIC_DRAIN`, `SPELL_PERIODIC_LEECH` |
| 12 | `summon` | `SPELL_SUMMON` |
| 13 | `death` | `UNIT_DIED` with last field 0 (feign death is not a death) |
| 14 | `resurrect` | `SPELL_RESURRECT` |

Not written: `SWING_DAMAGE` (the source-side copy of every swing; totals read
the landed stream only), feign deaths, aura refresh, aura broken, cast failed,
party kill and every other line.

## Columns (`events`)

Rows are in log order. Absent values are `null`, never 0.

| column | meaning |
|---|---|
| `t` | ms from the fight start (`event time - fight start`, as the base slice); may exceed the fight duration (retained tail) |
| `k` | kind code |
| `src`, `dst` | unit index or null (environmental damage has no source) |
| `spell` | spell index; null for a swing (shown as melee) |
| `amount` | amount as logged (damage, heal, absorb, energize; stacks for `auraStack`) |
| `overkill` | damage only: overkill floored at 0 (the log's -1 is 0) |
| `overheal` | heal only: overheal floored at 0 |
| `absorbed` | absorbed amount as logged (damage, heal, `miss` ABSORB) |
| `f` | flag bits: 1 crit, 2 periodic, 4 buff, 8 debuff |
| `miss` | `miss` rows: index into `missTypes` |
| `extra` | interrupted, dispelled or absorbing spell index |
| `caster` | `absorb` rows: the shield caster's unit index (src attacks dst) |

Present, on every row of every part, only when `advanced` is true (null on
rows without an advanced block):

| column | meaning |
|---|---|
| `unit` | the unit the advanced block describes (the target for damage, the source for swings and casts); null when the block's GUID is zero, and the row's `hp`, `hpMax`, `x`, `y` still carry the block |
| `hp`, `hpMax` | that unit's health and maximum health as logged |
| `x`, `y` | that unit's position in 1/100 yard; null when absent or 0,0 |

## Units

Numbered by first appearance over the whole fight (source, target, caster,
advanced unit, row by row); owners not otherwise seen follow. Each row:

| key | value |
|---|---|
| `name` | as logged, whole; null if never seen |
| `kind` | `player`, `pet` or `npc` |
| `roster` | index into `browse.players` when the unit is a credited player of this fight (a night member listed in the fight); else null (outsiders are null) |
| `owner` | unit index of the resolved owner (pets and guardians), else null |
| `hostile` | `true` when the unit flags' reaction bits say hostile at the unit's first sighting as a source, target or caster (flags 0 there count: not hostile); else `false` |
| `npcId` | creature id from a Creature/Vehicle GUID, else null |

`pet` = owned by a player-rooted owner, or a known pet whose owner is not known
(`Pet-` GUIDs and the fight's unowned list). A unit summoned by an NPC is an
`npc` (W-SCORE item 10). GUIDs are not written.

## Spells

`[id, name, school]` numbered by first appearance over the whole fight;
`school` is the spell school mask from the log (1 physical, 2 holy, 4 fire,
...; combined schools are masks), 0 when unknown. `extra` spells carry name
null and school 0. Environmental damage has id 0 and its type as the name.

## Totals rule (the site pivot must reproduce the engine exactly)

For each row of kind `damage` or `heal`:

- value = max(0, amount) - overkill (damage) or - overheal (heal), floored at 0;
  a null amount is 0, a null overkill/overheal subtracts nothing.
- credit(unit) = its `roster`; else, when it has an `owner`, the owner's
  `roster` (or nobody if that is null); else a `pet` with no owner goes to the
  "unknown owner" row; anything else is not credited.
- damage done: credit(src) of every damage row (friendly fire included);
  damage taken: credit(dst) of every damage row; healing: credit(src) of every
  heal row.

Note: this raw sum is not the fight slice's per-player `damage`, `healing`
and `damageTaken`. The slice also applies the engine's counting rules
(`browse/README.md`, "Counting rules"): friendly fire is left out, a kill's
damage stops at the boss death line, healing and absorbs stop when combat ends
(the fight's `ENCOUNTER_END` line, else its own end; scoring 1.7.0), and a unit
that is an enemy in the fight credits nobody. The part does not carry that
healing end: `durationMs` is the server's encounter length, not the
`ENCOUNTER_END` line's offset, so a reader cutting healing exactly as the slice
does would need a new optional per-fight field with that offset. To reproduce the slice, a reader needs each unit's side in the fight,
which the part does not carry (issue #109). `browse/events_test.go` sums a
synthetic fight that way, taking each unit's side from the engine, and gets
the slice exactly.

## Caps

Events are never truncated: a fight's events are stored whole or replaced by
a note.

- Per part: the seam's limits, 1 MiB gzip and 4 MiB JSON (`sliceBytes`,
  `extraJSONBytes`). A part over either makes the fight a `partBytes` note.
- Per fight: 4 MiB gzip over all its parts (`eventFightBytes`). Over it, the
  fight is a `fightBytes` note.
- Per fight, counts (the site reader, wow-forever-hub#26, refuses a fight over
  any of these before it parses or renders it; the same numbers are in its
  `eventsLimits.ts`): at most 400,000 rows (`eventFightRows`) in at most 16
  parts (`eventFightParts`, 16 x 25,000), and header lists of at most 4,096
  `units` (`eventUnits`), 4,096 `spells` (`eventSpells`), 16 `missTypes`
  (`eventMissTypes`) and 64 `bossDeaths` (`eventBossDeaths`). A fight over one
  is a `fightBytes` note (no new reason); its tables are never cut down.
- Per night, two budgets charged the same way: bosses within 20 MiB gzip
  (`eventBossBytes`), trash within 40 MiB gzip (`eventTrashBytes`, W10c). Each
  kind is charged in night order with its own total; bosses never touch the
  trash total and trash never touches the boss total. A fight is stored while
  its kind's total plus its parts stays within the budget (exactly at the
  budget is kept). A fight that does not fit is a `bossBudget` or
  `trashBudget` note and is not charged, so a later smaller fight of the same
  kind that still fits is stored. A fight already noted for `partBytes` or
  `fightBytes` keeps that reason and is not charged.
- Text: every unit name, spell name and miss word a fight would store must be
  valid UTF-8 within the base pack's 256 UTF-16 unit text bound (the base pack
  checks only damage/heal names). A fight with one that is not is an
  `invalidText` note and is not charged; the night's other fights are written
  as usual. A part the canonical encoder refuses for any other reason is also
  an `invalidText` note for that fight, never an error for the night.
- Numbers: every written integer (`amount`, `overkill`, `overheal`,
  `absorbed`, `hp`, `hpMax`, `x`, `y`, spell ids in `spells`, `npcId`) outside
  the reader's safe range +-(2^53 - 1) is written as null (the same bound as
  the base pack's `schemaNumber`); the row stays. A row offset outside that
  range is refused as in the base slice.
- Writer overrides (`Events{...}` fields, and caps passed to
  `EventFightParts`) can only lower a limit, never raise it: rows per part,
  per-part gzip and JSON, per-fight gzip, and both night budgets are each
  clamped to `limits.json`, and rows per part is at least 1 (`Caps()` takes
  the default for 0 or less; `EventFightParts` refuses `Rows <= 0`). So
  `count <= 25,000` holds for every caller. The registered writer is
  `Events{}`, whose stride is exactly 25,000, so its parts have
  `first = seq * 25000`. A lower row stride exists for tests only; its parts
  have `first = seq * stride` and the site reader (which requires
  `first = seq * 25000` and full non-final parts) refuses them.
- Pack arithmetic: the events lane stores at most 40 + 20 = 60 MiB gzip of
  parts, plus notes. A note is under 1 KiB gzip and the seam allows at most
  3,000 extras, so notes add under 3 MiB: the lane stays under 63 MiB, below
  the 64 MiB format-2 pack cap (`format2Bytes`) as long as the object counts
  fit (`TestEventBossBudgetAsRuled`). The base pack (browse plus fight slices) has
  its own 20 MiB cap (`packBytes`) and shares the 64 MiB cap with every extra,
  so a night that came close to all three limits at once would still be
  refused whole by the seam (`ErrLimit`). A real measured night is far below this:
  base 85 KB, events about 0.6 MiB.
  Object count is not covered by that arithmetic: every fight gets at least
  one events object, and the seam refuses the whole pack over 3,000 extras
  (`maxExtras`) or 3,400 objects (`maxObjects`), roughly 1,700 fights with
  the base pack. Pre-registration list: (1) dynamic byte budgets (below);
  (2) the object count, so a night near the 1,700-fight ceiling drops events
  per fight instead of losing the pack.
  This is accepted while the writer is unregistered. Before any extra is
  registered, the extras' budgets become dynamic: each extra is charged
  against the room left in the 64 MiB pack after the base pack and the extras
  written before it, so the pack is never refused whole for size.
- Retention (40 days) is the site's job.

## Example (one part, invented names)

```json
{"advanced":false,"bossDeaths":[{"t":4200,"unit":1}],"count":3,"durationMs":5000,
 "events":{"absorbed":[null,null,null],"amount":[120,null,null],"caster":[null,null,null],
  "dst":[1,1,1],"extra":[null,null,null],"f":[1,0,0],"k":[0,5,13],"miss":[null,null,null],
  "overheal":[null,null,null],"overkill":[0,null,null],"spell":[0,0,null],"src":[0,0,null],"t":[1000,1500,4200]},
 "fightId":"<64 hex>","first":0,"formatVersion":1,"kind":"events","kinds":["damage","miss","heal","absorb",
 "castStart","castSuccess","auraApplied","auraRemoved","auraStack","dispel","interrupt","energize","summon",
 "death","resurrect"],"missTypes":[],"omitted":null,"parts":1,"seq":0,"spanMs":4200,
 "spells":[[900001,"Practice Bolt",4]],"total":3,
 "units":[{"hostile":false,"kind":"player","name":"Practice-Tank","npcId":null,"owner":null,"roster":0},
  {"hostile":true,"kind":"npc","name":"Practice Sentinel","npcId":42,"owner":null,"roster":null}]}
```

A note for the same fight over the fight cap:

```json
{"advanced":false,"bossDeaths":[],"count":0,"durationMs":5000,"events":{"absorbed":[],"amount":[],
 "caster":[],"dst":[],"extra":[],"f":[],"k":[],"miss":[],"overheal":[],"overkill":[],"spell":[],"src":[],"t":[]},
 "fightId":"<64 hex>","first":0,"formatVersion":1,"kind":"events","kinds":["damage","..."],"missTypes":[],
 "omitted":{"reason":"fightBytes"},"parts":1,"seq":0,"spanMs":4200,"spells":[],"total":3,"units":[]}
```
