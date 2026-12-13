# Officer-controlled avoidable scoring

The hosted `Raid rules` schema 1 document may include an optional `avoidable` object:

```json
{
  "enabled": true,
  "abilities": [
    {"encounterId": 3345, "spellId": 1328846, "enabled": false},
    {"encounterId": 3345, "spellId": 1263738, "enabled": true, "weight": 0.5}
  ],
  "progressBosses": [3337]
}
```

All three object keys are required when the section is present. Ability entries require integer-literal `encounterId`, integer-literal `spellId`, and boolean `enabled`; `weight` is optional and defaults to 1. Weights are finite numbers in [0,1]. The site's save refuses unknown keys, nulls, duplicate ability pairs, duplicate progress bosses, unknown bosses, and unknown or wrong-boss spells. The selectable pairs are mirrored with the site's vocabulary in `desktop/internal/raid/cfg/hosted-rules.json` and are exactly the avoidable and carrier mechanics enabled in `rules/raid/encounters-enabled.json`: Wild Slash (Bandalar), Rotting Spit, Boiling Water and Reeking Miasma (Gharalis). Heaven's Wrath is off in the rules, so it is not selectable. A selected mechanic must also exist in the actual loaded rule bundle.

The app never refuses the hosted document over this section. An ability entry or progress boss it cannot apply (any of the reasons above, a raw duplicate key or an out-of-range number inside it, or a pair the loaded bundle does not have) is dropped and the rest is kept; a section whose own shape is wrong is dropped whole (the built-in policy applies). The officers' other rules always apply. Two raw problems are not isolated: an unpaired surrogate escape or a value nested deeper than 16 levels refuses the whole document wherever it is, inside one entry too (the site's save refuses both, so a stored document never has them). An entry whose boss and ability are well formed claims that pair even when its weight is out of range, so a later entry for the same pair is dropped as a duplicate; the site's save checks in the same order and lists both, and a repeated pair never applies (fail-closed). Each drop is recorded with the site's reason and path: `cfg.Config.HostedAvoidableDropped`, a desktop log line naming the first refusals, and the worker's `score_config` note `avoidable_dropped:<n>`. Both counts are refusals, not entries: one entry with two problems counts 2, and the record keeps at most 50 refusals plus one `too_many_refusals`. While reading, the parser stops storing refusals inside an entry once that many are held there and cuts stored paths after 256 bytes (ending in "…"), so a hostile document costs memory linear in its size; what is applied and the record's reasons are unchanged.

Absent section, omitted abilities, and explicit weight 1 preserve the built-in behavior. Global off takes precedence over progress bosses, which take precedence over per-ability settings. Progress bosses exclude avoidable scoring on both kills and wipes. This section does not change night wipe weighting or its cap.

The multiplier applies to each ability's admitted damage/max-health penalty, or to its carrier-splash penalty, before summing and applying the existing score floor. Disabled or zero-weight abilities are excluded. When no enabled ability remains for a role, avoidable is unmeasured, not a free perfect score. Officers cannot create a new mechanic, amplify a penalty, change a mechanic's role or reaction/exemption rules, reclassify a death, or disable generic death/aggro accountability through this section. The per-hit admission fields (`reaction_ms`, `min_reaction_ms`, `exempt_aura`, `exempt_after_ms`, `lock_auras`, `lock_after_ms`) and the aggro-episode price stay in the shipped rules files and are not officer-editable; the overlay passes them to the scorer unchanged.

Explanations describe actual admitted hits only, up to the wipe call (hits after it are never charged, so they are not counted as excluded or weighted either): for example, `Boiling Water: turned off by officers; 30000 damage excluded.` An exempt wash, a tank-exempt hit, or an unhit player receives no invented policy-impact line. The canonical part evidence remains bounded; the app evidence view displays every affected ability, backed by per-spell counts.

The scoring content version is unchanged. The existing hosted revision and saved date remain the provenance, including the `+rules.<revision>` config-version suffix.

## Reader floor

Relax Coach before 1.9.8.1 refuses a whole hosted document with this section: the desktop app keeps its previous cached rules and the raid worker scores with the built-in rules. From 1.9.8.1, every rules request (the app's `GET /api/companion/raid-rules` and the worker's `score/config`) sends `X-Raid-Rules-Reader: avoidable-1`, and the site serves the section only to a request that sends it; any other request gets the same revision without the section. `desktop/internal/raid/cfg/testdata/hosted-rules/raid-rules-reader/` is a byte-identical copy of the site's fixture for this contract. No database migration or production action is part of this app change.
