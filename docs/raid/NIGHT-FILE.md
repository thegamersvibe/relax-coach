# Night result file, format version 1

The one file the Relax Coach app gives the Guild Logs site per raid night (REQ-WEB-01).
Sources: DESIGN.md 10.2; PLAN.md section 4, items 4, 6, 7 and 8; PLAN.md section 4A (rows 1 to 19),
which settles the open field points. The site's upload route (W2) and pages are written against this document. Changing
a field's meaning, or adding a field or a flag, raises `formatVersion`.
The logged-name, death-evidence and night-flag rulings below amend version 1 before
its first use; `formatVersion` stays 1. They change neither admission nor scores.

## General rules

- JSON, one object, always in the canonical form below. File name `night-YYYYMMDD-<first 8 of nightId>.json`; the date is the
  local date of the first fight's start. A re-score writes the same name and replaces the file.
- `formatVersion` starts at 1. A reader refuses a file whose `formatVersion` is newer than it knows,
  and refuses a flag or an enumeration value it does not know.
- `kind` is `raid`. A dungeon run has its own file (last section).
- One file covers one run. Leaving and returning to the same instance continues that run only when
  zone-out to zone-in is strictly under the configured re-entry gap (default 30 minutes) and no
  different instance was entered in between. The open world is outside: older logs write it as
  instance 0, newer ones as its map id with difficulty 0 (for example `ZONE_CHANGE,1,"<zone>",0`),
  and both are exits. Map 1 is outside at any difficulty: leaving a raid can write it with the
  raid's difficulty still on it (`TestTrimStaleDifficultyExit`).
  A header (a `/reload` or relog) inside an instance, with the run's log
  version, build and advanced-logging setting and within the gap of the run's last line, is an
  exit at the header: when the next zone line, within the gap, is the same instance, the run
  continues and the lines between the header and that zone line belong to no fight. It continues
  only for the same raid: the first line after that zone line naming a player the run named
  (source, target or combatant info; a relog to an alt keeps the others) confirms it, and when the
  first `pull_gap_ms` of player fight lines names only other players (another session appended to
  the log) the run ends at the header after all and those lines start a new run
  (`TestReloadWithOtherRosterSplits`, `TestReloadWithSharedRosterJoins`). Only combat (damage, a
  miss, an interrupt or a dispel, a pet's included) starts that stranger window; a cast, a
  combatant line or a death naming only other players is a sighting and starts nothing
  (`TestANonCombatSightingsKeepEarlierTrashDeath`). A line naming a run player is checked first,
  so the stranger window is not a deadline: it ends the wait only at a later line naming no run
  player (a run player's line just past the window, with nothing between, still joins). Lines
  naming nobody decide nothing, and neither do an idle header with the run's log format, a zone
  line back into the same instance (an idle `/reload` writes it twice) or a trip to the open
  world: the run keeps waiting (`TestReloadRepeatedSameInstanceZoneLineKeepsWaiting`,
  `TestReloadIdleDoubleReloadJoinsOnRoster`, `TestAIdleBoundariesKeepEarlierTrashDeath`). The
  wait ends with a split at the header on a zone line into another instance, a header with another
  log format (`TestReloadChangedFormatHeaderSplits`) or the stranger window running out, and at
  the end of the log. A pet names the player that owns it: the owner its advanced block last
  named, or the summoner of a `SPELL_SUMMON`, followed through chains (a pet owned by a pet). A
  later block naming a non-player owner (the zero GUID or a creature) or an NPC's summon replaces
  the link, so the pet then names nobody (`TestReloadPetOwnerClearedByNonPlayerOwner`,
  `TestReloadSummonedPetConfirms`, `TestAProvenPetOwnersKeepSecondBoss`). These links end with
  their run, as the run's actors do, so a closed run's pet never confirms a later join
  (`TestReloadOwnerEndsWithItsRun`, `TestAClosedRunsDoNotLeakPetJoinEvidence`). Any other
  header, or anything else after it (another zone, another header, combat or an encounter before
  a zone line, the gap running out), starts a new run as before, ending the old one at the
  header. A changed log format never continues a run, since a run has one format. Some logs write
  no zone line back into an instance: outside, a boss pull (`ENCOUNTER_START` with an instance id
  and a difficulty) naming the instance just left, within the gap, continues the run as a zone
  return would, unless the exit line named that id as the open world (difficulty 0): then the run
  was a world boss's outdoor pull, and the next world boss there is no return. A boss pull alone opens a new run only for an instance listed in
  `instances.json`; a new raid must be added there. Such pulls naming an unlisted id are counted
  file-wide on the app's raid page (Problems: "N boss pulls outside any listed instance (possibly
  a raid not in instances.json)"); a world boss naming its map id with a difficulty is counted
  too, hence "possibly". Outside lines
  belong to no fight; each exit closes the current fight/tail. The run's end boundary remains its
  final zone-out timestamp (the first zone-out if it never returns), not a later outside line or
  repeated outside-zone change. A run that ends without a zone-out (end of log, a header or a
  header's pause, another instance) ends at its last line. Either way a run never ends before a
  fight line, player death or zone return it read, even when its last line or its zone-out carries
  an earlier clock: a death the run read on its corroborated clock (below) is never dropped by an
  exit stamped before it; a death after a quiet stretch longer than `pull_gap_ms` can be (the known
  limit, issue #161, below). Outside lines never count here. Another line stamped later (a clock spike on a combatant or repeated
  same-instance zone line) does not move the end, nor does a fight line or player death stamped more
  than `pull_gap_ms` after the run's clock (the later of its previous line and the latest such line
  already counted; a boss's END line counts from its START plus the fight length it carries): a death
  with a clock spike stays past the run's end, where `death.Review` excludes it
  (`TestRunEndClockSpike`). A fight line or player death stamped more than `pull_gap_ms` before the
  latest such line means the clock came back: the latest clock is reset to it, so a burst of spiked
  lines (each within `pull_gap_ms` of the one before) stops counting once the run's lines resume.
  The line that ends the run (a zone exit, a header, another instance's zone line, the last line at
  the end of the log) stamped more than `pull_gap_ms` before the latest clock means the same: a burst
  just before it does not count either. Within `pull_gap_ms` the run still never ends before its
  latest clock. The ending line never rolls back a corroborated clock, though: the run never ends
  before its latest fight line or player death that is within `pull_gap_ms` of a line the run's start
  reaches in steps of at most `pull_gap_ms` (a zone or encounter return starts the chain again), or
  of a boss's START plus the fight length its END carries. A spiked line breaks the chain. So an exit
  stamped early, or a later session appended to the log with an earlier clock, never drops a death
  on that corroborated chain (`TestEarlyStampedEndingKeepsCorroboratedClock`,
  `TestAppendedSessionKeepsEarlierRun`), and a spiked burst after the last boss END stays outside the
  run wherever the ending line is stamped (`TestEndingBeforeCorroboratedEndDropsSpikedBurst`). Known
  limit (issue #161, also before this rule): lines after a quiet stretch longer than `pull_gap_ms`
  are off the chain and read exactly like such a burst, so an ending line stamped before them ends
  the run at its corroborated clock and a death after the stretch is counted outside every run
  (`TestQuietStretchAfterEarlierEndingIsOutsideTheRun`). A night with such a death is refused
  (`TestAppendedSessionAfterQuietGapRefused`), see "Every death is accounted for" below.
  A boss START off the chain (after a quiet stretch, or a spiked START) vouches for its END only
  when a later line of the same fight agrees with the trusted clock before the START: it is
  stamped within `pull_gap_ms` of that chain. A line that is close only to the START shares the
  START's clock error and vouches for nothing, and a fight line on the chain but stamped more than
  `pull_gap_ms` before the START shows the START spiked, so nothing vouches. A fight line stamped
  more than `pull_gap_ms` before the chain too may be the spiked one itself: it shows nothing
  either way (`TestBClockRetainsOrRefuses`). When nothing vouches for an
  off-chain START that is not shown spiked, its END agrees with it, and the run ends before the
  START plus the fight length, a quiet stretch before a real pull and a clock spike read the same:
  the run is not published (the pipeline refuses the night, the worker builds none)
  (`TestOffChainStartBoundaries`, `TestQuietStretchBossClockIsAmbiguous`,
  `TestQuietStretchBossNightIsRefused`, `TestSpikedNeighbourDoesNotVouchForStart`).
  Known limit: such a night is refused even when its clock is fine, for example when the END is the
  run's last line and the fight length is 1 ms longer than END minus START. The app then saves no
  night, or only the worker's copy is refused (`TestR162FineClockIsRefused`). A missing night is
  better than a wrong death count. Wrong counts this check does not see are refused by the next one
  (`TestR162WrongDeathsAreRefused`, `TestR162DoubledDeathIsRefused`).
- **Every death is accounted for (scoring 1.14.2).** Each player death line the run's pulls read is
  one published death, or the end of a priest's spirit whose death is counted already, in this pull
  or the one before. The night is refused, by app and worker alike, if a death line is stamped after
  the run's end, if one stamped inside a pull was read by no pull, or if a player's second death line
  comes with no sign that he was alive in between. A sign is a resurrection, or at least 0.5 s after
  the first line health above 0, a cast (also one he only started), his own swing or a buff, or a new
  hit that took him to 0. A priest's spirit shows health, casts and buffs too, so they count for him only once it must be over, 15.5 s after his
  death at the latest. Who is a priest is read once from the whole run's log, by talents, else by
  casts, so two pulls never read one death differently. Nothing is remembered from one run to the next
  (`TestEveryDeathCountsOnce`, `TestDeathNoPullReadRefusesTheNight`,
  `TestNoDeathCrossesIntoTheNextRaid`, `TestPriestKnownInOnePullOnly`). Another raider's log of the
  same raid usually has no such fault; the app says so. A death stamped between two pulls belongs to
  no pull: it is not in the night and does not refuse it. The same goes for a death after the last
  pull that no pull read, also when the exit is stamped before it.
  Empty instance visits produce no run file; a visit needs at least
  one complete boss fight to produce one.
  All complete boss fights on both sides of an accepted return contribute to the same `nightId`.
- Players are keyed by the character name **exactly as the log wrote it**, the whole string. The file
  has **no `siteCharacterId` and no `siteName` field**: the site links names when a file is uploaded
  (PLAN.md 6.1, 6.2), and the app has no site client before W6.
- A value that is unknown or could not be measured is `null`, **never 0**. Coverage is the exception:
  it is always the measured number (see "Not enough data"). A field marked "absent"
  below does not exist in the file; it is not `null`.
- No raw events. Evidence is a summary (below); the full event lists stay in the app.
- Times: the night start and each fight start are a **time pair** `{"timeMs": int, "offsetH": int}`:
  local wall time as the log wrote it, in milliseconds since the Unix epoch, and the writer's
  whole-hour UTC offset. When a fight has no retained events, its offset falls back to
  the night/run offset; the first fight's time pair supplies the top-level start.
  Every time inside a fight is milliseconds from that fight's start.
- Numbers: part, fight and night scores are 0 to 100 with exactly one decimal place (`87.0`, not
  `87`). Coverage is 0 to 1 with exactly two (`0.75`). Rounding is half away from zero, in integer
  arithmetic, so the same input gives the same bytes. Counts and times are integers.


## Coverage exclusions and core guards (1.9.4)

The approved W-SCORE item 1 ruling keeps `formatVersion` at 1. This is an
additive contract amendment gated by `result.Input.IncludeCoverageDetail`,
off by default. The shared production switch `result.CoverageDetailReady` is
on from 1.9.4, after both strict site readers accepted the fields. That one
constant drives the desktop night/browse and worker night writers together.
Scoring and local cards are not gated; old readers receive only accepted keys.

- A **non-core** part with zero configured measures is **not built**. Its entire
  role weight leaves the coverage denominator. A configured measure that has
  no usable evidence remains **not measured**, and its weight stays in the
  denominator. One exception (scoring 1.7.0): the two measures read from the
  player's gear snapshot, enchants and (when his card ticks something) used,
  leave the denominator like a not-built part when the fight has no readable
  snapshot of him, which every trash pull lacks; see Preparation.
  An unconfigured individual measure inside a built part is not
  excluded. Today utility is not built; preparation is built but may be not
  measured. Neither state invents a zero score.
- Coverage is measured role weight divided by the total weight of built/core
  parts, less the share of preparation that the log cannot hold (see the
  enchants and used measures below). Exact rational arithmetic reaches both thresholds before the displayed
  hundredths are floored. Scored part values and their relative weighting are
  unchanged. Configuring a utility measure automatically restores its role
  weight, even if that newly configured measure cannot yet produce a score.
- `scoring.json` has a required `core_parts` map: `dps: ["output"]`,
  `healer: ["output"]`, `tank: ["mechanics"]`. The loader requires exactly the
  known roles, nonempty lists of known part names, and no duplicate parts.
  **Core parts cannot be not built.** A fight missing a core measure drops
  out of the night's score (no weight, no points) but keeps its weight in the
  night's coverage at zero coverage. Only a core
  part unmeasured in every fight of the night role leaves the night unranked
  with `core part not measured: <part>` (below). Activity and peer-relative
  parts are not separately required; when absent they contribute neither
  points nor measured weight.
- The ranking role is the role held in the most boss fights, then the most
  fights overall among tied roles. With no boss fights, use all fights. Counts
  are not weighted by duration, outcome, coverage or score presence. A remaining
  tie is unranked with `role varies`. Only fights matching this night role enter
  its score, coverage and core/lone-tank guard; other roles keep per-fight
  evidence but cannot dilute or block the night. Within that role, a fight
  that measured parts but missed a core part drops out of the score (adds no
  weight or points) when another fight measured that part: the night's score
  comes from the core-measured fights alone, so a core-less fight never
  carries or dominates it. When every boss fight of the role dropped out this
  way (boss fights are counted, not weighed, so a dropped wipe at
  `wipe_weight: 0` counts), the core-measured trash makes up the whole score
  and the whole night table (the boss share is not
  kept as missing evidence for the score, which is never dropped); a night
  with no boss fight at all still keeps the boss share. The night's coverage
  stays honest: the core-less fight keeps its weight there at zero coverage,
  and ranking needs that coverage. For example a lone DPS whose output had no
  peer in the boss keeps his trash pull's score, but his coverage is the
  pull's trash share (about 0.04), so he is never ranked off one trash pull
  (`coverage below ranking minimum`). When no fight of the role measured a
  core part, the night keeps the score and coverage of every fight's measured
  parts and is unranked with `core part not measured: <part>`.
  Partial/unscored fights (nothing measured) keep their weight at zero
  coverage in both.
- **Lone tank (night level, raids only).** A player whose night role is tank
  is a lone tank when no OTHER player held a boss on the night, that is, held
  the tank role in one of the night's boss fights, acted in it and was alive
  in it, whatever that other player's night role (scoring 1.9.0). A pull on
  which he tanked the adds does not make him one (scoring 1.14.0). Trash pulls
  never count. A lone tank is unranked with `no second tank to compare with`,
  even above the coverage threshold, unless one of his tank rows had its
  output scored against an outside baseline cell (scoring 1.10.4 and later;
  such cells score boss kills only): he was measured against someone, so the
  coverage gate decides. On a two-tank night that guard never
  unranks a tank, whether he solo-tanked a trash pull or a boss. A boss pull a
  player tanked counts in his night score and parts whatever his night role
  (raids only; the night-role election is unchanged). **The 0.60 coverage
  floor still applies:** in a single-tanked boss his peer-relative parts
  (output, activity) have no peer; they are not applicable there and leave
  that pull's denominator (below), so that boss still lowers his night
  coverage, by less than a missing part would. Stock rules, two tanks and
  three DPS, no prep reports, the second tank absent from the last boss: 3
  bosses give 0.64, 5 give 0.67, 12 give 0.69 (all ranked); with prep reports
  5 bosses give 0.75. Dungeons, trash-only and unknown runs never get the
  lone-tank reason (one tank per dungeon by design); the run kind is the one
  segmentation assigned, not a fight's own admission.
- Reason order: `role varies`; then `not enough measured data` (no night
  score); then a core part missing all night; then `not enough measured data`
  for a raid night role whose boss pulls were all off-tank pulls (scoring
  1.10.2 and later: an off-tank pull carries no coverage weight and keeps its
  score weight, so such a night keeps its score but has no boss coverage); then the
  lone-tank reason; then `coverage below ranking minimum`. The officer page's night-by-part table
  averages the same fights the score uses. It shows a part as not built only
  when no counted fight measured it; a part not built in one fight shows the
  value another fight measured.

### Additive fields

| Location | Optional field | Meaning |
|---|---|---|
| `players[name]` | `excludedParts: string[]` | Sorted unique union of that player's fight exclusions. |
| `players[name].fights[id]` | `excludedParts: string[]` | Sorted unique part names excluded from this fight's denominator. |
| `players[name].night` | `unrankedReason: string` | Name-free reason when the raid night is not ranked. |

On a raid night both `excludedParts` lists use only the five base part names:
`output`, `activity`, `mechanics`, `utility`, `preparation`. `mana` is never
listed there (scoring 1.10.6). It is a nullable part on healer rows (scoring
1.10.5): `parts.mana` is `null` when it is not built, for example when the
officers switched off both dry recovery and wasted mana, and the player's Why
lines explain those switches.
Fields are omitted while the reader flag is off or their list/reason is empty. Parts themselves retain
`null` for both unavailable and not-built values; for the five base parts,
`excludedParts` distinguishes those states without pretending a missing part
has measured coverage.
`unrankedReason` is `core part not measured: <part>`,
`no second tank to compare with`, `role varies`, `coverage below ranking minimum`, or
`not enough measured data`. Ranked rows have no reason. Both opted-in writers
(night file and browse pack) refuse any other reason, and any reason on a
ranked row, before publication. The new fields do not change the closed flags
lists or admission.

Display **not built: utility** (or the named excluded parts) beside the score,
and **not measured** for a configured part with no usable evidence. The local
card and evidence tables do this. The site's own card/trends require a separate
projection/wording PR; do not infer exclusions for older stored files. Old
files keep their old coverage and omissions until explicitly re-scored.

## Identity and revision

A night file exists only when the night has at least one complete boss fight;
`nightId` derivation assumes >=1. Complete means a boss with both encounter lines
(`type: "boss"`, `partial: false`), including a **wipe**. Trash-only nights and
nights whose every boss is partial have no file. They still show locally, with
"no completed boss fight: not uploaded". Readers refuse files with no complete
boss fight, and also refuse `nightId` equal to SHA-256 of the empty string
(`e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`),
whatever the fights say. A cfg-listed raid with only trash also saves its local
officer page with this notice, while retaining the existing "Unlisted instance
run" label and unknown-run admission (no raid ranking or history). This
pre-first-use ruling keeps `formatVersion` at 1. A listed raid run whose
largest group is 1 to `raid_group_size_above` reads as unlisted for kind and
admission (no notice, no admitted fight, no night file); its local page title
still names the listed map. Trash with no size evidence (group 0) keeps the
listed reading. Listing never makes a small farm a raid night. The
kind is decided for the whole run, not per fight: once the run's largest group
is over the threshold and a boss with size evidence is admitted as a raid
fight, every fight of the run is admitted, so a smaller boss kill in it is
scored and ranked too (a zone-entered Molten Core run with a 5-player boss and
6-player trash publishes a night with 5 ranks). A boss pull with no size
evidence (reports 0, nobody acting) admits no raid.

| Field | Type | Meaning |
|---|---|---|
| `nightId` | string, 64 lowercase hex | SHA-256 of the sorted ids of complete boss fights joined by a newline (`\n`, no trailing newline). Trash pulls and partial fights are excluded. Says *which night*. |
| `contentHash` | string, 64 lowercase hex | SHA-256 of the file's bytes with the 64 characters of the `contentHash` value replaced by 64 zeros (`0`). Says *which scoring of it*. |

The file on disk is always canonical (next section), so a reader checks `contentHash` on the raw bytes
and never re-writes the file. On upload: same `nightId` and same `contentHash` changes nothing. Same `nightId` with a
different `contentHash` is a re-score: it replaces the stored result, returns an approved night to
"uploaded" and shows what changed (REQ-WEB-05). Two loggers who saw the same complete boss fights get the same boss ids and `nightId`, despite
clock drift, different trash and logger-only failed casts. A missing/partial boss changes `nightId`;
the site resolves overlapping nights. Phase 1 scores one source log; later merging is PLAN 6B.

A complete boss has both encounter lines. Its id is lowercase hex SHA-256 of these
newline-joined values (no trailing newline): `boss`, instance id, encounter id, difficulty id,
group size, end-line success, end-line fight length in milliseconds, then the distinct player
ids from its `COMBATANT_INFO` lines in ascending byte order. Numbers are decimal. No timestamp,
failed cast, or other logger-specific event enters this hash.

When complete boss fights in the same file have every input above equal, the
second and later in file order append one additional newline-separated value:
`repeat 2`, `repeat 3`, and so on. The first appends nothing, preserving existing
ids. The counter is file-local, crosses headers/run boundaries, and counts only
complete bosses. A different server fight length (even by one millisecond) is a
different input, not a repeat. `nightId` still hashes the sorted complete ids,
including repeats. Reading the same file twice gives the same ids; a file that
contains only the second pull necessarily gives it the original, unsuffixed id.
No timestamp is added to the hash.

Trash and partial fights have file-local ids: the preceding complete boss id (or `start`),
a colon, and the one-based position after it. They are not matched between logs. Missing
server numeric fields are `unknown`, never an invented zero. The normal complete boss
contract requires all these fields; a malformed decoder must report the missing field.

## Canonical form

The writer emits exactly this, and it is the only form the file has:

- UTF-8, no byte-order mark, no trailing newline. No whitespace between tokens.
- Object keys in ascending order of their UTF-8 bytes; arrays in the order given.
- Strings: the bytes as logged, no Unicode normalisation. Only `"` and `\` are escaped (as `\"` and
  `\\`), and control characters below U+0020 as `\u00xx` with lower-case hex. Everything else,
  including all non-ASCII, `<`, `>`, `&`, U+2028 and U+2029, is written raw.
- Integers: digits with an optional leading `-`, no leading zeros, no `-0`.
- Scores and coverage: the fixed decimals above (`87.0`, `0.75`). No exponent form anywhere.
- `true`, `false`, `null` in lower case.

Go's `encoding/json` does not produce this (it escapes U+2028, U+2029 and, by default, `<`, `>`, `&`,
and does not write `87.0`), so the writer is its own small one, with a test per rule.

## Top level

| Field | Type | Required | Meaning |
|---|---|---|---|
| `formatVersion` | integer | yes | `1`. |
| `kind` | string | yes | `raid`. |
| `nightId` | string | yes | See above. |
| `contentHash` | string | yes | See above. |
| `configVersion` | string | yes | Version of the scoring configuration used (REQ-PAR-07, REQ-SCO-10). |
| `nightMode` | string | no | Raid nights only, from scoring 1.10.5: `"killsOnly"` when officers score the night on boss kills alone (wipes and trash are not in the score). Absent otherwise. |
| `dataVersion` | string | optional | Shared item database release tag, present only when a measure read it; otherwise absent (4A row 18). |
| `sourceLog` | object | optional | `{sha256, bytes}` of the entire unchanged raw log, including lines outside runs. No path or PC identifier (4A row 19). |
| `gameBuild` | string or null | yes | Game build from the log header, as written; `null` if the log has none. |
| `raid` | object | yes | `{"name": string or null, "instanceId": integer or null}`: the last zone-change name the log wrote for this run's instance id. |
| `start` | time pair | yes | Start of the first fight. |
| `loggers` | array of strings | yes | Characters whose logs this file was built from, names as logged. |
| `fights` | array of fight | yes | In start order. |
| `players` | object: name → player | yes | One entry per roster member. Each entry stands alone, so the site can serve one raider's part without the rest. |
| `wipes` | array of wipe summary | yes | One per wiped boss fight; empty when there were none. |
| `assignments` | array of assignment | yes | Empty when none were set. |
| `softReserve` | | absent | Does not exist in format version 1. |

`raid.name` is the exact name from the last zone-change line the log wrote for
the run's instance id, without normalization. The game can write a placeholder
name and correct it a moment later with the same id, so a repeated zone line or
an accepted re-entry carrying a name replaces the earlier one; a zone line
without a name keeps it. A zone line for another instance id opens another run
and never renames this one. It is `null` only when no such line carries a name
(for example, the log begins inside the instance). Never substitute the
configured instance label. The app's night listing shows the configured label
instead; only for an instance id that is not configured does it show this name,
then `Unlisted instance <id>`. The engine retains this metadata without changing
run or fight admission.

`dataVersion` and `sourceLog` are optional additive fields: `formatVersion` remains 1.

**Dropped pulls (scoring 1.8.0, E4).** In a raid night, a boss wipe in which
fewer than `scoring.night.drop_wipe_observed_below` (0.5) of the players
present are observed (an active own action inside the pull: a cast, an attack, a direct heal, an interrupt or a dispel; an aura falling off, a resource tick or a periodic tick is source presence, not engagement) leaves the night: it adds
no player fight row, no weight and no coverage. There is no duration test (a
29 s pull everyone fought is kept, with `confidence.short_fight_weight`).
Kills, unknown outcomes and dungeon runs are never dropped; 0 switches the
rule off. The fight itself stays in `fights` (the night id is unchanged); its
roster entries carry no score for it. Each dropped pull is evidence, never
hidden: the local raid page lists it under **Not engaged** with its counts
(fight, duration, observed of present). The night file does not carry the
list yet (no new key; night bytes move only through the dropped pull's
missing fight rows).

**Wipe weight (scoring 1.8.0, E3).** `scoring.night.progress_rule` decides how
a boss wipe weighs. Under `tonight` (shipped) a wipe is a progress wipe and
weighs `kill_weight`, unless the same encounter on the same difficulty was
killed earlier in the same night: then it is a farm wipe and weighs
`farm_wipe_weight` (0.25). A player's farm wipes together weigh at most
`farm_wipe_cap` (0.2) of his total boss weight, the capped farm wipes
included; above that they are scaled down evenly. So one kill and two farm
wipes weigh 1, 1/8 and 1/8 (the farm wipes together are 0.25, a fifth of the
1.25 total), not 1/10 each. A player with only farm wipes keeps them at their weight. Under `off`
every wipe weighs `wipe_weight`, as before. There is no kill history across
nights yet: each night is judged on its own. From scoring 1.8.1, progress and
farm wipes apply to raid runs only, as E4 does: a dungeon or other non-raid run
weighs every boss wipe at `wipe_weight` and has no farm wipes (1.8.0 applied
them to every run). No night-file key is added; the
officer page's night-by-part table weighs fights the same way.

**Short pulls and coverage (scoring 1.8.0, E3 ruling).** A boss pull shorter
than `scoring.night.min_coverage_pull_ms` (10000, so 10 s) carries no coverage
weight: beside a counted boss pull, a very short pull a player was not
measured in cannot pull his night coverage under the ranking minimum. A
player whose only boss pulls are all shorter than that has no boss data to
rank on: he stays unranked, shown as `coverage below ranking minimum`. A
short pull keeps its score weight. A pull of exactly `min_coverage_pull_ms` counts; 0
switches the rule off. From scoring 1.8.1 the rule applies to raid runs only: a
dungeon or other non-raid run keeps every pull's coverage weight (1.8.0 applied
it to every run).

### Source and duplicate ordering (W1/W2 rulings)

When `sourceLog` is present it has exactly two required keys, and no others:

- `sha256`: a string of exactly 64 lowercase hexadecimal characters.
- `bytes`: an integer from 1 through 9007199254740991, written without a fraction or exponent.

An empty object or `null` is invalid. The writer includes it only when both the
whole unchanged raw log's hash and byte length are known; otherwise it is absent.

The site's "overall coverage" for duplicate ordering is the arithmetic mean of
`players[*].night.coverage` over every player entry in the file. Missing players
are not counted; no players means overall coverage 0. Compare exact integer
hundredths, not floats: for nonempty files compare `sumA * countB` with
`sumB * countA`; an empty file's mean is zero. Equal coverage leaves the earlier
upload first. This comparison needs no additional field in the night file.

Single/merged provenance and source-log count are **not** night-file fields and
must never be inferred from `loggers`. The site sets them from the upload route:
an officer session/device upload is `single`, count 1; only the worker route may
set `merged`, with the count of originals the site supplied (at least 2). The
night file carries only `sourceLog`, when known, and `loggers` for this purpose.

The parser retains each fight's raw byte range from its first line's `Offset` through
its last line's `Offset + Len`, including the final line ending. Those ranges are
local indexing metadata, not raw events added to the night file.

### Local segmentation report (not serialized)

`fights.Result` exposes per-source-file counters, separate from this per-run
night/dungeon format:

- `PlayerDeathsOutsideRuns` ("player deaths outside runs"): non-feign player
  death lines outside every returned run's inclusive `[StartMs, EndMs]`. They
  are out of scope: not reviewed and not scored.
- `PlayerDeathsInRunsWithoutFight`: non-feign player death lines inside a
  returned run's span but assigned to no fight. Expected zero; a nonzero count
  is a segmentation diagnostic, not a death cause or a score adjustment.

Both require a `Player-` destination GUID and `model.Event.IsDeath()`. Fight
membership includes its retained post-end tail. Run-span membership uses the
final boundaries, including accepted re-entry gaps; it does not change which
outside lines are excluded from fight events. These counters are available in
Build and streaming Read, including index-only reads. They are not copied into
`model.RaidNight`, `model.DungeonRun` or this JSON format; `formatVersion` stays 1.

## Fight

| Field | Type | Required | Meaning |
|---|---|---|---|
| `id` | string | yes | Complete-boss hash or file-local id, as above. |
| `type` | string | yes | `boss` (bounded by its two encounter lines) or `pull`. |
| `name` | string | yes | Encounter name for a boss, the main enemy's name as logged for a pull. |
| `encounterId` | integer or null | yes | From the encounter line; `null` for a pull. |
| `start` | time pair | yes | Fight start. |
| `durationMs` | integer or null | yes | Boss: the end line's server fight length, never timestamp subtraction; `null` without that value. Pull: local end minus start. The configurable post-end tail belongs to the fight's events, not its server duration. |
| `outcome` | string or null | yes | `kill` or `wipe` from the end line's success field; `null` for a pull or a fight without an end line. |
| `partial` | boolean | yes | The log starts or ends inside the fight. |

A boss fight is named by its encounter line. A pull is named after its first
NPC: the first named `Creature-` or `Vehicle-` unit in its lines, target before
source. A player, a `Pet-` unit, a unit a player controls (totems, guardians,
mind control) or owns, and a pet or guardian whose owner is unknown never name
a pull. Ownership is read from the whole run, including lines after the pull,
so a streamed and a one-pass read name it alike. A bare `nil` zone name counts
as no name. An empty fight name is written as `Encounter <id>` when an encounter id
exists, otherwise `Unnamed fight`; it is never `null`. Complete bosses must have an
encounter id, server duration and outcome, or the writer refuses publication.

## Player (`players[<name as logged>]`)

| Field | Type | Required | Meaning |
|---|---|---|---|
| `class` | string or null | yes | Class token as the game gives it, e.g. `WARRIOR`. |
| `flags` | array of flag | yes | Night-level warnings derived from counting fights: `uncalibratedSpec`, then `differentBuild`. No `newAt60` in phase 1; see Flags. |
| `night` | object | yes | `{"score": number or null, "coverage": number, "rank": integer or null}`. |
| `fights` | object: fight id → player fight | yes | Only fights the player took part in. |
| `deaths` | array of death | yes | This player's deaths, in time order. |

`rank` starts at 1 within the night, over non-provisional players with a night score. Equal scores share a rank
and the next rank is skipped (1, 1, 3). Rank compares the stored, rounded score, so the file and the
page cannot disagree.

**Raid-one provisional rule (scoring 1.3.0, schema 2).** Coverage is always the
measured number, never `null`; nothing measurable is `0.00`.

- Coverage at or above `confidence.min_coverage` (0.60): normal score and, in a
  raid, a rank only if the core/solo-tank guards below also pass. A provisional
  *part* does not by itself exclude a normal night.
- At or above `confidence.provisional_min_coverage` (0.15), but below 0.60:
  `score` is set and `rank` is null. Show "provisional, NN% measured" separately
  from ranked players. These players do not consume a rank position.
- Below 0.15, or with no scored fight: `score` and `rank` are null. A reader
  recognises "not enough data" by `score` being null. One exception: when a
  fight lacking a core part drops out of the score (above), the score
  threshold reads the core-measured fights, so such a night can keep its score
  with a lower coverage (`rank` null, `coverage below ranking minimum` in a
  raid).

The same coverage thresholds apply to each fight, which has no rank. Scores
are rounded half away from zero to the configured step inside `score`, not by
the writer. Eligibility compares exact, unrounded coverage with the exact
configured threshold at both levels; public coverage is rounded DOWN to whole
hundredths. Thus 14.73 stores 14 and has no score, 15.0 has a score, 59.90
stores 59 and has no rank, and 60.0 can rank. Dungeon scores never have ranks, including normal
scores. Index-only fights (empty `Events`), unknown runs, and players missing
from the fight's roles are unscored. A roster-only player with no event evidence
inside the scoring interval is unmeasured, not idle or a zero-valued peer. An
observed unsuccessful action may still yield a measured zero. Partial fights retain a `partialFight`
row but no score. Boss confidence/time basis uses the server `DurationMs`;
trash uses end minus start. Missing duration is not guessed from boss clocks.

Night means use kill/wipe weights, the short-fight multiplier, and fight
exact (not stored/floored) coverage. Night coverage averages exact coverage with kill/wipe/short weights
without applying coverage a second time. Boss and trash groups are combined
only within their configured shares. No history, spec comparison, assignment,
support-credit or readiness scoring is enabled by this phase-one scorer.

## Player fight (`players[<name>].fights[<fight id>]`)

| Field | Type | Required | Meaning |
|---|---|---|---|
| `specId` | string or null | yes | `<CLASS>.<spec>` for this fight: the class token as the game gives it, a dot, and the spec id from the spec list, e.g. `PALADIN.holy`. The 28 entries of the spec list are 28 distinct pairs (only 25 spec words are distinct: `protection`, `holy` and `restoration` occur under two classes). The same string names the profile file, `rules/raid/specs/PALADIN.holy.json`. `null` when the spec is unknown. |
| `role` | string or null | yes | `tank`, `healer` or `dps` in this fight. Since scoring 1.14.0 a player set up as a tank is `tank` on a raid boss pull whatever he held (`rules/raid/README.md`); with the off-tank flag he tanked the adds, and that pull counts once in the night. |
| `score` | number or null | yes | Fight score: the weighted sum of the measurable parts for the role (REQ-SCO-01, 02). |
| `coverage` | number | yes | Share of weight that was measurable; always a number (see "Not enough data"). |
| `flags` | array of flag | yes | Flags for this fight. |
| `parts` | object | yes | Five keys: `output`, `activity`, `mechanics` (mechanics and survival), `utility` (utility and support), `preparation`; a healer row adds a sixth, `mana` (scoring 1.10.5, healer mana management), which is always present and `null` when officers switched every mana signal off. Each is a part, or `null` when the part could not be measured. |

## Part

| Field | Type | Required | Meaning |
|---|---|---|---|
| `score` | number | yes | 0 to 100, one decimal. |
| `coverage` | number | yes | Share of the part's inner weight that was measurable. |
| `baseline` | string or null | yes | For `output` and `activity`: which baseline was used, `own` (the player's history on that boss and spec), `guild` (the guild's same-spec history on that boss) or `role` (the same role in this fight) (REQ-SCO-12). `null` for the other parts. |
| `provisional` | boolean | yes | Fewer baseline samples than the configured minimum. `false` for parts without a baseline. |
| `evidence` | evidence | yes | Why the part has this score. |

These existing file fields are carried directly by `model.Part` (model addendum 3),
not by reserved keys in `Evidence.Counts`:

- `Coverage int`: hundredths, 0 to 100 inclusive, rounded down from exact measured
  weight. Measured parts require 1..100; a part below one hundredth remains
  unmeasured rather than inventing upward-rounded coverage. The writer formats
  it as `0.00` to `1.00` without rounding again; for example, 75 becomes `0.75`.
- `Provisional bool`: fewer baseline samples than the configured minimum.
  It is `false` when not set, including parts without a baseline.
- `Baseline string`: exactly `"own"`, `"guild"`, `"role"` or `""`. The empty
  string means not set and is written as `null`.

The model's zero values (`0`, `false`, `""`) mean not set. Coverage has no separate
presence bit; `Tenths` remains the optional score that distinguishes an unmeasured
part from a measured score of zero. This is an additive in-memory model change,
not a new file field or a change to `formatVersion`.

**Publication guard.** `score.ValidatePart` refuses a measured part with coverage
outside 1..100, score tenths outside 0..1000, absent/blank evidence text or an
absent counts object, text over 200 characters, more than 20 evidence times, a
baseline outside `""`, `own`, `guild`, `role`, or an output/activity part with an
empty baseline. An empty counts object and zero evidence times are valid. `score.Validate` walks the complete result and
`Score` calls it before returning. The future app/writer boundary must retain
this check; the `result` package's model-only import boundary is unchanged.

### Exact night shares

The trash share is the minimum of `trash_share`, `max_trash_share` and
`1 - min_boss_share`, computed as authored decimal rationals, including the
complement. This is an accepted numeric correction, **not** output-preserving
for every valid configuration. With shares `.2/.2/.8`, tank mechanics weight
100, measured death coverage 75 and only one trash fight (offset zero, no prep),
night coverage is exactly 15: a provisional score of 100.0 is present, without a
rank. The former float complement produced coverage 14 and no score. The exact
cap is shared with the transient night-part summary; it must not be reverted
to binary-float subtraction for compatibility.

### Phase-one measures

Only same-role-in-this-fight baselines are available, never spec or history.
Output and activity need at least two eligible role peers and a positive
baseline. On a boss pull where less than 10% of the damage dealers' damage hit
the boss or a listed add (in full), only healers have an Output from this
comparison (scoring 1.14.0): they are rated by their healing. Hostile
`Creature-` and `Vehicle-` units both count in the total. A tank without tank talents has no public number and is
compared with our other tanks. Two peers give a provisional part; one gives no relative measure.
On a raid pull where the player is alive and no other player of his role is
alive and observed (scoring 1.9.0), an unmeasured output or activity part is
not applicable: it carries the evidence count `no_role_peer` = 1 and leaves
the fight's coverage denominator, like a part with no configured measure; it
is not a zero and not missing. A lone healer's output keeps its team half
(not peer-relative) and only the individual half leaves. An outside baseline
cell that scores the output (a kill) makes it applicable again. The card
shows one line per such pull, naming only those parts, for example `Output
and activity not scored: no other healer on this pull to compare with`. A
tank's card shows one line for all such boss pulls and the pulls he
off-tanked adds on (scoring 1.12.0): `Output and Activity not scored on 2
boss pulls: no fair tank number to compare with`.
Dungeons keep the earlier rule.
Encounter 3489 (scoring 1.10.3): the player who holds its melee unit 271308
scores as a tank, so he is not a dps peer. The other dps rows on that pull
compare without him: their output and activity peer count drops by one, which
can move the baseline and set the provisional flag, and a lone dps left gets
no relative output or activity (not applicable, as above). A pull where nobody
tanks 271308 keeps the 1.10.2 rows. `melee_units` adds nothing to the damage
target set, which is chosen first as before; on a pull where the caster's max
health is missing from the log, that unchanged rule can still pick 271308 as
the boss unit.
Activity against the same spec (scoring 1.11.0): with a Warcraft Logs file
that holds activity shares, a raid boss pull compares activity with the middle
player of the same spec on that boss. The part still says `baseline` `role`
with no `baselineEntries`; readers accept an outside label on output only. Its
evidence counts hold `spec_active_entries` (players behind the number),
`spec_active_pooled` (1 when it is the spec's number over all bosses, else
absent) and `spec_active_top_ppm` (the share worth 100 on this pull, in
millionths). `baseline_active_num` / `baseline_active_den` stay the share he
was compared with: the middle on a kill, the middle times the pull's level on
a wipe. `baseline_players` is absent on such a kill, because nobody of the raid
was used; on a wipe it counts the players the level came from. A part without
`spec_active_entries` was compared with the role median.
REQ-SCO-13 excludes profiles explicitly flagged `uncalibrated` from all Output
measures and output-peer baselines (including healer halves), not merely their
label. Other parts remain measurable. An unknown spec retains the phase-one
role fallback and `uncalibratedSpec` flag; it is not an explicitly flagged profile.
R6/R7 exchange model cause and owner constants, not file-format cause keys.
A roster entry with only incoming damage/healing/health evidence and no owned
source or caster action is unmeasured: no Output/Activity, no peer-baseline
membership and no rank. An observed failed action can still be a genuine zero.
DPS and tanks compare effective boss damage, plus since scoring 1.14.0 damage to
the encounter's listed adds at their weight, per millisecond of the whole pull
(scoring 1.8.0; before it, per millisecond alive) to the role median (all
hostile, unowned creatures for trash). Time dead counts as zero, also between a
death and a battle resurrection. Only landed swing amounts
count; overkill is clamped at zero before subtraction. Pets use `Fight.Owners`.
Healer output combines the team and individual halves: an unhealed death charges
only its classifier-produced `OwnerKind=healers` / full logged `Owners` members.
Scoring must not recompute survival or a healing team for ownership, including
post-end and same-millisecond death/resurrection lines. Authored shares become
exact decimal rationals before multiplication by 100; no float-scaled weights
feed part/fight/night coverage or scores. Individual credit is effective healing plus consumed absorbs (the shield's `Caster`) on players
at or below the cutoff in their preceding valid `InfoUnit` HP/HPMax sample.
Unknown health is not low health. The individual share is compared with an
equal share of the healing team's total. A lone healer retains the team half,
not an invented individual baseline. The configured unhealed output cap applies.

**Active time** is the union of completed cast intervals and the cooldown after
each completed cast (`gcd_energy_ms` for cast `PowerType` 3, else `gcd_ms`), plus
a `gcd_ms` interval after each melee swing (landed stream or melee miss) by the
player. Overlaps count once; intervals are clipped to time alive, with real
deaths and resurrections but no feign deaths. From scoring 1.8.0 the active
share divides by the whole pull, not by time alive, so time dead is idle time. A channel
counts up to its aura's own removal, at most to the caster's death; a death without one
is no end (scoring 1.12.0). Failed/incomplete casts, pet
uptime, auras and RANGE damage/miss events provide no activity. Shots already
have `SPELL_CAST_SUCCESS` lines. A zero role median is unmeasured, not a free 70.
A start older than the known spell cast time must not pair with a success. The
current model exposes no spell cast time, so the inclusive cap comes from
scoring 1.5.0 `activity_cast_cap_ms` (seed 10000 ms), not a code constant. A stale
success contributes only its cooldown. A melee miss requires spell ID zero,
empty spell name and distinct source/target; a spell-zero self miss is not a swing.

Mechanics measures owned deaths (50) and non-tank boss swings (20); avoidable
mechanics (30) remain unavailable. Only `OwnerKind=player` with the full logged
name in `Owners` permits a death charge. Unresolved, unhealed and after-wipe
causes are not charged here. The configured death penalty scales linearly from
full at the pull to half at the end. Non-tanks lose the configured penalty per
landed boss swing; scores floor at zero. Boss swings never apply to a tank: on
a raid run a tank's mechanics coverage counts deaths and avoidable only, their
weights scaled back to the full mechanics weight (scoring 1.9.0), so the score
does not move and only the coverage weight does. Utility counts interrupts and dispels
but has no measured score. Idle trash is visible through active/alive evidence;
no new flag is added to the closed format-version-1 flag list.

Preparation uses `MatchPrep(reports, names)`: full logged name first, then ASCII
lowercase only. Ambiguous folded names and unmatched reports score nobody and
are returned to the page. A report stamped after the fight's **true UTC end**
is never used for that fight, for either gear or stock. Convert the log's wall
end using the first event's east-of-UTC `OffsetH`; receipt stamps are not shifted.
For gear, choose the latest report stamped at or before that end (inclusive).
A same-stamp tie chooses the larger sender clock, then the bytewise greatest
full-report JSON as a stable key. Both chosen clocks are retained. There is no
earliest-of-night fallback: without an eligible report the two report
measures (stock, bag gear) are unmeasured, with no selected receipt clocks
and no stock credit or gear charge. The enchants and used measures do not need a
report: they read the player's first snapshot in the fight from the log. With
the shipped rules, a readable snapshot and no report, preparation is the
enchants score alone at a quarter of the part's coverage.
This deliberately prefers a missed observation over a false claim about a raider.
Stock (25) gives 50 points each for any readable report of potion/food stock
stamped at or before that end, not necessarily the chosen gear report. Flasks
and elixirs are evidence only. Bag gear (25) starts at 100 and loses the
configured 25 per distinct better-item slot, skipping `NotScored` slots. Unchecked
or unreadable gear is unmeasured; stock without an eligible readable report is
unmeasured. Empty eligible readable bags are a measured zero stock, not missing
data. Used consumables (25) are unmeasured unless the rules' cards tick a
requirement; the shipped rules tick none. Enchants (25) start at 100 and lose
the same 25 per required slot that is empty or has no permanent enchant: an
empty required slot counts as missing, exactly as an unenchanted item there. A slot's enchant
field is readable only as `()` or `(permanent,temporary,0)`: plain decimal ids of
at most six digits and a literal `0` last. Any other value in a required worn
slot, a gear list that is not the 19-entry layout, or no snapshot leaves the
enchants measure unmeasured, never zero. An unmeasured enchants measure also
costs the player no coverage, because the log does not hold what it would
need: its 25 leave the preparation denominator (stock and bag gear measured
then give 50 of 75, shown as 66), and the same quarter of preparation's role
weight leaves the fight's denominator (2.5 of a DPS's 10). The used measure
follows the same rule when the player's card ticks a requirement and the
snapshot is missing or lists no auras; with nothing ticked it is unconfigured
and keeps its weight. Fight points are
unchanged; only coverage moves. A night score can still shift: the night
weights each fight by its coverage, so in a night that mixes fights with and
without a gear snapshot the fights that no longer lose coverage count for
more. With no `missing_prep_item` penalty in the
rules, or no enchantable slot named in them, the measure is unconfigured and
keeps its weight. Stock and bag gear keep theirs when unmeasured, and so does
used when the player's card ticks nothing. A readable snapshot always measures
enchants (and used, when the card ticks a requirement and the aura list is not
empty), even with the required slots empty; only a missing or unreadable
snapshot is excluded. The part's coverage is the measured weight over the
weight left of the part's actual total, at most 100. No eligible report lowers coverage
in the same way as no report; it does not invent a zero preparation score.

The fixture-night coverage table under the 1.9.0 rules (one boss fight; with /
without readable stock and checked gear; no gear snapshot in the log, so the
enchants measure is unmeasured in both columns and out of the denominator).
`TestCorrectedCoverageTable` computes
every value and fails if this table differs:

<!-- coverage-table:start -->
| Night | With prep | Without prep |
|---|---|---|
| Two or more DPS | 0.90 | 0.84 |
| Two or more healers | 0.89 | 0.82 |
| Lone healer | 0.78 | 0.66 |
| Two or more tanks | 0.78 | 0.71 |
| Lone tank | 0.63 | 0.51 |
<!-- coverage-table:end -->

Measurable peer output and activity are prerequisites for the non-lone rows.
All rows floor coverage. Rows at or above 0.60 rank; the lone rows retain a
provisional night score without a rank.

## Evidence

| Field | Type | Required | Meaning |
|---|---|---|---|
| `text` | string for a part; string or null for a death | yes | For a part, one plain English sentence, at most 200 characters, e.g. "No cast for 38 seconds from 2:10 in the add phase." Death evidence writes `null` in phase 1; no sentence is composed. |
| `counts` | object: string → integer | yes | Short name to count, e.g. `{"interrupts": 3}`. May be empty, never null; death evidence writes `{}` in phase 1. |
| `atMs` | array of integers | yes | At most 20 times, milliseconds from the fight start. May be empty. |

### Score evidence count keys

Every role measure has `measured.<measure>` equal to 0 or 1. Only measured
measures have `points_tenths.<measure>`, an integer score times ten. The complete
measure names (and therefore the complete suffixes for both key families) are:

| Part / role | Availability key | Points key (only if measured) |
|---|---|---|
| Output DPS/tank | `measured.boss_damage` | `points_tenths.boss_damage` |
| Output healer | `measured.healer_team` | `points_tenths.healer_team` |
| Output healer | `measured.healer_individual` | `points_tenths.healer_individual` |
| Activity | `measured.active_time` | `points_tenths.active_time` |
| Mechanics | `measured.deaths` | `points_tenths.deaths` |
| Mechanics | `measured.avoidable` | `points_tenths.avoidable` |
| Mechanics non-tank only | `measured.boss_swings` | `points_tenths.boss_swings` |
| Preparation | `measured.stock` | `points_tenths.stock` |
| Preparation | `measured.bag_gear` | `points_tenths.bag_gear` |
| Preparation | `measured.used` | `points_tenths.used` |
| Preparation | `measured.enchants` | `points_tenths.enchants` |

Utility has no scored measure; its raw counts remain available. `avoidable` is
always unavailable in phase one. `used` is unavailable unless the rules' cards
tick a requirement; the shipped rules tick none, so its points key is absent.

All additional raw count keys are listed here. Missing keys mean unavailable,
not zero. Reserved part metadata is **not** hidden in these maps.

| Keys | Meaning |
|---|---|
| `enchant_slots_checked`, `enchant_slots_missing`, `enchant_missing.<slot>` | Scoring 1.7.0, preparation part. From the player's first gear snapshot in the fight: the slots that `enchants.json` requires an enchant on, how many are empty or have none, and one key with value 1 per such slot (`enchant_missing.head`). Written only when the check is measured. With no gear snapshot, an unknown gear-list layout or an unreadable enchant field the check is unmeasured and all of these are absent; it is never a zero. An empty required slot counts as missing. These are count keys, not a new object, because the first site reader refuses unknown keys but takes any integer count. |
| `prep_items_required`, `prep_items_met`, `prep_items_missing`, `prep_missing.<item>` | Preparation part, written only when `used` is measured: the requirements the player's card ticks that could be read at the pull, how many were met, how many were not, and one key with value 1 per unmet one (`prep_missing.flask`, `prep_missing.elixir`, `prep_missing.elixir_group.<group>`, `prep_missing.food`, `prep_missing.weapon_buff`). Integer count keys for the same reason as the enchant keys. |
| `boss_damage`, `alive_ms`, `fight_ms` | Effective boss damage (hostile creature damage in trash), time alive, and the pull's scored duration in milliseconds (`fight_ms`, scoring 1.8.0). From 1.8.0 divide `boss_damage` by `fight_ms` for the exact output rate (before it, by `alive_ms`). `fight_ms` first appears in 1.8.0 night files; whole-pull scoring and the 1.8.0 configVersion land together, so no 1.7.1 night carries `fight_ms`. |
| `add_damage`, `add_weight_num`, `add_weight_den` | Scoring 1.14.0, Output compared with our own raid on a boss with an add list: damage to listed adds in full (0 is written too; `boss_damage` holds the boss alone), and the weight it counts at as a fraction (1 and 2). The exact output rate is (`boss_damage` + `add_damage` × num / den) / `fight_ms`. Absent without a list and against a public number. |
| `active_ms` | Union duration, clipped to alive intervals; from scoring 1.8.0 divide by `fight_ms` for the active share (before it, by `alive_ms`). |
| `baseline_players` | Eligible same-role peer count; also the healer equal-share divisor. |
| `baseline_damage_num`, `baseline_damage_den` | Exact reduced fraction for role-median damage per millisecond of the pull (scoring 1.8.0; before it, per millisecond alive). Where `add_damage` is written it includes listed adds at their weight. May be recorded even when insufficient peers prevent measurement. |
| `baseline_active_num`, `baseline_active_den` | Exact reduced fraction for the role-median active share. |
| `low_health_effective`, `team_low_health_effective` | Player's low-health effective healing plus consumed absorbs, and the healers' total. From scoring 1.7.0 only rows up to the end of combat count (the fight's `ENCOUNTER_END` line, else its own end); the tail after it counts nothing. |
| `compared_absorbs_excluded` | External foreverlogs healer comparison only, and only once the absorb release switch (`score.AbsorbsReaderReady`) is on; absent before that: shield absorbs credited to this player as caster (pets folded) in the compared window, left **out** of `compared_total`; saturates at int64 maximum. |
| `unhealed_deaths` | Unhealed deaths whose R6 `OwnerKind=healers` and `Owners` include this full logged name; controls the team half and output cap. |
| `owned_deaths`, `unresolved_deaths` | Death charges owned by this player, and their unresolved deaths (evidence only). |
| `death_severity_num`, `death_severity_den` | Exact reduced sum of death severity, each `1 - elapsed / (2 * duration)` with elapsed clipped to the fight. Multiply by configured `owned_death` penalty. |
| `boss_swings_taken` | Landed swings from the fight's boss units on this player; no tank measure. |
| `interrupts`, `dispels` | Counts including actions credited through the fight's owner map; not scored. |
| `prep_stamped_s`, `prep_sender_clock_s` | Server receipt stamp and sender clock of the chosen gear report, in seconds. |
| `fight_end_utc_s` | Fight end used to select that report, in Unix seconds: subtract the first event's east-of-UTC `OffsetH` from the log's wall time before converting to seconds. Receipt stamps are never shifted. Present beside the two prep clocks when a report is selected. |
| `potion_count`, `food_count`, `flask_count`, `elixir_count` | Maximum summed bag count per category across readable reports stamped at/before this fight's true UTC end, not a sum of repeated reports. Only potion and food presence score. |
| `better_gear_slots`, `not_scored_slots` | Distinct penalized slots and distinct explicitly skipped slots in the chosen report. |

Per-measure `points_tenths` values are rounded for display only. Raw, clamped
measures retain exact fractions through inner weighting and round once at the
part score. Recompute from raw evidence and config, not the rounded display
points. Part coverage stays exact internally through fight and night weighting;
stored floors must not be fed back into those calculations. The healer cap is applied after combining
its measured halves. `atMs` contains up to 20 sorted relative owned-death times;
raw event records are never embedded. The pure scorer returns all part evidence,
including unavailable-measure markers, for the officer page before file formatting.

## Death

| Field | Type | Required | Meaning |
|---|---|---|---|
| `fightId` | string | yes | Fight the death happened in. |
| `atMs` | integer | yes | Milliseconds from the fight start. |
| `cause` | string | yes | `avoidable` (avoidable ability), `unhealed` (unhealed over time), `pulledAggro`, `tankLostBoss`, `unavoidable` (unavoidable or one-shot), `afterWipeCall` or `unresolved` (REQ-DTH-01). |
| `suggestedCause` | string or null | only when `cause` is `unresolved` | One of the six other causes, or `null`. Absent for any other cause. |
| `confidence` | string | yes | `high`, `medium` or `low`. |
| `ownerKind` | string | yes | `player`, `healers`, `nobody` or `undecided` (always `undecided` for `unresolved`). |
| `owners` | array of strings | yes | Names as logged: the one player for `player`; every healer charged for `healers`; empty for `nobody` and `undecided`. A name and a keyword never share a field. |
| `evidence` | evidence | yes | Phase 1: `text: null`, `counts: {}`, and the retained relative `atMs` (at most 20). Part/score evidence is unchanged. |

## R6 engine contract (phase 1)

`death.Review(fight, runEndMs, config)` returns `[]model.Death`, `[]model.Wipe`
an integer count of excluded real player deaths stamped **after** the final
run end, and an error. `runEndMs <= 0` is an error with no partial results,
including for index-only fights. It writes nothing. Callers pass
`fights.Run.EndMs`, not `Fight.EndMs`.
The latter is an encounter boundary: valid post-end tail deaths can exceed it.
A death at the run end is included. Excluded deaths are never silently dropped;
callers expose the count alongside their diagnostics. No model struct changes.
It reads selected `Fight.Events` plus the roster, roles, owners and boss units.
No events means no judgment, not zero observed deaths. Feign lines and pet deaths
never become player deaths or excluded-player counts. Pet damage is credited
through `Fight.Owners`, never by name. Callers select detail and omit wipe
summaries from dungeon files. `TestRunEndClockSpike` proves that identical Fight
inputs with final run ends 2100 and 60000 yield one and two reviewed deaths;
the first also reports one exclusion, without dropping the valid tail at 2050.

The model uses descriptive cause values; the result writer maps them without
inventing another cause:

| `model.Death.Cause` / nonempty suggestion | File value |
|---|---|
| `avoidable ability` | `avoidable` |
| `unhealed over time` | `unhealed` |
| `pulled aggro` | `pulledAggro` |
| `tank lost the boss` | `tankLostBoss` |
| `unavoidable or one-shot` | `unavoidable` |
| `after the wipe call` | `afterWipeCall` |
| `unresolved` (cause only) | `unresolved` |

The classifier follows DESIGN section 8 order, with the architect's phase-1
predicates. One confident match is `high`; multiple confident rules retain the
first cause with `medium`. No confident match is `unresolved` / `low` /
`undecided`. A sparse unhealed match suggests `unhealed over time` but charges
nobody; otherwise the suggestion is empty. Wipe-call decisions keep priority,
but a second actual match (for example avoidable) makes confidence `medium`.
An unresolved aggro fallback does not count as a second rule match.
Environmental deaths are terminal `unavoidable or one-shot`, or `unresolved`
when an enabled mechanic covers the environmental killing hit; they never
charge the healing team. An absent source alone is **unknown**, not environmental.
The environmental model shape from `logfmt` is no source, no spell id, no swing
stream and an environmental type in `SpellName` (falling, drowning, fatigue,
fire, lava or slime). Unknown types remain unresolved.

- Positional rules use the original `Fight.Events` order, never a timestamp
  sort: this death line, the previous real death, the last preceding boss
  swing and window membership all retain their original event indices. A
  backward clock step anywhere in the fight's log order (including unrelated
  events, before the window or after the death) makes every death in that
  fight `unresolved` / `low` / `undecided`, with empty owners and suggestion;
  no rule runs. Only returned death rows are sorted for presentation.
- The review window begins at death minus `death.window_ms` (inclusive), or
  just after the victim's previous real `UNIT_DIED` line, whichever is later.
  It ends at **this particular death line**, not the end of its millisecond.
  Later same-ms damage, healing, health and survival transitions cannot change
  that death. A resurrection is not the life boundary; feigns are not deaths.
  A health sample belongs to the victim only when `InfoUnit` is the victim and
  present `HPMax` is positive; unrelated destination/source health is not
  substituted. Samples may occur on any event family.
- Unhealed starts at the first victim damage **after** the latest sample at or
  above `full_health_fraction`, otherwise the first victim damage in the
  window. Equal timestamps retain event order. The span must reach
  `unhealed_min_ms`, have zero effective healing and consumed absorbs, and
  have a healer alive throughout. Fewer than `min_health_samples` gives only
  a suggestion. A match names the entire healing team alive at death, not
  one selected healer. Death/resurrection transitions determine survival;
  feign death does not.
- Killing damage is the last landed damage to the victim. A majority spell
  contributes **more than half** of window damage after removing nonnegative
  overkill; `-1` overkill does not add damage. Source-side swings are excluded
  from totals. Self-source debuffs remain eligible mechanic evidence, and
  death-time aura removal cannot erase a spell/role match.
- An avoidable match needs an enabled mechanic for this encounter, the
  killing or majority spell id, `avoidable`, and the victim's role. Empty
  `Roles` means all roles; `AffectedPlayers` and `ValidResponse` are display
  text only. Candidate/research entries cannot assign blame.
- Raid-wide candidates are non-swing damage from hostile creatures, not pets
  or guardians; an enabled avoidable mechanic excludes the spell regardless
  of its role list. Count distinct player targets of that spell from any
  creature inside the inclusive `raidwide_window_ms` interval on either side
  of the killing hit. Divide by players alive at interval start (victim
  included), never group size or pets. At least three must be hit and the
  share must reach `raidwide_share`. A simultaneous unhealed match makes this
  `medium`. One-shot damage must reach the victim's sampled maximum health
  inside `one_shot_window_ms` before death.
- Both aggro rules require a **known** non-tank role (`dps` or `healer`) and
  killing damage that is a landed swing by one of `BossUnits`. Missing or
  uncomputed roles do not prove non-tank status. The killing run starts at
  that boss unit's first landed/missed/dodged/parried swing on the victim
  inside the life-scoped window; source-side swing duplicates do not count.
- Pulled aggro requires the victim's first damage to that unit **in the fight**
  to precede every tank's first damage to it. The run must start at or after
  that damage and within `death.pulled_aggro_ms` (inclusive). The range check
  is isolated in `pulledAggroInRange`; no hardcoded lookback is supplied.
  A passive victim cannot be blamed. The no-living-tank alternative is removed;
  all tanks dead belongs to the configured wipe rule. A tank's earlier damage
  is not erased because that tank subsequently died.
- Lost boss requires an observed holder: the destination of this boss unit's
  last swing **before** the run in stable log order, including missed swings
  and an earlier same-ms line. That swing must be no older than `window_ms`
  before the run. Its destination must be a tank alive at run start, not at
  the killing hit. Only that tank can own the death. His last damage on that
  boss must precede the run by **more than** `lost_boss_gap_ms`; no damage counts
  as more. A damage event at the turn millisecond counts (unless after this
  death line). A tank's missed attacks do not refresh this damage-only clock;
  the architect's damage-event definition supersedes the earlier threat idea.
  Two tanks' hit times cannot choose the holder; a prior non-tank target or no
  recent target gives no match. Ambiguous boss-melee deaths remain `unresolved`,
  `undecided`, with **empty** suggestion and boss-swing evidence. R8 may label
  them "aggro: puller or tank"; this is not a new model/file enumeration.

`Death.TimeMs` and its `Evidence` times are absolute model milliseconds. The
writer subtracts `Fight.StartMs` for file times. Recap evidence retains the
last ten victim damage/heal/absorb times in the window; aggro evidence keeps
only the **most recent ten** landed boss swings on the victim. These references
point into selected events, not raw events in this file. Equal timestamps can
refer to multiple lines. `TestRecapBossKeepsRecentTen` pins twelve swings to the
last ten. [R6 evidence](R6-REVIEW-EVIDENCE.md) records the checks.
R8/result rendering and officer override/tagging remain separate lanes.

## Wipe summary (`wipes[]`)

| Field | Type | Required | Meaning |
|---|---|---|---|
| `fightId` | string | yes | The wiped boss fight. |
| `firstDeath` | object or null | yes | `{"player": name as logged, "atMs": integer, "cause": cause}`; `null` if nobody died before/on the end line or the fight's clock stepped backward. |
| `following` | array of objects | yes | Deaths inside the configured window after the first, same shape, in time order (REQ-DTH-06). |

The default wipe call is the first observed moment the configured dead share
is reached, or all members of a nonempty tank/healer role are dead when that
role toggle is enabled. A priest counts as dead here at his death line, not at
the hit that killed him: his spirit still heals, so the raid has not lost him
yet. His death itself is listed at the hit (scoring 1.14.0), once: a further hit
on him while he is dead adds none. Deaths strictly later than the call have no owner;
deaths at the call time are still reviewed normally. Resurrections before
that first moment affect the count; they do not retract an established call.
A summary is returned only for a boss with explicit failure (`Success = 0`),
not a kill, unknown outcome or trash. `model.Wipe.FirstDeath` is a zero-based
index into that fight's returned deaths; `-1` means no reliable first death:
none before/on the encounter end, or a backward clock step anywhere in the
fight's original log order. With a configured summary window, a clock-stepped
wipe retains its summary row with `FirstDeath = -1` and no `Following`; returned
deaths remain unresolved and presentation-sorted, not a trustworthy death order.
The result writer maps this to `firstDeath: null` and `following: []`. The officer
page must not name a first death or reconstruct following deaths from those
sorted rows. This reuses the existing empty-summary shape without a new field
or format version. On a clean clock (equal timestamps allowed), `Following`
excludes the first death and includes deaths at the inclusive
`summary_window_ms` edge. A null configured summary window is not replaced by a
guessed default.

## Assignment (`assignments[]`)

| Field | Type | Required | Meaning |
|---|---|---|---|
| `player` | string | yes | Name as logged. |
| `fightId` | string | yes | The fight it applies to. |
| `fromMs` | integer or null | yes | Start of the interval, from the fight start; `null` for the whole fight. |
| `toMs` | integer or null | yes | End of the interval; `null` for the whole fight. |
| `job` | string | yes | `offTank`, `kiter`, `interrupter` or `decurser` (decurser or dispeller) (DESIGN.md 7.5). |
| `result` | string or null | yes | For `kiter`: the officer's mark, `done` or `failed`; `null` until marked and for other jobs. |
| `setBy` | string | yes | The officer who set it, character name as in the app. |

## Flags

A closed list. A reader refuses a flag it does not know; adding one raises `formatVersion`.

| Flag | Where | Meaning |
|---|---|---|
| `lowConfidenceFight` | player fight | The fight lasted under 45 seconds. |
| `partialFight` | player fight | The fight is `partial`. |
| `uncalibratedSpec` | player, player fight | The spec has no calibrated output baseline (REQ-SCO-13). |
| `newAt60` | player | New at level 60. Never written or inferred in phase 1: nothing measures it. |
| `differentBuild` | player, player fight | The fight's game build differs from the baselines' (REQ-PAR-07). |

Night-level player flags are derived **only** from that player's per-fight flags.
`uncalibratedSpec` and `differentBuild` are present if at least one fight that
counts toward the player's night score carries the flag: any occurrence is a
warning. The writer reads the scorer's present fight score (`Tenths.Present`),
including a measured zero, rather than re-deciding admission or using night
rank/coverage as a gate. A flag only on a non-counting (unscored) fight is not
promoted. `lowConfidenceFight` and `partialFight` remain fight-level only.
Night flags follow the table order with no duplicates: in phase 1,
`uncalibratedSpec` before `differentBuild`.

## Dungeon file

Same structure and rules as the night file, with these differences. Its id (written in `nightId`) is
built the same way, from the run's sorted complete boss fight ids, excluding trash and partials.

| Field or rule | Dungeon file |
|---|---|
| File name | `dungeon-YYYYMMDD-<first 8 of the run's id>.json`, same date rule |
| `kind` | `dungeon` |
| `raid` | Absent; replaced by `instanceId` (integer) and `name` (string or null, with the same last-zone name rule as `raid.name`) |
| `partial` | Boolean at top level: the log starts mid-fight; an EOF/header cut affects the open fight, not this flag |
| Fight `type` | `boss` or `pull`, as in the night file |
| Player `night` | Replaced by `run`: `{"score": number or null, "coverage": number}`, no rank |
| `wipes`, `assignments` | Absent |

A dungeon without its required instance id is refused, not written with `null`
or an invented id. This does not change the nullable `raid.instanceId` rule.
