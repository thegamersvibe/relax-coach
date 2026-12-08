# COMBATANT_INFO: WoW Forever 1.60.1 field map

## Scope and evidence

This is step one: a read-only structural census and a test of the existing decoder,
not a gear panel, stat-name implementation or decoder change. The source baseline
is `bf1bdb0`. Both inspected log headers declare client build `1.60.1`.

Only positions, shapes and aggregate counts appear here. No original line, actor
identity, equipment value, talent value or local input path is reproduced. Exact
private numeric minima/maxima are deliberately withheld: the range information
below is **digit-count and collection-length ranges**, not private scalar values.
The Go test uses independently invented **SYNTHETIC** scalar values and identifiers;
it preserves only the measured collection shapes. There are no example log lines
in this document.

Evidence keys used throughout:

- **E0 — measured structure:** the two authorized originals, read in place, with
  bracket/quote-aware parsing; the original inputs remained unchanged.
- **E1 — existing numeric/identity reader:**
  [`combatant`](../../desktop/internal/raid/logfmt/structure.go), lines 52–83:
  player identity, 24 unnamed numeric cells and three-integer talent tuples.
- **E2 — existing gear reader/model:** the same file, lines 84–98, and
  [`GearSlot`](../../desktop/internal/raid/model/model.go), lines 197–201:
  item ID, item level and three opaque extra fields in each five-member tuple.
- **E3 — existing aura reader/model:** `structure.go`, lines 99–109, and
  [`Aura`](../../desktop/internal/raid/model/model.go), lines 203–207:
  caster identity, spell ID and stacks, repeated in a flat list.
- **E4 — field boundaries:**
  [`split`](../../desktop/internal/raid/logfmt/fields.go), lines 5–52, and
  [`formats`](../../desktop/internal/raid/logfmt/layouts.go), line 35: nested
  commas are not top-level separators; the accepted top-level width is 34.
- **E5 — synthetic pin:**
  [`TestCombatantFieldMapSyntheticWidths`](../../desktop/internal/raid/logfmt/combatant_fieldmap_test.go)
  asserts every existing typed field and all retained raw fields without using
  the combatant fixture writer to construct the payload.

**MAPPED** means an existing typed decoder meaning plus a compatible measured
shape, not independent in-game confirmation. **UNMAPPED** means the semantic
meaning is not established, or a flat position has more than one nested address.
Being decoded or retained raw does not make an unnamed stat, talent member or
extra field semantically mapped. No Retail/Era layout is treated as proof for
Forever. Suggested meanings below are explicitly **UNVERIFIED**.

## Census and the counting correction

| Input | Lines | Headers | Advanced-header flag | COMBATANT_INFO records |
|---|---:|---:|---|---:|
| A | 86,170 | 1 | enabled | 50 |
| B | 180,813 | 1 | disabled | 0 |

The previous probe counted comma tokens without respecting nested brackets and
reported only its three most frequent widths. Those were **195, 199 and 204**,
not the full observed range. The complete census has **nine flat widths** and
**13 collection-shape variants**. **Every one of the 50 records has 34 top-level
fields**, including the event token (33 payload fields). These are not nine
versions of the top-level protocol. Empty collections and changing talent,
gear-extra and aura list lengths explain the flat-width differences.

The absence of snapshots in B is observed; two logs do not prove that toggling
one header flag alone causes every snapshot difference. B cannot supply a field
map and must not be interpreted as a player with empty gear or zero stats.

All positions in this document are **zero-based**, exclude the timestamp and
include the event token at position 0. `f[n]` is a bracket-aware top-level field;
`p` is a flat comma-token position. They agree only before the first collection.
Never index a combatant using `p`, or select its nested layout by flat width.

### Per-width coverage

The following counts classify **flat positions**, not observations or players.
A position is MAPPED only if it has one nested address across all records of that
width and that address has a typed meaning. A union of possible addresses is
UNMAPPED even when some alternatives individually have typed meanings. Therefore
195 and 199 have fewer stable mapped flat positions than a single shape would.
The exhaustive tables later include every `p`, with no elided positions.

| Flat width | Records | MAPPED positions | UNMAPPED positions | Positions with multiple nested addresses |
|---:|---:|---:|---:|---:|
| 189 | 4 | 43 | 146 | 0 |
| 194 | 5 | 46 | 148 | 0 |
| 195 | 11 | 12 | 183 | 83 |
| 199 | 10 | 2 | 197 | 115 |
| 201 | 5 | 52 | 149 | 0 |
| 202 | 3 | 49 | 153 | 0 |
| 204 | 5 | 52 | 152 | 0 |
| 206 | 5 | 46 | 160 | 0 |
| 208 | 2 | 2 | 206 | 133 |

## Stable top-level map (all nine flat widths)

The shapes are measured across all 50 records. `iNd` means a nonnegative decimal
integer of N digits; `iN–Md` is a digit-count range. A digit count is not a value.
No floating-point, nil or malformed token was observed in these snapshots.
`player-id` and `unit-id` are redacted identity shapes, not literal identifiers.
The top-level breakdown is 5 MAPPED containers/fields and 29 UNMAPPED fields;
that count is distinct relative to the finer flat-position counts above.

| f position | Shape / count range | Current decoder reads | Proposed meaning and status |
|---:|---|---|---|
| 0 | event token; 50 occurrences | event dispatch | **MAPPED** — event kind (E4) |
| 1 | player-id; 50 occurrences | `Combatant.PlayerID` | **MAPPED** — snapshot subject (E1) |
| 2 | i1d; 50 occurrences | `Stats[0]` (`S0`) | **UNMAPPED** — Faction? The fixture writer calls this faction, but the observed invariant alone cannot confirm it. UNVERIFIED (E0/E1). |
| 3 | i2–3d; 50 occurrences | `Stats[1]` (`S1`) | **UNMAPPED** — Strength? UNVERIFIED (E0/E1). |
| 4 | i2–3d; 50 occurrences | `Stats[2]` (`S2`) | **UNMAPPED** — Agility? UNVERIFIED (E0/E1). |
| 5 | i3d; 50 occurrences | `Stats[3]` (`S3`) | **UNMAPPED** — Stamina? UNVERIFIED (E0/E1). |
| 6 | i2–3d; 50 occurrences | `Stats[4]` (`S4`) | **UNMAPPED** — Intellect? UNVERIFIED (E0/E1). |
| 7 | i2–3d; 50 occurrences | `Stats[5]` (`S5`) | **UNMAPPED** — Spirit? UNVERIFIED (E0/E1). |
| 8 | i1–2d; 50 occurrences | `Stats[6]` (`S6`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 9 | i1–2d; 50 occurrences | `Stats[7]` (`S7`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 10 | i1d; 50 occurrences | `Stats[8]` (`S8`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 11 | i1–2d; 50 occurrences | `Stats[9]` (`S9`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 12 | i1–2d; 50 occurrences | `Stats[10]` (`S10`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 13 | i1–2d; 50 occurrences | `Stats[11]` (`S11`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 14 | i1d; 50 occurrences | `Stats[12]` (`S12`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 15 | i1d; 50 occurrences | `Stats[13]` (`S13`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 16 | i1d; 50 occurrences | `Stats[14]` (`S14`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 17 | i1d; 50 occurrences | `Stats[15]` (`S15`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 18 | i1d; 50 occurrences | `Stats[16]` (`S16`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 19 | i1d; 50 occurrences | `Stats[17]` (`S17`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 20 | i1d; 50 occurrences | `Stats[18]` (`S18`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 21 | i1d; 50 occurrences | `Stats[19]` (`S19`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 22 | i1d; 50 occurrences | `Stats[20]` (`S20`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 23 | i1d; 50 occurrences | `Stats[21]` (`S21`) | **UNMAPPED** — Unclassified numeric stat; no specific stat label established. UNVERIFIED (E0/E1). |
| 24 | i3–4d; 50 occurrences | `Stats[22]` (`S22`) | **UNMAPPED** — Armor? The larger numeric shape and within-subject variation are consistent, not proof. UNVERIFIED (E0/E1). |
| 25 | i4d; 50 occurrences | `Stats[23]` (`S23`) | **UNMAPPED** — Class/spec discriminator? Stable within each subject in this sample; 7 distinct values, not a class/spec lookup. UNVERIFIED (E0/E1). |
| 26 | list of 15–21 three-integer tuples | `Talents[k][0:3]` | **MAPPED** container (E1); all three member meanings **UNMAPPED** |
| 27 | tuple of 4 integers, each i1d | `Raw[27]` only | **UNMAPPED** — auxiliary tuple; PvP-related interpretation is not established |
| 28 | list of 19 five-member tuples | `Gear[k]` | **MAPPED** container (E2); nested extras and game-slot numbering remain **UNMAPPED** |
| 29 | list of 0–24 scalar members, in groups of 3 | `Auras[k]` | **MAPPED** — 0–8 caster/spell/stack triples (E3); empty list is present-empty, not missing |
| 30 | i1d; 50 occurrences | `Raw[30]` only | **UNMAPPED** — trailing scalar |
| 31 | i1d; 50 occurrences | `Raw[31]` only | **UNMAPPED** — trailing scalar |
| 32 | i1d; 50 occurrences | `Raw[32]` only | **UNMAPPED** — trailing scalar |
| 33 | i1d; 50 occurrences | `Raw[33]` only | **UNMAPPED** — trailing scalar |

The five suggested primary-stat names are a positional hypothesis only: the
24-cell numeric block has no stat names in the current decoder, and no independent
in-game comparison has been supplied. Positions 8–23 must not reuse labels of
a superficially similar Retail or Classic layout. Exact numeric ranges are not
published, and a constant value is not evidence for a named stat or an absent stat.

## Nested map and compact address legend

In the exhaustive tables, all ordinals (`k`, `j`) are zero-based positions within
the recorded list, **not confirmed game equipment-slot numbers or talent-tree
numbers**. The table below gives the proposed meaning, decoder destination,
shape/count range and evidence for every compact address. Each full flat table
inherits these definitions. A slash between addresses lists alternatives; it
never means join or assume the first alternative.

| Address | Nested field / current read | Observed shape and aggregate counts | Proposed meaning / status |
|---|---|---|---|
| `event` | `f[0]`, dispatch | event token; 50 | **MAPPED** — event kind (E4) |
| `PlayerID` | `f[1]` | player-id; 50 | **MAPPED** — snapshot subject (E1) |
| `S0` … `S23` | `f[2]` … `f[25]` → `Stats[0:24]` | integers; 24 cells per record | **UNMAPPED** — per-position hypotheses above; stored, not named (E1) |
| `Tk.0` | `f[26][k][0]` → `Talents[k][0]` | i6d; 942 cells | **UNMAPPED** — talent-record ID? UNVERIFIED (E0/E1) |
| `Tk.1` | `f[26][k][1]` → `Talents[k][1]` | i6d; 942 cells | **UNMAPPED** — spell/rank ID? UNVERIFIED (E0/E1) |
| `Tk.2` | `f[26][k][2]` → `Talents[k][2]` | i1d; 942 cells | **UNMAPPED** — rank/points? UNVERIFIED (E0/E1) |
| `R27.j` | `f[27][j]`, j = 0–3; raw only | four integers, each i1d, per record | **UNMAPPED** — auxiliary tuple (E0) |
| `Gk.id` | `f[28][k][0]` → `Gear[k].ItemID` | i1–6d; 950 cells | **MAPPED** — item ID (E2); no item-name lookup |
| `Gk.level` | `f[28][k][1]` → `Gear[k].ItemLevel` | i1–2d; 950 cells | **MAPPED** — item level (E2); tooltip comparison still pending |
| `Gk.extra0` / `.j` | `f[28][k][2]` → `Gear[k].Extra[0]`, opaque | 810 empty tuples; 140 three-integer tuples; members i1–4d | **UNMAPPED** — enchant-related tuple? UNVERIFIED; no member identified as permanent or temporary enchant |
| `Gk.extra1` / `.0` | `f[28][k][3]` → `Gear[k].Extra[1]`, opaque | 915 empty tuples; 35 one-integer tuples, i5d | **UNMAPPED** — auxiliary item data; gem/bonus interpretation unverified |
| `Gk.extra2` | `f[28][k][4]` → `Gear[k].Extra[2]`, opaque | 950 empty tuples | **UNMAPPED** — empty opaque item data, not a proven zero enchant |
| `Ak.caster` | `f[29][3*k]` → `Auras[k].CasterID` | 117 player-id and 7 non-player unit-id cells | **MAPPED** — aura caster (E3); not necessarily the snapshot subject |
| `Ak.spell` | `f[29][3*k+1]` → `Auras[k].SpellID` | i2–7d; 124 cells | **MAPPED** — aura spell ID (E3); no spell-name lookup |
| `Ak.stacks` | `f[29][3*k+2]` → `Auras[k].Stacks` | i1d; 124 cells | **MAPPED** — stacks (E3), not a duration |
| `A.empty` | `f[29]` → empty `Auras` | empty list; 10 records | **MAPPED** — present-empty aura list (E3) |
| `R30` … `R33` | `f[30]` … `f[33]`; raw only | four integers, each i1d, per record | **UNMAPPED** — trailing scalars |

There are **942 talent tuples**, not three talent-tree point totals. The step-one
contract does not establish a transformation to `[tab, points]`. Gear has **950
item tuples** (19 per snapshot), but the raw ordinal-to-equipped-slot convention
has not been confirmed in game. The three extras stay opaque strings, including
the difference between an empty tuple and a one-member tuple. Do not interpret any
of them as `enchant`, `tempEnchant`, gem or bonus fields on this evidence alone.

## Collection-shape variants

Variant letters are deterministic shape labels, not player aliases. The two gear
columns list only tuple **ordinals** with a three-member `extra0` or one-member
`extra1`. All other extras are empty tuples; `extra2` is always empty. These are
positions/counts only, never original item or enchant values. This inventory also
explains why the synthetic test has more cases than flat widths.

| Variant | Records | Talent tuples | Aura triples | Gear ordinals with extra0 length 3 | Gear ordinals with extra1 length 1 |
|---|---:|---:|---:|---|---|
| 189a | 4 | 19 | 1 | none | 8 |
| 194a | 5 | 19 | 2 | 6 | 0, 7, 14, 15 |
| 195a | 5 | 19 | 0 | 4, 7, 9, 15 | 2 |
| 195b | 5 | 19 | 3 | none | none |
| 195c | 1 | 19 | 3 | none | 8 |
| 199a | 5 | 18 | 4 | 4, 9 | 15 |
| 199b | 5 | 21 | 0 | 4, 6, 9 | none |
| 201a | 5 | 18 | 4 | 4, 8, 15 | none |
| 202a | 3 | 18 | 3 | 4, 6, 7, 9, 17 | none |
| 204a | 5 | 19 | 4 | 4, 7, 15 | none |
| 206a | 5 | 19 | 2 | 4, 6, 7, 8, 9, 15, 16 | none |
| 208a | 1 | 15 | 8 | 4, 6, 7, 9, 17 | none |
| 208b | 1 | 18 | 5 | 4, 6, 7, 9, 17 | none |

## Exhaustive flat-token maps

Each row covers exactly one flat position for the selected width. Shape suffixes
and prefixes retain the observed bracket structure, but replace the actual value
with its type/digit count. `×N` is the number of records having that shape at this
position; shape counts in each row sum to that section's record count. Empty
collections retain their surrounding delimiters. Address alternatives are unions
across the section, not an ordered pairing with the shape alternatives. Use the
nested reader, not these aggregate flat positions, to decode an individual line.

The **current reader** is explicit in each address: `S`, `T`, `G` and `A` identify
model fields; `R` is raw-only retention. Thus an UNMAPPED row may still be read
and round-trip correctly. The meaning/status of a single address is in the legend;
a multiple-address row is additionally UNMAPPED as a flat positional lookup.

### Flat width 189

Records: 4. MAPPED: 43. UNMAPPED: 146.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×4 | `event` | MAPPED |
| 1 | `player-id` ×4 | `PlayerID` | MAPPED |
| 2 | `i1d` ×4 | `S0` | UNMAPPED |
| 3 | `i2d` ×4 | `S1` | UNMAPPED |
| 4 | `i2d` ×4 | `S2` | UNMAPPED |
| 5 | `i3d` ×4 | `S3` | UNMAPPED |
| 6 | `i3d` ×4 | `S4` | UNMAPPED |
| 7 | `i3d` ×4 | `S5` | UNMAPPED |
| 8 | `i1d` ×4 | `S6` | UNMAPPED |
| 9 | `i1d` ×4 | `S7` | UNMAPPED |
| 10 | `i1d` ×4 | `S8` | UNMAPPED |
| 11 | `i1d` ×4 | `S9` | UNMAPPED |
| 12 | `i1d` ×4 | `S10` | UNMAPPED |
| 13 | `i1d` ×4 | `S11` | UNMAPPED |
| 14 | `i1d` ×4 | `S12` | UNMAPPED |
| 15 | `i1d` ×4 | `S13` | UNMAPPED |
| 16 | `i1d` ×4 | `S14` | UNMAPPED |
| 17 | `i1d` ×4 | `S15` | UNMAPPED |
| 18 | `i1d` ×4 | `S16` | UNMAPPED |
| 19 | `i1d` ×4 | `S17` | UNMAPPED |
| 20 | `i1d` ×4 | `S18` | UNMAPPED |
| 21 | `i1d` ×4 | `S19` | UNMAPPED |
| 22 | `i1d` ×4 | `S20` | UNMAPPED |
| 23 | `i1d` ×4 | `S21` | UNMAPPED |
| 24 | `i3d` ×1; `i4d` ×3 | `S22` | UNMAPPED |
| 25 | `i4d` ×4 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×4 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×4 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×4 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×4 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×4 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×4 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×4 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×4 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×4 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×4 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×4 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×4 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×4 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×4 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×4 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×4 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×4 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×4 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×4 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×4 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×4 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×4 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×4 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×4 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×4 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×4 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×4 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×4 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×4 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×4 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×4 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×4 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×4 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×4 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×4 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×4 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×4 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×4 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×4 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×4 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×4 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×4 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×4 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×4 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×4 | `T14.2` | UNMAPPED |
| 71 | `(i6d` ×4 | `T15.0` | UNMAPPED |
| 72 | `i6d` ×4 | `T15.1` | UNMAPPED |
| 73 | `i1d)` ×4 | `T15.2` | UNMAPPED |
| 74 | `(i6d` ×4 | `T16.0` | UNMAPPED |
| 75 | `i6d` ×4 | `T16.1` | UNMAPPED |
| 76 | `i1d)` ×4 | `T16.2` | UNMAPPED |
| 77 | `(i6d` ×4 | `T17.0` | UNMAPPED |
| 78 | `i6d` ×4 | `T17.1` | UNMAPPED |
| 79 | `i1d)` ×4 | `T17.2` | UNMAPPED |
| 80 | `(i6d` ×4 | `T18.0` | UNMAPPED |
| 81 | `i6d` ×4 | `T18.1` | UNMAPPED |
| 82 | `i1d)]` ×4 | `T18.2` | UNMAPPED |
| 83 | `(i1d` ×4 | `R27.0` | UNMAPPED |
| 84 | `i1d` ×4 | `R27.1` | UNMAPPED |
| 85 | `i1d` ×4 | `R27.2` | UNMAPPED |
| 86 | `i1d)` ×4 | `R27.3` | UNMAPPED |
| 87 | `[(i5d` ×4 | `G0.id` | MAPPED |
| 88 | `i2d` ×4 | `G0.level` | MAPPED |
| 89 | `()` ×4 | `G0.extra0` | UNMAPPED |
| 90 | `()` ×4 | `G0.extra1` | UNMAPPED |
| 91 | `())` ×4 | `G0.extra2` | UNMAPPED |
| 92 | `(i5d` ×4 | `G1.id` | MAPPED |
| 93 | `i2d` ×4 | `G1.level` | MAPPED |
| 94 | `()` ×4 | `G1.extra0` | UNMAPPED |
| 95 | `()` ×4 | `G1.extra1` | UNMAPPED |
| 96 | `())` ×4 | `G1.extra2` | UNMAPPED |
| 97 | `(i5d` ×4 | `G2.id` | MAPPED |
| 98 | `i2d` ×4 | `G2.level` | MAPPED |
| 99 | `()` ×4 | `G2.extra0` | UNMAPPED |
| 100 | `()` ×4 | `G2.extra1` | UNMAPPED |
| 101 | `())` ×4 | `G2.extra2` | UNMAPPED |
| 102 | `(i6d` ×4 | `G3.id` | MAPPED |
| 103 | `i1d` ×4 | `G3.level` | MAPPED |
| 104 | `()` ×4 | `G3.extra0` | UNMAPPED |
| 105 | `()` ×4 | `G3.extra1` | UNMAPPED |
| 106 | `())` ×4 | `G3.extra2` | UNMAPPED |
| 107 | `(i5d` ×4 | `G4.id` | MAPPED |
| 108 | `i2d` ×4 | `G4.level` | MAPPED |
| 109 | `()` ×4 | `G4.extra0` | UNMAPPED |
| 110 | `()` ×4 | `G4.extra1` | UNMAPPED |
| 111 | `())` ×4 | `G4.extra2` | UNMAPPED |
| 112 | `(i5d` ×4 | `G5.id` | MAPPED |
| 113 | `i2d` ×4 | `G5.level` | MAPPED |
| 114 | `()` ×4 | `G5.extra0` | UNMAPPED |
| 115 | `()` ×4 | `G5.extra1` | UNMAPPED |
| 116 | `())` ×4 | `G5.extra2` | UNMAPPED |
| 117 | `(i5d` ×1; `(i6d` ×3 | `G6.id` | MAPPED |
| 118 | `i2d` ×4 | `G6.level` | MAPPED |
| 119 | `()` ×4 | `G6.extra0` | UNMAPPED |
| 120 | `()` ×4 | `G6.extra1` | UNMAPPED |
| 121 | `())` ×4 | `G6.extra2` | UNMAPPED |
| 122 | `(i5d` ×4 | `G7.id` | MAPPED |
| 123 | `i2d` ×4 | `G7.level` | MAPPED |
| 124 | `()` ×4 | `G7.extra0` | UNMAPPED |
| 125 | `()` ×4 | `G7.extra1` | UNMAPPED |
| 126 | `())` ×4 | `G7.extra2` | UNMAPPED |
| 127 | `(i5d` ×4 | `G8.id` | MAPPED |
| 128 | `i2d` ×4 | `G8.level` | MAPPED |
| 129 | `()` ×4 | `G8.extra0` | UNMAPPED |
| 130 | `(i5d)` ×4 | `G8.extra1.0` | UNMAPPED |
| 131 | `())` ×4 | `G8.extra2` | UNMAPPED |
| 132 | `(i6d` ×4 | `G9.id` | MAPPED |
| 133 | `i2d` ×4 | `G9.level` | MAPPED |
| 134 | `()` ×4 | `G9.extra0` | UNMAPPED |
| 135 | `()` ×4 | `G9.extra1` | UNMAPPED |
| 136 | `())` ×4 | `G9.extra2` | UNMAPPED |
| 137 | `(i5d` ×4 | `G10.id` | MAPPED |
| 138 | `i2d` ×4 | `G10.level` | MAPPED |
| 139 | `()` ×4 | `G10.extra0` | UNMAPPED |
| 140 | `()` ×4 | `G10.extra1` | UNMAPPED |
| 141 | `())` ×4 | `G10.extra2` | UNMAPPED |
| 142 | `(i5d` ×4 | `G11.id` | MAPPED |
| 143 | `i2d` ×4 | `G11.level` | MAPPED |
| 144 | `()` ×4 | `G11.extra0` | UNMAPPED |
| 145 | `()` ×4 | `G11.extra1` | UNMAPPED |
| 146 | `())` ×4 | `G11.extra2` | UNMAPPED |
| 147 | `(i5d` ×4 | `G12.id` | MAPPED |
| 148 | `i2d` ×4 | `G12.level` | MAPPED |
| 149 | `()` ×4 | `G12.extra0` | UNMAPPED |
| 150 | `()` ×4 | `G12.extra1` | UNMAPPED |
| 151 | `())` ×4 | `G12.extra2` | UNMAPPED |
| 152 | `(i5d` ×4 | `G13.id` | MAPPED |
| 153 | `i2d` ×4 | `G13.level` | MAPPED |
| 154 | `()` ×4 | `G13.extra0` | UNMAPPED |
| 155 | `()` ×4 | `G13.extra1` | UNMAPPED |
| 156 | `())` ×4 | `G13.extra2` | UNMAPPED |
| 157 | `(i6d` ×4 | `G14.id` | MAPPED |
| 158 | `i2d` ×4 | `G14.level` | MAPPED |
| 159 | `()` ×4 | `G14.extra0` | UNMAPPED |
| 160 | `()` ×4 | `G14.extra1` | UNMAPPED |
| 161 | `())` ×4 | `G14.extra2` | UNMAPPED |
| 162 | `(i5d` ×4 | `G15.id` | MAPPED |
| 163 | `i2d` ×4 | `G15.level` | MAPPED |
| 164 | `()` ×4 | `G15.extra0` | UNMAPPED |
| 165 | `()` ×4 | `G15.extra1` | UNMAPPED |
| 166 | `())` ×4 | `G15.extra2` | UNMAPPED |
| 167 | `(i5d` ×4 | `G16.id` | MAPPED |
| 168 | `i2d` ×4 | `G16.level` | MAPPED |
| 169 | `()` ×4 | `G16.extra0` | UNMAPPED |
| 170 | `()` ×4 | `G16.extra1` | UNMAPPED |
| 171 | `())` ×4 | `G16.extra2` | UNMAPPED |
| 172 | `(i5d` ×4 | `G17.id` | MAPPED |
| 173 | `i2d` ×4 | `G17.level` | MAPPED |
| 174 | `()` ×4 | `G17.extra0` | UNMAPPED |
| 175 | `()` ×4 | `G17.extra1` | UNMAPPED |
| 176 | `())` ×4 | `G17.extra2` | UNMAPPED |
| 177 | `(i6d` ×4 | `G18.id` | MAPPED |
| 178 | `i2d` ×4 | `G18.level` | MAPPED |
| 179 | `()` ×4 | `G18.extra0` | UNMAPPED |
| 180 | `()` ×4 | `G18.extra1` | UNMAPPED |
| 181 | `())]` ×4 | `G18.extra2` | UNMAPPED |
| 182 | `[player-id` ×4 | `A0.caster` | MAPPED |
| 183 | `i6d` ×4 | `A0.spell` | MAPPED |
| 184 | `i1d]` ×4 | `A0.stacks` | MAPPED |
| 185 | `i1d` ×4 | `R30` | UNMAPPED |
| 186 | `i1d` ×4 | `R31` | UNMAPPED |
| 187 | `i1d` ×4 | `R32` | UNMAPPED |
| 188 | `i1d` ×4 | `R33` | UNMAPPED |

### Flat width 194

Records: 5. MAPPED: 46. UNMAPPED: 148.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×5 | `event` | MAPPED |
| 1 | `player-id` ×5 | `PlayerID` | MAPPED |
| 2 | `i1d` ×5 | `S0` | UNMAPPED |
| 3 | `i3d` ×5 | `S1` | UNMAPPED |
| 4 | `i2d` ×5 | `S2` | UNMAPPED |
| 5 | `i3d` ×5 | `S3` | UNMAPPED |
| 6 | `i3d` ×5 | `S4` | UNMAPPED |
| 7 | `i3d` ×5 | `S5` | UNMAPPED |
| 8 | `i1d` ×5 | `S6` | UNMAPPED |
| 9 | `i2d` ×5 | `S7` | UNMAPPED |
| 10 | `i1d` ×5 | `S8` | UNMAPPED |
| 11 | `i1d` ×5 | `S9` | UNMAPPED |
| 12 | `i1d` ×5 | `S10` | UNMAPPED |
| 13 | `i1d` ×5 | `S11` | UNMAPPED |
| 14 | `i1d` ×5 | `S12` | UNMAPPED |
| 15 | `i1d` ×5 | `S13` | UNMAPPED |
| 16 | `i1d` ×5 | `S14` | UNMAPPED |
| 17 | `i1d` ×5 | `S15` | UNMAPPED |
| 18 | `i1d` ×5 | `S16` | UNMAPPED |
| 19 | `i1d` ×5 | `S17` | UNMAPPED |
| 20 | `i1d` ×5 | `S18` | UNMAPPED |
| 21 | `i1d` ×5 | `S19` | UNMAPPED |
| 22 | `i1d` ×5 | `S20` | UNMAPPED |
| 23 | `i1d` ×5 | `S21` | UNMAPPED |
| 24 | `i4d` ×5 | `S22` | UNMAPPED |
| 25 | `i4d` ×5 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×5 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×5 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×5 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×5 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×5 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×5 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×5 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×5 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×5 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×5 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×5 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×5 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×5 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×5 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×5 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×5 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×5 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×5 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×5 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×5 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×5 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×5 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×5 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×5 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×5 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×5 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×5 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×5 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×5 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×5 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×5 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×5 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×5 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×5 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×5 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×5 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×5 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×5 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×5 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×5 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×5 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×5 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×5 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×5 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×5 | `T14.2` | UNMAPPED |
| 71 | `(i6d` ×5 | `T15.0` | UNMAPPED |
| 72 | `i6d` ×5 | `T15.1` | UNMAPPED |
| 73 | `i1d)` ×5 | `T15.2` | UNMAPPED |
| 74 | `(i6d` ×5 | `T16.0` | UNMAPPED |
| 75 | `i6d` ×5 | `T16.1` | UNMAPPED |
| 76 | `i1d)` ×5 | `T16.2` | UNMAPPED |
| 77 | `(i6d` ×5 | `T17.0` | UNMAPPED |
| 78 | `i6d` ×5 | `T17.1` | UNMAPPED |
| 79 | `i1d)` ×5 | `T17.2` | UNMAPPED |
| 80 | `(i6d` ×5 | `T18.0` | UNMAPPED |
| 81 | `i6d` ×5 | `T18.1` | UNMAPPED |
| 82 | `i1d)]` ×5 | `T18.2` | UNMAPPED |
| 83 | `(i1d` ×5 | `R27.0` | UNMAPPED |
| 84 | `i1d` ×5 | `R27.1` | UNMAPPED |
| 85 | `i1d` ×5 | `R27.2` | UNMAPPED |
| 86 | `i1d)` ×5 | `R27.3` | UNMAPPED |
| 87 | `[(i5d` ×5 | `G0.id` | MAPPED |
| 88 | `i2d` ×5 | `G0.level` | MAPPED |
| 89 | `()` ×5 | `G0.extra0` | UNMAPPED |
| 90 | `(i5d)` ×5 | `G0.extra1.0` | UNMAPPED |
| 91 | `())` ×5 | `G0.extra2` | UNMAPPED |
| 92 | `(i6d` ×5 | `G1.id` | MAPPED |
| 93 | `i2d` ×5 | `G1.level` | MAPPED |
| 94 | `()` ×5 | `G1.extra0` | UNMAPPED |
| 95 | `()` ×5 | `G1.extra1` | UNMAPPED |
| 96 | `())` ×5 | `G1.extra2` | UNMAPPED |
| 97 | `(i5d` ×5 | `G2.id` | MAPPED |
| 98 | `i2d` ×5 | `G2.level` | MAPPED |
| 99 | `()` ×5 | `G2.extra0` | UNMAPPED |
| 100 | `()` ×5 | `G2.extra1` | UNMAPPED |
| 101 | `())` ×5 | `G2.extra2` | UNMAPPED |
| 102 | `(i2d` ×5 | `G3.id` | MAPPED |
| 103 | `i1d` ×5 | `G3.level` | MAPPED |
| 104 | `()` ×5 | `G3.extra0` | UNMAPPED |
| 105 | `()` ×5 | `G3.extra1` | UNMAPPED |
| 106 | `())` ×5 | `G3.extra2` | UNMAPPED |
| 107 | `(i5d` ×5 | `G4.id` | MAPPED |
| 108 | `i2d` ×5 | `G4.level` | MAPPED |
| 109 | `()` ×5 | `G4.extra0` | UNMAPPED |
| 110 | `()` ×5 | `G4.extra1` | UNMAPPED |
| 111 | `())` ×5 | `G4.extra2` | UNMAPPED |
| 112 | `(i6d` ×5 | `G5.id` | MAPPED |
| 113 | `i2d` ×5 | `G5.level` | MAPPED |
| 114 | `()` ×5 | `G5.extra0` | UNMAPPED |
| 115 | `()` ×5 | `G5.extra1` | UNMAPPED |
| 116 | `())` ×5 | `G5.extra2` | UNMAPPED |
| 117 | `(i6d` ×5 | `G6.id` | MAPPED |
| 118 | `i2d` ×5 | `G6.level` | MAPPED |
| 119 | `(i4d` ×5 | `G6.extra0.0` | UNMAPPED |
| 120 | `i1d` ×5 | `G6.extra0.1` | UNMAPPED |
| 121 | `i1d)` ×5 | `G6.extra0.2` | UNMAPPED |
| 122 | `()` ×5 | `G6.extra1` | UNMAPPED |
| 123 | `())` ×5 | `G6.extra2` | UNMAPPED |
| 124 | `(i5d` ×5 | `G7.id` | MAPPED |
| 125 | `i2d` ×5 | `G7.level` | MAPPED |
| 126 | `()` ×5 | `G7.extra0` | UNMAPPED |
| 127 | `(i5d)` ×5 | `G7.extra1.0` | UNMAPPED |
| 128 | `())` ×5 | `G7.extra2` | UNMAPPED |
| 129 | `(i6d` ×5 | `G8.id` | MAPPED |
| 130 | `i2d` ×5 | `G8.level` | MAPPED |
| 131 | `()` ×5 | `G8.extra0` | UNMAPPED |
| 132 | `()` ×5 | `G8.extra1` | UNMAPPED |
| 133 | `())` ×5 | `G8.extra2` | UNMAPPED |
| 134 | `(i6d` ×5 | `G9.id` | MAPPED |
| 135 | `i2d` ×5 | `G9.level` | MAPPED |
| 136 | `()` ×5 | `G9.extra0` | UNMAPPED |
| 137 | `()` ×5 | `G9.extra1` | UNMAPPED |
| 138 | `())` ×5 | `G9.extra2` | UNMAPPED |
| 139 | `(i5d` ×5 | `G10.id` | MAPPED |
| 140 | `i2d` ×5 | `G10.level` | MAPPED |
| 141 | `()` ×5 | `G10.extra0` | UNMAPPED |
| 142 | `()` ×5 | `G10.extra1` | UNMAPPED |
| 143 | `())` ×5 | `G10.extra2` | UNMAPPED |
| 144 | `(i6d` ×5 | `G11.id` | MAPPED |
| 145 | `i2d` ×5 | `G11.level` | MAPPED |
| 146 | `()` ×5 | `G11.extra0` | UNMAPPED |
| 147 | `()` ×5 | `G11.extra1` | UNMAPPED |
| 148 | `())` ×5 | `G11.extra2` | UNMAPPED |
| 149 | `(i5d` ×5 | `G12.id` | MAPPED |
| 150 | `i2d` ×5 | `G12.level` | MAPPED |
| 151 | `()` ×5 | `G12.extra0` | UNMAPPED |
| 152 | `()` ×5 | `G12.extra1` | UNMAPPED |
| 153 | `())` ×5 | `G12.extra2` | UNMAPPED |
| 154 | `(i5d` ×5 | `G13.id` | MAPPED |
| 155 | `i2d` ×5 | `G13.level` | MAPPED |
| 156 | `()` ×5 | `G13.extra0` | UNMAPPED |
| 157 | `()` ×5 | `G13.extra1` | UNMAPPED |
| 158 | `())` ×5 | `G13.extra2` | UNMAPPED |
| 159 | `(i5d` ×5 | `G14.id` | MAPPED |
| 160 | `i2d` ×5 | `G14.level` | MAPPED |
| 161 | `()` ×5 | `G14.extra0` | UNMAPPED |
| 162 | `(i5d)` ×5 | `G14.extra1.0` | UNMAPPED |
| 163 | `())` ×5 | `G14.extra2` | UNMAPPED |
| 164 | `(i5d` ×5 | `G15.id` | MAPPED |
| 165 | `i2d` ×5 | `G15.level` | MAPPED |
| 166 | `()` ×5 | `G15.extra0` | UNMAPPED |
| 167 | `(i5d)` ×5 | `G15.extra1.0` | UNMAPPED |
| 168 | `())` ×5 | `G15.extra2` | UNMAPPED |
| 169 | `(i5d` ×5 | `G16.id` | MAPPED |
| 170 | `i2d` ×5 | `G16.level` | MAPPED |
| 171 | `()` ×5 | `G16.extra0` | UNMAPPED |
| 172 | `()` ×5 | `G16.extra1` | UNMAPPED |
| 173 | `())` ×5 | `G16.extra2` | UNMAPPED |
| 174 | `(i5d` ×5 | `G17.id` | MAPPED |
| 175 | `i2d` ×5 | `G17.level` | MAPPED |
| 176 | `()` ×5 | `G17.extra0` | UNMAPPED |
| 177 | `()` ×5 | `G17.extra1` | UNMAPPED |
| 178 | `())` ×5 | `G17.extra2` | UNMAPPED |
| 179 | `(i4d` ×5 | `G18.id` | MAPPED |
| 180 | `i1d` ×5 | `G18.level` | MAPPED |
| 181 | `()` ×5 | `G18.extra0` | UNMAPPED |
| 182 | `()` ×5 | `G18.extra1` | UNMAPPED |
| 183 | `())]` ×5 | `G18.extra2` | UNMAPPED |
| 184 | `[player-id` ×5 | `A0.caster` | MAPPED |
| 185 | `i7d` ×5 | `A0.spell` | MAPPED |
| 186 | `i1d` ×5 | `A0.stacks` | MAPPED |
| 187 | `player-id` ×5 | `A1.caster` | MAPPED |
| 188 | `i7d` ×5 | `A1.spell` | MAPPED |
| 189 | `i1d]` ×5 | `A1.stacks` | MAPPED |
| 190 | `i1d` ×5 | `R30` | UNMAPPED |
| 191 | `i1d` ×5 | `R31` | UNMAPPED |
| 192 | `i1d` ×5 | `R32` | UNMAPPED |
| 193 | `i1d` ×5 | `R33` | UNMAPPED |

### Flat width 195

Records: 11. MAPPED: 12. UNMAPPED: 183.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×11 | `event` | MAPPED |
| 1 | `player-id` ×11 | `PlayerID` | MAPPED |
| 2 | `i1d` ×11 | `S0` | UNMAPPED |
| 3 | `i2d` ×6; `i3d` ×5 | `S1` | UNMAPPED |
| 4 | `i2d` ×11 | `S2` | UNMAPPED |
| 5 | `i3d` ×11 | `S3` | UNMAPPED |
| 6 | `i3d` ×11 | `S4` | UNMAPPED |
| 7 | `i3d` ×11 | `S5` | UNMAPPED |
| 8 | `i1d` ×11 | `S6` | UNMAPPED |
| 9 | `i1d` ×11 | `S7` | UNMAPPED |
| 10 | `i1d` ×11 | `S8` | UNMAPPED |
| 11 | `i1d` ×6; `i2d` ×5 | `S9` | UNMAPPED |
| 12 | `i1d` ×6; `i2d` ×5 | `S10` | UNMAPPED |
| 13 | `i1d` ×6; `i2d` ×5 | `S11` | UNMAPPED |
| 14 | `i1d` ×11 | `S12` | UNMAPPED |
| 15 | `i1d` ×11 | `S13` | UNMAPPED |
| 16 | `i1d` ×11 | `S14` | UNMAPPED |
| 17 | `i1d` ×11 | `S15` | UNMAPPED |
| 18 | `i1d` ×11 | `S16` | UNMAPPED |
| 19 | `i1d` ×11 | `S17` | UNMAPPED |
| 20 | `i1d` ×11 | `S18` | UNMAPPED |
| 21 | `i1d` ×11 | `S19` | UNMAPPED |
| 22 | `i1d` ×11 | `S20` | UNMAPPED |
| 23 | `i1d` ×11 | `S21` | UNMAPPED |
| 24 | `i4d` ×11 | `S22` | UNMAPPED |
| 25 | `i4d` ×11 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×11 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×11 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×11 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×11 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×11 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×11 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×11 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×11 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×11 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×11 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×11 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×11 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×11 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×11 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×11 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×11 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×11 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×11 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×11 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×11 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×11 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×11 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×11 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×11 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×11 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×11 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×11 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×11 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×11 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×11 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×11 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×11 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×11 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×11 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×11 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×11 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×11 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×11 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×11 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×11 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×11 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×11 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×11 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×11 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×11 | `T14.2` | UNMAPPED |
| 71 | `(i6d` ×11 | `T15.0` | UNMAPPED |
| 72 | `i6d` ×11 | `T15.1` | UNMAPPED |
| 73 | `i1d)` ×11 | `T15.2` | UNMAPPED |
| 74 | `(i6d` ×11 | `T16.0` | UNMAPPED |
| 75 | `i6d` ×11 | `T16.1` | UNMAPPED |
| 76 | `i1d)` ×11 | `T16.2` | UNMAPPED |
| 77 | `(i6d` ×11 | `T17.0` | UNMAPPED |
| 78 | `i6d` ×11 | `T17.1` | UNMAPPED |
| 79 | `i1d)` ×11 | `T17.2` | UNMAPPED |
| 80 | `(i6d` ×11 | `T18.0` | UNMAPPED |
| 81 | `i6d` ×11 | `T18.1` | UNMAPPED |
| 82 | `i1d)]` ×11 | `T18.2` | UNMAPPED |
| 83 | `(i1d` ×11 | `R27.0` | UNMAPPED |
| 84 | `i1d` ×11 | `R27.1` | UNMAPPED |
| 85 | `i1d` ×11 | `R27.2` | UNMAPPED |
| 86 | `i1d)` ×11 | `R27.3` | UNMAPPED |
| 87 | `[(i4d` ×5; `[(i5d` ×1; `[(i6d` ×5 | `G0.id` | MAPPED |
| 88 | `i2d` ×11 | `G0.level` | MAPPED |
| 89 | `()` ×11 | `G0.extra0` | UNMAPPED |
| 90 | `()` ×11 | `G0.extra1` | UNMAPPED |
| 91 | `())` ×11 | `G0.extra2` | UNMAPPED |
| 92 | `(i4d` ×5; `(i5d` ×6 | `G1.id` | MAPPED |
| 93 | `i2d` ×11 | `G1.level` | MAPPED |
| 94 | `()` ×11 | `G1.extra0` | UNMAPPED |
| 95 | `()` ×11 | `G1.extra1` | UNMAPPED |
| 96 | `())` ×11 | `G1.extra2` | UNMAPPED |
| 97 | `(i5d` ×1; `(i6d` ×10 | `G2.id` | MAPPED |
| 98 | `i2d` ×11 | `G2.level` | MAPPED |
| 99 | `()` ×11 | `G2.extra0` | UNMAPPED |
| 100 | `()` ×6; `(i5d)` ×5 | `G2.extra1` / `G2.extra1.0` | UNMAPPED |
| 101 | `())` ×11 | `G2.extra2` | UNMAPPED |
| 102 | `(i1d` ×5; `(i6d` ×6 | `G3.id` | MAPPED |
| 103 | `i1d` ×11 | `G3.level` | MAPPED |
| 104 | `()` ×11 | `G3.extra0` | UNMAPPED |
| 105 | `()` ×11 | `G3.extra1` | UNMAPPED |
| 106 | `())` ×11 | `G3.extra2` | UNMAPPED |
| 107 | `(i5d` ×6; `(i6d` ×5 | `G4.id` | MAPPED |
| 108 | `i2d` ×11 | `G4.level` | MAPPED |
| 109 | `()` ×6; `(i4d` ×5 | `G4.extra0` / `G4.extra0.0` | UNMAPPED |
| 110 | `()` ×6; `i1d` ×5 | `G4.extra0.1` / `G4.extra1` | UNMAPPED |
| 111 | `())` ×6; `i1d)` ×5 | `G4.extra0.2` / `G4.extra2` | UNMAPPED |
| 112 | `()` ×5; `(i5d` ×1; `(i6d` ×5 | `G4.extra1` / `G5.id` | UNMAPPED |
| 113 | `())` ×5; `i2d` ×6 | `G4.extra2` / `G5.level` | UNMAPPED |
| 114 | `()` ×6; `(i5d` ×5 | `G5.id` / `G5.extra0` | UNMAPPED |
| 115 | `()` ×6; `i2d` ×5 | `G5.level` / `G5.extra1` | UNMAPPED |
| 116 | `()` ×5; `())` ×6 | `G5.extra0` / `G5.extra2` | UNMAPPED |
| 117 | `()` ×5; `(i5d` ×1; `(i6d` ×5 | `G5.extra1` / `G6.id` | UNMAPPED |
| 118 | `())` ×5; `i2d` ×6 | `G5.extra2` / `G6.level` | UNMAPPED |
| 119 | `()` ×6; `(i5d` ×5 | `G6.id` / `G6.extra0` | UNMAPPED |
| 120 | `()` ×6; `i2d` ×5 | `G6.level` / `G6.extra1` | UNMAPPED |
| 121 | `()` ×5; `())` ×6 | `G6.extra0` / `G6.extra2` | UNMAPPED |
| 122 | `()` ×5; `(i5d` ×1; `(i6d` ×5 | `G6.extra1` / `G7.id` | UNMAPPED |
| 123 | `())` ×5; `i2d` ×6 | `G6.extra2` / `G7.level` | UNMAPPED |
| 124 | `()` ×6; `(i5d` ×5 | `G7.id` / `G7.extra0` | UNMAPPED |
| 125 | `()` ×6; `i2d` ×5 | `G7.level` / `G7.extra1` | UNMAPPED |
| 126 | `())` ×6; `(i4d` ×5 | `G7.extra0.0` / `G7.extra2` | UNMAPPED |
| 127 | `(i5d` ×1; `(i6d` ×5; `i1d` ×5 | `G7.extra0.1` / `G8.id` | UNMAPPED |
| 128 | `i1d)` ×5; `i2d` ×6 | `G7.extra0.2` / `G8.level` | UNMAPPED |
| 129 | `()` ×11 | `G7.extra1` / `G8.extra0` | UNMAPPED |
| 130 | `()` ×5; `())` ×5; `(i5d)` ×1 | `G7.extra2` / `G8.extra1` / `G8.extra1.0` | UNMAPPED |
| 131 | `())` ×6; `(i6d` ×5 | `G8.id` / `G8.extra2` | UNMAPPED |
| 132 | `(i6d` ×6; `i2d` ×5 | `G8.level` / `G9.id` | UNMAPPED |
| 133 | `()` ×5; `i2d` ×6 | `G8.extra0` / `G9.level` | UNMAPPED |
| 134 | `()` ×11 | `G8.extra1` / `G9.extra0` | UNMAPPED |
| 135 | `()` ×6; `())` ×5 | `G8.extra2` / `G9.extra1` | UNMAPPED |
| 136 | `())` ×6; `(i5d` ×5 | `G9.id` / `G9.extra2` | UNMAPPED |
| 137 | `(i5d` ×6; `i2d` ×5 | `G9.level` / `G10.id` | UNMAPPED |
| 138 | `(i4d` ×5; `i2d` ×6 | `G9.extra0.0` / `G10.level` | UNMAPPED |
| 139 | `()` ×6; `i1d` ×5 | `G9.extra0.1` / `G10.extra0` | UNMAPPED |
| 140 | `()` ×6; `i1d)` ×5 | `G9.extra0.2` / `G10.extra1` | UNMAPPED |
| 141 | `()` ×5; `())` ×6 | `G9.extra1` / `G10.extra2` | UNMAPPED |
| 142 | `())` ×5; `(i5d` ×1; `(i6d` ×5 | `G9.extra2` / `G11.id` | UNMAPPED |
| 143 | `(i5d` ×5; `i2d` ×6 | `G10.id` / `G11.level` | UNMAPPED |
| 144 | `()` ×6; `i2d` ×5 | `G10.level` / `G11.extra0` | UNMAPPED |
| 145 | `()` ×11 | `G10.extra0` / `G11.extra1` | UNMAPPED |
| 146 | `()` ×5; `())` ×6 | `G10.extra1` / `G11.extra2` | UNMAPPED |
| 147 | `())` ×5; `(i5d` ×1; `(i6d` ×5 | `G10.extra2` / `G12.id` | UNMAPPED |
| 148 | `(i5d` ×5; `i2d` ×6 | `G11.id` / `G12.level` | UNMAPPED |
| 149 | `()` ×6; `i2d` ×5 | `G11.level` / `G12.extra0` | UNMAPPED |
| 150 | `()` ×11 | `G11.extra0` / `G12.extra1` | UNMAPPED |
| 151 | `()` ×5; `())` ×6 | `G11.extra1` / `G12.extra2` | UNMAPPED |
| 152 | `())` ×5; `(i5d` ×6 | `G11.extra2` / `G13.id` | UNMAPPED |
| 153 | `(i5d` ×5; `i1d` ×1; `i2d` ×5 | `G12.id` / `G13.level` | UNMAPPED |
| 154 | `()` ×6; `i2d` ×5 | `G12.level` / `G13.extra0` | UNMAPPED |
| 155 | `()` ×11 | `G12.extra0` / `G13.extra1` | UNMAPPED |
| 156 | `()` ×5; `())` ×6 | `G12.extra1` / `G13.extra2` | UNMAPPED |
| 157 | `())` ×5; `(i6d` ×6 | `G12.extra2` / `G14.id` | UNMAPPED |
| 158 | `(i5d` ×5; `i2d` ×6 | `G13.id` / `G14.level` | UNMAPPED |
| 159 | `()` ×6; `i2d` ×5 | `G13.level` / `G14.extra0` | UNMAPPED |
| 160 | `()` ×11 | `G13.extra0` / `G14.extra1` | UNMAPPED |
| 161 | `()` ×5; `())` ×6 | `G13.extra1` / `G14.extra2` | UNMAPPED |
| 162 | `())` ×5; `(i5d` ×6 | `G13.extra2` / `G15.id` | UNMAPPED |
| 163 | `(i6d` ×5; `i2d` ×6 | `G14.id` / `G15.level` | UNMAPPED |
| 164 | `()` ×6; `i2d` ×5 | `G14.level` / `G15.extra0` | UNMAPPED |
| 165 | `()` ×11 | `G14.extra0` / `G15.extra1` | UNMAPPED |
| 166 | `()` ×5; `())` ×6 | `G14.extra1` / `G15.extra2` | UNMAPPED |
| 167 | `())` ×5; `(i1d` ×5; `(i5d` ×1 | `G14.extra2` / `G16.id` | UNMAPPED |
| 168 | `(i5d` ×5; `i1d` ×5; `i2d` ×1 | `G15.id` / `G16.level` | UNMAPPED |
| 169 | `()` ×6; `i2d` ×5 | `G15.level` / `G16.extra0` | UNMAPPED |
| 170 | `()` ×6; `(i4d` ×5 | `G15.extra0.0` / `G16.extra1` | UNMAPPED |
| 171 | `())` ×6; `i1d` ×5 | `G15.extra0.1` / `G16.extra2` | UNMAPPED |
| 172 | `(i5d` ×6; `i1d)` ×5 | `G15.extra0.2` / `G17.id` | UNMAPPED |
| 173 | `()` ×5; `i2d` ×6 | `G15.extra1` / `G17.level` | UNMAPPED |
| 174 | `()` ×6; `())` ×5 | `G15.extra2` / `G17.extra0` | UNMAPPED |
| 175 | `()` ×6; `(i1d` ×5 | `G16.id` / `G17.extra1` | UNMAPPED |
| 176 | `())` ×6; `i1d` ×5 | `G16.level` / `G17.extra2` | UNMAPPED |
| 177 | `()` ×5; `(i6d` ×6 | `G16.extra0` / `G18.id` | UNMAPPED |
| 178 | `()` ×5; `i2d` ×6 | `G16.extra1` / `G18.level` | UNMAPPED |
| 179 | `()` ×6; `())` ×5 | `G16.extra2` / `G18.extra0` | UNMAPPED |
| 180 | `()` ×6; `(i5d` ×5 | `G17.id` / `G18.extra1` | UNMAPPED |
| 181 | `())]` ×6; `i2d` ×5 | `G17.level` / `G18.extra2` | UNMAPPED |
| 182 | `()` ×5; `[player-id` ×5; `[unit-id` ×1 | `G17.extra0` / `A0.caster` | UNMAPPED |
| 183 | `()` ×5; `i6d` ×1; `i7d` ×5 | `G17.extra1` / `A0.spell` | UNMAPPED |
| 184 | `())` ×5; `i1d` ×6 | `G17.extra2` / `A0.stacks` | UNMAPPED |
| 185 | `(i6d` ×5; `player-id` ×6 | `G18.id` / `A1.caster` | UNMAPPED |
| 186 | `i2d` ×5; `i7d` ×6 | `G18.level` / `A1.spell` | UNMAPPED |
| 187 | `()` ×5; `i1d` ×6 | `G18.extra0` / `A1.stacks` | UNMAPPED |
| 188 | `()` ×5; `player-id` ×6 | `G18.extra1` / `A2.caster` | UNMAPPED |
| 189 | `())]` ×5; `i6d` ×6 | `G18.extra2` / `A2.spell` | UNMAPPED |
| 190 | `[]` ×5; `i1d]` ×6 | `A.empty` / `A2.stacks` | UNMAPPED |
| 191 | `i1d` ×11 | `R30` | UNMAPPED |
| 192 | `i1d` ×11 | `R31` | UNMAPPED |
| 193 | `i1d` ×11 | `R32` | UNMAPPED |
| 194 | `i1d` ×11 | `R33` | UNMAPPED |

### Flat width 199

Records: 10. MAPPED: 2. UNMAPPED: 197.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×10 | `event` | MAPPED |
| 1 | `player-id` ×10 | `PlayerID` | MAPPED |
| 2 | `i1d` ×10 | `S0` | UNMAPPED |
| 3 | `i2d` ×5; `i3d` ×5 | `S1` | UNMAPPED |
| 4 | `i2d` ×5; `i3d` ×5 | `S2` | UNMAPPED |
| 5 | `i3d` ×10 | `S3` | UNMAPPED |
| 6 | `i2d` ×5; `i3d` ×5 | `S4` | UNMAPPED |
| 7 | `i2d` ×5; `i3d` ×5 | `S5` | UNMAPPED |
| 8 | `i1d` ×10 | `S6` | UNMAPPED |
| 9 | `i1d` ×10 | `S7` | UNMAPPED |
| 10 | `i1d` ×10 | `S8` | UNMAPPED |
| 11 | `i1d` ×5; `i2d` ×5 | `S9` | UNMAPPED |
| 12 | `i1d` ×5; `i2d` ×5 | `S10` | UNMAPPED |
| 13 | `i1d` ×5; `i2d` ×5 | `S11` | UNMAPPED |
| 14 | `i1d` ×10 | `S12` | UNMAPPED |
| 15 | `i1d` ×10 | `S13` | UNMAPPED |
| 16 | `i1d` ×10 | `S14` | UNMAPPED |
| 17 | `i1d` ×10 | `S15` | UNMAPPED |
| 18 | `i1d` ×10 | `S16` | UNMAPPED |
| 19 | `i1d` ×10 | `S17` | UNMAPPED |
| 20 | `i1d` ×10 | `S18` | UNMAPPED |
| 21 | `i1d` ×10 | `S19` | UNMAPPED |
| 22 | `i1d` ×10 | `S20` | UNMAPPED |
| 23 | `i1d` ×10 | `S21` | UNMAPPED |
| 24 | `i4d` ×10 | `S22` | UNMAPPED |
| 25 | `i4d` ×10 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×10 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×10 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×10 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×10 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×10 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×10 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×10 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×10 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×10 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×10 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×10 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×10 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×10 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×10 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×10 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×10 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×10 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×10 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×10 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×10 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×10 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×10 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×10 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×10 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×10 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×10 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×10 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×10 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×10 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×10 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×10 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×10 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×10 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×10 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×10 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×10 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×10 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×10 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×10 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×10 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×10 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×10 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×10 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×10 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×10 | `T14.2` | UNMAPPED |
| 71 | `(i6d` ×10 | `T15.0` | UNMAPPED |
| 72 | `i6d` ×10 | `T15.1` | UNMAPPED |
| 73 | `i1d)` ×10 | `T15.2` | UNMAPPED |
| 74 | `(i6d` ×10 | `T16.0` | UNMAPPED |
| 75 | `i6d` ×10 | `T16.1` | UNMAPPED |
| 76 | `i1d)` ×10 | `T16.2` | UNMAPPED |
| 77 | `(i6d` ×10 | `T17.0` | UNMAPPED |
| 78 | `i6d` ×10 | `T17.1` | UNMAPPED |
| 79 | `i1d)` ×5; `i1d)]` ×5 | `T17.2` | UNMAPPED |
| 80 | `(i1d` ×5; `(i6d` ×5 | `T18.0` / `R27.0` | UNMAPPED |
| 81 | `i1d` ×5; `i6d` ×5 | `T18.1` / `R27.1` | UNMAPPED |
| 82 | `i1d` ×5; `i1d)` ×5 | `T18.2` / `R27.2` | UNMAPPED |
| 83 | `(i6d` ×5; `i1d)` ×5 | `T19.0` / `R27.3` | UNMAPPED |
| 84 | `[(i6d` ×5; `i6d` ×5 | `T19.1` / `G0.id` | UNMAPPED |
| 85 | `i1d)` ×5; `i2d` ×5 | `T19.2` / `G0.level` | UNMAPPED |
| 86 | `()` ×5; `(i6d` ×5 | `T20.0` / `G0.extra0` | UNMAPPED |
| 87 | `()` ×5; `i6d` ×5 | `T20.1` / `G0.extra1` | UNMAPPED |
| 88 | `())` ×5; `i1d)]` ×5 | `T20.2` / `G0.extra2` | UNMAPPED |
| 89 | `(i1d` ×5; `(i4d` ×5 | `R27.0` / `G1.id` | UNMAPPED |
| 90 | `i1d` ×5; `i2d` ×5 | `R27.1` / `G1.level` | UNMAPPED |
| 91 | `()` ×5; `i1d` ×5 | `R27.2` / `G1.extra0` | UNMAPPED |
| 92 | `()` ×5; `i1d)` ×5 | `R27.3` / `G1.extra1` | UNMAPPED |
| 93 | `())` ×5; `[(i5d` ×5 | `G0.id` / `G1.extra2` | UNMAPPED |
| 94 | `(i5d` ×5; `i2d` ×5 | `G0.level` / `G2.id` | UNMAPPED |
| 95 | `()` ×5; `i2d` ×5 | `G0.extra0` / `G2.level` | UNMAPPED |
| 96 | `()` ×10 | `G0.extra1` / `G2.extra0` | UNMAPPED |
| 97 | `()` ×5; `())` ×5 | `G0.extra2` / `G2.extra1` | UNMAPPED |
| 98 | `())` ×5; `(i5d` ×5 | `G1.id` / `G2.extra2` | UNMAPPED |
| 99 | `(i1d` ×5; `i2d` ×5 | `G1.level` / `G3.id` | UNMAPPED |
| 100 | `()` ×5; `i1d` ×5 | `G1.extra0` / `G3.level` | UNMAPPED |
| 101 | `()` ×10 | `G1.extra1` / `G3.extra0` | UNMAPPED |
| 102 | `()` ×5; `())` ×5 | `G1.extra2` / `G3.extra1` | UNMAPPED |
| 103 | `())` ×5; `(i6d` ×5 | `G2.id` / `G3.extra2` | UNMAPPED |
| 104 | `(i4d` ×5; `i2d` ×5 | `G2.level` / `G4.id` | UNMAPPED |
| 105 | `()` ×5; `i2d` ×5 | `G2.extra0` / `G4.level` | UNMAPPED |
| 106 | `()` ×5; `(i4d` ×5 | `G2.extra1` / `G4.extra0.0` | UNMAPPED |
| 107 | `())` ×5; `i1d` ×5 | `G2.extra2` / `G4.extra0.1` | UNMAPPED |
| 108 | `(i2d` ×5; `i1d)` ×5 | `G3.id` / `G4.extra0.2` | UNMAPPED |
| 109 | `()` ×5; `i1d` ×5 | `G3.level` / `G4.extra1` | UNMAPPED |
| 110 | `()` ×5; `())` ×5 | `G3.extra0` / `G4.extra2` | UNMAPPED |
| 111 | `()` ×5; `(i5d` ×5 | `G3.extra1` / `G5.id` | UNMAPPED |
| 112 | `())` ×5; `i2d` ×5 | `G3.extra2` / `G5.level` | UNMAPPED |
| 113 | `()` ×5; `(i5d` ×5 | `G4.id` / `G5.extra0` | UNMAPPED |
| 114 | `()` ×5; `i2d` ×5 | `G4.level` / `G5.extra1` | UNMAPPED |
| 115 | `())` ×5; `(i4d` ×5 | `G4.extra0.0` / `G5.extra2` | UNMAPPED |
| 116 | `(i5d` ×5; `i1d` ×5 | `G4.extra0.1` / `G6.id` | UNMAPPED |
| 117 | `i1d)` ×5; `i2d` ×5 | `G4.extra0.2` / `G6.level` | UNMAPPED |
| 118 | `()` ×10 | `G4.extra1` / `G6.extra0` | UNMAPPED |
| 119 | `()` ×5; `())` ×5 | `G4.extra2` / `G6.extra1` | UNMAPPED |
| 120 | `())` ×5; `(i5d` ×5 | `G5.id` / `G6.extra2` | UNMAPPED |
| 121 | `(i5d` ×5; `i2d` ×5 | `G5.level` / `G7.id` | UNMAPPED |
| 122 | `()` ×5; `i2d` ×5 | `G5.extra0` / `G7.level` | UNMAPPED |
| 123 | `()` ×10 | `G5.extra1` / `G7.extra0` | UNMAPPED |
| 124 | `()` ×5; `())` ×5 | `G5.extra2` / `G7.extra1` | UNMAPPED |
| 125 | `())` ×5; `(i5d` ×5 | `G6.id` / `G7.extra2` | UNMAPPED |
| 126 | `(i6d` ×5; `i2d` ×5 | `G6.level` / `G8.id` | UNMAPPED |
| 127 | `(i4d` ×5; `i2d` ×5 | `G6.extra0.0` / `G8.level` | UNMAPPED |
| 128 | `()` ×5; `i1d` ×5 | `G6.extra0.1` / `G8.extra0` | UNMAPPED |
| 129 | `()` ×5; `i1d)` ×5 | `G6.extra0.2` / `G8.extra1` | UNMAPPED |
| 130 | `()` ×5; `())` ×5 | `G6.extra1` / `G8.extra2` | UNMAPPED |
| 131 | `())` ×5; `(i5d` ×5 | `G6.extra2` / `G9.id` | UNMAPPED |
| 132 | `(i5d` ×5; `i2d` ×5 | `G7.id` / `G9.level` | UNMAPPED |
| 133 | `(i4d` ×5; `i2d` ×5 | `G7.level` / `G9.extra0.0` | UNMAPPED |
| 134 | `()` ×5; `i1d` ×5 | `G7.extra0` / `G9.extra0.1` | UNMAPPED |
| 135 | `()` ×5; `i1d)` ×5 | `G7.extra1` / `G9.extra0.2` | UNMAPPED |
| 136 | `()` ×5; `())` ×5 | `G7.extra2` / `G9.extra1` | UNMAPPED |
| 137 | `())` ×5; `(i6d` ×5 | `G8.id` / `G9.extra2` | UNMAPPED |
| 138 | `(i6d` ×5; `i2d` ×5 | `G8.level` / `G10.id` | UNMAPPED |
| 139 | `()` ×5; `i2d` ×5 | `G8.extra0` / `G10.level` | UNMAPPED |
| 140 | `()` ×10 | `G8.extra1` / `G10.extra0` | UNMAPPED |
| 141 | `()` ×5; `())` ×5 | `G8.extra2` / `G10.extra1` | UNMAPPED |
| 142 | `())` ×5; `(i5d` ×5 | `G9.id` / `G10.extra2` | UNMAPPED |
| 143 | `(i5d` ×5; `i2d` ×5 | `G9.level` / `G11.id` | UNMAPPED |
| 144 | `(i4d` ×5; `i2d` ×5 | `G9.extra0.0` / `G11.level` | UNMAPPED |
| 145 | `()` ×5; `i1d` ×5 | `G9.extra0.1` / `G11.extra0` | UNMAPPED |
| 146 | `()` ×5; `i1d)` ×5 | `G9.extra0.2` / `G11.extra1` | UNMAPPED |
| 147 | `()` ×5; `())` ×5 | `G9.extra1` / `G11.extra2` | UNMAPPED |
| 148 | `())` ×5; `(i6d` ×5 | `G9.extra2` / `G12.id` | UNMAPPED |
| 149 | `(i5d` ×5; `i2d` ×5 | `G10.id` / `G12.level` | UNMAPPED |
| 150 | `()` ×5; `i2d` ×5 | `G10.level` / `G12.extra0` | UNMAPPED |
| 151 | `()` ×10 | `G10.extra0` / `G12.extra1` | UNMAPPED |
| 152 | `()` ×5; `())` ×5 | `G10.extra1` / `G12.extra2` | UNMAPPED |
| 153 | `())` ×5; `(i5d` ×5 | `G10.extra2` / `G13.id` | UNMAPPED |
| 154 | `(i5d` ×5; `i2d` ×5 | `G11.id` / `G13.level` | UNMAPPED |
| 155 | `()` ×5; `i2d` ×5 | `G11.level` / `G13.extra0` | UNMAPPED |
| 156 | `()` ×10 | `G11.extra0` / `G13.extra1` | UNMAPPED |
| 157 | `()` ×5; `())` ×5 | `G11.extra1` / `G13.extra2` | UNMAPPED |
| 158 | `())` ×5; `(i5d` ×5 | `G11.extra2` / `G14.id` | UNMAPPED |
| 159 | `(i5d` ×5; `i2d` ×5 | `G12.id` / `G14.level` | UNMAPPED |
| 160 | `()` ×5; `i2d` ×5 | `G12.level` / `G14.extra0` | UNMAPPED |
| 161 | `()` ×10 | `G12.extra0` / `G14.extra1` | UNMAPPED |
| 162 | `()` ×5; `())` ×5 | `G12.extra1` / `G14.extra2` | UNMAPPED |
| 163 | `())` ×5; `(i5d` ×5 | `G12.extra2` / `G15.id` | UNMAPPED |
| 164 | `(i6d` ×5; `i2d` ×5 | `G13.id` / `G15.level` | UNMAPPED |
| 165 | `()` ×5; `i2d` ×5 | `G13.level` / `G15.extra0` | UNMAPPED |
| 166 | `()` ×5; `(i5d)` ×5 | `G13.extra0` / `G15.extra1.0` | UNMAPPED |
| 167 | `()` ×5; `())` ×5 | `G13.extra1` / `G15.extra2` | UNMAPPED |
| 168 | `())` ×5; `(i5d` ×5 | `G13.extra2` / `G16.id` | UNMAPPED |
| 169 | `(i6d` ×5; `i2d` ×5 | `G14.id` / `G16.level` | UNMAPPED |
| 170 | `()` ×5; `i2d` ×5 | `G14.level` / `G16.extra0` | UNMAPPED |
| 171 | `()` ×10 | `G14.extra0` / `G16.extra1` | UNMAPPED |
| 172 | `()` ×5; `())` ×5 | `G14.extra1` / `G16.extra2` | UNMAPPED |
| 173 | `())` ×5; `(i6d` ×5 | `G14.extra2` / `G17.id` | UNMAPPED |
| 174 | `(i5d` ×5; `i2d` ×5 | `G15.id` / `G17.level` | UNMAPPED |
| 175 | `()` ×5; `i2d` ×5 | `G15.level` / `G17.extra0` | UNMAPPED |
| 176 | `()` ×10 | `G15.extra0` / `G17.extra1` | UNMAPPED |
| 177 | `()` ×5; `())` ×5 | `G15.extra1` / `G17.extra2` | UNMAPPED |
| 178 | `())` ×5; `(i1d` ×5 | `G15.extra2` / `G18.id` | UNMAPPED |
| 179 | `(i5d` ×5; `i1d` ×5 | `G16.id` / `G18.level` | UNMAPPED |
| 180 | `()` ×5; `i2d` ×5 | `G16.level` / `G18.extra0` | UNMAPPED |
| 181 | `()` ×10 | `G16.extra0` / `G18.extra1` | UNMAPPED |
| 182 | `()` ×5; `())]` ×5 | `G16.extra1` / `G18.extra2` | UNMAPPED |
| 183 | `())` ×5; `[player-id` ×5 | `G16.extra2` / `A0.caster` | UNMAPPED |
| 184 | `(i6d` ×5; `i7d` ×5 | `G17.id` / `A0.spell` | UNMAPPED |
| 185 | `i1d` ×5; `i2d` ×5 | `G17.level` / `A0.stacks` | UNMAPPED |
| 186 | `()` ×5; `player-id` ×5 | `G17.extra0` / `A1.caster` | UNMAPPED |
| 187 | `()` ×5; `i7d` ×5 | `G17.extra1` / `A1.spell` | UNMAPPED |
| 188 | `())` ×5; `i1d` ×5 | `G17.extra2` / `A1.stacks` | UNMAPPED |
| 189 | `(i1d` ×5; `player-id` ×5 | `G18.id` / `A2.caster` | UNMAPPED |
| 190 | `i1d` ×5; `i7d` ×5 | `G18.level` / `A2.spell` | UNMAPPED |
| 191 | `()` ×5; `i1d` ×5 | `G18.extra0` / `A2.stacks` | UNMAPPED |
| 192 | `()` ×5; `player-id` ×5 | `G18.extra1` / `A3.caster` | UNMAPPED |
| 193 | `())]` ×5; `i7d` ×5 | `G18.extra2` / `A3.spell` | UNMAPPED |
| 194 | `[]` ×5; `i1d]` ×5 | `A.empty` / `A3.stacks` | UNMAPPED |
| 195 | `i1d` ×10 | `R30` | UNMAPPED |
| 196 | `i1d` ×10 | `R31` | UNMAPPED |
| 197 | `i1d` ×10 | `R32` | UNMAPPED |
| 198 | `i1d` ×10 | `R33` | UNMAPPED |

### Flat width 201

Records: 5. MAPPED: 52. UNMAPPED: 149.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×5 | `event` | MAPPED |
| 1 | `player-id` ×5 | `PlayerID` | MAPPED |
| 2 | `i1d` ×5 | `S0` | UNMAPPED |
| 3 | `i3d` ×5 | `S1` | UNMAPPED |
| 4 | `i3d` ×5 | `S2` | UNMAPPED |
| 5 | `i3d` ×5 | `S3` | UNMAPPED |
| 6 | `i2d` ×5 | `S4` | UNMAPPED |
| 7 | `i2d` ×5 | `S5` | UNMAPPED |
| 8 | `i2d` ×5 | `S6` | UNMAPPED |
| 9 | `i1d` ×5 | `S7` | UNMAPPED |
| 10 | `i1d` ×5 | `S8` | UNMAPPED |
| 11 | `i2d` ×5 | `S9` | UNMAPPED |
| 12 | `i2d` ×5 | `S10` | UNMAPPED |
| 13 | `i2d` ×5 | `S11` | UNMAPPED |
| 14 | `i1d` ×5 | `S12` | UNMAPPED |
| 15 | `i1d` ×5 | `S13` | UNMAPPED |
| 16 | `i1d` ×5 | `S14` | UNMAPPED |
| 17 | `i1d` ×5 | `S15` | UNMAPPED |
| 18 | `i1d` ×5 | `S16` | UNMAPPED |
| 19 | `i1d` ×5 | `S17` | UNMAPPED |
| 20 | `i1d` ×5 | `S18` | UNMAPPED |
| 21 | `i1d` ×5 | `S19` | UNMAPPED |
| 22 | `i1d` ×5 | `S20` | UNMAPPED |
| 23 | `i1d` ×5 | `S21` | UNMAPPED |
| 24 | `i4d` ×5 | `S22` | UNMAPPED |
| 25 | `i4d` ×5 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×5 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×5 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×5 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×5 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×5 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×5 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×5 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×5 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×5 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×5 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×5 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×5 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×5 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×5 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×5 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×5 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×5 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×5 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×5 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×5 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×5 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×5 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×5 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×5 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×5 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×5 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×5 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×5 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×5 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×5 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×5 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×5 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×5 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×5 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×5 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×5 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×5 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×5 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×5 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×5 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×5 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×5 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×5 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×5 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×5 | `T14.2` | UNMAPPED |
| 71 | `(i6d` ×5 | `T15.0` | UNMAPPED |
| 72 | `i6d` ×5 | `T15.1` | UNMAPPED |
| 73 | `i1d)` ×5 | `T15.2` | UNMAPPED |
| 74 | `(i6d` ×5 | `T16.0` | UNMAPPED |
| 75 | `i6d` ×5 | `T16.1` | UNMAPPED |
| 76 | `i1d)` ×5 | `T16.2` | UNMAPPED |
| 77 | `(i6d` ×5 | `T17.0` | UNMAPPED |
| 78 | `i6d` ×5 | `T17.1` | UNMAPPED |
| 79 | `i1d)]` ×5 | `T17.2` | UNMAPPED |
| 80 | `(i1d` ×5 | `R27.0` | UNMAPPED |
| 81 | `i1d` ×5 | `R27.1` | UNMAPPED |
| 82 | `i1d` ×5 | `R27.2` | UNMAPPED |
| 83 | `i1d)` ×5 | `R27.3` | UNMAPPED |
| 84 | `[(i5d` ×5 | `G0.id` | MAPPED |
| 85 | `i2d` ×5 | `G0.level` | MAPPED |
| 86 | `()` ×5 | `G0.extra0` | UNMAPPED |
| 87 | `()` ×5 | `G0.extra1` | UNMAPPED |
| 88 | `())` ×5 | `G0.extra2` | UNMAPPED |
| 89 | `(i6d` ×5 | `G1.id` | MAPPED |
| 90 | `i2d` ×5 | `G1.level` | MAPPED |
| 91 | `()` ×5 | `G1.extra0` | UNMAPPED |
| 92 | `()` ×5 | `G1.extra1` | UNMAPPED |
| 93 | `())` ×5 | `G1.extra2` | UNMAPPED |
| 94 | `(i6d` ×5 | `G2.id` | MAPPED |
| 95 | `i2d` ×5 | `G2.level` | MAPPED |
| 96 | `()` ×5 | `G2.extra0` | UNMAPPED |
| 97 | `()` ×5 | `G2.extra1` | UNMAPPED |
| 98 | `())` ×5 | `G2.extra2` | UNMAPPED |
| 99 | `(i2d` ×5 | `G3.id` | MAPPED |
| 100 | `i1d` ×5 | `G3.level` | MAPPED |
| 101 | `()` ×5 | `G3.extra0` | UNMAPPED |
| 102 | `()` ×5 | `G3.extra1` | UNMAPPED |
| 103 | `())` ×5 | `G3.extra2` | UNMAPPED |
| 104 | `(i5d` ×5 | `G4.id` | MAPPED |
| 105 | `i2d` ×5 | `G4.level` | MAPPED |
| 106 | `(i4d` ×5 | `G4.extra0.0` | UNMAPPED |
| 107 | `i1d` ×5 | `G4.extra0.1` | UNMAPPED |
| 108 | `i1d)` ×5 | `G4.extra0.2` | UNMAPPED |
| 109 | `()` ×5 | `G4.extra1` | UNMAPPED |
| 110 | `())` ×5 | `G4.extra2` | UNMAPPED |
| 111 | `(i6d` ×5 | `G5.id` | MAPPED |
| 112 | `i2d` ×5 | `G5.level` | MAPPED |
| 113 | `()` ×5 | `G5.extra0` | UNMAPPED |
| 114 | `()` ×5 | `G5.extra1` | UNMAPPED |
| 115 | `())` ×5 | `G5.extra2` | UNMAPPED |
| 116 | `(i6d` ×5 | `G6.id` | MAPPED |
| 117 | `i2d` ×5 | `G6.level` | MAPPED |
| 118 | `()` ×5 | `G6.extra0` | UNMAPPED |
| 119 | `()` ×5 | `G6.extra1` | UNMAPPED |
| 120 | `())` ×5 | `G6.extra2` | UNMAPPED |
| 121 | `(i6d` ×5 | `G7.id` | MAPPED |
| 122 | `i2d` ×5 | `G7.level` | MAPPED |
| 123 | `()` ×5 | `G7.extra0` | UNMAPPED |
| 124 | `()` ×5 | `G7.extra1` | UNMAPPED |
| 125 | `())` ×5 | `G7.extra2` | UNMAPPED |
| 126 | `(i6d` ×5 | `G8.id` | MAPPED |
| 127 | `i2d` ×5 | `G8.level` | MAPPED |
| 128 | `(i3d` ×5 | `G8.extra0.0` | UNMAPPED |
| 129 | `i1d` ×5 | `G8.extra0.1` | UNMAPPED |
| 130 | `i1d)` ×5 | `G8.extra0.2` | UNMAPPED |
| 131 | `()` ×5 | `G8.extra1` | UNMAPPED |
| 132 | `())` ×5 | `G8.extra2` | UNMAPPED |
| 133 | `(i6d` ×5 | `G9.id` | MAPPED |
| 134 | `i2d` ×5 | `G9.level` | MAPPED |
| 135 | `()` ×5 | `G9.extra0` | UNMAPPED |
| 136 | `()` ×5 | `G9.extra1` | UNMAPPED |
| 137 | `())` ×5 | `G9.extra2` | UNMAPPED |
| 138 | `(i5d` ×5 | `G10.id` | MAPPED |
| 139 | `i2d` ×5 | `G10.level` | MAPPED |
| 140 | `()` ×5 | `G10.extra0` | UNMAPPED |
| 141 | `()` ×5 | `G10.extra1` | UNMAPPED |
| 142 | `())` ×5 | `G10.extra2` | UNMAPPED |
| 143 | `(i5d` ×5 | `G11.id` | MAPPED |
| 144 | `i2d` ×5 | `G11.level` | MAPPED |
| 145 | `()` ×5 | `G11.extra0` | UNMAPPED |
| 146 | `()` ×5 | `G11.extra1` | UNMAPPED |
| 147 | `())` ×5 | `G11.extra2` | UNMAPPED |
| 148 | `(i6d` ×5 | `G12.id` | MAPPED |
| 149 | `i2d` ×5 | `G12.level` | MAPPED |
| 150 | `()` ×5 | `G12.extra0` | UNMAPPED |
| 151 | `()` ×5 | `G12.extra1` | UNMAPPED |
| 152 | `())` ×5 | `G12.extra2` | UNMAPPED |
| 153 | `(i6d` ×5 | `G13.id` | MAPPED |
| 154 | `i2d` ×5 | `G13.level` | MAPPED |
| 155 | `()` ×5 | `G13.extra0` | UNMAPPED |
| 156 | `()` ×5 | `G13.extra1` | UNMAPPED |
| 157 | `())` ×5 | `G13.extra2` | UNMAPPED |
| 158 | `(i5d` ×5 | `G14.id` | MAPPED |
| 159 | `i2d` ×5 | `G14.level` | MAPPED |
| 160 | `()` ×5 | `G14.extra0` | UNMAPPED |
| 161 | `()` ×5 | `G14.extra1` | UNMAPPED |
| 162 | `())` ×5 | `G14.extra2` | UNMAPPED |
| 163 | `(i5d` ×5 | `G15.id` | MAPPED |
| 164 | `i2d` ×5 | `G15.level` | MAPPED |
| 165 | `(i4d` ×5 | `G15.extra0.0` | UNMAPPED |
| 166 | `i4d` ×5 | `G15.extra0.1` | UNMAPPED |
| 167 | `i1d)` ×5 | `G15.extra0.2` | UNMAPPED |
| 168 | `()` ×5 | `G15.extra1` | UNMAPPED |
| 169 | `())` ×5 | `G15.extra2` | UNMAPPED |
| 170 | `(i5d` ×5 | `G16.id` | MAPPED |
| 171 | `i2d` ×5 | `G16.level` | MAPPED |
| 172 | `()` ×5 | `G16.extra0` | UNMAPPED |
| 173 | `()` ×5 | `G16.extra1` | UNMAPPED |
| 174 | `())` ×5 | `G16.extra2` | UNMAPPED |
| 175 | `(i5d` ×5 | `G17.id` | MAPPED |
| 176 | `i2d` ×5 | `G17.level` | MAPPED |
| 177 | `()` ×5 | `G17.extra0` | UNMAPPED |
| 178 | `()` ×5 | `G17.extra1` | UNMAPPED |
| 179 | `())` ×5 | `G17.extra2` | UNMAPPED |
| 180 | `(i6d` ×5 | `G18.id` | MAPPED |
| 181 | `i2d` ×5 | `G18.level` | MAPPED |
| 182 | `()` ×5 | `G18.extra0` | UNMAPPED |
| 183 | `()` ×5 | `G18.extra1` | UNMAPPED |
| 184 | `())]` ×5 | `G18.extra2` | UNMAPPED |
| 185 | `[player-id` ×5 | `A0.caster` | MAPPED |
| 186 | `i2d` ×5 | `A0.spell` | MAPPED |
| 187 | `i1d` ×5 | `A0.stacks` | MAPPED |
| 188 | `player-id` ×5 | `A1.caster` | MAPPED |
| 189 | `i5d` ×5 | `A1.spell` | MAPPED |
| 190 | `i1d` ×5 | `A1.stacks` | MAPPED |
| 191 | `player-id` ×5 | `A2.caster` | MAPPED |
| 192 | `i7d` ×5 | `A2.spell` | MAPPED |
| 193 | `i1d` ×5 | `A2.stacks` | MAPPED |
| 194 | `player-id` ×5 | `A3.caster` | MAPPED |
| 195 | `i7d` ×5 | `A3.spell` | MAPPED |
| 196 | `i1d]` ×5 | `A3.stacks` | MAPPED |
| 197 | `i1d` ×5 | `R30` | UNMAPPED |
| 198 | `i1d` ×5 | `R31` | UNMAPPED |
| 199 | `i1d` ×5 | `R32` | UNMAPPED |
| 200 | `i1d` ×5 | `R33` | UNMAPPED |

### Flat width 202

Records: 3. MAPPED: 49. UNMAPPED: 153.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×3 | `event` | MAPPED |
| 1 | `player-id` ×3 | `PlayerID` | MAPPED |
| 2 | `i1d` ×3 | `S0` | UNMAPPED |
| 3 | `i3d` ×3 | `S1` | UNMAPPED |
| 4 | `i3d` ×3 | `S2` | UNMAPPED |
| 5 | `i3d` ×3 | `S3` | UNMAPPED |
| 6 | `i3d` ×3 | `S4` | UNMAPPED |
| 7 | `i3d` ×3 | `S5` | UNMAPPED |
| 8 | `i1d` ×3 | `S6` | UNMAPPED |
| 9 | `i1d` ×3 | `S7` | UNMAPPED |
| 10 | `i1d` ×3 | `S8` | UNMAPPED |
| 11 | `i2d` ×3 | `S9` | UNMAPPED |
| 12 | `i2d` ×3 | `S10` | UNMAPPED |
| 13 | `i2d` ×3 | `S11` | UNMAPPED |
| 14 | `i1d` ×3 | `S12` | UNMAPPED |
| 15 | `i1d` ×3 | `S13` | UNMAPPED |
| 16 | `i1d` ×3 | `S14` | UNMAPPED |
| 17 | `i1d` ×3 | `S15` | UNMAPPED |
| 18 | `i1d` ×3 | `S16` | UNMAPPED |
| 19 | `i1d` ×3 | `S17` | UNMAPPED |
| 20 | `i1d` ×3 | `S18` | UNMAPPED |
| 21 | `i1d` ×3 | `S19` | UNMAPPED |
| 22 | `i1d` ×3 | `S20` | UNMAPPED |
| 23 | `i1d` ×3 | `S21` | UNMAPPED |
| 24 | `i4d` ×3 | `S22` | UNMAPPED |
| 25 | `i4d` ×3 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×3 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×3 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×3 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×3 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×3 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×3 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×3 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×3 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×3 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×3 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×3 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×3 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×3 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×3 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×3 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×3 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×3 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×3 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×3 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×3 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×3 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×3 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×3 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×3 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×3 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×3 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×3 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×3 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×3 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×3 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×3 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×3 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×3 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×3 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×3 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×3 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×3 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×3 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×3 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×3 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×3 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×3 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×3 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×3 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×3 | `T14.2` | UNMAPPED |
| 71 | `(i6d` ×3 | `T15.0` | UNMAPPED |
| 72 | `i6d` ×3 | `T15.1` | UNMAPPED |
| 73 | `i1d)` ×3 | `T15.2` | UNMAPPED |
| 74 | `(i6d` ×3 | `T16.0` | UNMAPPED |
| 75 | `i6d` ×3 | `T16.1` | UNMAPPED |
| 76 | `i1d)` ×3 | `T16.2` | UNMAPPED |
| 77 | `(i6d` ×3 | `T17.0` | UNMAPPED |
| 78 | `i6d` ×3 | `T17.1` | UNMAPPED |
| 79 | `i1d)]` ×3 | `T17.2` | UNMAPPED |
| 80 | `(i1d` ×3 | `R27.0` | UNMAPPED |
| 81 | `i1d` ×3 | `R27.1` | UNMAPPED |
| 82 | `i1d` ×3 | `R27.2` | UNMAPPED |
| 83 | `i1d)` ×3 | `R27.3` | UNMAPPED |
| 84 | `[(i5d` ×3 | `G0.id` | MAPPED |
| 85 | `i2d` ×3 | `G0.level` | MAPPED |
| 86 | `()` ×3 | `G0.extra0` | UNMAPPED |
| 87 | `()` ×3 | `G0.extra1` | UNMAPPED |
| 88 | `())` ×3 | `G0.extra2` | UNMAPPED |
| 89 | `(i4d` ×3 | `G1.id` | MAPPED |
| 90 | `i2d` ×3 | `G1.level` | MAPPED |
| 91 | `()` ×3 | `G1.extra0` | UNMAPPED |
| 92 | `()` ×3 | `G1.extra1` | UNMAPPED |
| 93 | `())` ×3 | `G1.extra2` | UNMAPPED |
| 94 | `(i5d` ×3 | `G2.id` | MAPPED |
| 95 | `i2d` ×3 | `G2.level` | MAPPED |
| 96 | `()` ×3 | `G2.extra0` | UNMAPPED |
| 97 | `()` ×3 | `G2.extra1` | UNMAPPED |
| 98 | `())` ×3 | `G2.extra2` | UNMAPPED |
| 99 | `(i4d` ×3 | `G3.id` | MAPPED |
| 100 | `i2d` ×3 | `G3.level` | MAPPED |
| 101 | `()` ×3 | `G3.extra0` | UNMAPPED |
| 102 | `()` ×3 | `G3.extra1` | UNMAPPED |
| 103 | `())` ×3 | `G3.extra2` | UNMAPPED |
| 104 | `(i5d` ×3 | `G4.id` | MAPPED |
| 105 | `i2d` ×3 | `G4.level` | MAPPED |
| 106 | `(i4d` ×3 | `G4.extra0.0` | UNMAPPED |
| 107 | `i1d` ×3 | `G4.extra0.1` | UNMAPPED |
| 108 | `i1d)` ×3 | `G4.extra0.2` | UNMAPPED |
| 109 | `()` ×3 | `G4.extra1` | UNMAPPED |
| 110 | `())` ×3 | `G4.extra2` | UNMAPPED |
| 111 | `(i5d` ×3 | `G5.id` | MAPPED |
| 112 | `i2d` ×3 | `G5.level` | MAPPED |
| 113 | `()` ×3 | `G5.extra0` | UNMAPPED |
| 114 | `()` ×3 | `G5.extra1` | UNMAPPED |
| 115 | `())` ×3 | `G5.extra2` | UNMAPPED |
| 116 | `(i5d` ×3 | `G6.id` | MAPPED |
| 117 | `i2d` ×3 | `G6.level` | MAPPED |
| 118 | `(i4d` ×3 | `G6.extra0.0` | UNMAPPED |
| 119 | `i1d` ×3 | `G6.extra0.1` | UNMAPPED |
| 120 | `i1d)` ×3 | `G6.extra0.2` | UNMAPPED |
| 121 | `()` ×3 | `G6.extra1` | UNMAPPED |
| 122 | `())` ×3 | `G6.extra2` | UNMAPPED |
| 123 | `(i5d` ×3 | `G7.id` | MAPPED |
| 124 | `i2d` ×3 | `G7.level` | MAPPED |
| 125 | `(i4d` ×3 | `G7.extra0.0` | UNMAPPED |
| 126 | `i1d` ×3 | `G7.extra0.1` | UNMAPPED |
| 127 | `i1d)` ×3 | `G7.extra0.2` | UNMAPPED |
| 128 | `()` ×3 | `G7.extra1` | UNMAPPED |
| 129 | `())` ×3 | `G7.extra2` | UNMAPPED |
| 130 | `(i5d` ×3 | `G8.id` | MAPPED |
| 131 | `i2d` ×3 | `G8.level` | MAPPED |
| 132 | `()` ×3 | `G8.extra0` | UNMAPPED |
| 133 | `()` ×3 | `G8.extra1` | UNMAPPED |
| 134 | `())` ×3 | `G8.extra2` | UNMAPPED |
| 135 | `(i5d` ×3 | `G9.id` | MAPPED |
| 136 | `i2d` ×3 | `G9.level` | MAPPED |
| 137 | `(i4d` ×3 | `G9.extra0.0` | UNMAPPED |
| 138 | `i1d` ×3 | `G9.extra0.1` | UNMAPPED |
| 139 | `i1d)` ×3 | `G9.extra0.2` | UNMAPPED |
| 140 | `()` ×3 | `G9.extra1` | UNMAPPED |
| 141 | `())` ×3 | `G9.extra2` | UNMAPPED |
| 142 | `(i4d` ×3 | `G10.id` | MAPPED |
| 143 | `i2d` ×3 | `G10.level` | MAPPED |
| 144 | `()` ×3 | `G10.extra0` | UNMAPPED |
| 145 | `()` ×3 | `G10.extra1` | UNMAPPED |
| 146 | `())` ×3 | `G10.extra2` | UNMAPPED |
| 147 | `(i5d` ×3 | `G11.id` | MAPPED |
| 148 | `i2d` ×3 | `G11.level` | MAPPED |
| 149 | `()` ×3 | `G11.extra0` | UNMAPPED |
| 150 | `()` ×3 | `G11.extra1` | UNMAPPED |
| 151 | `())` ×3 | `G11.extra2` | UNMAPPED |
| 152 | `(i6d` ×3 | `G12.id` | MAPPED |
| 153 | `i2d` ×3 | `G12.level` | MAPPED |
| 154 | `()` ×3 | `G12.extra0` | UNMAPPED |
| 155 | `()` ×3 | `G12.extra1` | UNMAPPED |
| 156 | `())` ×3 | `G12.extra2` | UNMAPPED |
| 157 | `(i5d` ×3 | `G13.id` | MAPPED |
| 158 | `i2d` ×3 | `G13.level` | MAPPED |
| 159 | `()` ×3 | `G13.extra0` | UNMAPPED |
| 160 | `()` ×3 | `G13.extra1` | UNMAPPED |
| 161 | `())` ×3 | `G13.extra2` | UNMAPPED |
| 162 | `(i6d` ×3 | `G14.id` | MAPPED |
| 163 | `i2d` ×3 | `G14.level` | MAPPED |
| 164 | `()` ×3 | `G14.extra0` | UNMAPPED |
| 165 | `()` ×3 | `G14.extra1` | UNMAPPED |
| 166 | `())` ×3 | `G14.extra2` | UNMAPPED |
| 167 | `(i5d` ×3 | `G15.id` | MAPPED |
| 168 | `i2d` ×3 | `G15.level` | MAPPED |
| 169 | `()` ×3 | `G15.extra0` | UNMAPPED |
| 170 | `()` ×3 | `G15.extra1` | UNMAPPED |
| 171 | `())` ×3 | `G15.extra2` | UNMAPPED |
| 172 | `(i1d` ×3 | `G16.id` | MAPPED |
| 173 | `i1d` ×3 | `G16.level` | MAPPED |
| 174 | `()` ×3 | `G16.extra0` | UNMAPPED |
| 175 | `()` ×3 | `G16.extra1` | UNMAPPED |
| 176 | `())` ×3 | `G16.extra2` | UNMAPPED |
| 177 | `(i5d` ×3 | `G17.id` | MAPPED |
| 178 | `i2d` ×3 | `G17.level` | MAPPED |
| 179 | `(i3d` ×3 | `G17.extra0.0` | UNMAPPED |
| 180 | `i1d` ×3 | `G17.extra0.1` | UNMAPPED |
| 181 | `i1d)` ×3 | `G17.extra0.2` | UNMAPPED |
| 182 | `()` ×3 | `G17.extra1` | UNMAPPED |
| 183 | `())` ×3 | `G17.extra2` | UNMAPPED |
| 184 | `(i1d` ×3 | `G18.id` | MAPPED |
| 185 | `i1d` ×3 | `G18.level` | MAPPED |
| 186 | `()` ×3 | `G18.extra0` | UNMAPPED |
| 187 | `()` ×3 | `G18.extra1` | UNMAPPED |
| 188 | `())]` ×3 | `G18.extra2` | UNMAPPED |
| 189 | `[player-id` ×3 | `A0.caster` | MAPPED |
| 190 | `i7d` ×3 | `A0.spell` | MAPPED |
| 191 | `i1d` ×3 | `A0.stacks` | MAPPED |
| 192 | `player-id` ×3 | `A1.caster` | MAPPED |
| 193 | `i6d` ×3 | `A1.spell` | MAPPED |
| 194 | `i1d` ×3 | `A1.stacks` | MAPPED |
| 195 | `player-id` ×3 | `A2.caster` | MAPPED |
| 196 | `i7d` ×3 | `A2.spell` | MAPPED |
| 197 | `i1d]` ×3 | `A2.stacks` | MAPPED |
| 198 | `i1d` ×3 | `R30` | UNMAPPED |
| 199 | `i1d` ×3 | `R31` | UNMAPPED |
| 200 | `i1d` ×3 | `R32` | UNMAPPED |
| 201 | `i1d` ×3 | `R33` | UNMAPPED |

### Flat width 204

Records: 5. MAPPED: 52. UNMAPPED: 152.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×5 | `event` | MAPPED |
| 1 | `player-id` ×5 | `PlayerID` | MAPPED |
| 2 | `i1d` ×5 | `S0` | UNMAPPED |
| 3 | `i2d` ×5 | `S1` | UNMAPPED |
| 4 | `i2d` ×5 | `S2` | UNMAPPED |
| 5 | `i3d` ×5 | `S3` | UNMAPPED |
| 6 | `i3d` ×5 | `S4` | UNMAPPED |
| 7 | `i3d` ×5 | `S5` | UNMAPPED |
| 8 | `i1d` ×5 | `S6` | UNMAPPED |
| 9 | `i1d` ×5 | `S7` | UNMAPPED |
| 10 | `i1d` ×5 | `S8` | UNMAPPED |
| 11 | `i2d` ×5 | `S9` | UNMAPPED |
| 12 | `i2d` ×5 | `S10` | UNMAPPED |
| 13 | `i2d` ×5 | `S11` | UNMAPPED |
| 14 | `i1d` ×5 | `S12` | UNMAPPED |
| 15 | `i1d` ×5 | `S13` | UNMAPPED |
| 16 | `i1d` ×5 | `S14` | UNMAPPED |
| 17 | `i1d` ×5 | `S15` | UNMAPPED |
| 18 | `i1d` ×5 | `S16` | UNMAPPED |
| 19 | `i1d` ×5 | `S17` | UNMAPPED |
| 20 | `i1d` ×5 | `S18` | UNMAPPED |
| 21 | `i1d` ×5 | `S19` | UNMAPPED |
| 22 | `i1d` ×5 | `S20` | UNMAPPED |
| 23 | `i1d` ×5 | `S21` | UNMAPPED |
| 24 | `i3d` ×1; `i4d` ×4 | `S22` | UNMAPPED |
| 25 | `i4d` ×5 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×5 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×5 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×5 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×5 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×5 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×5 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×5 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×5 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×5 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×5 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×5 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×5 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×5 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×5 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×5 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×5 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×5 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×5 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×5 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×5 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×5 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×5 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×5 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×5 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×5 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×5 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×5 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×5 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×5 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×5 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×5 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×5 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×5 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×5 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×5 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×5 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×5 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×5 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×5 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×5 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×5 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×5 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×5 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×5 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×5 | `T14.2` | UNMAPPED |
| 71 | `(i6d` ×5 | `T15.0` | UNMAPPED |
| 72 | `i6d` ×5 | `T15.1` | UNMAPPED |
| 73 | `i1d)` ×5 | `T15.2` | UNMAPPED |
| 74 | `(i6d` ×5 | `T16.0` | UNMAPPED |
| 75 | `i6d` ×5 | `T16.1` | UNMAPPED |
| 76 | `i1d)` ×5 | `T16.2` | UNMAPPED |
| 77 | `(i6d` ×5 | `T17.0` | UNMAPPED |
| 78 | `i6d` ×5 | `T17.1` | UNMAPPED |
| 79 | `i1d)` ×5 | `T17.2` | UNMAPPED |
| 80 | `(i6d` ×5 | `T18.0` | UNMAPPED |
| 81 | `i6d` ×5 | `T18.1` | UNMAPPED |
| 82 | `i1d)]` ×5 | `T18.2` | UNMAPPED |
| 83 | `(i1d` ×5 | `R27.0` | UNMAPPED |
| 84 | `i1d` ×5 | `R27.1` | UNMAPPED |
| 85 | `i1d` ×5 | `R27.2` | UNMAPPED |
| 86 | `i1d)` ×5 | `R27.3` | UNMAPPED |
| 87 | `[(i5d` ×5 | `G0.id` | MAPPED |
| 88 | `i2d` ×5 | `G0.level` | MAPPED |
| 89 | `()` ×5 | `G0.extra0` | UNMAPPED |
| 90 | `()` ×5 | `G0.extra1` | UNMAPPED |
| 91 | `())` ×5 | `G0.extra2` | UNMAPPED |
| 92 | `(i5d` ×5 | `G1.id` | MAPPED |
| 93 | `i2d` ×5 | `G1.level` | MAPPED |
| 94 | `()` ×5 | `G1.extra0` | UNMAPPED |
| 95 | `()` ×5 | `G1.extra1` | UNMAPPED |
| 96 | `())` ×5 | `G1.extra2` | UNMAPPED |
| 97 | `(i5d` ×5 | `G2.id` | MAPPED |
| 98 | `i2d` ×5 | `G2.level` | MAPPED |
| 99 | `()` ×5 | `G2.extra0` | UNMAPPED |
| 100 | `()` ×5 | `G2.extra1` | UNMAPPED |
| 101 | `())` ×5 | `G2.extra2` | UNMAPPED |
| 102 | `(i4d` ×5 | `G3.id` | MAPPED |
| 103 | `i1d` ×5 | `G3.level` | MAPPED |
| 104 | `()` ×5 | `G3.extra0` | UNMAPPED |
| 105 | `()` ×5 | `G3.extra1` | UNMAPPED |
| 106 | `())` ×5 | `G3.extra2` | UNMAPPED |
| 107 | `(i5d` ×5 | `G4.id` | MAPPED |
| 108 | `i2d` ×5 | `G4.level` | MAPPED |
| 109 | `(i3d` ×5 | `G4.extra0.0` | UNMAPPED |
| 110 | `i1d` ×5 | `G4.extra0.1` | UNMAPPED |
| 111 | `i1d)` ×5 | `G4.extra0.2` | UNMAPPED |
| 112 | `()` ×5 | `G4.extra1` | UNMAPPED |
| 113 | `())` ×5 | `G4.extra2` | UNMAPPED |
| 114 | `(i6d` ×5 | `G5.id` | MAPPED |
| 115 | `i2d` ×5 | `G5.level` | MAPPED |
| 116 | `()` ×5 | `G5.extra0` | UNMAPPED |
| 117 | `()` ×5 | `G5.extra1` | UNMAPPED |
| 118 | `())` ×5 | `G5.extra2` | UNMAPPED |
| 119 | `(i5d` ×5 | `G6.id` | MAPPED |
| 120 | `i2d` ×5 | `G6.level` | MAPPED |
| 121 | `()` ×5 | `G6.extra0` | UNMAPPED |
| 122 | `()` ×5 | `G6.extra1` | UNMAPPED |
| 123 | `())` ×5 | `G6.extra2` | UNMAPPED |
| 124 | `(i5d` ×5 | `G7.id` | MAPPED |
| 125 | `i2d` ×5 | `G7.level` | MAPPED |
| 126 | `(i4d` ×5 | `G7.extra0.0` | UNMAPPED |
| 127 | `i1d` ×5 | `G7.extra0.1` | UNMAPPED |
| 128 | `i1d)` ×5 | `G7.extra0.2` | UNMAPPED |
| 129 | `()` ×5 | `G7.extra1` | UNMAPPED |
| 130 | `())` ×5 | `G7.extra2` | UNMAPPED |
| 131 | `(i6d` ×5 | `G8.id` | MAPPED |
| 132 | `i2d` ×5 | `G8.level` | MAPPED |
| 133 | `()` ×5 | `G8.extra0` | UNMAPPED |
| 134 | `()` ×5 | `G8.extra1` | UNMAPPED |
| 135 | `())` ×5 | `G8.extra2` | UNMAPPED |
| 136 | `(i6d` ×5 | `G9.id` | MAPPED |
| 137 | `i2d` ×5 | `G9.level` | MAPPED |
| 138 | `()` ×5 | `G9.extra0` | UNMAPPED |
| 139 | `()` ×5 | `G9.extra1` | UNMAPPED |
| 140 | `())` ×5 | `G9.extra2` | UNMAPPED |
| 141 | `(i5d` ×5 | `G10.id` | MAPPED |
| 142 | `i2d` ×5 | `G10.level` | MAPPED |
| 143 | `()` ×5 | `G10.extra0` | UNMAPPED |
| 144 | `()` ×5 | `G10.extra1` | UNMAPPED |
| 145 | `())` ×5 | `G10.extra2` | UNMAPPED |
| 146 | `(i5d` ×5 | `G11.id` | MAPPED |
| 147 | `i2d` ×5 | `G11.level` | MAPPED |
| 148 | `()` ×5 | `G11.extra0` | UNMAPPED |
| 149 | `()` ×5 | `G11.extra1` | UNMAPPED |
| 150 | `())` ×5 | `G11.extra2` | UNMAPPED |
| 151 | `(i5d` ×5 | `G12.id` | MAPPED |
| 152 | `i2d` ×5 | `G12.level` | MAPPED |
| 153 | `()` ×5 | `G12.extra0` | UNMAPPED |
| 154 | `()` ×5 | `G12.extra1` | UNMAPPED |
| 155 | `())` ×5 | `G12.extra2` | UNMAPPED |
| 156 | `(i6d` ×5 | `G13.id` | MAPPED |
| 157 | `i2d` ×5 | `G13.level` | MAPPED |
| 158 | `()` ×5 | `G13.extra0` | UNMAPPED |
| 159 | `()` ×5 | `G13.extra1` | UNMAPPED |
| 160 | `())` ×5 | `G13.extra2` | UNMAPPED |
| 161 | `(i5d` ×5 | `G14.id` | MAPPED |
| 162 | `i2d` ×5 | `G14.level` | MAPPED |
| 163 | `()` ×5 | `G14.extra0` | UNMAPPED |
| 164 | `()` ×5 | `G14.extra1` | UNMAPPED |
| 165 | `())` ×5 | `G14.extra2` | UNMAPPED |
| 166 | `(i5d` ×5 | `G15.id` | MAPPED |
| 167 | `i2d` ×5 | `G15.level` | MAPPED |
| 168 | `(i4d` ×5 | `G15.extra0.0` | UNMAPPED |
| 169 | `i1d` ×5 | `G15.extra0.1` | UNMAPPED |
| 170 | `i1d)` ×5 | `G15.extra0.2` | UNMAPPED |
| 171 | `()` ×5 | `G15.extra1` | UNMAPPED |
| 172 | `())` ×5 | `G15.extra2` | UNMAPPED |
| 173 | `(i5d` ×5 | `G16.id` | MAPPED |
| 174 | `i2d` ×5 | `G16.level` | MAPPED |
| 175 | `()` ×5 | `G16.extra0` | UNMAPPED |
| 176 | `()` ×5 | `G16.extra1` | UNMAPPED |
| 177 | `())` ×5 | `G16.extra2` | UNMAPPED |
| 178 | `(i5d` ×5 | `G17.id` | MAPPED |
| 179 | `i2d` ×5 | `G17.level` | MAPPED |
| 180 | `()` ×5 | `G17.extra0` | UNMAPPED |
| 181 | `()` ×5 | `G17.extra1` | UNMAPPED |
| 182 | `())` ×5 | `G17.extra2` | UNMAPPED |
| 183 | `(i4d` ×5 | `G18.id` | MAPPED |
| 184 | `i1d` ×5 | `G18.level` | MAPPED |
| 185 | `()` ×5 | `G18.extra0` | UNMAPPED |
| 186 | `()` ×5 | `G18.extra1` | UNMAPPED |
| 187 | `())]` ×5 | `G18.extra2` | UNMAPPED |
| 188 | `[unit-id` ×5 | `A0.caster` | MAPPED |
| 189 | `i6d` ×5 | `A0.spell` | MAPPED |
| 190 | `i1d` ×5 | `A0.stacks` | MAPPED |
| 191 | `player-id` ×5 | `A1.caster` | MAPPED |
| 192 | `i7d` ×5 | `A1.spell` | MAPPED |
| 193 | `i1d` ×5 | `A1.stacks` | MAPPED |
| 194 | `player-id` ×5 | `A2.caster` | MAPPED |
| 195 | `i6d` ×5 | `A2.spell` | MAPPED |
| 196 | `i1d` ×5 | `A2.stacks` | MAPPED |
| 197 | `player-id` ×5 | `A3.caster` | MAPPED |
| 198 | `i6d` ×5 | `A3.spell` | MAPPED |
| 199 | `i1d]` ×5 | `A3.stacks` | MAPPED |
| 200 | `i1d` ×5 | `R30` | UNMAPPED |
| 201 | `i1d` ×5 | `R31` | UNMAPPED |
| 202 | `i1d` ×5 | `R32` | UNMAPPED |
| 203 | `i1d` ×5 | `R33` | UNMAPPED |

### Flat width 206

Records: 5. MAPPED: 46. UNMAPPED: 160.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×5 | `event` | MAPPED |
| 1 | `player-id` ×5 | `PlayerID` | MAPPED |
| 2 | `i1d` ×5 | `S0` | UNMAPPED |
| 3 | `i3d` ×5 | `S1` | UNMAPPED |
| 4 | `i3d` ×5 | `S2` | UNMAPPED |
| 5 | `i3d` ×5 | `S3` | UNMAPPED |
| 6 | `i2d` ×5 | `S4` | UNMAPPED |
| 7 | `i2d` ×5 | `S5` | UNMAPPED |
| 8 | `i1d` ×5 | `S6` | UNMAPPED |
| 9 | `i1d` ×5 | `S7` | UNMAPPED |
| 10 | `i1d` ×5 | `S8` | UNMAPPED |
| 11 | `i2d` ×5 | `S9` | UNMAPPED |
| 12 | `i2d` ×5 | `S10` | UNMAPPED |
| 13 | `i2d` ×5 | `S11` | UNMAPPED |
| 14 | `i1d` ×5 | `S12` | UNMAPPED |
| 15 | `i1d` ×5 | `S13` | UNMAPPED |
| 16 | `i1d` ×5 | `S14` | UNMAPPED |
| 17 | `i1d` ×5 | `S15` | UNMAPPED |
| 18 | `i1d` ×5 | `S16` | UNMAPPED |
| 19 | `i1d` ×5 | `S17` | UNMAPPED |
| 20 | `i1d` ×5 | `S18` | UNMAPPED |
| 21 | `i1d` ×5 | `S19` | UNMAPPED |
| 22 | `i1d` ×5 | `S20` | UNMAPPED |
| 23 | `i1d` ×5 | `S21` | UNMAPPED |
| 24 | `i4d` ×5 | `S22` | UNMAPPED |
| 25 | `i4d` ×5 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×5 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×5 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×5 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×5 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×5 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×5 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×5 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×5 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×5 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×5 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×5 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×5 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×5 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×5 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×5 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×5 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×5 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×5 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×5 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×5 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×5 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×5 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×5 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×5 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×5 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×5 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×5 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×5 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×5 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×5 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×5 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×5 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×5 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×5 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×5 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×5 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×5 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×5 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×5 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×5 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×5 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×5 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×5 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×5 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×5 | `T14.2` | UNMAPPED |
| 71 | `(i6d` ×5 | `T15.0` | UNMAPPED |
| 72 | `i6d` ×5 | `T15.1` | UNMAPPED |
| 73 | `i1d)` ×5 | `T15.2` | UNMAPPED |
| 74 | `(i6d` ×5 | `T16.0` | UNMAPPED |
| 75 | `i6d` ×5 | `T16.1` | UNMAPPED |
| 76 | `i1d)` ×5 | `T16.2` | UNMAPPED |
| 77 | `(i6d` ×5 | `T17.0` | UNMAPPED |
| 78 | `i6d` ×5 | `T17.1` | UNMAPPED |
| 79 | `i1d)` ×5 | `T17.2` | UNMAPPED |
| 80 | `(i6d` ×5 | `T18.0` | UNMAPPED |
| 81 | `i6d` ×5 | `T18.1` | UNMAPPED |
| 82 | `i1d)]` ×5 | `T18.2` | UNMAPPED |
| 83 | `(i1d` ×5 | `R27.0` | UNMAPPED |
| 84 | `i1d` ×5 | `R27.1` | UNMAPPED |
| 85 | `i1d` ×5 | `R27.2` | UNMAPPED |
| 86 | `i1d)` ×5 | `R27.3` | UNMAPPED |
| 87 | `[(i5d` ×5 | `G0.id` | MAPPED |
| 88 | `i2d` ×5 | `G0.level` | MAPPED |
| 89 | `()` ×5 | `G0.extra0` | UNMAPPED |
| 90 | `()` ×5 | `G0.extra1` | UNMAPPED |
| 91 | `())` ×5 | `G0.extra2` | UNMAPPED |
| 92 | `(i5d` ×5 | `G1.id` | MAPPED |
| 93 | `i2d` ×5 | `G1.level` | MAPPED |
| 94 | `()` ×5 | `G1.extra0` | UNMAPPED |
| 95 | `()` ×5 | `G1.extra1` | UNMAPPED |
| 96 | `())` ×5 | `G1.extra2` | UNMAPPED |
| 97 | `(i5d` ×5 | `G2.id` | MAPPED |
| 98 | `i2d` ×5 | `G2.level` | MAPPED |
| 99 | `()` ×5 | `G2.extra0` | UNMAPPED |
| 100 | `()` ×5 | `G2.extra1` | UNMAPPED |
| 101 | `())` ×5 | `G2.extra2` | UNMAPPED |
| 102 | `(i6d` ×5 | `G3.id` | MAPPED |
| 103 | `i2d` ×5 | `G3.level` | MAPPED |
| 104 | `()` ×5 | `G3.extra0` | UNMAPPED |
| 105 | `()` ×5 | `G3.extra1` | UNMAPPED |
| 106 | `())` ×5 | `G3.extra2` | UNMAPPED |
| 107 | `(i6d` ×5 | `G4.id` | MAPPED |
| 108 | `i2d` ×5 | `G4.level` | MAPPED |
| 109 | `(i3d` ×5 | `G4.extra0.0` | UNMAPPED |
| 110 | `i1d` ×5 | `G4.extra0.1` | UNMAPPED |
| 111 | `i1d)` ×5 | `G4.extra0.2` | UNMAPPED |
| 112 | `()` ×5 | `G4.extra1` | UNMAPPED |
| 113 | `())` ×5 | `G4.extra2` | UNMAPPED |
| 114 | `(i5d` ×5 | `G5.id` | MAPPED |
| 115 | `i2d` ×5 | `G5.level` | MAPPED |
| 116 | `()` ×5 | `G5.extra0` | UNMAPPED |
| 117 | `()` ×5 | `G5.extra1` | UNMAPPED |
| 118 | `())` ×5 | `G5.extra2` | UNMAPPED |
| 119 | `(i5d` ×5 | `G6.id` | MAPPED |
| 120 | `i2d` ×5 | `G6.level` | MAPPED |
| 121 | `(i4d` ×5 | `G6.extra0.0` | UNMAPPED |
| 122 | `i1d` ×5 | `G6.extra0.1` | UNMAPPED |
| 123 | `i1d)` ×5 | `G6.extra0.2` | UNMAPPED |
| 124 | `()` ×5 | `G6.extra1` | UNMAPPED |
| 125 | `())` ×5 | `G6.extra2` | UNMAPPED |
| 126 | `(i5d` ×5 | `G7.id` | MAPPED |
| 127 | `i2d` ×5 | `G7.level` | MAPPED |
| 128 | `(i3d` ×5 | `G7.extra0.0` | UNMAPPED |
| 129 | `i1d` ×5 | `G7.extra0.1` | UNMAPPED |
| 130 | `i1d)` ×5 | `G7.extra0.2` | UNMAPPED |
| 131 | `()` ×5 | `G7.extra1` | UNMAPPED |
| 132 | `())` ×5 | `G7.extra2` | UNMAPPED |
| 133 | `(i5d` ×5 | `G8.id` | MAPPED |
| 134 | `i2d` ×5 | `G8.level` | MAPPED |
| 135 | `(i3d` ×5 | `G8.extra0.0` | UNMAPPED |
| 136 | `i1d` ×5 | `G8.extra0.1` | UNMAPPED |
| 137 | `i1d)` ×5 | `G8.extra0.2` | UNMAPPED |
| 138 | `()` ×5 | `G8.extra1` | UNMAPPED |
| 139 | `())` ×5 | `G8.extra2` | UNMAPPED |
| 140 | `(i5d` ×5 | `G9.id` | MAPPED |
| 141 | `i2d` ×5 | `G9.level` | MAPPED |
| 142 | `(i4d` ×5 | `G9.extra0.0` | UNMAPPED |
| 143 | `i1d` ×5 | `G9.extra0.1` | UNMAPPED |
| 144 | `i1d)` ×5 | `G9.extra0.2` | UNMAPPED |
| 145 | `()` ×5 | `G9.extra1` | UNMAPPED |
| 146 | `())` ×5 | `G9.extra2` | UNMAPPED |
| 147 | `(i5d` ×5 | `G10.id` | MAPPED |
| 148 | `i2d` ×5 | `G10.level` | MAPPED |
| 149 | `()` ×5 | `G10.extra0` | UNMAPPED |
| 150 | `()` ×5 | `G10.extra1` | UNMAPPED |
| 151 | `())` ×5 | `G10.extra2` | UNMAPPED |
| 152 | `(i5d` ×5 | `G11.id` | MAPPED |
| 153 | `i2d` ×5 | `G11.level` | MAPPED |
| 154 | `()` ×5 | `G11.extra0` | UNMAPPED |
| 155 | `()` ×5 | `G11.extra1` | UNMAPPED |
| 156 | `())` ×5 | `G11.extra2` | UNMAPPED |
| 157 | `(i5d` ×5 | `G12.id` | MAPPED |
| 158 | `i2d` ×5 | `G12.level` | MAPPED |
| 159 | `()` ×5 | `G12.extra0` | UNMAPPED |
| 160 | `()` ×5 | `G12.extra1` | UNMAPPED |
| 161 | `())` ×5 | `G12.extra2` | UNMAPPED |
| 162 | `(i5d` ×5 | `G13.id` | MAPPED |
| 163 | `i2d` ×5 | `G13.level` | MAPPED |
| 164 | `()` ×5 | `G13.extra0` | UNMAPPED |
| 165 | `()` ×5 | `G13.extra1` | UNMAPPED |
| 166 | `())` ×5 | `G13.extra2` | UNMAPPED |
| 167 | `(i5d` ×5 | `G14.id` | MAPPED |
| 168 | `i2d` ×5 | `G14.level` | MAPPED |
| 169 | `()` ×5 | `G14.extra0` | UNMAPPED |
| 170 | `()` ×5 | `G14.extra1` | UNMAPPED |
| 171 | `())` ×5 | `G14.extra2` | UNMAPPED |
| 172 | `(i6d` ×5 | `G15.id` | MAPPED |
| 173 | `i2d` ×5 | `G15.level` | MAPPED |
| 174 | `(i1d` ×5 | `G15.extra0.0` | UNMAPPED |
| 175 | `i4d` ×5 | `G15.extra0.1` | UNMAPPED |
| 176 | `i1d)` ×5 | `G15.extra0.2` | UNMAPPED |
| 177 | `()` ×5 | `G15.extra1` | UNMAPPED |
| 178 | `())` ×5 | `G15.extra2` | UNMAPPED |
| 179 | `(i5d` ×5 | `G16.id` | MAPPED |
| 180 | `i2d` ×5 | `G16.level` | MAPPED |
| 181 | `(i4d` ×5 | `G16.extra0.0` | UNMAPPED |
| 182 | `i4d` ×5 | `G16.extra0.1` | UNMAPPED |
| 183 | `i1d)` ×5 | `G16.extra0.2` | UNMAPPED |
| 184 | `()` ×5 | `G16.extra1` | UNMAPPED |
| 185 | `())` ×5 | `G16.extra2` | UNMAPPED |
| 186 | `(i5d` ×5 | `G17.id` | MAPPED |
| 187 | `i2d` ×5 | `G17.level` | MAPPED |
| 188 | `()` ×5 | `G17.extra0` | UNMAPPED |
| 189 | `()` ×5 | `G17.extra1` | UNMAPPED |
| 190 | `())` ×5 | `G17.extra2` | UNMAPPED |
| 191 | `(i6d` ×5 | `G18.id` | MAPPED |
| 192 | `i2d` ×5 | `G18.level` | MAPPED |
| 193 | `()` ×5 | `G18.extra0` | UNMAPPED |
| 194 | `()` ×5 | `G18.extra1` | UNMAPPED |
| 195 | `())]` ×5 | `G18.extra2` | UNMAPPED |
| 196 | `[player-id` ×5 | `A0.caster` | MAPPED |
| 197 | `i4d` ×5 | `A0.spell` | MAPPED |
| 198 | `i1d` ×5 | `A0.stacks` | MAPPED |
| 199 | `player-id` ×5 | `A1.caster` | MAPPED |
| 200 | `i5d` ×5 | `A1.spell` | MAPPED |
| 201 | `i1d]` ×5 | `A1.stacks` | MAPPED |
| 202 | `i1d` ×5 | `R30` | UNMAPPED |
| 203 | `i1d` ×5 | `R31` | UNMAPPED |
| 204 | `i1d` ×5 | `R32` | UNMAPPED |
| 205 | `i1d` ×5 | `R33` | UNMAPPED |

### Flat width 208

Records: 2. MAPPED: 2. UNMAPPED: 206.

| p | Wire shape / digit-count range and occurrences | Decoder address / proposed meaning via legend | Status |
|---:|---|---|---|
| 0 | `event` ×2 | `event` | MAPPED |
| 1 | `player-id` ×2 | `PlayerID` | MAPPED |
| 2 | `i1d` ×2 | `S0` | UNMAPPED |
| 3 | `i3d` ×2 | `S1` | UNMAPPED |
| 4 | `i3d` ×2 | `S2` | UNMAPPED |
| 5 | `i3d` ×2 | `S3` | UNMAPPED |
| 6 | `i3d` ×2 | `S4` | UNMAPPED |
| 7 | `i3d` ×2 | `S5` | UNMAPPED |
| 8 | `i1d` ×2 | `S6` | UNMAPPED |
| 9 | `i1d` ×2 | `S7` | UNMAPPED |
| 10 | `i1d` ×2 | `S8` | UNMAPPED |
| 11 | `i2d` ×2 | `S9` | UNMAPPED |
| 12 | `i2d` ×2 | `S10` | UNMAPPED |
| 13 | `i2d` ×2 | `S11` | UNMAPPED |
| 14 | `i1d` ×2 | `S12` | UNMAPPED |
| 15 | `i1d` ×2 | `S13` | UNMAPPED |
| 16 | `i1d` ×2 | `S14` | UNMAPPED |
| 17 | `i1d` ×2 | `S15` | UNMAPPED |
| 18 | `i1d` ×2 | `S16` | UNMAPPED |
| 19 | `i1d` ×2 | `S17` | UNMAPPED |
| 20 | `i1d` ×2 | `S18` | UNMAPPED |
| 21 | `i1d` ×2 | `S19` | UNMAPPED |
| 22 | `i1d` ×2 | `S20` | UNMAPPED |
| 23 | `i1d` ×2 | `S21` | UNMAPPED |
| 24 | `i4d` ×2 | `S22` | UNMAPPED |
| 25 | `i4d` ×2 | `S23` | UNMAPPED |
| 26 | `[(i6d` ×2 | `T0.0` | UNMAPPED |
| 27 | `i6d` ×2 | `T0.1` | UNMAPPED |
| 28 | `i1d)` ×2 | `T0.2` | UNMAPPED |
| 29 | `(i6d` ×2 | `T1.0` | UNMAPPED |
| 30 | `i6d` ×2 | `T1.1` | UNMAPPED |
| 31 | `i1d)` ×2 | `T1.2` | UNMAPPED |
| 32 | `(i6d` ×2 | `T2.0` | UNMAPPED |
| 33 | `i6d` ×2 | `T2.1` | UNMAPPED |
| 34 | `i1d)` ×2 | `T2.2` | UNMAPPED |
| 35 | `(i6d` ×2 | `T3.0` | UNMAPPED |
| 36 | `i6d` ×2 | `T3.1` | UNMAPPED |
| 37 | `i1d)` ×2 | `T3.2` | UNMAPPED |
| 38 | `(i6d` ×2 | `T4.0` | UNMAPPED |
| 39 | `i6d` ×2 | `T4.1` | UNMAPPED |
| 40 | `i1d)` ×2 | `T4.2` | UNMAPPED |
| 41 | `(i6d` ×2 | `T5.0` | UNMAPPED |
| 42 | `i6d` ×2 | `T5.1` | UNMAPPED |
| 43 | `i1d)` ×2 | `T5.2` | UNMAPPED |
| 44 | `(i6d` ×2 | `T6.0` | UNMAPPED |
| 45 | `i6d` ×2 | `T6.1` | UNMAPPED |
| 46 | `i1d)` ×2 | `T6.2` | UNMAPPED |
| 47 | `(i6d` ×2 | `T7.0` | UNMAPPED |
| 48 | `i6d` ×2 | `T7.1` | UNMAPPED |
| 49 | `i1d)` ×2 | `T7.2` | UNMAPPED |
| 50 | `(i6d` ×2 | `T8.0` | UNMAPPED |
| 51 | `i6d` ×2 | `T8.1` | UNMAPPED |
| 52 | `i1d)` ×2 | `T8.2` | UNMAPPED |
| 53 | `(i6d` ×2 | `T9.0` | UNMAPPED |
| 54 | `i6d` ×2 | `T9.1` | UNMAPPED |
| 55 | `i1d)` ×2 | `T9.2` | UNMAPPED |
| 56 | `(i6d` ×2 | `T10.0` | UNMAPPED |
| 57 | `i6d` ×2 | `T10.1` | UNMAPPED |
| 58 | `i1d)` ×2 | `T10.2` | UNMAPPED |
| 59 | `(i6d` ×2 | `T11.0` | UNMAPPED |
| 60 | `i6d` ×2 | `T11.1` | UNMAPPED |
| 61 | `i1d)` ×2 | `T11.2` | UNMAPPED |
| 62 | `(i6d` ×2 | `T12.0` | UNMAPPED |
| 63 | `i6d` ×2 | `T12.1` | UNMAPPED |
| 64 | `i1d)` ×2 | `T12.2` | UNMAPPED |
| 65 | `(i6d` ×2 | `T13.0` | UNMAPPED |
| 66 | `i6d` ×2 | `T13.1` | UNMAPPED |
| 67 | `i1d)` ×2 | `T13.2` | UNMAPPED |
| 68 | `(i6d` ×2 | `T14.0` | UNMAPPED |
| 69 | `i6d` ×2 | `T14.1` | UNMAPPED |
| 70 | `i1d)` ×1; `i1d)]` ×1 | `T14.2` | UNMAPPED |
| 71 | `(i1d` ×1; `(i6d` ×1 | `T15.0` / `R27.0` | UNMAPPED |
| 72 | `i1d` ×1; `i6d` ×1 | `T15.1` / `R27.1` | UNMAPPED |
| 73 | `i1d` ×1; `i1d)` ×1 | `T15.2` / `R27.2` | UNMAPPED |
| 74 | `(i6d` ×1; `i1d)` ×1 | `T16.0` / `R27.3` | UNMAPPED |
| 75 | `[(i5d` ×1; `i6d` ×1 | `T16.1` / `G0.id` | UNMAPPED |
| 76 | `i1d)` ×1; `i2d` ×1 | `T16.2` / `G0.level` | UNMAPPED |
| 77 | `()` ×1; `(i6d` ×1 | `T17.0` / `G0.extra0` | UNMAPPED |
| 78 | `()` ×1; `i6d` ×1 | `T17.1` / `G0.extra1` | UNMAPPED |
| 79 | `())` ×1; `i1d)]` ×1 | `T17.2` / `G0.extra2` | UNMAPPED |
| 80 | `(i1d` ×1; `(i4d` ×1 | `R27.0` / `G1.id` | UNMAPPED |
| 81 | `i1d` ×1; `i2d` ×1 | `R27.1` / `G1.level` | UNMAPPED |
| 82 | `()` ×1; `i1d` ×1 | `R27.2` / `G1.extra0` | UNMAPPED |
| 83 | `()` ×1; `i1d)` ×1 | `R27.3` / `G1.extra1` | UNMAPPED |
| 84 | `())` ×1; `[(i5d` ×1 | `G0.id` / `G1.extra2` | UNMAPPED |
| 85 | `(i5d` ×1; `i2d` ×1 | `G0.level` / `G2.id` | UNMAPPED |
| 86 | `()` ×1; `i2d` ×1 | `G0.extra0` / `G2.level` | UNMAPPED |
| 87 | `()` ×2 | `G0.extra1` / `G2.extra0` | UNMAPPED |
| 88 | `()` ×1; `())` ×1 | `G0.extra2` / `G2.extra1` | UNMAPPED |
| 89 | `())` ×1; `(i4d` ×1 | `G1.id` / `G2.extra2` | UNMAPPED |
| 90 | `(i4d` ×1; `i2d` ×1 | `G1.level` / `G3.id` | UNMAPPED |
| 91 | `()` ×1; `i2d` ×1 | `G1.extra0` / `G3.level` | UNMAPPED |
| 92 | `()` ×2 | `G1.extra1` / `G3.extra0` | UNMAPPED |
| 93 | `()` ×1; `())` ×1 | `G1.extra2` / `G3.extra1` | UNMAPPED |
| 94 | `())` ×1; `(i5d` ×1 | `G2.id` / `G3.extra2` | UNMAPPED |
| 95 | `(i5d` ×1; `i2d` ×1 | `G2.level` / `G4.id` | UNMAPPED |
| 96 | `()` ×1; `i2d` ×1 | `G2.extra0` / `G4.level` | UNMAPPED |
| 97 | `()` ×1; `(i4d` ×1 | `G2.extra1` / `G4.extra0.0` | UNMAPPED |
| 98 | `())` ×1; `i1d` ×1 | `G2.extra2` / `G4.extra0.1` | UNMAPPED |
| 99 | `(i4d` ×1; `i1d)` ×1 | `G3.id` / `G4.extra0.2` | UNMAPPED |
| 100 | `()` ×1; `i2d` ×1 | `G3.level` / `G4.extra1` | UNMAPPED |
| 101 | `()` ×1; `())` ×1 | `G3.extra0` / `G4.extra2` | UNMAPPED |
| 102 | `()` ×1; `(i5d` ×1 | `G3.extra1` / `G5.id` | UNMAPPED |
| 103 | `())` ×1; `i2d` ×1 | `G3.extra2` / `G5.level` | UNMAPPED |
| 104 | `()` ×1; `(i5d` ×1 | `G4.id` / `G5.extra0` | UNMAPPED |
| 105 | `()` ×1; `i2d` ×1 | `G4.level` / `G5.extra1` | UNMAPPED |
| 106 | `())` ×1; `(i4d` ×1 | `G4.extra0.0` / `G5.extra2` | UNMAPPED |
| 107 | `(i5d` ×1; `i1d` ×1 | `G4.extra0.1` / `G6.id` | UNMAPPED |
| 108 | `i1d)` ×1; `i2d` ×1 | `G4.extra0.2` / `G6.level` | UNMAPPED |
| 109 | `()` ×1; `(i4d` ×1 | `G4.extra1` / `G6.extra0.0` | UNMAPPED |
| 110 | `())` ×1; `i1d` ×1 | `G4.extra2` / `G6.extra0.1` | UNMAPPED |
| 111 | `(i5d` ×1; `i1d)` ×1 | `G5.id` / `G6.extra0.2` | UNMAPPED |
| 112 | `()` ×1; `i2d` ×1 | `G5.level` / `G6.extra1` | UNMAPPED |
| 113 | `()` ×1; `())` ×1 | `G5.extra0` / `G6.extra2` | UNMAPPED |
| 114 | `()` ×1; `(i5d` ×1 | `G5.extra1` / `G7.id` | UNMAPPED |
| 115 | `())` ×1; `i2d` ×1 | `G5.extra2` / `G7.level` | UNMAPPED |
| 116 | `(i4d` ×1; `(i5d` ×1 | `G6.id` / `G7.extra0.0` | UNMAPPED |
| 117 | `i1d` ×1; `i2d` ×1 | `G6.level` / `G7.extra0.1` | UNMAPPED |
| 118 | `(i4d` ×1; `i1d)` ×1 | `G6.extra0.0` / `G7.extra0.2` | UNMAPPED |
| 119 | `()` ×1; `i1d` ×1 | `G6.extra0.1` / `G7.extra1` | UNMAPPED |
| 120 | `())` ×1; `i1d)` ×1 | `G6.extra0.2` / `G7.extra2` | UNMAPPED |
| 121 | `()` ×1; `(i5d` ×1 | `G6.extra1` / `G8.id` | UNMAPPED |
| 122 | `())` ×1; `i2d` ×1 | `G6.extra2` / `G8.level` | UNMAPPED |
| 123 | `()` ×1; `(i5d` ×1 | `G7.id` / `G8.extra0` | UNMAPPED |
| 124 | `()` ×1; `i2d` ×1 | `G7.level` / `G8.extra1` | UNMAPPED |
| 125 | `())` ×1; `(i4d` ×1 | `G7.extra0.0` / `G8.extra2` | UNMAPPED |
| 126 | `(i5d` ×1; `i1d` ×1 | `G7.extra0.1` / `G9.id` | UNMAPPED |
| 127 | `i1d)` ×1; `i2d` ×1 | `G7.extra0.2` / `G9.level` | UNMAPPED |
| 128 | `()` ×1; `(i4d` ×1 | `G7.extra1` / `G9.extra0.0` | UNMAPPED |
| 129 | `())` ×1; `i1d` ×1 | `G7.extra2` / `G9.extra0.1` | UNMAPPED |
| 130 | `(i5d` ×1; `i1d)` ×1 | `G8.id` / `G9.extra0.2` | UNMAPPED |
| 131 | `()` ×1; `i2d` ×1 | `G8.level` / `G9.extra1` | UNMAPPED |
| 132 | `()` ×1; `())` ×1 | `G8.extra0` / `G9.extra2` | UNMAPPED |
| 133 | `()` ×1; `(i4d` ×1 | `G8.extra1` / `G10.id` | UNMAPPED |
| 134 | `())` ×1; `i2d` ×1 | `G8.extra2` / `G10.level` | UNMAPPED |
| 135 | `()` ×1; `(i5d` ×1 | `G9.id` / `G10.extra0` | UNMAPPED |
| 136 | `()` ×1; `i2d` ×1 | `G9.level` / `G10.extra1` | UNMAPPED |
| 137 | `())` ×1; `(i4d` ×1 | `G9.extra0.0` / `G10.extra2` | UNMAPPED |
| 138 | `(i5d` ×1; `i1d` ×1 | `G9.extra0.1` / `G11.id` | UNMAPPED |
| 139 | `i1d)` ×1; `i2d` ×1 | `G9.extra0.2` / `G11.level` | UNMAPPED |
| 140 | `()` ×2 | `G9.extra1` / `G11.extra0` | UNMAPPED |
| 141 | `()` ×1; `())` ×1 | `G9.extra2` / `G11.extra1` | UNMAPPED |
| 142 | `())` ×1; `(i4d` ×1 | `G10.id` / `G11.extra2` | UNMAPPED |
| 143 | `(i6d` ×1; `i2d` ×1 | `G10.level` / `G12.id` | UNMAPPED |
| 144 | `()` ×1; `i2d` ×1 | `G10.extra0` / `G12.level` | UNMAPPED |
| 145 | `()` ×2 | `G10.extra1` / `G12.extra0` | UNMAPPED |
| 146 | `()` ×1; `())` ×1 | `G10.extra2` / `G12.extra1` | UNMAPPED |
| 147 | `())` ×1; `(i5d` ×1 | `G11.id` / `G12.extra2` | UNMAPPED |
| 148 | `(i5d` ×1; `i2d` ×1 | `G11.level` / `G13.id` | UNMAPPED |
| 149 | `()` ×1; `i2d` ×1 | `G11.extra0` / `G13.level` | UNMAPPED |
| 150 | `()` ×2 | `G11.extra1` / `G13.extra0` | UNMAPPED |
| 151 | `()` ×1; `())` ×1 | `G11.extra2` / `G13.extra1` | UNMAPPED |
| 152 | `())` ×1; `(i6d` ×1 | `G12.id` / `G13.extra2` | UNMAPPED |
| 153 | `(i6d` ×1; `i2d` ×1 | `G12.level` / `G14.id` | UNMAPPED |
| 154 | `()` ×1; `i2d` ×1 | `G12.extra0` / `G14.level` | UNMAPPED |
| 155 | `()` ×2 | `G12.extra1` / `G14.extra0` | UNMAPPED |
| 156 | `()` ×1; `())` ×1 | `G12.extra2` / `G14.extra1` | UNMAPPED |
| 157 | `())` ×1; `(i5d` ×1 | `G13.id` / `G14.extra2` | UNMAPPED |
| 158 | `(i5d` ×1; `i2d` ×1 | `G13.level` / `G15.id` | UNMAPPED |
| 159 | `()` ×1; `i2d` ×1 | `G13.extra0` / `G15.level` | UNMAPPED |
| 160 | `()` ×2 | `G13.extra1` / `G15.extra0` | UNMAPPED |
| 161 | `()` ×1; `())` ×1 | `G13.extra2` / `G15.extra1` | UNMAPPED |
| 162 | `())` ×1; `(i6d` ×1 | `G14.id` / `G15.extra2` | UNMAPPED |
| 163 | `(i1d` ×1; `i2d` ×1 | `G14.level` / `G16.id` | UNMAPPED |
| 164 | `()` ×1; `i1d` ×1 | `G14.extra0` / `G16.level` | UNMAPPED |
| 165 | `()` ×2 | `G14.extra1` / `G16.extra0` | UNMAPPED |
| 166 | `()` ×1; `())` ×1 | `G14.extra2` / `G16.extra1` | UNMAPPED |
| 167 | `())` ×1; `(i5d` ×1 | `G15.id` / `G16.extra2` | UNMAPPED |
| 168 | `(i5d` ×1; `i2d` ×1 | `G15.level` / `G17.id` | UNMAPPED |
| 169 | `()` ×1; `i2d` ×1 | `G15.extra0` / `G17.level` | UNMAPPED |
| 170 | `()` ×1; `(i3d` ×1 | `G15.extra1` / `G17.extra0.0` | UNMAPPED |
| 171 | `())` ×1; `i1d` ×1 | `G15.extra2` / `G17.extra0.1` | UNMAPPED |
| 172 | `(i1d` ×1; `i1d)` ×1 | `G16.id` / `G17.extra0.2` | UNMAPPED |
| 173 | `()` ×1; `i1d` ×1 | `G16.level` / `G17.extra1` | UNMAPPED |
| 174 | `()` ×1; `())` ×1 | `G16.extra0` / `G17.extra2` | UNMAPPED |
| 175 | `()` ×1; `(i1d` ×1 | `G16.extra1` / `G18.id` | UNMAPPED |
| 176 | `())` ×1; `i1d` ×1 | `G16.extra2` / `G18.level` | UNMAPPED |
| 177 | `()` ×1; `(i5d` ×1 | `G17.id` / `G18.extra0` | UNMAPPED |
| 178 | `()` ×1; `i2d` ×1 | `G17.level` / `G18.extra1` | UNMAPPED |
| 179 | `())]` ×1; `(i3d` ×1 | `G17.extra0.0` / `G18.extra2` | UNMAPPED |
| 180 | `[player-id` ×1; `i1d` ×1 | `G17.extra0.1` / `A0.caster` | UNMAPPED |
| 181 | `i1d)` ×1; `i6d` ×1 | `G17.extra0.2` / `A0.spell` | UNMAPPED |
| 182 | `()` ×1; `i1d` ×1 | `G17.extra1` / `A0.stacks` | UNMAPPED |
| 183 | `())` ×1; `unit-id` ×1 | `G17.extra2` / `A1.caster` | UNMAPPED |
| 184 | `(i1d` ×1; `i6d` ×1 | `G18.id` / `A1.spell` | UNMAPPED |
| 185 | `i1d` ×2 | `G18.level` / `A1.stacks` | UNMAPPED |
| 186 | `()` ×1; `player-id` ×1 | `G18.extra0` / `A2.caster` | UNMAPPED |
| 187 | `()` ×1; `i7d` ×1 | `G18.extra1` / `A2.spell` | UNMAPPED |
| 188 | `())]` ×1; `i1d` ×1 | `G18.extra2` / `A2.stacks` | UNMAPPED |
| 189 | `[player-id` ×1; `player-id` ×1 | `A0.caster` / `A3.caster` | UNMAPPED |
| 190 | `i7d` ×2 | `A0.spell` / `A3.spell` | UNMAPPED |
| 191 | `i1d` ×2 | `A0.stacks` / `A3.stacks` | UNMAPPED |
| 192 | `player-id` ×2 | `A1.caster` / `A4.caster` | UNMAPPED |
| 193 | `i6d` ×2 | `A1.spell` / `A4.spell` | UNMAPPED |
| 194 | `i1d` ×2 | `A1.stacks` / `A4.stacks` | UNMAPPED |
| 195 | `player-id` ×2 | `A2.caster` / `A5.caster` | UNMAPPED |
| 196 | `i7d` ×2 | `A2.spell` / `A5.spell` | UNMAPPED |
| 197 | `i1d` ×2 | `A2.stacks` / `A5.stacks` | UNMAPPED |
| 198 | `player-id` ×2 | `A3.caster` / `A6.caster` | UNMAPPED |
| 199 | `i7d` ×2 | `A3.spell` / `A6.spell` | UNMAPPED |
| 200 | `i1d` ×2 | `A3.stacks` / `A6.stacks` | UNMAPPED |
| 201 | `player-id` ×2 | `A4.caster` / `A7.caster` | UNMAPPED |
| 202 | `i7d` ×2 | `A4.spell` / `A7.spell` | UNMAPPED |
| 203 | `i1d]` ×2 | `A4.stacks` / `A7.stacks` | UNMAPPED |
| 204 | `i1d` ×2 | `R30` | UNMAPPED |
| 205 | `i1d` ×2 | `R31` | UNMAPPED |
| 206 | `i1d` ×2 | `R32` | UNMAPPED |
| 207 | `i1d` ×2 | `R33` | UNMAPPED |

## In-game confirmation checklist (not yet performed)

Use one consenting participant and retain the identity/value comparison privately.
A checked-off structural test is not a substitute for these comparisons.

1. Confirm client build `1.60.1` and capture a new snapshot with advanced logging
   enabled. Record the complete stat pane at the same moment, including buffs.
2. Compare the five primary attributes with `f[3:8]`, and armor with `f[24]`.
   Repeat after one controlled buff/equipment change; match changed positions,
   not just a plausible magnitude. Confirm faction separately for `f[2]`.
3. Compare defensive, critical and haste values with `f[8:24]` before naming any
   of those fields. Check whether logged integers are ratings, percentages or
   rounded values. An invariant sample cannot establish units or a zero meaning.
4. Record class and selected specialization, where applicable, to resolve
   `f[25]`. Do not infer a class/spec ID mapping using digit count or stability.
5. Compare talent point selections and spent points per tree with the tuple list at
   `f[26]`; identify each tuple member and prove any tree-total conversion.
   A permitted one-rank change can distinguish ranks and identifier fields.
6. Compare each gear tuple's ID and item level with the equipped item's tooltip
   and the equipped-slot order. Confirm empty slots separately. For permanent
   and temporary enchants, compare before/after snapshots independently; do not
   treat the three extras as mapped until the affected member is demonstrated.
7. Compare a known aura's caster and stack change with `f[29]`. Confirm an empty
   aura list independently. Leave `f[27]` and `f[30:34]` raw unless a separate
   controlled observation establishes their meanings.

## Step-one boundary

The committed test pins all 13 measured shapes, including the required 195,
199 and 204 widths, with independent synthetic values. It checks identity, all
24 numeric cells, every talent triple, all 19 gear ID/level pairs and their opaque
extras, every aura triple (including a non-player caster), empty aura lists and
all 34 raw fields. Distinct synthetic sentinels make offset or member swaps
observable. No production decoder change, new dependency, public private-log
fixture, pack writer, panel, lookup table or scoring change belongs to this step.

The structural map does not establish all field meanings. Follow-up work must
wait for the checks above; do not turn an UNMAPPED field into a public named stat
or enchant merely because it already appears in `Combatant.Raw` or `Stats`.
