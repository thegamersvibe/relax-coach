# Class and spec identity

The night-file format remains **1**. Existing `players[name].class` and
`players[name].fights[fightId].specId` fields now receive measured identity.
Previously stored nights are not rewritten and keep their old null values.

## Evidence

- Each fight uses only its own COMBATANT_INFO talents: (node, entry, rank).
  `talent-nodes.json` maps nodes to class trees and tabs for client build
  1.60.1.71139. A unique top tab with at least 31 points maps to CLASS.spec.
- An unknown node, multiple trees, duplicate nodes or invalid ranks invalidate
  the talent identity. A tie or fewer than 31 points leaves spec unknown but
  preserves a uniquely established class tree. Empty/no snapshots are unknown.
  Each rank must be 1..maxRanks for its node; totals above the level-60
  cap of 51 are rejected. `TalentRejectedSnapshots` counts nonempty member
  snapshots rejected by identity validation. No spec carries across fights.
- Class evidence order: that fight's talents, matched readable prep class, then
  successful class-only casts across the complete run, including between pulls.
  At least two cast classes give unknown unless higher-priority evidence exists.
  Prep uses the newest readable report in the existing matched night window;
  conflicting reports at the same timestamp are not authoritative.
- `ClassAmbiguousPlayers` counts participating players with two or more cast
  classes once per run. `ClassDisagreements` counts player-fights with a selected
  class contradicted by another source, once per player-fight, not per cast.
  It also counts one cross-fight talent-class contradiction per player.
  These counters are retained on the engine run / desktop diagnostic model.
  Night class prefers talents from any fight, then prep, then casts.
  Lower-priority contradictions never erase stronger evidence. Conflicting
  talent classes remain unknown, regardless of boss/pull status or fight order.
- Spec never sets a role by itself. A known fight spec only gates the measured
  tank rule (rules/raid/README.md): a known spec outside `specs.json`
  `tank_capable` (one that can never tank) is never a measured tank, a
  tank-capable spec (every warrior spec, protection paladin, enhancement
  shaman, feral druid) is left to the 20% melee share (raid runs only; other
  runs keep the landed-swing rule), an unknown spec lets the share decide only
  for a class with a tank-capable spec (warrior, paladin, shaman, druid; an
  unknown class never), and a primary-tank spec
  lets a measured trash tank keep tank over a non-tank night role (raid runs
  only; non-raid runs keep measured trash roles). That trash
  branch is inert until the log carries talent snapshots on trash pulls: they
  are written only at boss encounter start, so trash spec is always unknown and
  the night role decides. Profile `uncalibrated` still controls
  output eligibility for unsupported archetypes; it is not evidence of an
  applied baseline.
  `uncalibratedSpec` means no spec+boss baseline was applied to that score row.
  Every scored row retains the warning here. The private `partResult`
  `specBaselineApplied` seam is reserved for a later baseline lane: only an
  actually used external cell with at least 15 entries may set it.
  Apart from that tank gate, identity changes no score, part or night value.

## Reader-first format-2 browse extension

Site main was inspected read-only at
`499355f3e4469b38c705b15120804de43b05718c`. Its
`src/lib/companion/browsePack.ts` strict schemas **reject** these additions:

| Target (format 2 only) | Field | Required reader shape |
| --- | --- | --- |
| BrowseNightSchema.players[] | `specs` | optional array of NIGHT_SPEC_IDS; distinct, first occurrence in night-file fight order; empty allowed |
| BrowseFightSchema.players[] | `spec` | optional nullable NIGHT_SPEC_IDS; null for unknown and the unowned-pet row |

The site reader must ship first, accepting absence for existing stored format-2
packs. Format 1 must continue to reject the new fields. Existing browse player
`spec` (single consensus or null) remains for compatibility.

That rule covers the two spec fields above only. The coverage keys are a
separate switch (`browse.Input.IncludeCoverageDetail`, set from
`result.CoverageDetailReady`) and are written in both formats: a night player
in a format-1 or format-2 `browse.json.gz` may carry `excludedParts` and
`unrankedReason`. Browse fight parts carry neither.

The writer is implemented behind explicit `browse.Input.IncludeSpecs`, default
false, and the format-2 seam shared by Encode and Registry.Encode. From 1.9.4
every production night and pack writer sets it from `result.SpecsReaderReady`.
Format 1 ignores it byte-for-byte. Enabling format 2 alone is not proof that
the reader supports these identity fields; the switch is.
The existing site schema mirror is unchanged; opted-in fields are separately
validated against the same spec enum before compression and size checks.
No site files, storage schema or migrations are changed here.

## Out of scope: talent-only spell fallback (12a)

The additional same-build derivation supplies per-node maximum ranks used
above. Spell fallback is **not implemented in this lane**; the spell joins
and rank chains are not copied here. Fights without talent evidence retain
unknown spec even when class is known.
