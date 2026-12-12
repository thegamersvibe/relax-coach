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

All three object keys are required when the section is present. Ability entries require integer-literal `encounterId`, integer-literal `spellId`, and boolean `enabled`; `weight` is optional and defaults to 1. Weights are finite numbers in [0,1]. Unknown keys, nulls, duplicate ability pairs, duplicate progress bosses, unknown bosses, and unknown or wrong-boss spells are refused. The selectable pairs are mirrored with the site's vocabulary in `desktop/internal/raid/cfg/hosted-rules.json` and are exactly the avoidable and carrier mechanics enabled in `rules/raid/encounters-enabled.json`: Wild Slash (Bandalar), Rotting Spit, Boiling Water and Reeking Miasma (Gharalis). Heaven's Wrath is off in the rules, so it is not selectable. A selected mechanic must also exist in the actual loaded rule bundle.

Absent section, omitted abilities, and explicit weight 1 preserve the built-in behavior. Global off takes precedence over progress bosses, which take precedence over per-ability settings. Progress bosses exclude avoidable scoring on both kills and wipes. This section does not change night wipe weighting or its cap.

The multiplier applies to each ability's admitted damage/max-health penalty, or to its carrier-splash penalty, before summing and applying the existing score floor. Disabled or zero-weight abilities are excluded. When no enabled ability remains for a role, avoidable is unmeasured, not a free perfect score. Officers cannot create a new mechanic, amplify a penalty, change a mechanic's role or reaction/exemption rules, reclassify a death, or disable generic death/aggro accountability through this section. The per-hit admission fields (`reaction_ms`, `min_reaction_ms`, `exempt_aura`, `exempt_after_ms`, `lock_auras`, `lock_after_ms`) and the aggro-episode price stay in the shipped rules files and are not officer-editable; the overlay passes them to the scorer unchanged.

Explanations describe actual admitted hits only, up to the wipe call (hits after it are never charged, so they are not counted as excluded or weighted either): for example, `Boiling Water: turned off by officers; 30000 damage excluded.` An exempt wash, a tank-exempt hit, or an unhit player receives no invented policy-impact line. The canonical part evidence remains bounded; the app evidence view displays every affected ability, backed by per-spell counts.

The scoring content version is unchanged. The existing hosted revision and saved date remain the provenance, including the `+rules.<revision>` config-version suffix.

## Rollout

Older released apps reject unknown keys. Do not start serving this extension to them before the new reader is active. Reader acceptance is additive, not a promise that an old binary accepts the new document. No database migration or production action is part of this app change.
