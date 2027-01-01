# Relax Raid configuration (R5)

`cfg.Load(dir)` delegates to `cfg.LoadFS(os.DirFS(dir))`; both read all nine
JSON files on **every call**, without caching or writing. They return
`(*cfg.Config, error)` and no partial config on error. Library callers must not
edit a source filesystem while a snapshot is loading.

For raid 1 the app uses only the rules compiled into the exe: one app version
means one config. The only overrides are the optional baseline snapshot and
the officers' hosted raid rules (see "Hosted officers' rules" below), each
laid over these files and checked by the same loader. After editing these canonical JSON files, run
`go generate` in `desktop/raidrules/` (or `python3 scripts/gen_raid_rules.py` from the repo
root), then commit the generated `desktop/raidrules/raid_rules/` copy. The normal Go test
suite compares every byte and the complete embedded file inventory before any
regeneration; stale, missing and extra files fail CI. The app accessor loads
once, retains any error for the Raids page, and hands callers detached snapshots.
A tuning change therefore needs an app release until a separate validated rule
update channel exists.

`Load` exposes a detached public view and retains a private validated snapshot.
`Profile`, `Encounter`, and `OutputTargets` return deep copies, including nested
slices and optional spell sources. `c.Snapshot()` returns a fresh complete copy
(including scoring maps); mutating any returned value never changes the next
lookup/snapshot. To apply a configuration change, edit its JSON and reload rather
than mutate a returned view.

## Version and validation contract

Like `rules/rules.json`, `schema` is the reader format and `version` is the
content revision. `scoring.json` requires schema 2; the other eight files require
schema 1. Any other schema is refused, including scoring schema 1 (no implicit
migration or defaults). Schema 2 accounts for the newly required energy GCD,
provisional coverage, four death-predicate fields, the bounded-aggro duration and the cast-start cap. Nothing has been released. A newer
`major.minor.patch` **content** version is accepted without rebuilding, provided
its schema is supported. Every file requires a source note. Bump content versions
when tuning data; bump schema for incompatible field changes.

Unknown keys (also nested), case-folded aliases, duplicate keys, missing required
fields, null nonoptional values, malformed/trailing JSON, invalid ranges,
duplicate identities and broken profile/support references are rejected with
file and field context (including nested JSON paths). Invalid UTF-8 is rejected
before JSON decoding can silently replace it. Duplicate ids/keys are compared
with lowercase/trim-space normalization; this does not rewrite canonical ids or
make lookups fuzzy. Distinct spell names cannot share a nonzero spell id, even
across catalogues. Empty arrays and explicit false/zero values are not missing data.
Nullable fields mean **unknown**, not zero and not permission for a compiled-in
fallback. Spell IDs require their own `{kind, note}` source (`real_log` or
`forever_source`); a schema check cannot independently establish the truth of a
source claim, so provenance review is still required.

`spec-ids.json.classes` started as the JSON-value copy of the GearQuest spec
list in `wow-forever-leveling/assets/specs.json`, retaining id, label and
default. Profiles use `CLASS.spec` identities, because `holy`, `protection` and
`restoration` are not unique words. Loading requires exact profile coverage of
that copy, and the seed test requires 28 profiles. CI does not access the skill
folder.

Specs are the talent-tree names only (owner ruling; spec-ids 1.1.0, specs
1.3.0): every id is a `talent-nodes.json` tab of its class, except `DRUID.bear`,
which stays a card of its own beside `DRUID.feral` (same tree, another role and
other consumables). Gearing styles are not specs, so these five entries were
removed with their profiles: `PALADIN.shockadin` (Shockadin),
`SHAMAN.enhancement_tank` (Enhancement Tank, also removed from `tank_capable`),
`MAGE.battlemage_frost`, `MAGE.battlemage_fire` and `MAGE.battlemage_arcane`
(Battle Mage). A player built that way gets his talent-tree spec from the
talents (`fights.TalentSpecFor`), or unknown under 31 points in one tab or on a
tie, exactly as before: no talent tab or cast signature ever produced those ids.
A `baseline-forever.json` written before the removal may still map cells to
those five ids: such a cell, with that id's class, loads as an unmapped cell
(its `profile` is dropped, the cell and every other cell stay), so the file
keeps working. A cell naming one of the five with another class, a duplicate
mapped cell (checked before the profile is dropped) and any other unknown
profile in a baseline are still refused.
Every loader that refuses an unknown spec id now refuses them (a `specs.json`
profile or `tank_capable` entry, a `prep-rules.json` spec card); `dpsCards`
keys are form-checked only and never match. The baseline is the one exception,
as described above: a cell naming one of the five, with that id's class,
loads unmapped.

## Consumer alignment

The full exported shapes and JSON tags are in
`desktop/internal/raid/cfg/types.go`. No consumer needs to read raw JSON.

`Config` fields:

| Field | Type | File |
|---|---|---|
| `Scoring` | `Scoring` | scoring.json |
| `Specs` | `Specs` (`Profiles []Profile`, `TankCapable []string`) | specs.json |
| `SpecIDs` | `SpecIDs` (`Classes map[string][]SpecID`) | spec-ids.json |
| `Support` | `Support` (`Effects []SupportEffect`) | support.json |
| `Candidates` | `Candidates` (`Encounters []Candidate`) | encounters-candidate.json |
| `Encounters` | `Encounters` (`DefaultTargetRule string`, `Encounters []EncounterRule`) | encounters-enabled.json |
| `Consumables` | `Consumables` (`Categories []string`) | consumables.json |
| `Realms` | `RealmLabels` (`Labels []string`) | realm-labels.json |
| `Instances` | `Instances` (`RaidGroupSizeAbove int64`, `Instances []Instance`) | instances.json |
| `Enchants` | `Enchants` (`EnchantableSlots []string`, `KnownEnchants []KnownEnchant`) | enchants.json |
| `PrepRules` | `PrepRules` (`Groups`, `Catalogue []PrepItem`, `DPSCards`, `Roles`, `Specs map[string]PrepCard`) | prep-rules.json |

All file structs embed `Metadata { Schema int; Version, Source string }`.

### Every death counts once (scoring 1.14.2)

- A priest who dies in one pull and whose death line comes in the next died
  once: that line only ends his spirit. The same goes for two lines at most
  15.5 s apart with nothing between that his spirit could not do itself.
- A boss pull ends at its END line, also when the fight length written there
  runs longer. So a priest killed 15.5 s or less before the END is counted
  (issue 274).
- A second death needs a sign that he was alive in between, and a death must lie
  inside the run. If a log fails that, the night is refused instead of published
  with a wrong count (`docs/raid/NIGHT-FILE.md`).

No price, weight, role rule or mechanic changes.

### The unit with the encounter's name is the boss (scoring 1.14.1)

On an encounter without `boss_units` the boss was the damaged creature with the
most max health, and one hit was enough to be a candidate. On Sonya Darkhallow
(3490) a Spirit of Vengeance has more health than she has: one stray hit on a
Spirit made it the boss, and all damage to her was gone.

- Of the creatures players damaged, one with the encounter's own name is the
  boss, if the log shows its max health. If there is none, or if two have that
  name, the most max health decides as before.
- The rest stays: `boss_units` come first, and a listed add, a `melee_units`
  unit, a friendly unit or a pet is never picked.
- Both names come from the same log. If they differ in a client's language, max
  health decides as before.

No price, weight, role rule or mechanic changes.

### Tanks, adds that have to die and spirit priests (scoring 1.14.0)

Who is a tank on a raid boss pull:

- A player who is set up as a tank is a tank on that pull, even if he holds
  only adds, one of several bosses, or a boss that only casts. Set up as a tank
  means tank talents (`c.PrimaryTankSpecs()`), or known talents of a
  `tank_capable` spec and at least 80% of the pull, up to his first death, in
  tank stance, bear form or Righteous Fury.
- A player whose talents are not in the log stays on the older rules. Healers
  never change, and whoever was a tank by the older rules stays one.
- A set-up player is also an add tank when he takes the minimum tank share of
  the add swings, landed or avoided, not only of the health lost. An
  encounter's `melee_units` are no adds here. An add tank
  has no Output or Activity on that pull, whether his role there is tank or
  dps, and the pull counts once in his night.
- A tank is compared with tanks only. Without tank talents he has no public
  number, so he is compared with our other tanks. If there is none, Output and
  Activity are left out.

Adds that have to die:

- An encounter's `target_rule` lists the adds the raid has to kill. Both must be
  true in our own logs: the add hurts the raid or helps the boss until it is
  dead (it does not leave by itself or go when something else dies), and on our
  kills the raid killed it as a rule. With no kill yet the first decides alone.
  Packs outside the fight are never listed. All other adds count for nothing.
- `add_damage_weight` in `scoring.json` is what damage to a listed add is worth
  next to boss damage: 0.5, the same for every listed add on every boss.
  Allowed is above 0 up to 1. Rules that list an add without it are refused:
  there is no default. Without any list the key may be missing.
- It changes only Output against our own raid, for the player and for the group's
  middle. Output against a public number stays as it is. Roles, boss swings,
  aggro and deaths never read the list.
- A listed add is never picked as the boss unit. If the raid hit nothing but
  listed adds, the pull has no boss unit and the adds still count at their weight.
- Some listed units hold a player (a bubble, a tomb, a bramble), and the log names
  that player as the owner. They count all the same: the NPC id decides.
- Council of Thorns (3347) is entered with its four bosses and their Treants, so
  it has Output for the first time. Encounters-enabled 1.9.0 lists adds on nine
  bosses; each entry names its evidence.
- The guard: our own comparison gives only healers an Output (rated by their
  healing) on a boss pull where less than 10% of the damage dealers' damage hit
  the boss or a listed add. Listed adds
  count in full here, not half: the guard asks whether the raid was fighting,
  not what the damage is worth. The total is all their damage to hostile units,
  whether the log calls them `Creature-` or `Vehicle-`.

Priests and healers:

- A priest dies at the hit that kills him, whenever his spirit's death line
  comes: up to 15.5 s later, after the pull, or never because he was revived
  first. A line less than 1 s after the hit is an ordinary one and stands. A hit
  that shows 0 of 0 health says nothing about his health.
- With no death line, the hit is his death when the pull ends at most 15.5 s
  later. Lines logged after the pull do not take it away. A hit on a priest who is
  already dead is no second death.
- As a spirit he is nobody's patient, and its full mana is not his: it does not
  end his dry stretch. What he heals as a spirit still counts as Activity.
- The wipe call keeps the death line, because the spirit still heals and the
  raid has not lost him yet.
- On the raid logs we have, a healer's second death no longer raises his
  Activity; an unusual order of log lines still could. He is also compared as if
  he had lived from each of his deaths on, and the lowest score stands. The
  spirit's own health does not count as his wound being healed there.
- Dry, then dead too soon for a missed recovery to count by itself: the miss
  stays, also when he uses a recovery item after his revival.

### A flask between two raids (scoring 1.13.0)

A flask drunk between two raids in the same log now counts at the second raid.
No price, role list or mechanic changes. It holds for every buff of the
catalogue's `flask`, `elixir` and `food` items:

- A buff counts at a pull if its "applied" line comes, in file order, after the
  last point that cleared preparation, and no removal line follows.
- Two things clear it: leaving an instance that has a difficulty without
  rejoining it within 30 minutes, and a log header that ends a run. A buff
  gained outside after such an exit is kept for the next run, if its last
  "applied" or "refresh" line names the player himself as the caster. One that
  another player gave him last (a Juju, for example) is not kept.
- A log header that comes before the next run has begun (only zone lines since
  its zone line) drops what was kept for that run. It drops nothing else.
- So a flask drunk inside the first raid, or before a new log header, still
  counts as missing at the second raid when its pull snapshot does not list it.
- A dungeon visit between the two raids clears too, with or without a fight:
  any line read inside it other than a zone line, a buff line included, opens
  a run there, and leaving that run clears. Only a visit with no such line
  clears nothing.
- When a pull on another map ends a run that no zone line names (see "Run
  admission" below), no exit was read: every open buff counts at that pull,
  except one that another player gave him last.

### Deaths and activity (scoring 1.12.0)

No price, role list or mechanic changes. Deaths:

- Fresh start: a tank's gap without a swing on the boss restarts when he is
  revived, and a hit from a player's earlier life is not his pull of the boss.
- Last tick: a hit up to 50 ms after a ground effect's aura is removed still
  belongs to that stay, because the log writes the removal just before it.
- Same source: a mechanic that charges one hit per unit still charges the
  damage once, but a killing blow from a later hit of that unit is judged.
- Priests: the log writes a priest's death when Spirit of Redemption ends, up to
  15 s late (every case since 1.14.0, above). Causes, recap, killed-by and the lost-boss grace use the hit itself.

Activity:

- A player seen acting who dies on the pull's own millisecond keeps his zero
  when his spec has a public number, as he would a millisecond later. A buff
  falling off is no action.
- A death is no end of a channel. Only the aura's own removal shows that it was
  held, up to the death at most; without one it counts its cooldown. Public
  numbers must be measured the same way.
- A healer's own death never eases his comparison: the other healers' need is
  also read as if he had lived, and the lower of the two scores stands (since
  1.14.0 once for each of his deaths, and the lowest stands). The
  killing hit does not make him their patient; a wound from before it does.

### Warcraft Logs baseline (scoring 1.11.0)

- `baseline-forever.json` may come from Warcraft Logs: source name
  `Warcraft Logs` with a `https://forever.warcraftlogs.com` URL (bare or with a
  `/` path) and `damageMode` `all-enemies`. In such a file every boss names
  `source` `warcraftlogs`; an absent or `foreverlogs` boss is refused, so a
  Warcraft Logs file never writes the forever-logs label.
- The Forever Logs file (`Forever Logs`, `https://foreverlogs.gg`, `damageMode`
  `standard`) is still accepted, unchanged. It may not name a warcraftlogs
  boss. Any other name and URL pair, or a provider with the other's damage
  mode, is refused.
- `WarcraftLogsReaderReady` is on: a warcraftlogs cell scores the boss kill
  output part like a foreverlogs cell and writes
  `external:warcraft-logs:<date>`. The switch itself changes no night scored
  with a Forever Logs file except `configVersion`.
- An app up to 1.9.19 refuses a Warcraft Logs file and keeps its cached Forever
  Logs copy.

### Activity against the same spec (scoring 1.11.0)

- Why: specs are not equally busy by nature. One middle for the whole role
  took points from specs with slower attacks and gave them to fast casters.
- `activity_by_spec` in `scoring.json` switches it on. Without the field (a
  rules folder from 1.10.x) every player is compared with the role median as
  in 1.10.7, even when the numbers file holds the metrics below.
- A Warcraft Logs file may hold two more metrics per boss and spec.
  `activity` is active time over the whole pull. `activity_need` is a
  healer's active time over the time someone needed healing. Values are
  shares, with `0 < median <= p75 <= p90 <= 1`. `p90` is required. `pooled`
  true means the number is the spec's over all bosses. A Forever Logs file
  may not hold these metrics, and dps/hps cells may not hold the two fields.
- The weights do not change. How a player is measured changes in two places,
  on every fight, trash, dungeons and fights without public numbers too:
  `activity_channels` now lists all 70 ranks of the 15 player channel spells
  (it held 10 ids and missed the other ranks, so a channel of such a rank
  counted as one global cooldown), and a healer's need time runs on when he
  dies (healer scoring, below). So activity can move without public numbers,
  and one player's better measure can move the role median of the others.
- Boss kill in a raid: half the middle is 0, the middle is 70, and the top is
  100, with straight lines between. The top is `p90`, but at least the
  middle + 0.05 and at most 1, so active the whole time is always 100.
- Boss wipe in a raid: public numbers come from kills only. So the pull's own
  level is taken out first: the median of share / middle over the players of
  the role who have a number. It needs `min_measurable_players` of them and
  is provisional under `min_baseline_players`.
- A `DRUID.feral` player who tanks the pull uses the `DRUID.bear` number, by
  role and not by form time.
- No number with `forever_baseline.min_entries` entries, or too few players
  on a wipe: compared with the role median, as before. Trash, dungeons and
  files without these metrics are always compared that way; what is measured
  there can still move (above).
- A lone tank gets an activity score on a kill, still none on a wipe. An
  off-tank pull still has no activity.
- The part keeps `baseline` `role` and no entries, because the site accepts an
  outside label on output only. The evidence counts say what was used
  (`docs/raid/NIGHT-FILE.md`).

### Three mistakes cost more (scoring 1.11.0)

| `count_penalties` | Before | Now | Per |
|---|---|---|---|
| `owned_death` | 40 | 100 | own-fault death at the pull, half of it at the end |
| `avoidable_per_maxhp` | 50 | 100 | full health bar of avoidable damage |
| `aggro_episode` | 15 | 30 | aggro episode of a non-tank |

Why: independent reviews of two raid nights ranked players by their mistakes
far more than our score did. An own-fault death used to cost about 0.4 points
of a night; it now costs about 1. What counts as a mistake does not change, and
neither does any part or measure weight. Each measure still stops at 0. The
officers' saved rules carry none of these three prices, so they apply with
saved rules too; an officer's weight on an ability still scales its price.

### Healer scoring (scoring 1.10.5)

Healer rows only; dps and tank rows are unchanged but for `configVersion`
and `contentHash` (and the planned death-verdict changes below).

- Output is answered healing (`healer.output_method: "answered"`): heals and
  consumed absorbs that answered damage the player had taken this pull, as a
  share of the healers' answered healing. `"low_health"` keeps the 1.10.4
  measure.
- An unhealed death charges the team only when a healer could have rescued
  him: alive, within `death.heal_range_yd`, not busy, and with a global
  cooldown plus `death.rescue_reaction_ms` inside the window
  (`death.rescue_position_ms`; all three null give the 1.10.4 verdict).
- Utility (`healer-support.json`): dispels 50, mana help 30, battle rez 20,
  each capped at a fair share. Dispels are scored from 3 opportunities
  (`healer.utility_min_opportunities`); mana help and battle rez count from
  1 opportunity (a 30-minute battle rez would otherwise never count). One
  debuff application gives at most one dispel credit across all healers: the
  first removal in log order owns it. Utility can only add: it is compared
  on the complete published row, mana part included, and a Utility that
  would lower the row leaves it. Utility never changes coverage, so a
  healer's own Utility can't lower his night score, change his scored or
  provisional state, or leave him unranked; it counts only on a fight that
  has a score without it. His place in the ranking can still move when
  another healer's Utility lifts that healer.
- Mana is a sixth healer part (weight 10; the other healer weights are the
  1.10.4 ones times 0.9). Dry is own mana at or below
  `healer.mana_dry_fraction` (0.1) for at least a global cooldown plus the
  rescue reaction while a roster player in heal range was at or below 90%
  health. A healer who ran dry and died before that time was up still has the
  episode (scoring 1.12.0): his death does not remove a missed recovery. Mana
  read at 0 health is left out: the log writes 0 there whatever he had left.
  `dry_recovery` (70) credits a mana potion or Dark Rune used in a
  dry episode where one was off cooldown (`mana_recovery`: two separate 120 s
  groups). Without a bag report stock is unknown: one opportunity per
  episode. With one, each recovery in stock and off cooldown is an
  opportunity, and a known bag with none gives no opportunity. Episodes are
  matched in order: a use answers at most one episode, only a use of an
  eligible recovery counts, and each use keeps its real cooldown; the dry
  time "with a recovery ready" is the part of the episode in which one was
  off cooldown.
  `wasted_mana` (30) compares overheal with same-spec healers on the pull,
  only when a dry episode had a death or damage on a living player in range
  (no swing-source duplicate lines, no corpse hits). A mana part with no
  measure leaves its weight.
- Activity for a healer is need-aware: his active time while another living
  player in reach needed healing, over all the time one did. Time dead counts
  for a healer as it does for everyone: need time runs on through his own
  death, with reach from his last known position, and his own wounds are no
  need. His active time, his dry time and his forced idle (dry episodes' time
  with every recovery on cooldown, taken out of both sides) count only while
  he is alive. So the same casts never earn more Activity because he died.
  A dry stretch his death cut under the least length is forced idle only
  where that does not raise his share (scoring 1.12.0).
  From 1.10.5 until 1.11.0 need time stopped at his death; scores made in
  between gave a healer who died too much Activity, or left it out. Life and
  range follow the player views: a dead player is alive again at the
  effective revival or the first line proving life. A pull with under
  `confidence.low_confidence_fight_ms` of need time leaves Activity out; a
  pull with no health samples keeps the 1.10.4 Activity.
- Kills only (`night.kills_only`): the night score counts confirmed boss
  kills alone (a boss pull whose outcome is unknown is not a kill). One
  contributing set feeds every night walk: the night-role election, the page
  summary, tank eligibility, W3 survival pooling, the night Baseline and the
  player's own death and avoidable evidence. A night with no confirmed kill
  is unranked ("no boss kill counted tonight"), the Why says how many pulls
  had an unknown outcome, and the night file says `"nightMode": "killsOnly"`.
- Officers switch every new signal off: `healer.team_charge_off`,
  `utility_off`, `dispel_off_auras`, `mana_off` (`capacity`, `dry_recovery`,
  `wasted_mana`), `night.kills_only`. A switched-off measure is excluded,
  never scored 0 or 100, and leaves its part's weight base, so the part keeps
  its full influence (an enabled measure with no data still lowers coverage).
  Team charge off excludes the team measure: Output is the individual
  measure. The Why names every switch that changed a score: team charge,
  Utility measures, each switched-off debuff (by name when the log has it,
  and aura id) and all mana signals off. The hosted rules document carries
  the same switches under `healer` (`dispelDebuffs[{auraId, enabled}]`: the
  harmful aura on the raid member) and `night`; a key repeated inside one
  hosted object is dropped in every occurrence (`duplicate_key`), so the
  built-in value applies, and its valid siblings still apply.
- The Why text adds a mana line on healer nights (recoveries used, lowest
  and last mana, dry time with a recovery ready, stock), a Kills only line,
  and the healer drivers: the answered-Output share and the need-aware
  Activity line.
- Rollback: with every 1.10.5 switch off (output `low_health`, the three
  rescue keys null, team charge, Utility and mana off, Kills only off) a
  night scores as 1.10.4 except for two disclosed differences: the raw
  one-shot rule (the death pre-check sums damage before overkill) stays, and
  the new evidence fields stay in the night file.

### Lone tank with an outside cell (scoring 1.10.4)

- On a raid run, a tank with no second boss holder keeps the lone-tank reason
  only when none of his tank rows had its output scored against an outside
  baseline cell (`model.IsExternalBaseline`: a Forever or Warcraft Logs cell
  with at least `min_entries` entries, set on boss kills only). With such a
  row he was measured against someone, so he is ranked like any other tank:
  the coverage gate decides, and a core part missing all night still wins.
  Wipes only, output from a dps row, or output against a trash peer never
  lift the reason.
- His Why text states his boss swings over the boss-melee filter of W3 (tank
  survival, inert until melee cells ship: how many boss swings a tank avoided
  and how many crits and crushing blows he took, each against a per-encounter
  median for his spec; boss units and the encounter's melee units, swings on
  his corpse left out):
  avoided of all swings, crits and crushing blows of the landed hits, and the
  average hit before absorbs and blocks, on exactly the pulls W3 pools: none
  while the tank survival switch (`score.MeleeCellsReady`) is off, and with
  it on a counted tank boss pull without his melee cell for that measure is
  left out. These lines are not scored.
- The lone-tank rule leaves a night with no lone tank unchanged but for its
  `configVersion` and `contentHash`; the three corrections below can change
  such a night. The version moves past 1.10.3 so a night's `configVersion`
  tells these nights apart.

### Every boss unit, unit holds and healer switches (scoring 1.10.4)

The same release adds three corrections found replaying a raid night.

- Boss units: encounters-enabled 1.5.0 lists both units of 3340 (NPC 250071
  and 257638, which share a max health, so the highest-max-health rule kept
  only 257638) and the three commanders of 3339 (NPC 250080, 250081 and
  261790; the rule kept only 250080). Damage to each now counts as boss
  damage, and each unit's swings count as boss melee. Their troops stay adds.
- Unit hold: on a raid boss pull with two or more boss or melee units, a
  player one unit swung at `tank_min_unit_hold_swings` (5) straight times is a
  tank whatever his share of the pull's melee. Landed and missed swings count;
  a swing at another player breaks the run, a swing at a pet does not. With
  one unit the 20% share alone decides. Without it, listing more units would
  pool their melee and turn the tank who holds the smaller unit into a dps;
  with it, a dps who takes one stray hit stays a dps.
- Healer switch: a raid boss pull a player scored as healer counts in his
  night whatever his night role, at the healer weights and core parts, like a
  boss pull he tanked (1.9.11 R1). The election still counts rows by role, and
  trash and dungeon pulls are unchanged.
- Life after a death: for Activity and `alive_ms`, a player who died is alive
  again from the first line whose advanced block shows him above 0 HP (his
  own cast or swing, or a hit or heal he takes), with or without a RESURRECT
  line (an unlogged soulstone or self-resurrection). A line of his without
  his own sample proves nothing: a dead player's procs and bleeds still log
  him as the source. Activity still divides by the whole pull.
  The death rules' corpse state (avoidable, carrier, aggro, wipe call) still
  reads the RESURRECT-based revival.

### 3489 melee unit (scoring 1.10.3)

- Encounter 3489 lists its melee unit 271308 in `melee_units` (below): the
  player who takes its swings can hold the boss and score as a tank, and he
  leaves the dps peer group. That is the chosen behavior: on a pull where a
  tank-capable player holds 271308, the other dps rows compare without him,
  so their Output peer baseline and provisional flag can move, and a lone dps
  left has no peer-relative Output (an outside baseline still gives one). `melee_units` does not add to the existing
  damage-target set: boss selection runs before melee selection, so on a pull
  where the caster's max health is missing, 271308 can still be picked as the
  boss unit, as before 1.10.3. A night with no 271308 tank is unchanged but
  for its `configVersion` and `contentHash`. The version moves
  past 1.10.2 so a night's `configVersion` tells these nights apart. W3
  (next section) stays inert.

### Two bosses on 3338 and 3485 (scoring 1.12.0)

- Encounters-enabled 1.8.0: 3338 lists Foglurker (265113) in `melee_units`,
  3485 lists Ravus (259905) and Darlissa (259906) in `boss_units`. The player
  who holds the second boss scores as a tank, not as a dps off-tanking adds.
  On 3338 the damage target stays Old Gloomlurker alone; on 3485 damage to
  either boss is boss damage.
  A tank who holds both bosses stays the only tank.

### Tank survival (W3, inert until melee cells ship)

- `tank_survival` splits a raid tank's mechanics as deaths 50, avoidable 30,
  boss swings avoided 10 and crits plus crushing blows 10 on a raid boss pull
  where he held the tank role and took a boss swing. Avoided counts MISS,
  DODGE, PARRY and full BLOCK over all swings from boss units and the
  encounter's melee units; crit plus crushing counts landed hits with either
  flag (once) over those landed hits. Adds never count, nor a swing on his
  corpse (`cfg.CorpseHits`, the mask of avoidable damage and aggro).
- Both are pooled over the night as observed against expected: expected is
  each pull's swings (or landed hits) times that boss's median rate for his
  profile in the melee cells (a Feral druid holding boss melee uses the bear
  cell). The value is shrunk toward expected, (O + k) / (E + k) with
  k = (1 - p) / `shrink_x`^2 and p = E over the night's swings or hits, and
  scored on `ratio_points`: avoided on O/E, crit plus crushing on E/O. The same
  night value goes on every such pull.
- A cell under `min_cell_kills` kills, or a zero median, is missing; a pull
  whose boss has no cell leaves O and E; a measure with no expected event all
  night drops out and its weight is spread over the others. With neither
  measure scored a tank's pull is exactly the pull before W3 (62.5 / 37.5).
- The cells are `baseline-melee.json`, a file of their own beside
  `baseline-forever.json` (schema 1: `version` dated by `source.fetchedUtc`,
  `cells` of `encounterId`, `profile`, `metric` `avoided` or `crit_crush`,
  `median` in [0, 1) and `kills`; unknown or missing keys refused). An app
  that predates it never reads it. The app fetches it, and scoring uses it,
  only when `score.MeleeCellsReady` is on; until then it moves no published
  byte, and switching the cells on moves the scoring version again.
- Before `score.MeleeCellsReady` is switched on (each with a failing test
  first):
  - M1: the worker reads the same validated melee cells as the app, their
    digest is part of the worker's applied and rebuild identity, the app and
    the worker publish the same night bytes for the same input, and a resume
    after a cells change is shown. Both rules trees ship the file.
  - L1: decide whether the dormant reads stay. With the flag off the app
    still loads a valid cached cells file, and a malformed local
    `baseline-melee.json` still fails the worker's config load.
  - H4: the worker's higher-coverage replacement of a log must not accept an
    incoming log that loses W3 evidence the kept log has. Today the compared
    projection carries no crushing flag and no swing misses, so a replacement
    that drops a crushing blow or a PARRY (or another missed swing) on a boss
    swing passes and moves the tank's avoided or crit-plus-crushing value. The
    check must compare, per boss swing at the tank, the count of swings, the
    landed hits with crit or crushing, and each missed swing's outcome; keep
    the old log when they disagree, and verify again after composing. The
    off-state bytes stay as they are; a flag flip or a same-file parity test
    does not satisfy it.

### Off-tank coverage (scoring 1.10.2, 1.9.12)

- On a raid run, an off-tank pull (a boss pull where a dps-role player, or since
  1.14.0 one set up as a tank, is flagged off-tank, 1.9.11 R2) carries no coverage weight in whichever night
  role it counts. It builds no output or activity, and utility (no configured
  measures) leaves the denominator, so with the stock weights and no prep
  report only mechanics can cover it: about 51% in the tests (14 of 27.5,
  mechanics 20 plus the 7.5 of preparation left in the denominator), at most
  about 73% (20 of 27.5) with every mechanics measure covered. Counting it
  pushed a dps who off-tanked several bosses under the 0.60 ranking minimum.
  It keeps its score weight, the same way a boss pull under
  `min_coverage_pull_ms` does, so night scores do not move; a night's
  coverage, and so its rank, can.
  The rule is neutral both ways: an off-tank pull can neither lower nor raise
  the coverage.
- A night role whose boss pulls were all off-tank pulls has no boss coverage
  to judge. It keeps its score and is unranked as `not enough measured data`,
  never as `coverage below ranking minimum`. A core part missing all night
  keeps its precedence (a dps who off-tanked every boss and played no trash
  never measured output).
- Before 1.14.0 tank rows were never off-tank pulls. Since then the row of a
  player set up as a tank who tanked the adds is one, and counts once;
  an off-tank pull merged into a tank or healer night is neutral there too.
  An unknown-role player is never flagged. Dungeons and other non-raid runs
  are unchanged.
- The version moves to 1.10.2, past the 1.10.1 merge (corpse state with tank
  roles and the bear lookup) that ships in 1.9.11, so a night's
  `configVersion` tells these nights apart.

### Merge of 1.8.3 and 1.10.0 (scoring 1.10.1)

- The corpse state rules (1.8.3, below) and the bear lookup and tank roles
  (1.10.0 and 1.9.0) apply together; no scoring value changed. The version
  moves past both so a night's `configVersion` tells these nights from
  1.8.3 and 1.10.0 nights.

### Bear lookup (scoring 1.10.0, 1.9.11)

- The feral talent tree has one spec id, so a bear tank and a cat are both
  `DRUID.feral`. On a boss kill such a player's outside cell follows his form
  time on the pull: `DRUID.bear` on a bear pull, `DRUID.feral` on a cat pull,
  and no outside cell when the form is unclear (never the cat cell). On an
  unclear pull his output part is not applicable (owner ruling N3): no
  points, no peer fallback, no cat or bear cell; it leaves the weight like a
  not-built part, and the card says "Output not scored: form changed during
  this pull". Activity, mechanics, utility and preparation score as usual and
  the pull stays in the night. A dps or healer night still needs output
  measured on some pull to rank; a tank ranks on mechanics as usual. When every
  candidate pull of a dps or healer night was form-unclear, the night has no
  rank and the card says "No rank: output couldn't be scored on any pull (form
  unclear)". Every other spec is unchanged.
- Form time is read from the form auras and form-only casts in log order. A
  removal of a form he is not in leaves his current form. A line stamped
  before the previous one counts at the previous stamp; events are never
  sorted by time. Deaths are not modelled: a form with no logged removal
  counts to the end of the pull, which can only inflate that form's share and
  cannot flip the cell.
- `specs.json` `druid_forms` lists the bear and cat form auras and form-only
  abilities; `scoring.json` `druid_form` holds `min_form_share` (0.5) and
  `dominant_share` (0.8). Both are optional; when either is absent a feral
  druid's form is never decided, so (after N3, with a snapshot loaded) his
  output is not applicable on every boss kill.
- The output part of such a pull carries `druid_form_bear_ms`,
  `druid_form_cat_ms` and `druid_form_unknown_ms` (and `druid_form_unclear`)
  only when a snapshot is loaded, so nights without one keep their bytes.
- The version moves from 1.9.0 (tank roles, below) to 1.10.0 so a night's
  `configVersion` tells these nights apart.

### Tank roles (scoring 1.9.0)

- On a raid run, a boss pull a player tanked counts in his night score
  whatever his night role, at that pull's own role score, weights and core
  part. The night-role election still counts fight rows by their role, and a
  role-varies night still uses every fight.
- On a raid run, the lone-tank check counts every player who held a boss
  (tank role on a boss pull, observed and alive), whatever his night role.
  The ranking group stays the night role.
- Dungeons and other non-raid runs are unchanged.
- The version moves from 1.8.2 to 1.9.0 so a night's `configVersion` tells

### Corpse state in every rule (scoring 1.8.3)

- The wipe call, the pulled-aggro rule and the carrier read the same corpse
  state as the avoidable rule: a dead player is alive again where
  `cfg.Revivals` revives him (not at the raw RESURRECT line), and a hit, a
  boss swing or a carrier aura on his corpse (`cfg.Corpses` /
  `cfg.CorpseHits`) counts for nothing (#202, #203, #204).
- The other readers follow: aggro episodes, the raid-wide check (who is
  alive, who was hit), the one-shot window, the unhealed rule's owners and
  the score's time alive.
- The version moves from 1.8.2 to 1.8.3 so a night's `configVersion` tells
  nights scored under these rules from 1.8.2 nights.

### Avoidable damage follow-ups (scoring 1.8.2)

- A hit on a corpse is not avoidable damage and no warning. The corpse runs
  from the player's death to the line where `cfg.Revivals` revives him; a
  resurrection his next health sample contradicts and that is never
  accepted leaves him a corpse to his next death or the fight end. Avoidable
  hits and carrier hits read the same corpse state (`cfg.Corpses`).
- The other avoidable false-blame follow-ups of #197 (wipe call, stuns,
  other players' auras, per-aura locks) ship with it.
- The version moves from 1.8.1 to 1.8.2 so a night's `configVersion` tells
  nights scored under these rules from 1.8.1 nights.

### Raid-only wipe weighting (scoring 1.8.1)

- `night.progress_rule` and `night.min_coverage_pull_ms` apply to raid runs
  only. Dungeons and other non-raid runs keep `wipe_weight` for every boss
  wipe and every pull's coverage weight, as before 1.8.0.
- The version moves from 1.8.0 to 1.8.1 so a night's `configVersion` tells
  dungeon nights scored under these rules from 1.8.0 nights.

### Owner rulings after Hyjal (scoring 1.8.0)

- Output and activity divide by the whole pull, not time alive (E2).
- `night.drop_wipe_observed_below` (0.5) leaves out a boss wipe that fewer
  than half of the players present engaged in, at any length, never a kill
  (E4).
- `night.progress_rule` (`tonight`): progress wipes weigh a kill; farm wipes
  (after a kill of the same boss and difficulty tonight) weigh
  `farm_wipe_weight` (a quarter of a kill), capped together at `farm_wipe_cap`
  (a fifth) of the player's boss weight; `off` keeps `wipe_weight` (E3).
  `night.min_coverage_pull_ms` (10 s): a shorter boss pull carries no
  coverage weight. Both E3 rules apply to raid runs only, as E4 does: a
  dungeon or other non-raid run weighs every boss wipe at `wipe_weight`, has
  no farm wipes and keeps a short pull's coverage weight.
- The version moves from 1.7.1 to 1.8.0 so a night's `configVersion` tells
  nights scored under these rules from older ones.

### Hyjal Summit encounter rules (scoring 1.7.1)

- No scoring value changed. encounters-enabled 1.2.0 changes Hyjal Summit
  scores (both Gharalis boss units, three avoidable mechanics), so the scoring
  version moves with it: a night's `configVersion` tells nights scored under
  the new encounter rules (1.7.1) from older ones (1.7.0).

### Enchants (scoring 1.7.0)

- `enchants.json` lists the slots whose worn item must carry a permanent
  enchant (`enchantable_slots`; names: head, neck, shoulder, chest, legs, feet,
  wrist, hands, back, main_hand) and a `known_enchants` list of `{id, name}`
  for display. The key is required; the list may be empty. An id that is not
  listed still counts as enchanted.
  The seed names 280 enchant ids from the game client data; it lists what the
  client contains, not what is obtainable.
  The seed lists back, chest, wrist, hands, feet and main_hand. Head, shoulder
  and legs are left out because almost nobody has those enchants yet; add a
  name when its enchant becomes obtainable.
  The off hand cannot be listed: the log does not say what kind of item is there.
- The preparation part gains the measure `enchants`:
  `count_start_score` minus `count_penalties.missing_prep_item` (25) per
  listed slot that is empty or has no permanent enchant, clamped to 0..100,
  from the player's first gear snapshot in the fight. A temporary enchant does
  not count. An empty listed slot counts as missing, as an unenchanted item
  there. No gear snapshot leaves the measure unmeasured.
  An unmeasured enchants measure costs no coverage: trash pulls never have a
  snapshot, so its 25 leave the preparation part's denominator and the same
  quarter of preparation's role weight leaves the fight's (see
  docs/raid/NIGHT-FILE.md). Without a `missing_prep_item` penalty the measure
  is unconfigured and keeps its weight, like any unconfigured measure.
- Preparation weights are `stock` 25, `bag_gear` 25, `used` 25, `enchants` 25.
- `Config.EnchantRules().Check(model.Combatant)` is the one check; the score
  and the gear page both use it. Both read a slot's enchant field through
  `model.GearSlot.Enchants`, which accepts only `()` or
  `(permanent,temporary,0)` with plain decimal ids of at most six digits. Any
  other value in a worn listed slot leaves the measure unmeasured.

### Healing stops when combat ends (scoring 1.7.0)

- Healing and shield absorbs count until combat ends, not until a boss dies.
  A boss fight ends at its `ENCOUNTER_END` line; if the log has none, at the
  fight's own end. A trash fight ends at its own end (`EndMs`: the last line
  the fight kept before the pull gap closed it).
- A heal or absorb logged exactly at that moment counts; one logged later does
  not. The 2.5 s tail kept after `ENCOUNTER_END` (`fights.tail_ms`) still
  feeds deaths and the fight span, but its healing and absorbs count nowhere.
- In a multi-boss encounter, healing after the first boss dies keeps counting
  until `ENCOUNTER_END`. Wipes end at `ENCOUNTER_END` too.
- One function decides it, `score.HealingCreditEndMs`, and every healing user
  calls it: the role healer measure (`low_health_effective`), the foreverlogs
  healer comparison (`compared_total`, `compared_ms`,
  `compared_absorbs_excluded`), and the log browser pack's healing and absorb
  totals. The healer comparison divides by the same window (fight start to
  combat end).
- Damage, damage taken and every other measure are unchanged: damage on a kill
  still stops at the boss death line.

### Consumables at the pull (prep-rules.json)

- `prep-rules.json` holds the consumables catalogue and the cards that say what
  a role or spec must have at a boss pull. Its shape is the officer page's
  document, so a hosted copy can later replace this file and go through the
  same loader. Keys: `groups` (`{id, name}`: elixir stat groups, plus families
  for `other` items such as Blasted Lands items or alcohol), `catalogue`
  (`{itemId, name, category, auraIds?, tempEnchantIds?, groups?, retired?}`;
  categories flask, elixir, food, weapon, potion, scroll, other), `dpsCards`
  (`CLASS` or `CLASS.spec` -> melee, ranged or caster), `roles` (exactly
  melee, ranged, caster, healer and tank) and `specs` (customised specs only).
  A card is `{flask, elixir, elixirGroups, food, weaponBuff, potionShown}`;
  `flask`, `elixir`, `food` and `weaponBuff` are `{required, only?}`.
- The catalogue's item, aura and temporary-enchant ids, names, categories and
  stat groups come from the game client data (build 1.60.1.71139). The shipped
  role cards tick nothing and there are no spec cards, so the measure is
  unmeasured for everyone until officers tick requirements.
- Every elixir carries the stat groups its aura grants (client data, matched on
  the item id), with one exception: Potion of Demon Slaying (9224) stays
  ungrouped. Its aura gives attack power against demons only and lasts five
  minutes, so it is not general attack power, and no elixir group can be met
  with it. Elixir of the Sages (13447, intellect and spirit) and Forever's
  Elixir of Sages (250338, crit) are two different items.
- The loader refuses an unknown key, category or group, a duplicate item id,
  aura id or temporary enchant id within an item, temporary enchant ids on a
  non-weapon item, groups on an item other than an elixir or `other` item, an
  `only` id that is not a catalogue item of that category, an unknown spec, a
  missing or extra role card and a malformed `dpsCards` entry.
- The loader also refuses a ticked requirement that no pull can meet, because
  it would cost every player: an `only` item that is not retired and has no
  aura id (for a weapon item, no temporary enchant id), or an `only` list of
  retired items only (see below); a ticked flask, elixir or food with no list
  when the catalogue has no such item that is not retired and has an aura id;
  and a ticked group with no such elixir (a group that only
  `other` items carry cannot be an elixir group). An unticked pick may keep
  any list.
- The preparation measure `used` (scored when a card ticks something): the
  spec's own card, else the fight role's card (a dps picks melee, ranged or
  caster from `dpsCards`, by spec, then class). Each ticked item is one
  requirement: the flask; one elixir (from `only` when set); one elixir per
  ticked group (an elixir in two groups covers both); food; the weapon buff.
  `used` = `count_start_score` minus `count_penalties.missing_prep_item` (25)
  per unmet requirement, clamped to 0..100. When the card ticks something
  but the fight has no snapshot of the player, or one with an empty aura
  list, `used` is unmeasured and costs no coverage, exactly like an
  unmeasured enchants measure: its 25 leave both denominators. A card that
  ticks nothing leaves `used` unconfigured, and it keeps its weight.
- Evidence is the player's first COMBATANT_INFO snapshot in the fight: its aura
  list, plus any aura applied on the player from the fight's start to its
  end. An aura applied in the events kept after the fight's end does not
  count. A retired item never counts. An `only` list proves the buff, not the
  item: two items that share an aura id (for example two foods giving the
  same Well Fed) both satisfy a list that names one of them. When ticking
  flask with no list ("any flask"), a player with no flask aura is left
  unmeasured for the flask while the catalogue has a flask with no aura id
  (see below); list the flasks that have an aura id to measure him. A
  `tempEnchantIds` value longer than six digits is
  refused, because the gear reader never returns one. The weapon buff reads the second value of the main hand's
  enchant triple as its temporary enchant. That reading is **inferred**: on two
  private logs every non-zero value matched a sharpening or weight stone the
  player had used shortly before; no document defines the field. With no
  `only` list any non-zero value counts (class imbues and poisons are not
  catalogue items). An empty main hand in a readable snapshot misses the
  weapon buff; an unreadable or unknown-layout main hand leaves the weapon
  requirement out.
- Unmeasured, never 0: no card for the player (unknown role, or a dps whose
  class and spec have no `dpsCards` entry), a card with nothing ticked, no
  snapshot in the fight, an empty aura list (seen on players who had buffs on
  at the pull), or no `missing_prep_item` penalty.
- A non-empty aura list is not proven complete: on two private logs many
  snapshots lacked buffs that were on the player at the pull (class auras,
  shouts, procs, other players' buffs). No catalogue consumable was among them,
  but no consumable was seen that way either. This is why the shipped cards
  tick nothing.
- Potions are shown only (`potionShown`); they are never required.
- A card may instead ask for at least N of its `elixirGroups`
  (`elixirGroupsRequired`, 0 to their number; absent means every group). Each
  group short of N is one missing item (`elixir_groups.<k>`). The loader
  refuses an N outside that range and an N above the number of listed groups
  that have an elixir a pull can show.
- "Any flask" and an unprovable flask: when the catalogue lists a flask that is
  not retired and has no aura id, a player with no flask aura may be on it, so
  the flask requirement is left out for him (unmeasured), never charged. A
  required `only` list may name a retired item beside one a pull can show (the
  retired item never counts); a list of retired items only is refused.
- Item names: not blank, at most 256 UTF-16 units (the site's rule). Each
  item's `auraIds` and `tempEnchantIds` hold at most 4 ids
  (`PrepMaxIDsPerItem`, four times the shipped longest list of 1).
- `raid-buffs.json` (1.1.0) lists class buffs only: Forever raids have no world
  buffs, so the world rows were removed. It is display only.

### Hosted officers' rules (raid-prep-rules schema 1)

- At start (window mode only, beside the baseline read, 5 s limit) a linked
  app reads `GET /api/companion/raid-rules` through its device link: ETag =
  sha256 of the bytes, `If-None-Match`, `Accept-Encoding: identity`, at most
  256 KiB, no answer unlinks the app (a 401 included). A 200 document is
  cached in `ForeverCoach/raid-rules` (app data) only when this app's loader
  accepts it laid over these files. `404 no_rules` (nothing saved yet)
  removes the cache: the built-in files score, never a default. A cache that
  cannot be removed is marked withdrawn (`raid-rules.withdrawn` in the app
  data folder) and never scores again until a new document is stored. The
  mark is created at its final name before its text is written, so any file
  there, even an empty or partly written one, means withdrawn. When the app
  data folder takes no file, so that no mark could be saved, or is not a
  plain folder (a link or junction), the cache is not trusted at all: the
  built-in files score until the folder is writable again. A new document
  that is saved while the mark cannot be lifted keeps the cache withdrawn,
  and the log says so. Offline, a
  timeout, 304, 401, 403 or 5xx keep the cache. A refused download also keeps
  the cache, and the guild upload line and the raid page then say which rules
  score: `raid rules revision N refused; using revision M` (M is the cached
  revision the app loaded) or `...; using the built-in rules` when there is
  no usable cache.
- `cfg.ReadHostedRules` is the site reader refusal for refusal (reasons,
  paths, order, byte cap, list limits in `cfg/hosted-rules.json`); the shared
  fixture (golden, bad cases, limits, the at-limits document) is pinned by
  sha256 in `cfg/testdata/hosted-rules/`. A read lists at most 50 refusals
  (`cfg.HostedRulesMaxRefusals`, the site's `RAID_RULES_MAX_REFUSALS`): the
  51st stops the checks and the list ends with one `too_many_refusals` at
  `$`. The at-limits document (every list at its limit) passes the reader and
  the loader.
- `cfg.LoadHostedFS` translates the document into these files and runs the
  normal loader: catalogue -> prep-rules.json catalogue (one item per entry,
  item id = spell id = its one aura id; weapon entries carry no id; built-in
  item ids are a separate namespace and stay out, so a spell id may equal
  one; a built-in flask with no aura id still makes "any flask" unmeasured
  for a player with no flask aura); roles/specs -> cards (elixir
  `{required N, only groups}` -> `elixirGroups` + `elixirGroupsRequired`,
  food and weaponBuff -> required picks with no list, potionShown as is;
  offHandBuff is not measured; a spec card for an id with no profile is left
  out); `enchants.slots` -> `enchantable_slots`; `penalties.missingPrepItem`
  -> `count_penalties.missing_prep_item`. `raidBuffs` is checked, not applied
  (class buffs are display only). Groups, dpsCards, known enchants and all
  content versions stay built-in. The loader may refuse what the site stored
  (for example a ticked requirement no pull can meet, or a blank name); the
  cache is then kept or the built-in files score.
- The night records the rules: `configVersion` is the scoring version for the
  built-in files and `<scoring version>+rules.<revision>` when the officers'
  rules scored it (also on the raid page's "Scoring" line).

### R4: fights

- `Scoring.Fights.PullGapMs int64` = 10000; `TailMs int64` = 2500. The tail
  keeps lines after `ENCOUNTER_END` for deaths and the span only; from scoring
  1.7.0 it credits no healing or absorbs.
- `Scoring.Confidence.LowConfidenceFightMs int64` = 45000;
  `ShortFightWeight float64` = 0.5 (R7 applies the weight).
- Scoring 1.6.0 adds, for **raid runs only**,
  `Scoring.Fights.TankMinMeleeDamageShare float64` = 0.20 (validated `0 < x <= 1`).
  Dungeons, mixed-instance dungeons, unknown-kind and trash-only runs keep the
  earlier landed-swing rule unchanged: `TankMinBossSwingShare float64` = 0.15
  of the landed swings (boss units on bosses, non-pet creatures on trash) and
  `TankMinTopRatio float64` = 0.5 of the top taker's count, both validated
  `0 < x <= 1`; a boss with no landed swing on a player gives no roles.
  Scoring 1.10.4 adds `TankMinUnitHoldSwings int64` = 5 (validated `> 0`):
  on a raid boss pull with two or more boss or melee units, 5 straight swings
  of one unit at a player make him a tank whatever his share. The run
  kind is the fights layer's `Run.Kind` (one check, `raidRoleRules`), decided
  at run end (the Stream emit uses the index pass's kind). A 5-player dungeon
  log showed second and third tanks beside the real one under the share rule.
  On raids a tank takes **at least** 20% of effective hostile NPC melee damage to all
  friendly units, including pets/guardians: boss units only on bosses, all
  hostile NPCs on trash. A friendly target is a participant, a participant-owned
  unit, or explicitly friendly in that event; an otherwise unproved target is
  excluded. Only the player's own melee taken enters their numerator, never
  their pet's. Subtract overkill; exclude source-side duplicates, spells, misses,
  pet/guardian sources and player-owned NPC sources. Unknown source reaction
  is not hostile evidence. On bosses, absent tank evidence keeps measured
  DPS/healing.
- On trash, an empty measured role stays unknown and unscored, as on bosses.
  Otherwise retain the player's night role unless the measured tank predicate
  passes AND either the night role is tank or the fight's spec has tank as its
  primary role. Thus night-DPS/healers do not become tanks from stray melee;
  a night-tank below 20% still stays tank by the explicit night-role fallback.
  A null night role keeps the measured fight role. The shared boss-majority
  helper ignores trash when the player has any boss row (even unknown); only
  no-boss players use all measured rows. Tied leaders stay null. Votes are
  frozen before trash projection, including for streaming and partial detail.
  A boss pull votes with the role it publishes, also when a player is a tank
  there only because he is set up as one (scoring 1.14.0). When tank wins his
  night vote, his active trash rows follow it.
  Raid runs only: the night vote and the trash projection read the run kind
  the fights layer assigned (`Run.Kind`, the same kind scoring receives).
  Dungeons, mixed-instance dungeons and trash-only runs keep each fight's
  measured role.
- `c.PrimaryTankSpecs()` derives IDs from the FIRST role in the validated
  `specs.json` profile `roles` list (there is no primary-role field). The current
  IDs are `WARRIOR.protection`, `PALADIN.protection` and `DRUID.bear` (feral
  tank). Arms, fury, retribution and DPS-first feral are
  not primary tanks. Sources: profile class-study references in
  `warrior-rogue.md`, `paladin-shaman.md` and `priest-druid.md`.
- `specs.json` `tank_capable` (content 1.2.0; 1.3.0 removed the gearing-style
  shaman entry) lists the `CLASS.spec` profiles that can ever tank:
  `WARRIOR.arms`, `WARRIOR.fury`, `WARRIOR.protection`, `PALADIN.protection`,
  `SHAMAN.enhancement`, `DRUID.feral` and `DRUID.bear`. Talent tabs can only publish arms, fury,
  protection, feral and enhancement, so a bear tank reads as feral and a shaman
  tank as enhancement. The loader refuses a missing, null or empty list, an
  unknown or wrongly cased profile id and a duplicate. `c.TankCapableSpecs()`
  returns a detached copy.
- `fights.Params.SpecFor` looks up a fight-local spec. A known spec outside
  `tank_capable` (it can never tank: mage, warlock, priest, rogue, hunter,
  holy/retribution paladin, balance/restoration druid, elemental/restoration
  shaman, ...) forbids measured tank eligibility; for a tank-capable spec the
  20% melee share decides. With an unknown spec (no talent snapshot, a shallow
  build, nil lookup) the share makes a tank only when the player's class has a
  `tank_capable` spec (`c.TankCapableClasses()`: warrior, paladin, shaman and
  druid, derived from `tank_capable`); hunters, rogues, mages, priests and
  warlocks never become tanks from a melee share, and neither does a player
  with no class evidence. Class comes from the fight's talents, prep or
  run-wide class casts, final at run end. Spec alone never
  assigns tank on trash; on a raid boss pull tank talents do (scoring 1.14.0,
  above). Native and worker analysis wire `fights.TalentSpecFor`: the
  spec that fight's own talent snapshots publish in `Fight.Specs` (see
  `docs/raid/CLASS-SPEC.md`); no spec carries across fights.
- The trash spec branch (a primary-tank spec keeps a measured trash tank over a
  non-tank night role) is inert until the log carries talent snapshots on trash
  pulls: the client writes them only at boss encounter start, so trash spec is
  always unknown and the night role decides.
- `ReentryGapMs int64` = 1800000 (30 minutes): a ZONE_CHANGE out of an
  instance (to instance 0, or to an open-world map id with difficulty 0) and
  back into the same instance id within this gap, with no other instance in
  between, continues the run; lines outside belong to no fight. A real raid
  log shows graveyard returns within a minute and `/reload` headers followed
  by the same zone; a same-format header within the gap is such an exit (see
  `docs/raid/NIGHT-FILE.md`). Some logs write no zone line back in: outside,
  a boss pull (ENCOUNTER_START with an instance id and a difficulty) naming
  the instance just left, within this gap, continues the run, unless the
  exit line named that id as the open world (difficulty 0). A boss pull
  alone opens a new run only for an instance listed in `instances.json`, so
  an outdoor boss naming an unlisted map id stays outside.
- `HealerRequiresNotTank bool` = true, `HealerMinHealingDamageRatio float64`
  = 1, `HealerStrictlyGreater bool` = true. Test tank first; otherwise compare
  effective healing with damage done using the configured strictness. No swing
  evidence is not a tank share of 100%.
- `BossUnitSelection string` = `highest_max_health_damaged_creature`:
  among creatures players damaged, the one with the encounter's own name
  (scoring 1.14.1), otherwise the one with the highest maximum observed health.
  Both names come from the same log, never from our rules.
  `c.Encounter(encounterID)` returns `(EncounterRule, bool)` from enabled
  rules only. A nonempty `EncounterRule.BossUnits []CreatureSelector` replaces
  the heuristic; selectors have `ID int64`, `Name, Source string`. ID denotes a
  creature type, never a per-pull GUID. A selector requires `id > 0`;
  `Name` is an optional display/comment label, never matched. Use
  `selector.Matches(npcID)` for ID-only matching, including localized logs.
  The fight engine's boss-unit match still compares a set `Name` with the
  logged display name, which a client in another language changes, so the
  enabled `boss_units` leave `name` out and keep the English label in
  `source`.
  Repeating an NPC id within an encounter's boss selectors is refused.
- `EncounterRule.MeleeUnits []CreatureSelector` (`melee_units`, optional, the
  same selector rules) are boss-side units that swing at the tanks. They do
  not add to the damage-target set (boss selection runs first, unchanged, and
  a unit it picked is no melee unit). The fight lists them in `Fight.MeleeUnits`; only the
  tank role (melee share, boss-swing night roles) and W3 read them. Boss
  damage, Output, aggro and the death rules read `BossUnits` alone. A melee
  unit that is also a boss unit is refused.
- Output policy is separate: `c.OutputTargets(encounterID) TargetRule` defaults
  to `boss_only`; `boss_and_units` adds explicitly listed units. Do not count
  those added output targets in the tank's boss-swing denominator. Since
  scoring 1.14.0 the scorer counts them at `add_damage_weight` (above).
- `c.InstanceKind(instanceID, groupSize int64) (model.RunKind, bool)` prioritizes
  the listed kind. The bool is **listed**, not confidence: callers must report
  unlisted IDs even when group size above `Instances.RaidGroupSizeAbove` (5)
  identifies a raid. An unlisted five-player encounter is unknown, not an
  invented dungeon listing. Four separate rules:
  - Classification: a listed raid with a group of 1 to `RaidGroupSizeAbove`
    answers as the unlisted map would (unknown, not listed). Group 0 (no
    size evidence) keeps the listed kind.
  - Run admission: the pull-only entry gate asks with group 0, so any pull
    naming a listed map (with a difficulty) opens a run, whatever size it
    reports. The run's kind is decided for the whole run by its largest
    admission group, and a raid kind holds only with a boss admitted as a
    raid fight that has size evidence (reports or shows at least one
    member). One fight over the threshold admits every fight of the run,
    smaller boss kills included.
  - One map per run: a run that no zone line names has one map, the map of
    its first pull. A pull on any other map, listed or not, ends it at the
    run's own last line. That pull is then read as if the earlier run were
    not in the log: after an open-world zone line it opens a run only on a
    listed map with a difficulty, and after a header alone on any map. A run
    a zone line names, or later confirms (a zone line back into its map, also
    after an exit and a timely return), keeps every later pull, whatever map
    the pull names.
  - Page naming: a run of a listed map is titled with the listed name at any
    size, whatever zone name the log wrote. A map that is not listed keeps
    the log's name, then its id. The night file always keeps the log's name.
    A run whose largest group is 1 to `RaidGroupSizeAbove` still
    reads as no raid: unknown kind, the "Unlisted instance run" label, no
    notice and no published night. Trash with no size evidence (group 0)
    keeps the listed reading. Listing never makes a small farm a raid night.
  Shipped (1.2.0): every party and raid map
  in the Forever client's Map table, 14 raids and 27 dungeons, kind from the
  map's instance type (party is dungeon); each `source` names the client
  build and the map's largest difficulty size. Left out: test and unused
  maps, solo maps, maps in encrypted sections, and Blackrock Spire (229) on
  purpose: one map holds LBRS (5) and UBRS (10) and the client calls it a
  party map, so listing it would turn 10-player UBRS runs into dungeon runs;
  unlisted, group size keeps deciding. A listed dungeon is a dungeon at any
  size (a 10-player dungeon run is no longer an inferred raid).
  **New raid: add it to `instances.json`.** Until it is listed, a boss pull
  without a zone line into it opens no run (see `ReentryGapMs` above).
- `Realms.Labels []string` starts with PvP-EU. `c.Profile("CLASS.spec")`
  returns `(Profile, bool)`. All `Profile.CastSignatures []Spell` are deliberately
  empty: none of the study's shared/hybrid spell lists establishes a validated
  cast-only discriminator. R4 therefore keeps spec unknown, not guessed.

### R7: score

- Scoring 1.5.0 adds `Scoring.ActivityCastCapMs int64` (`activity_cast_cap_ms`):
  10000 ms, the previous completed-cast cap moved into data by the round-2
  ruling. Required, strictly positive, non-null; fractional/string values are
  refused. Snapshot copies this scalar by value. A matching start at the cap
  is included; one beyond it is not. No compiled-in fallback.


- `Scoring.Weights RoleWeights { DPS, Healer, Tank PartWeights }`;
  `PartWeights { Output, Activity, Mechanics, Utility, Preparation float64 }`.
- `Scoring.Night NightWeights { TrashShare, MaxTrashShare, MinBossShare,
  KillWeight, WipeWeight float64 }`.
- `Scoring.Confidence Confidence { MinCoverage, ProvisionalMinCoverage float64;
  LowConfidenceFightMs int64; ShortFightWeight float64;
  MinBaselinePlayers, MinMeasurablePlayers int }` (3 and 2; a sole player is N/A).
  `MinCoverage` stays 0.6; `ProvisionalMinCoverage` is 0.15. At or above 0.6 a
  raid night can receive a normal score/rank; at or above 0.15 but below 0.6 it
  receives an unranked provisional score, labelled with measured coverage.
  Below 0.15, or without a scored fight, the night score is null. The same
  coverage thresholds apply per fight (which has no rank). Dungeon runs still
  have no rank. These are consumer rules, not a scorer implemented in cfg.
- `Scoring.RatioPoints []RatioPoint { Ratio, Score float64 }` stores
  0.5→0, 1→70, 1.3→100. `CountStartScore float64` = 100.
- `Scoring.Healer Healer { TeamShare, IndividualShare, UnhealedTeamScore,
  UnhealedOutputCap float64; LowHealthFraction *float64 }` stores the half/half
  split and the unhealed-death guard. The health cutoff is 0.5, an architect-ruled
  starting guess, not a calibrated threshold.
- `Scoring.Death Death { WindowMs int64; WipeDeadShare float64;
  WipeAllTanksDead, WipeAllHealersDead bool; OneShotWindowMs, UnhealedMinMs int64;
  LostBossGapMs, SummaryWindowMs *int64 }` holds DESIGN 8/9 values for R6 too.
  `LostBossGapMs` is 4000 (starting guess for rule 4); `SummaryWindowMs` is
  10000, matching `WindowMs`, for deaths following the first death in a wipe.
- `Scoring.Toggles Toggles { RequiredConsumables, Readiness, SupportCredit,
  History bool }` starts all off. `Assignments []Assignment` holds the five
  future jobs and 15-point output-to-utility transfers. Neither implements
  phase-2 behavior in cfg.
- `NewAt60Seconds, GCDMs, GCDEnergyMs *int64`, `RoundingStep *float64`,
  `MeasureWeights map[string]map[string]float64`,
  `CountPenalties map[string]float64` expose data, with no compiled-in defaults.
  `GCDMs` is 1500; `GCDEnergyMs` is 1000 and applies when a cast's `PowerType`
  is 3. `RoundingStep` is 0.1. `NewAt60Seconds` stays null: it is a prep-report
  label, not a score. All these JSON keys are required; the pointer values,
  including `gcd_energy_ms`, may explicitly be null to mean unconfigured.
  Consumers must leave the affected measure unmeasured, not substitute zero
  or treat it as fully measured. The shipped GCD/rounding values are non-null.

### Architect-ruled raid-1 data (scoring 1.2.0 and 1.3.0)

The PHASE1-BRIEF section **R6 and R7 on main 6208b16** supplies the starting
values; **Raid 1 gets a score** supersedes its tank-output, preparation and
provisional-score rules. No role-part weights, healer shares or phase-2 toggles
change. The JSON `source` distinguishes measured evidence, rulings and guesses.

| JSON field | Value | Source / status |
|---|---|---|
| `rounding_step` | 0.1 | PLAN 4A row 7 |
| `gcd_ms` | 1500 | Architect reports second-log cast-gap peak at 1.4–1.5 s |
| `gcd_energy_ms` | 1000 | Second peak at 0.9–1.0 s; cast PowerType 3 |
| `healer.low_health_fraction` | 0.5 | Starting guess |
| `death.lost_boss_gap_ms` | 4000 | Starting guess |
| `death.summary_window_ms` | 10000 | Same as the death window |
| `confidence.provisional_min_coverage` | 0.15 | Raid-1 architect ruling, starting value |
| `count_penalties.owned_death` | 100 | Owner decision 23 December (was 40) |
| `count_penalties.avoidable_per_maxhp` | 100 | Owner decision 23 December (was 50) |
| `count_penalties.aggro_episode` | 30 | Owner decision 23 December (was 15) |
| `count_penalties.boss_swing_taken` | retired | Replaced by `aggro_episode`; the loader refuses a penalty key no measure reads |
| `count_penalties.better_item_in_bags` | 25 | Raid-1 architect ruling, per better-gear slot |
| `new_at_60_seconds` | null (unchanged) | Prep-report label, not scored |

Exact `measure_weights` (original measures are guesses; preparation weights are
the newer architect ruling; none are calibrated):

| Part | Measure weights | Phase-1 consumer meaning |
|---|---|---|
| `output` | `boss_damage: 100` | DPS **and tanks**, boss damage plus listed adds at `add_damage_weight`, each against their own role's median; two tanks are provisional, one is unmeasured |
| `activity` | `active_time: 100` | Cast/swing activity against the spec's public median per boss (since 1.11.0), else the role median |
| `mechanics` | `deaths: 50`, `avoidable: 30`, `boss_swings: 20` | Avoidable is unmeasured until mechanics are enabled; tanks have no boss-swings measure |
| `preparation` | `stock: 30`, `bag_gear: 30`, `used: 40` | Prep-report stock and better gear; used is unmeasured until a consumable aura map exists |

Utility is absent from the map and remains unmeasured (interrupts/dispels are
evidence only). Healer output uses the existing team/individual shares, not a
new damage measure. No separate tank-output key or weight is added.
Preparation requires a report: potion and food stock contribute 50 each;
flasks/elixirs are evidence only. Bag gear subtracts the configured 25 per
better-item slot, floors at zero, and is unmeasured if unchecked or unreadable;
not-scored slots are skipped. With both stock and bag gear measurable,
preparation coverage is 0.6, not 1. A weight is not evidence of measurability.
The app-side prep reader and scoring/attribution belong to later lanes.

### R6 predicate data (scoring 1.3.0)

The PHASE1-BRIEF **R6: four predicates DESIGN 8 left open** ruling adds four
required, non-null fields under `death`. All four are architect guesses to tune
after raid 1, not log-calibrated values:

| JSON key | Go field/type | Value | Validation |
|---|---|---|---|
| `full_health_fraction` | `FullHealthFraction float64` | 0.9 | `(0,1]` |
| `min_health_samples` | `MinHealthSamples int` | 2 | integer >= 1, bounded by Go int |
| `raidwide_share` | `RaidwideShare float64` | 0.6 | `(0,1]` |
| `raidwide_window_ms` | `RaidwideWindowMs int64` | 2000 | `0 < raidwide_window_ms <= window_ms` |

Existing reflection decoding enforces exact keys, types, required values and
file/field errors. `Snapshot()` and Load views copy these scalar fields by value.
A changed value requires reloading the files, not rebuilding the consumer.
R6 uses the full-health cutoff to start the unhealed span, the sample minimum to
withhold attribution, and the raid-wide share/window to test distinct players
hit around the killing hit. Pets belong in neither side of that share.

Version 1.3.0 also follows **R7: three gaps found by the builder** and PLAN 4A
row 15: `confidence.provisional_min_coverage` is 0.15. A lone
tank's measurable coverage can now qualify without inventing a peer baseline.
The validation rule stays `0 < provisional_min_coverage < min_coverage`.

### R6 bounded aggro (scoring 1.4.0)

PHASE1-BRIEF **R6: rules 3 and 4 bounded** adds required, non-null
`death.pulled_aggro_ms` (`PulledAggroMs int64`), starting at 10000. This is an
architect guess to tune after raid 1, not a measured threshold. It must be
positive; the typed decoder rejects fractions and int64 overflow. `Snapshot()`
copies the scalar by value. Rule 3 bounds the time from the victim's first
damage on the boss to the start of its killing run with this value, rather
than blaming an early opener for a later unrelated death.

### Validation bounds

- `instances.raid_group_size_above >= 5`: five is the dungeon-size cutoff;
  equality is valid, and only a group strictly above the configured cutoff is
  inferred as a raid. Larger configured cutoffs remain valid.
- `0 <= fights.tail_ms <= fights.pull_gap_ms`, with a positive pull gap: a
  post-combat tail cannot bridge more than the gap that separates pulls.
- Role-part weights and inner measure weights are in `[0, 100]`, matching the
  existing 100-point weighting/score semantics. Role parts and each configured
  inner measure set must sum to 100, using the same floating-point tolerance.
  An absent part (or an empty outer map) remains unconfigured, not implicit
  equal weights; a present part with an empty inner map is refused.
- Night kill weight is in `(0, 1]`, and wipe weight in `[0, kill_weight)`:
  the existing full-kill contribution is the unit reference, while a wipe
  contributes strictly less (the pre-existing kill/wipe distinction). This is a guardrail, not a new tuned seed value.
  Short-fight weights, shares and fractions stay in `[0, 1]` (positive where
  already required); role scores, penalties and point transfers stay in `[0, 100]`.
- Ratio points have strictly increasing ratios and nondecreasing scores.
- A configured `rounding_step` is in `(0, 100]` score points: 100 is the entire
  score scale, so a larger quantum exceeds that scale rather than expressing
  useful score precision. Null stays unconfigured; this bound chooses no default.
- `0 < confidence.provisional_min_coverage < confidence.min_coverage`;
  the new provisional threshold is required and non-null, and compares against
  the configured normal threshold rather than a hardcoded 0.6.
- Non-null `gcd_ms`, `gcd_energy_ms`, `death.lost_boss_gap_ms` and
  `death.summary_window_ms` are positive `int64` milliseconds. Their upper
  representation bound is `9223372036854775807`; overflow is refused by the
  typed decoder. No unsourced gameplay ceiling or equality to the starting
  value is imposed. `rounding_step` is in `(0, 100]` and
  `healer.low_health_fraction` in `(0, 1]` when configured. All configured
  measure weights and count penalties remain in `[0, 100]`.

These bounds preserve the fractional-versus-point distinction in `scoring.json`
and its DESIGN 7/9 source; they do not supply compiled-in weight defaults.

## Evidence boundaries and open tuning

No shipped profile is uncalibrated: the five that were (the gearing styles
listed under the spec ids above) are no longer specs. The `uncalibrated` flag
stays in the schema; a profile carrying it keeps its output unmeasured and the
`uncalibratedSpec` warning. The profiles describe documented archetypes,
**not validated numerical raid benchmarks**; runtime peer baselines remain
provisional. No profile contains a spell ID, item name or talent table.

Candidate encounters contain the study's 22 named encounters and only identified
ability-name leads. Unassigned Crystal Giant mechanics were not assigned to
Amethrax from resemblance. The enabled registry holds encounter 478 (Balnazzar)
with sourced NPC selectors and no enabled mechanics, and two Hyjal Summit
encounters from one real log (encounters-enabled 1.2.0): Bandalar 3337 with
Wild Slash (avoidable for dps and healers), and Gharalis 3345 with both boss
units (the Vehicle- boss 250075 and Kathris 254472) plus the Rotting Spit acid
pool and Boiling Water (avoidable for every role). With both units listed, a
Gharalis tank's 20% melee share is measured over both units' melee; from
scoring 1.10.4 a Kathris tank below 20% of the combined melee is still a tank
when Kathris swung at him 5 straight times. Encounters-enabled 1.5.0 lists the
two units of 3340 and the three commanders of 3339 (scoring 1.10.4, above). Encounters-enabled
1.4.0 adds Khalith the Dreadspinner 3489 (The Barrow Deeps) with no boss unit,
one melee unit and no mechanic. The highest-max-health rule still picks the
boss 259902, which casts and does no melee, as the one damage target, as
before the entry (when the caster's max health is missing from the log, the
same unchanged rule can pick 271308 instead). 271308, the only unit that
swings at the tanks, is a melee unit: without it the pull has no boss melee
and no one holds the boss. It changes who holds the boss and the swings he
takes (tank role, W3), and so the dps peer group, which the holder leaves:
the other dps rows' Output baseline and provisional flag can move, and a lone
dps left has no Output. A night where nobody tanks 271308 is byte for byte
what it was but for its `configVersion` (scoring 1.10.3). Enabling a
mechanic requires affected-player and valid-response descriptions plus
`EvidenceSource SpellSource` with kind `real_log`; datamining alone is refused.
Unknown-ability reports belong to the event consumers, not the loader.

Per PHASE1-BRIEF **R6: four predicates DESIGN 8 left open**, rule 3, an empty
mechanic `roles: []` means **every role**. A nonempty list restricts applicability
to its named roles (`dps`, `healer`, `tank`) and must not contain duplicates.
The encounters schema still requires the `roles` key and a non-null array; an
absent key or explicit null is refused, not interpreted as all roles. Profile
roles remain nonempty; this relaxation is specific to mechanics.

Support `Stacks *bool` describes additive copies from **different providers**,
not a single aura's charges or Sunder stack count. It is null where unverified;
no cross-family stacking behavior is invented. Every effect also has a required
`Verified bool` (`verified`): a conservative source-evidence gate for documented
scope and known same-effect stacking, not a claim of runtime validation. Every
seed marked unverified/unknown, including Mana Spring, Mana Tide and Healing
Stream, has `verified=false` and `credit=false`. This also withholds credit where
cross-provider stacking is still unverified. Loading refuses `credit=true` with
`verified=false`; `verified=true` is necessary, not sufficient, for credit.
The seed's 50 unverified effects receive no credit; 15 have documented
classifications, of which seven are credit-eligible and eight are personal.
Personal effects never earn
support credit. Furious Howl has conflicting party versus party/raid scope in
the two study reports: its scope is `unknown` and credit is disabled pending
source resolution. A phase-2 consumer must not assume additive credit from null
stacking. Loading also refuses `credit=true` with `stacks=null`: both explicit
`false` (non-stacking) and `true` are stack rules, but null is not. Unknown and
personal scope remain ineligible even with `verified=true` and known stacking.
Consumables are categories only; requirements and item mappings need
separate evidence.

The raid-1 rulings now supply the inner-measure weights, penalties, low-health
cutoff, GCD durations, rounding step, provisional coverage, lost-boss gap and
wipe-summary window listed above. These are replaceable starting data, not
validated numerical benchmarks. `new_at_60_seconds` remains null by ruling;
utility, consumable-use mappings and phase-2 history/support credit remain
unmeasured or disabled, never filled from builder memory.

`desktop/internal/itemdata` does not exist on this base. `cfg.ItemLabel(id)`
returns the decimal ID. There is no duplicate loot/item database, no item-based
measure and no database version to claim. Integrating the real provider later
also needs an explicit import-gate change; cfg currently imports only model.

## Verification and layout rulings

The authoritative PHASE1-BRIEF uses `specs.json` and separate candidate/enabled
files. PLAN 3.2 still names per-profile files and a combined `encounters.json`;
the brief's layout is used. Its no-talent-table ruling takes precedence over
PLAN row R5's prospective talent-table slot. No placeholder file is shipped.

`test/raid/cfg/module.json` is discovered by the existing CI Go `--all` step and
uses race detection. Its `inputs: ["rules/raid/"]` selects cfg and dependents for
data-only changes. A new unclaimed raid data path selects all modules rather
than silently selecting none. Mutants remain scoped to Go source, not inputs.

The four `TestReload*` tests edit real files, reload in the same running binary,
re-score a stored synthetic input through a small independent test consumer,
and read the persisted result back. Each is also challenged by a caching mutant.
This verifies R5's no-rebuild contract, **not an integration test of R7**, which
is absent on this branch; R7 must repeat these four cases through its full engine.
Native Windows/game tests and full desktop CI are not part of this lane.

Round-1 changes, study-line spell corrections, test-first red/green runs, all
reviewer hand-survivor mappings, mutation counts and the actual final verification
output are recorded in [R5 review evidence](../../docs/raid/R5-REVIEW-EVIDENCE.md).
