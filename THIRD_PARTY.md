# Third-party media and data

## Optional Forever Logs output baseline

The optional private median snapshot comes from [foreverlogs.gg](https://foreverlogs.gg).
Their terms require visible linked attribution and prohibit bulk redistribution.
No real snapshot is redistributed in this repository or embedded executable;
tests use invented values only. Authorized guild bundles may include a privately
supplied file. See [deployment, schema and reader contract](docs/FOREVER_BASELINE.md).
The card must show “Source: foreverlogs.gg, <date>” and the cell entry count.


## Raid talent-node identities

`rules/raid/talent-nodes.json` is an IDs-only derivation of Blizzard client data
from [wago.tools DB2 exports](https://wago.tools/db2), build `1.60.1.71139`.
TraitNode, TraitNodeGroup, TraitNodeGroupXTraitNode and SkillLineXTraitTree map
nodes to class trees and tabs; TraitNodeEntry, TraitDefinition, Talent and
TalentTab were used to cross-check tab identity. The supplied derivation is
recorded in the table; class tokens are uppercased to match spec-ids.json.
No client code, descriptions, icons or third-party site spell tables are copied.
The combat-log header does not establish this exact build: unknown nodes fail
closed. Per-node maximum ranks join TraitNodeXTraitNodeEntry to
TraitNodeEntry.MaxRanks from that same build; only node IDs and integer caps
are retained. Ranks outside 1..maxRanks or more than 51 total points (level 60)
fail closed. The 31-point threshold is policy, not a claim about calibration.


| Component | Author | Imported material | Licence / source |
|---|---|---|---|
| Keep or Toss: Forever 1.7.0 | Aquary | data tables only, no code; positive KEEP evidence in `addon/RelaxQuestPlanner/Core/CleanupUses.lua` | No licence file in the package; included under the owner's ruling. [Pinned package](https://www.curseforge.com/wow/addons/keep-or-toss-forever/files/9575258). |

Keep or Toss archive SHA-256: `03910d502a00f6912cb372f946873908ed7c9ed6f6261c5c645a49991a6fb33d`.
Each generated block names the data file, file hash and build. The archive,
verdict logic and English reason strings are not bundled. Regenerate/check with
`python -I -B tools/gen_cleanup_uses.py /path/KeepOrToss-1.7.0.zip --check`.

## Raid class-only cast identities

`rules/raid/class-spells.json` contains a conservative subset of class-exclusive
spell IDs observed as successful player casts in the permitted combat logs.
Each ID's class was checked against its linked public Wowhead Forever entry.
Only IDs, class tokens and source URLs are shipped, not spell descriptions or
player identities. Racials, item/profession spells, shared spells and unverified
custom ranks are excluded. This is not an exhaustive class spell catalogue.

## Relax Quest Planner runtime adapters

RQP reads installed QuestieDB and ForeverDungeonJournal at runtime only. No quest,
NPC, item or location records from either addon are shipped by the dungeon-chain
feature. The existing optional DungeonGuideForever adapter is unchanged.

The journal overlay reads `id`, `name`, `faction`, `classOnly`, `requires`, `pickup`,
`turnin`, `startsInDungeon`, `startItem`, `startObject`, `hideFromMainList`,
`requiredItem`, `requiredItems`, `profession`, `attunement`, `repeatable`,
`unavailable` and `unavailableRaces`, including entries already in QuestieDB.
It also reads runtime page membership and ordered chains (`choice`, `itemStep`);
existing level, prerequisite-detail and map-pin reads remain. Foreign fields are
validated and snapshotted under protected calls; an unsupported layout becomes
no journal. QuestieDB remains the prerequisite and exact NPC-position source.
Fixtures contain invented records, not donor extracts. No new data source is added.

## Travel supplication

- File: `addon/ForeverCoach/Media/Reactions/flight.mp3`
- Description: Travel supplication (dua al-safar), Saudia pre-take-off recording.
- Provenance: supplied by the owner on 2026-11-16.
- Source SHA-256: `9f9b9fa41300d060dfaa031c545932277fbad41d6900f72591c034640e40e02f`.
- Processing: whole clip, +3.6 dB gain; metadata stripped; MP3, 44.1 kHz stereo, 192 kbps. No cut, limiter or normalization.
- Licence: licence not established; included by the owner's ruling.

## Forever Logs Companion (timings and client observations only)

- Used in: `addon/RelaxRaid/Log.lua` (the combat-logging retry schedule).
- Author: FangYuanWoW. Version 0.2.3, MIT. Archive SHA-256:
  `8dfe737a4eefdd772474fa4e2c4a09690cfd75447957850fdcd3b7d00ef31cc1`
  ([CurseForge file 9536234](https://www.curseforge.com/wow/addons/forever-logs-companion/files/all)).
- Taken: the retry times 3, 6, 10, 15, 20 and 30 seconds, the 35-second trust of an accepted start, and
  the author's reports about the client (a start ignored for about 10 s after a loading screen, a lagging
  state read, a header line per repeated start). No code or text is copied.
