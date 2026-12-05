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
  No build or spec is carried forward across fights.
- Class evidence order: that fight's talents, matched readable prep class, then
  successful class-only casts across the complete run, including between pulls.
  At least two cast classes give unknown unless higher-priority evidence exists.
  Prep uses the newest readable report in the existing matched night window;
  conflicting reports at the same timestamp are not authoritative.
- `ClassAmbiguousPlayers` counts participating players with two or more cast
  classes once per run. `ClassDisagreements` counts player-fights with a selected
  class contradicted by another source, once per player-fight, not per cast.
  Both are retained on the engine run / desktop diagnostic model. Night class
  is null if known per-fight classes disagree, rather than choosing the last.
- Spec never sets role. Role inference and profile calibration are unchanged.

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

The writer is implemented behind explicit `browse.Input.IncludeSpecs`, default
false, and the format-2 seam shared by Encode and Registry.Encode. No production
caller enables it. Format 1 ignores it byte-for-byte. Thus current uploads do
not contain new strict-schema keys, even when extras are registered. Enabling
format 2 alone is not proof that the reader supports these identity fields.
The existing site schema mirror is unchanged; opted-in fields are separately
validated against the same spec enum before compression and size checks.
No site files, storage schema or migrations are changed here.

## Blocked sub-item: talent-only spell fallback (12a)

The supplied derivation contains node-to-tree/tab IDs only. It does not contain
TraitNodeEntry/TraitDefinition spell joins or grant/rank relationships that can
prove a spell is granted by only one tab. The fallback is **not implemented**;
no IDs are inferred from spell names or third-party signatures. It needs the
same-build source exports and exclusive grant/rank mapping before the one-tab,
two-tab and no-tab cases can be implemented and verified. Until then, fights
without talent evidence have unknown spec even when class is known.
