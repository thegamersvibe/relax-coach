# Optional Forever Logs output baseline (1.9.4)

DEC-41 / W-BASELINE Version 2 authorizes a private, dated per-boss/per-profile
median from [foreverlogs.gg](https://foreverlogs.gg). It supersedes the older
`specs.json` calibration note's “only observed runtime baselines” restriction
**only when a usable external cell is actually applied**. Profile identity
alone still does not establish calibration. No API key, weekly refresh or guild-history takeover is part of the app.
From 1.9.5 the app makes one network request for the baseline: at start, a PC
linked to the guild site asks the site for the shared copy, waits at most
5 seconds, and keeps it only if the same checks as for a local file accept it.
Up to 1.9.4 the app made no network request for it.

## Deployment and privacy

The public repository and executable contain **no real Statistics snapshot**.
The only checked-in example is
`desktop/internal/raid/cfg/testdata/baseline-forever-synthetic.json`; every value
is invented. Never place the real snapshot in a tracked path. The basename
`baseline-forever.json` is ignored, and the rule-copy generator excludes it.

Normal rules remain embedded and immutable. At startup the desktop optionally
loads exactly one file:

1. `RELAX_RAID_BASELINE_PATH`, if set (an explicit private file path), otherwise
2. the newer, by snapshot date, of the hosted copy (downloaded from the guild
   site by a linked app and kept as `baseline-forever.json` in
   `ForeverCoach/raid-baseline` under the user config folder) and `rules/raid/baseline-forever.json` next to
   `RelaxCoach.exe`, **not** relative to the current working directory. On the
   same date the hosted copy wins; an unusable hosted copy is ignored, and the
   file beside the exe is then loaded exactly as before.

Missing file means the previous scoring behavior. Other read errors or malformed
content refuse the configuration with `cfg.ErrForeverBaseline`, naming the file.
The first success/error is cached; replace the file and restart to change it.
The override cannot replace scoring, talent, encounter or other embedded rules.
The plain `cfg.Load`/`cfg.LoadFS` API also reads the optional basename at the
root of the selected rules directory/filesystem, and the raid worker's optional
private `eras/` folder there (`docs/raid/WORKER.md`, Dated baselines).

### Private guild bundle

```sh
python scripts/build_guild_bundle.py --exe dist/RelaxCoach.exe \
  --forever-baseline "$PRIVATE_FOREVER_SNAPSHOT"
```

The argument is optional and defaults to absent. Its source must be an existing
regular file **outside the repository**; symlinks are refused by the existing
bundle input checks. The builder copies only this file to
`rules/raid/baseline-forever.json` inside the private archive and includes its
size and SHA-256 in the manifest. A rebuild without the argument removes any
previous private payload from the generated package. It never copies a source
snapshot into `rules/raid/` or the embedded rules directory.

Use the supplied **manual** `Install-RelaxCoach.ps1` for this private archive.
It accepts only that exact new payload name, installs it beside the application,
and uses the existing backed-up, checksum-verified, rollback-aware file slot.
Installing an ordinary bundle leaves an already installed optional snapshot
alone. To disable it, remove that private file (and unset the path override)
and restart. The normal in-app addon updater's allowlist is deliberately
unchanged: it refuses the optional private archive; do not advertise that
archive to the public updater/release feed. Public builds omit the argument.
Native PowerShell installation/rollback still requires Windows acceptance.

## Snapshot schema and policy

The strict loader uses the existing duplicate-key, case-sensitive field,
required-shape, UTF-8 and Unicode-escape guards, not a permissive JSON reader.
Unknown fields at every depth, missing required fields, wrong scalar types,
invalid dates, negative medians/counts, unknown non-null profile IDs, mismatched
classes, duplicate mapped cells and unknown bosses are refused. One exception:
a cell whose profile is one of the five ids removed as gearing styles
(`PALADIN.shockadin`, `SHAMAN.enhancement_tank`, `MAGE.battlemage_frost`,
`MAGE.battlemage_fire`, `MAGE.battlemage_arcane`), with that id's class, loads
as an unmapped cell instead of being refused. Null profiles
and null encounter IDs explicitly mean no mapping. p75 is retained/validated
but does not affect scoring. Zero-median cells are valid data but unusable as a
divisor and fall back to role scoring.

The schema-1 manual export has `version` (`YYYY-MM-DD.N`), a `source` object,
`bosses`, and `cells`. Source records `name`, `url`, `fetchedUtc`, `how`, `filters`,
`terms`, and `unknown`; filters record phase, phaseName, location, difficulty,
bracket and damageMode. Boss records
hold bossId, name, kills and nullable encounterId. Cells hold bossId, metric,
class, spec, nullable profile, median, p75 and entries. The fixture is the exact
machine-readable example of a Forever Logs file.

**File provider (scoring 1.11.0).** The file-level `source` names one of two
providers, by exact name, URL and damage mode. The URL is the host alone or the
host followed by a `/` path. Any other combination is refused.

| `name` | `url` host | `damageMode` |
|---|---|---|
| `Forever Logs` | `https://foreverlogs.gg` | `standard` |
| `Warcraft Logs` | `https://forever.warcraftlogs.com` | `all-enemies` |

A Warcraft Logs file also needs at least one boss and one cell. Apps up to
1.9.19 accept only the Forever Logs row.

**Per-boss provider (1.9.8, stricter from scoring 1.11.0).** A boss record may
also carry `source`, the provider its cells come from: `foreverlogs` or
`warcraftlogs`. An absent key means `foreverlogs`. Any other value is refused,
in any letter case or spelling, and so is an empty string or null. There is no
per-cell `source`. The boss must match the file:

- In a Forever Logs file every boss is `foreverlogs` or has no `source`. A
  `warcraftlogs` boss is refused, because its numbers would be credited to the
  wrong provider.
- In a Warcraft Logs file every boss says `warcraftlogs`. A `foreverlogs` boss,
  or one without the key, is refused.

So one file never mixes providers. From 1.9.8 to 1.9.19 a Forever Logs file
could mark some bosses `warcraftlogs`; such a merged file is now refused. The
configured `min_entries` (a snapshot threshold is still refused), encounter
exclusions and the other boss and cell checks are the same for both providers;
only the activity shares below need a Warcraft Logs file. An app or worker older
than 1.9.8 refuses any file that uses the key.

**Raw export discrepancy:** the supplied manual export's `source.fetchedUtc`
is a date, not a timestamp, and it has no build. Optional top-level `date` must
be `YYYY-MM-DD` and equal that source date; if absent it is derived from the
validated source date. Optional `build` is `major.minor.patch.build`; absent
means unknown, never a guess from the log or talent catalogue. Explicit empty
or null values are refused. Both forms use the same strict loader.

`scoring.json.forever_baseline` holds the default `min_entries: 15` and
`excluded_encounters: [3063]`. The configuration alone owns the threshold; a
snapshot `min_entries` key, in any letter case, is refused with a named error, even if its value
matches or raises the configured minimum. Older rule sets without the policy still load when the
snapshot is absent; they refuse a supplied external snapshot until configured.

## Scoring

- Use the fight's resolved `Specs[playerID]`, never a night-wide consensus.
- Map encounter ID through `bosses`, then profile through `cells`.
- DPS and tank roles use `dps`; healers use `hps`.
- Output cells (`dps`, `hps`) apply only to confirmed boss kills. On wipes and
  unknown outcomes the output part keeps the role baseline, including short
  wipes. Activity cells also apply to raid boss wipes (Activity shares, below).
- A usable cell at the configured entry threshold replaces the **entire output
  part** with compared-per-second / cell median through the existing
  `ratio_points` curve and rounding. Healer output on this path is HPS, not the
  legacy low-health/team-share measure. Other parts/role inference are unchanged.
- A cell applies only to a measured output. Only that row clears
  `uncalibratedSpec`. The entry count is not a peer count.
- Unknown specs, null profiles (including Justicar and Gladiator), missing/thin
  cells, excluded combined encounter 3063, and Hyjal encounters absent from the
  snapshot retain the existing role method. Gyth/Rend are not split here.
- Partial/unobserved fights keep the existing unmeasured behavior. A tank can
  receive an external output measure without acquiring a peer-based night rank;
  the existing ranking/coverage rules remain unchanged.

The separate external comparison includes the opening event. For damage it
ends at the mapped boss's real death **line** (including the killing hit,
excluding later lines at the same timestamp), removes overkill, credits pets to
their player owner, excludes friendly targets, and counts standard damage to
adds as well as the boss. Healing removes overheal and never adds absorbs. From
scoring 1.7.0 healing ends when combat ends, never at a boss death: every heal
up to the fight's `ENCOUNTER_END` line (`score.HealingCreditEndMs`, a heal at
that exact time included), divided by the time from the fight start to that
line. The death search below applies to damage only. Only the landed swing
stream contributes. The search stays inside the fight's retained event lines
and accepts a death no later than one second after the timestamped
`ENCOUNTER_END` (inclusive); it also accepts deaths before that end. The server's
reported duration does not limit this search. The denominator is whole fight
length, not alive time. If there is no boss death in that window, the comparison
uses the logged duration for both the damage/healing window and denominator.
These rules do not change the existing role output, browsing totals or other
parts. Counting the opening event intentionally differs from Forever Logs.

Known limit (1.9.4): the death search matches the snapshot's boss id against
the dying creature's npc id. For encounter 3062 the snapshot's boss id (10311)
differs from the npc that dies in the log (9816), so that encounter always
falls back to the logged duration (about 42 ms in a 15.9 s kill). A per-boss npc
id map is planned for 1.9.5.

The score uses the exact rational median. The evidence holds a copy of it:
`baseline_median_num` over `baseline_median_den`. The copy is exact while both
are at most 2^53-1, the largest whole number the site reads. Past that it is
rounded to millionths (`baseline_median_den` 1000000), because the site refuses
a whole night over one larger count.

`compared_total` (the player's compared damage or healing) saturates: a sum
past int64 maximum stays at int64 maximum, sets
`compared_total_saturated` to 1, and scores from the saturated total instead of
wrapping. Only a crafted log can reach it.

With the absorb release switch on (`score.AbsorbsReaderReady`, passed to
`Night.IncludeAbsorbEvidence`), healer comparisons also record
`compared_absorbs_excluded`: the shield absorbs credited to the player as the
shield's caster (pets folded into owners) in the same window, which the
comparison leaves out of `compared_total` (their rule). It is evidence only and
saturates at int64 maximum. While the switch is off (the default, until the site
absorbs reader ships) the key is omitted, not written as 0, so night files and
their content hash stay byte-identical to the release before it. The role/peer healer
measure is unchanged and keeps crediting consumed absorbs to the caster
(`low_health_effective`).

## Night/pack reader contract

`model.Part.Baseline` carries `external:forever-logs:YYYY-MM-DD` when applied,
or `external:warcraft-logs:YYYY-MM-DD` for a cell whose boss names
`warcraftlogs` (the date is the snapshot's), otherwise the existing role value (unmeasured parts remain null). The new model
field is `BaselineEntries` (`model.Opt`); the JSON name is **`baselineEntries`**,
a positive integer present only for an applied external cell.

The existing night part `baseline` is always serialized. New night
`baselineEntries` is gated by **`result.Input.IncludeSpecs`**. Format-2 browse
fight player rows carry `outputBaseline` and optional `baselineEntries` behind
**`browse.Input.IncludeSpecs`**, the same gate as #95's spec fields. Both
inputs are set from the one production switch `result.SpecsReaderReady`, on
from 1.9.4. An unmeasured output stays null in the night file and has neither
`outputBaseline` nor `baselineEntries` on its browse player row. Format 1 and
flag-off browse output have no new fields. The coverage-detail fields have
their own gate, `IncludeCoverageDetail` (production switch
`result.CoverageDetailReady`); the baseline fields stay behind `IncludeSpecs`,
with no separate baseline flag.

A `warcraftlogs` cell is applied only with the release switch
`score.WarcraftLogsReaderReady` on (producers pass it to
`Night.IncludeWarcraftLogsBaseline`; `score.Score` leaves it off). It is on
from scoring 1.11.0, because the site's night reader accepts
`external:warcraft-logs:<date>` and shows that provider's attribution. With it
off, such a cell is not used at all: the row keeps the role method and the night file is
byte-identical to one scored without that boss in the snapshot. It is never
relabelled as foreverlogs.

The site reader/card lane must accept the dated baseline string and optional
count, then display **“Source: foreverlogs.gg, <date>”** with a visible link to
https://foreverlogs.gg and the entry count. Ship that reader before enabling the
new fields or distributing an enabled private snapshot. This repository does
not implement the site reader/UI.

## Activity shares (scoring 1.11.0)

A Warcraft Logs file may also hold cells with metric `activity` or
`activity_need`. Their median, p75 and the required `p90` are shares above 0
and at most 1, in rising order, and `pooled` is optional. They score the
activity part of raid boss pulls (`rules/raid/README.md`). A Forever Logs file
with such a cell is refused, and so is `p90` or `pooled` on a dps or hps cell.
An app that does not know these metrics refuses the whole file.

## Regression evidence

Tests cover the 15/14 boundary, configurable threshold, unknown/null specs,
missing cells/file, zero median, combined encounter exclusion, Hyjal fallback,
healer HPS, tank DPS, per-fight respec, row-local warning, N0 counting and
non-output invariance. Loader tests cover strict schema and detached snapshots;
runtime tests cover exe-relative/private-path selection and cached errors.
Night/pack tests cover attribution/count projection and reader gates. Existing
R10/night/browse goldens are not regenerated: they prove absent-file behavior
is byte-identical. Packaging tests use synthetic data outside their fixture
repository and exercise the real CLI. Real-log evidence stays private and is
reported only as counts, pseudonyms and score-delta ranges.
