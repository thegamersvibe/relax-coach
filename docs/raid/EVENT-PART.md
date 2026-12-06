# Event part (W-PARITY P0)

One compact, columnar event list per fight, written by the engine through the
format-2 extras seam (`desktop/internal/raid/browse/extras.go`). The site builds
its tables (damage, healing, taken, casts, auras, deaths, compare, timeline)
from it. The writer is `browse.Events`; it is registered only in tests until
the site's strict reader ships (site first).

## Path and envelope

- Path: `nights/<nightId>/<revision>/x/events/<fightId>/000.json.gz` (kind
  `events`, seq 0). One part per fight; no night-level object.
- A fight without a part has no events extra in the manifest. The site shows
  "events not available for this fight".
- Top-level keys (all always present):

| key | value |
|---|---|
| `kind` | `"events"` |
| `formatVersion` | `1` |
| `fightId` | the fight id (as in the manifest descriptor) |
| `seq` | `0` |
| `count` | number of rows; every column has exactly this length |
| `advanced` | `true` when any row carries an advanced-logging unit block |
| `kinds` | the closed kind list below, in code order |
| `missTypes` | miss words as logged, numbered by first appearance |
| `units` | unit table |
| `spells` | spell table |
| `events` | object of columns |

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

Present only when `advanced` is true:

| column | meaning |
|---|---|
| `unit` | the unit the advanced block describes (the target for damage, the source for swings and casts) |
| `hp`, `hpMax` | that unit's health and maximum health as logged |
| `x`, `y` | that unit's position in 1/100 yard; null when absent or 0,0 |

## Units

Numbered by first appearance (source, target, caster, advanced unit, row by
row); owners not otherwise seen follow. Each row:

| key | value |
|---|---|
| `kind` | `player`, `pet` or `npc` |
| `player` | index into `browse.players` when the unit is a credited player of this fight (a night member listed in the fight); else null |
| `owner` | unit index of the resolved owner (pets and guardians), else null |
| `name` | as logged, whole; null if never seen |
| `reaction` | `friendly`, `neutral`, `hostile` from the unit flags at first sighting; null when unknown |
| `npcId` | creature id from a Creature/Vehicle GUID, else null |

`pet` = owned by a player-rooted owner, or a known pet whose owner is not known
(`Pet-` GUIDs and the fight's unowned list). A unit summoned by an NPC is an
`npc` (W-SCORE item 10). GUIDs are not written.

## Spells

`{id, name, school}` numbered by first appearance; `school` is the spell
school mask from the log (1 physical, 2 holy, 4 fire, ...; combined schools
are masks), null when unknown. `extra` spells carry `name` and `school` null.
Environmental damage has id 0 and its type as the name.

## Totals rule (the site pivot must reproduce the engine exactly)

For each row of kind `damage` or `heal`:

- value = max(0, amount) - overkill (damage) or - overheal (heal), floored at 0;
  a null amount is 0, a null overkill/overheal subtracts nothing.
- credit(unit) = its `player`; else, when it has an `owner`, the owner's
  `player` (or nobody if that is null); else a `pet` with no owner goes to the
  "unknown owner" row; anything else is not credited.
- damage done: credit(src) of every damage row (friendly fire included);
  damage taken: credit(dst) of every damage row; healing: credit(src) of every
  heal row.

These equal the fight slice's per-player `damage`, `healing` and
`damageTaken` (and its null-player row) exactly. `browse/events_test.go`
proves it on a synthetic fight segmented by the real engine; the private
measurement test (`desktop/raid_event_sizes_test.go`, run only with
`RELAX_EVENT_SIZES_LOG` and `RELAX_EVENT_SIZES_OUT`) proves it on real logs.

## Caps

- A part is never truncated. Over the per-part cap (default: the seam's
  1 MiB gzip and 4 MiB JSON per part) it is omitted.
- Bosses are always kept when within the per-part cap. Trash parts are kept in
  night order while the night's trash total stays within 40 MiB gzip
  (`eventTrashBytes` in `browse/limits.json`, W10c); a trash part that does not fit is omitted and
  later smaller ones may still fit.
- Retention (60 days) is the site's job.
