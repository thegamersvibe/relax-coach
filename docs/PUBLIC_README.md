# Relax Coach

A leveling coach for **World of Warcraft: Forever**, with a Windows application for reports and addon updates.

This is a **legacy Coach-only archive**, not the current combined guild download. For Coach, Journey and guide content together, use `RelaxCoach-RaidBundle-1.9.12.zip` on [release v1.9.12](https://github.com/thegamersvibe/relax-coach/releases/tag/v1.9.12). A current release need not contain a Coach-only ZIP.

## What's new in v1.9.12

- **Off-tanking no longer unranks a dps.** On a raid, a boss pull where a dps off-tanked adds no longer counts toward his night's coverage, up or down. It keeps its score weight, so night scores do not change, but a rank can. A night whose boss pulls were all off-tank pulls keeps its score and is unranked as not enough measured data, not as coverage below the ranking minimum. Real tanks and dungeons are unchanged.
- **Bear or cat follows the log order.** When the log stamps a feral druid's form line earlier than the line before it, the change counts at that previous line's time, so the time between keeps the old form instead of being counted backwards.
- **Uploads Off also stops an identity request already out.** Turning uploads **Off** now cancels an officer check the app already sent to the guild site, retries included, so no further identity request goes out for it.
- **Relax Raid keeps your own preparation report when addon chat is blocked.** While the game blocks addon messages, a player logging the raid still saves his own preparation report when he is in a raid, out of combat and outside a boss encounter; nothing is sent while chat is blocked. Relax Raid also keeps a small daily count of why its last broadcasts stored or sent nothing. It holds no names, stays in your saved settings and is never uploaded.
- **Scoring version 1.10.2.** The scoring rules move from **1.10.1** to **1.10.2**, so a night file shows which rules scored it. Raid nights change where the cases above occur. Nights already saved on this PC keep their scores until the combat log is scored again. Nights scored on the guild site use 1.10.2 once its scoring service is updated.
- **Update from 1.9.11, 1.9.10, 1.9.9, 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.12**; Coach changes only its version number. Relax Raid moves to **0.3.2**; its only change is the preparation report above. Restart WoW after updating so the game loads it. Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.11

- **A boss pull you tanked counts as tanking.** On a raid, a boss pull a player tanked counts in his night score at that pull's tank score, whatever his night role. A dps who picks up adds on a raid boss pull under a tank marker is scored as an off-tank for that pull, and an off-tank is not counted as a dps peer. The lone-tank check counts everyone who held a boss. Dungeons are unchanged.
- **Fairer parts for tanks and lone roles.** Boss swings no longer count against a tank's mechanics. A part that is judged against others of the same role is not scored on a raid pull where the player has no same-role peer (a lone tank or lone healer) instead of being scored against nobody.
- **Feral druids: bear or cat per pull.** On a boss kill a feral druid is compared with bears on a bear pull and with cats on a cat pull. When the form is unclear, that pull's output is not scored and the card says so; the rest of the pull still scores.
- **Corpse state everywhere.** The wipe call, pulled aggro and the carrier rule read the same corpse state as avoidable damage: a hit, a boss swing or a carrier aura on a dead player counts for nothing, and he is up again only where the log shows him back.
- **Officers can tune avoidable damage.** Officers on the linked guild site can switch a built-in avoidable ability off, give it a weight, or mark a boss as progress. Switches only ever lower a charge; a fight the built-in rules leave unmeasured stays unmeasured. An invalid officer entry drops only that entry. This takes effect once the guild site enables officer switches; until then the built-in rules apply unchanged.
- **Raids tab for site officers.** The Raids tab also opens when the app is linked and the guild site says the account is an officer or admin, using a recent site answer only. With uploads **Off**, the app starts no identity request to the site.
- **Uploads keep their preparation report.** A preparation upload that hits a conflict retries once without it, the receipt keeps the report that was sent, and a stopped or resumed upload keeps its own copy and its own choice.
- **Trash pulls with many guardians load faster.** Naming a pull no longer slows down on logs with thousands of guardians.
- **Scoring version 1.10.1.** The scoring rules move from **1.8.2** to **1.10.1**, so a night file shows which rules scored it. Raid nights change where the cases above occur. Nights already saved on this PC keep their scores until the combat log is scored again. Nights scored on the guild site use 1.10.1 once its scoring service is updated.
- **Update from 1.9.10, 1.9.9, 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.11**; Coach changes only its version number. Relax Raid stays **0.3.1**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.10

- **The upload status line shows the current state.** Retry and Wake keep a waiting upload's message instead of replacing it with the linked line, and an upload held until the site says whether it scores uploaded logs says so on every pass, also after a restart. After a queue removal or a restart, the line follows the queue instead of keeping an old message. The standard build no longer asks the site again on Retry or Wake when nothing is queued.
- **Dungeon wipes weigh as before.** v1.9.8 applied the new wipe weighting to boss wipes in dungeons too. From v1.9.10 it applies to raids only: in a dungeon (or a run the app could not label) a boss wipe weighs half a kill again, there are no farm wipes, and a short boss pull counts toward coverage.
- **Avoidable damage only counts hits on a player who is up.** A resurrection the log contradicts (his next health reading is 0) does not bring him back; until his health shows again, he dies again or the fight ends, hits on him are not avoidable damage, carrier splash on him is nobody's charge, and his death is not blamed on a hit he took as a corpse. A fight whose log clock steps backwards, or an admitted hit with no damage amount, leaves avoidable damage unmeasured for that fight instead of a clean 100. Removing one movement-lock aura keeps a player locked while he still holds another.
- **The officer page's night table and Why this score read the same fights as the score.** No score changes.
- **Night names follow the log.** A run is named by the last zone name the log wrote for it, in the night file and in the night list, so on non-English game clients the night list now shows the raid's localized zone name. A pull is named after its first NPC, never after a player. No score changes. Nights already on the site keep their old names until they are saved or scored again.
- **Upload log for every guild member.** Once the guild site scores uploads itself, **Upload log** appears for every linked guild member, not only officers and admins. While the site's switch is off or cannot be confirmed, nothing changes.
- **Uploads carry the raid's prep data.** A combat-log upload now also sends a small excerpt of the Relax Raid prep reports for the players in that raid, so the guild site can score preparation from the addon's data. It holds only those players' reports from that raid's time window, never settings, ranks or the whole save, and it is capped at 1 MiB. If the excerpt cannot be built safely, the log is uploaded without it.
- **Known limit:** re-uploading a night first uploaded from another PC or an older app version may be refused; upload it from the PC that first sent it.
- **Scoring version 1.8.2.** The scoring rules move from **1.8.0** to **1.8.2**, so a night file shows which rules scored it. A raid night's score changes only where the avoidable-damage cases above occur. Nights already saved on this PC keep their scores until the combat log is scored again.
- **Update from 1.9.9, 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.10**; Coach changes only its version number. Relax Raid stays **0.3.1**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.9

- **Upload log no longer stalls.** When the site's check fails or is replaced by a newer one, a queued upload resumes by itself once the site answers again, instead of waiting for **Retry**. Upload log appears only for officers, and only once the site turns server scoring on.
- **Score on this PC scores the log it checked.** If the combat log grows after the check, the app no longer scores the longer file.
- **Update from 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.9**; Coach changes only its version number. Relax Raid stays **0.3.1**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.8

- **Your score covers the whole pull.** Damage, healing and activity are now measured across the whole pull, not only the time you stayed alive, so dying early no longer makes a short burst look like a full pull's work.
- **Wipes the raid never engaged in are left out.** A boss wipe in which fewer than half of the players present acted is dropped from the night's scores, whatever its length; a kill is never dropped. The raid page lists these pulls under **Not engaged**.
- **Progress wipes count as much as a kill; very short pulls no longer unrank you.** A boss wipe now weighs as much as a kill (before: half a kill), unless that boss was already killed earlier the same night on the same difficulty. Such a farm wipe weighs a quarter of a kill; when a player's farm wipes would add up to more than a fifth of his boss weight, they are scaled down evenly to that fifth, and a player with only farm wipes keeps them at a quarter each. Only tonight's kills count. A boss pull shorter than 10 seconds no longer counts toward coverage, so next to a counted boss pull it cannot leave you unranked; it keeps its score weight. The same weighting applies to boss wipes in dungeons.
- **Explanations show only what the log recorded.** **Why this score** says how many of your counted boss fights were wipes and what each one weighed. **Next raid: fix this** names up to two causes you control that cost points, such as avoidable hits that counted, carrier splash, aggro or missing preparation. The **Raid summary** lists the first death of each wipe and the avoidable abilities that counted. A fight left out of your score is not explained, and nothing is shown without a recorded fact; missing evidence is not a perfect score.
- **Avoidable damage and aggro are judged more fairly.** Hits after the wipe call, hits taken while stunned, hits on dead players and damage from other players' auras no longer count against you as avoidable damage. Aggro right after a tank dies is excused for up to 5 seconds.
- **Upload log for officers, once the guild site scores uploads.** **Upload log** appears only for an officer or admin, and only after the guild site confirms that it scores uploads itself. If the site turns that off, the app keeps your combat log, removes the upload-only job and says why; **Score on this PC** then scores it on this PC and uploads as usual. If the site's status cannot be confirmed, a queued upload waits instead of being dropped. Until the site turns its own scoring on, nothing changes.
- **Scoring version 1.8.0.** The scoring rules move from **1.7.1** to **1.8.0**, so a night file shows which rules scored it. Nights already saved on this PC keep their scores until the combat log is scored again.
- **Update from 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.8**; Coach changes only its version number. Relax Raid stays **0.3.1**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.7

- **Uploading a combat log that was never scored.** In **Settings → Upload existing saved files**, leave the night file empty and choose the combat log: **Queue saved raid night and log** now scores the log first, as the Raids tab does, and its eligible raid nights are queued for upload. Before, it showed an error and nothing was queued. Without the Raids tab it says "This combat log hasn't been scored yet. Score it first, then upload." If scoring fails, it says so and that nothing was queued; if the raid rules could not be loaded, it asks you to restart Relax Coach. **Retry uploads** with nothing queued now says "Nothing is queued to retry." A raid night file that is too large for the site now says how large it is and the site's limit, instead of "Only raid night files ... can be uploaded."
- **Nights the guild site scores itself.** When the guild site scores a night itself and so turns down the app's night file, the upload status now reads "Night file: This night is scored by the site; this PC's night file is not needed." instead of an unexpected-response error. The raw log upload is unaffected, and the app does not retry that night file. Officers no longer get a "Browse pack not uploaded" notice for such a night; another night in the same upload whose night file was refused still shows its own notice. Until the site switches on its own scoring, nothing changes.
- **One run per raid or dungeon visit.** A raid or dungeon run with graveyard trips or a /reload now shows as one run. Before, each graveyard run or /reload could start a new run, so one raid night could show as many runs. A boss pull right after a graveyard run now belongs to its run even when the combat log has no zone line for the return. Nights already saved on this PC keep their runs until the combat log is scored again.
- **A /reload joins a run only when it is the same group.** After a /reload, the log continues the run only when a player from that run, or a run player's pet, shows up again; otherwise what follows is a separate run, so another group's raid is never added to yours. A death in a boss fight is counted once, even when the game logs the boss pull late.
- **Hyjal Summit rules.** Gharalis the Abyssal now counts both of its boss units, so boss damage, boss melee and tank roles on that fight read both. Three Hyjal mechanics are now avoidable: Wild Slash on Bandalar (for damage dealers and healers; a tank in front of the boss is doing their job), and the Rotting Spit acid pool and Boiling Water on Gharalis (for everyone). A death to one of them counts as an avoidable death, and Relax Raid's Death Recap marks these three spells as on the guild's avoidable list. Hyjal nights score differently from 1.9.6, so the scoring version moves to **1.7.1**; no other scoring value changes.
- **Update from 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.7**; Coach changes only its version number. Relax Raid moves to **0.3.1**; its only change is that the in-game Death Recap marks the three Hyjal avoidable spells above as on the guild's avoidable list. Restart WoW after updating so the game loads it. Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.6

- **Buffs on at the pull reach the site.** Processing a night now writes each player's flask, elixirs, food and raid buffs that were already on when the pull started into the night's buff data, for buffs in the app's built-in buff lists and catalogue, when the upload has room. A night uploaded to a guild site that only accepts the older upload format gets no buff rows. Officers' hosted raid rules do not change which buffs are included. The site's Buffs tab can then show them as seen. Scores do not change. Nights first uploaded with 1.9.6 get these buff rows; nights already uploaded with an earlier app keep their current Buffs tab, unless processing the night again changes the night itself (for example after officers save new raid rules), in which case its new upload can carry the buff rows.
- **Update from 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.6**; Coach changes only its version number. Relax Raid stays **0.3.0**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.5

- **Normally the same scoring reference on every linked PC.** When the app starts on a PC linked to the guild site, it asks the site for the guild's shared scoring reference (the output figures a fight is compared with), waiting at most 5 seconds, and keeps it only if the app's own checks accept it. A night's score then normally no longer depends on which officer's PC processed it; a reference file beside the app that is newer than the site's copy wins. If the PC is not linked or is offline, or the site has no reference, the app keeps the copy it already has; a download it refuses is reported on the start-up status line (with its version when that can be read), and the old copy stays.
- **Missing enchants now count in preparation.** Raid scoring rules move to 1.7.0. On each boss fight the app checks the slots the raid rules list (by default back, chest, wrist, hands, feet and main hand; officers' saved rules can change the list) for a permanent enchant, and each missing one lowers the preparation part of the score. A temporary enchant such as a weapon oil does not count. The game logs gear only with Advanced Combat Logging on and only at boss pulls, so without it, and on trash, enchants are not checked; they are never counted as missing. The guild site's gear view names each known permanent enchant for nights processed with app 1.9.5.
- **Officers can require consumables.** The raid rules can tick consumables a role or spec must use (flask, elixirs, food, weapon buff); each one missing in the fight lowers the preparation part of the score. Nothing is ticked by default, so nothing changes until officers tick something, and with no readable gear snapshot the check costs nothing.
- **Unchecked gear costs no coverage.** When the log holds no readable gear snapshot for a player (every trash pull), the enchant and consumable checks are left out instead of lowering coverage. In a readable snapshot an empty required slot counts as missing, like an unenchanted item. A night score can still move slightly, because the night weights each fight by its coverage.
- **Healing counts until combat ends.** Healing now counts until the boss encounter ends instead of stopping when the boss dies, and healing in the few seconds the log keeps after the encounter has ended no longer counts, on the score and on the fight pages. Shields follow the same rule in the score only; fight pages do not show shields in this release. Damage is counted as before.
- **Cleaner totals on fight pages.** Damage to your own raid and pets no longer counts as damage done, and hits from your own raid no longer count as damage taken. On a kill, damage totals stop when the boss dies. A creature a player controlled in an earlier fight counts as an enemy in later fights, and a controlled creature's damage and healing go to the player who controlled it in that fight. Scores are not changed by this. Only nights processed with app 1.9.5 get these totals; nights uploaded earlier are not changed.
- **Officers' saved Raid rules now apply in the app.** When the app starts on a PC linked to the guild site, it downloads the raid rules officers saved on the site and scores with them once its own checks accept them. Offline it keeps the last copy it accepted. If the site has no saved rules, the built-in rules score; a refused download keeps the last accepted copy (or the built-in rules when there is none), and the start-up line says which.
- **Specs are talent trees only.** Shockadin, Enhancement Tank and the three Battle Mage entries were gearing styles, not specs, and are no longer in the spec list; a player built that way gets the talent-tree spec his talents show. Bear stays beside Feral (same tree, another role).
- **Re-uploading a night.** Process the night's log again with 1.9.5 and upload it; the site replaces the old copy.
- **Update from 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.5**; Coach changes only its version number. Relax Raid stays **0.3.0**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.


## What's new in v1.9.4

- **Gear advice for levels 1–9 (Coach).** Newer GearQuest Forever versions store their level 1–9 gear picks in a format Coach could not read, so those picks were not shown. Coach now shows them, and still works with older GearQuest versions.
- **Parts the app cannot measure yet no longer count against you.** A raid score has five parts. A part the app has no way to measure yet (today: utility) no longer lowers your coverage, so it can no longer leave you unranked on its own. A part it can measure but found no data for (for example preparation without prep reports) still counts.
- **Your night follows your main role.** Your role for the night is the one you played in the most boss fights, and only fights in that role count toward your score. If two roles are tied, the night is not ranked.
- **A fight without your key part no longer drags your score.** That key part is output for DPS and healers, mechanics for tanks. A fight where it could not be measured adds nothing to your score, but still counts toward coverage, so one good trash pull alone cannot rank you. If it was not measured in any fight, the night is not ranked.
- **Who counts as a tank on a raid.** On a raid boss fight a tank is now a player who takes at least a fifth of the boss's melee damage on the raid. On trash a player keeps the role he had on the night's bosses: he counts as a tank there only if he tanked the bosses or plays a tank spec, and a boss tank stays a tank on a quiet pull. A class or spec that cannot tank is never counted as one. Dungeon runs keep the earlier rule.
- **One tank on a raid night.** A tank with no second tank to compare against keeps his score for the night but is not ranked. Dungeons are not affected.
- **Only your raid is scored.** On a raid night, players outside your group who show up in the combat log no longer get a score or change anyone else's, and a player has to be in the group for at least one boss fight to get a night score. Dungeon runs are unchanged.
- **Enemy adds stay enemies.** Creatures summoned by a boss or another enemy are no longer mistaken for a player's pet, and damage with no known source no longer shows up under an unknown pet on fight pages.
- **Spec and score details on the guild site.** Nights the app uploads from 1.9.4 tell the guild site each player's spec fight by fight where the app could tell it (a night already carried a spec per fight, and the fight pages showed one spec per player), which parts of the score could not be counted, and why a night is not ranked (for example no second tank to compare with, or too little of the night measured). Nights uploaded before 1.9.4 are not changed.
- **More on fight pages.** The guild site's fight pages can now show gear, positions and buffs (auras) for each player. Gear and positions need Advanced Combat Logging to be on while the raid is logged. Consumable use during fights is not scored yet. Only nights processed with app 1.9.4 get them; nights uploaded before 1.9.4 are not changed.
- **Update from 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.4**. Relax Raid stays **0.3.0**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.3

- **Scored nights on the guild site.** Officers can upload a saved raid night file with its combat log from Settings, so the guild site can show the scored night.
- **Automatic upload after scoring.** Link this PC to the guild site and leave uploads enabled; eligible saved raid nights are queued automatically after scoring. The queue is kept across app restarts and resumes unfinished uploads. Turn uploads off in Settings to stop them. Linked members also upload their raw combat logs for officer review; only officers can publish scored nights.
- **Fight pages now fill in.** After the site accepts an officer's night, the app automatically uploads its browse pack with fight details. If the site does not support the newer pack format, the app falls back to the basic format automatically. A browse-pack failure does not discard the saved night or its raw upload.
- **Server-side merging is not live yet.** The merge worker is in the source but has not been deployed; it makes no user-visible change in this release.
- **Coming in 1.9.4:** positions, buffs (auras) and gear/talents are planned for **1.9.4**; consumables and the event list for a later version. None of these extras is included in 1.9.3.
- **Update from 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.3**. Relax Raid stays **0.3.0**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged. This release does not harden the deferred restore folder-swap race.
- **AH Profit clock-limit clarification:** a file dated more than one day ahead of the PC clock is ignored locally or refused as a download; existing bytes are left untouched. A slow PC clock alone does not make every file invalid.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.2

- **Raid reports use the group seen in each fight.** Group size is the larger of the reported size and distinct observed members. Membership counts decoded source/target Player GUIDs with MINE, PARTY or RAID affiliation, plus the shield caster in `SPELL_ABSORBED`, and unions that fight's `COMBATANT_INFO` Player GUIDs without duplicates. Environmental damage contributes only its target. Pets, NPCs and unaffiliated outsiders do not count; an outside player charmed into your party (party-affiliated) counts as a member.
  - **Counted actor event types:** `SWING_MISSED`, `SPELL_MISSED`, `SPELL_PERIODIC_MISSED`, `RANGE_MISSED`, `DAMAGE_SHIELD_MISSED`, `SPELL_HEAL`, `SPELL_PERIODIC_HEAL`, `SPELL_ABSORBED`, `SPELL_ENERGIZE`, `SPELL_PERIODIC_ENERGIZE`, `SPELL_PERIODIC_LEECH`, `SPELL_DRAIN`, `SPELL_PERIODIC_DRAIN`, `SPELL_CAST_START`, `SPELL_CAST_SUCCESS`, `SPELL_CAST_FAILED`, `SPELL_AURA_APPLIED`, `SPELL_AURA_REMOVED`, `SPELL_AURA_REFRESH`, `SPELL_AURA_APPLIED_DOSE`, `SPELL_AURA_REMOVED_DOSE`, `SPELL_AURA_BROKEN`, `SPELL_AURA_BROKEN_SPELL`, `SPELL_INTERRUPT`, `SPELL_DISPEL`, `SPELL_SUMMON`, `SPELL_RESURRECT`, `UNIT_DIED`, `PARTY_KILL`, `SWING_DAMAGE`, `SWING_DAMAGE_LANDED`, `SPELL_DAMAGE`, `SPELL_PERIODIC_DAMAGE`, `RANGE_DAMAGE`, `DAMAGE_SHIELD`, `DAMAGE_SPLIT`, `ENVIRONMENTAL_DAMAGE`.
  - **Not counted:** `SPELL_CREATE`, `SPELL_EXTRA_ATTACKS`, `SPELL_INSTAKILL` and `ENCHANT_*` (`ENCHANT_APPLIED`, `ENCHANT_REMOVED`): their actors are not decoded into the event model. Unknown event types, `MAP_CHANGE`, headers and encounter/zone metadata do not add actor membership.
- **Run labels follow the run's kind.** A trash-only run is never a raid (no raid label, no ranks); it is shown under its own kind: **Dungeon run** for a listed dungeon, or **Unlisted instance run** for an unknown/unlisted instance, including no zone. Admitted fight rows stay visible. An unlisted instance needs more than five members in a fight to admit it, and at least one admitted boss encounter before the run is labelled a raid. Qualifying trash does not admit smaller neighbouring fights. Config-listed raids keep every fight admitted, including small trash pulls; listed dungeons keep their existing kind. No raid instance is listed yet; current admission uses the larger of reported and observed membership. A missing fight instance inherits the run instance without changing the logged fight identity. No size threshold changed.
- **AH Profit future-file recovery:** a local generated file dated more than one day ahead is treated as missing when checking for updates. A valid download can replace it; a failed download leaves its bytes untouched. Exactly one day ahead is still accepted. The write-time recheck uses the same bound.
- If the PC clock is more than a day behind, local AH Profit price files are treated as absent and downloads are refused as "in the future" until the clock is corrected; files are left untouched.
- **Update from 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, use **Check App Update → Update App**; it replaces only the app, then the new app restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.2**. Relax Raid stays **0.3.0**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- Scoring a full raid night can still use several GB of RAM; close the game first. This release does not add a streaming memory ceiling or harden the deferred restore folder-swap race.
- **Not tested in game: alpha, owner's decision.** Offline tests and cross-builds do not establish native Windows or game acceptance.

- **AH Profit prices:** the Windows app checks the installed addon’s three generated data files at startup, hourly and after game-folder changes. Only valid newer data replaces usable local files; no addon code or SavedVariables is changed. `/reload` after an update; `-no-update` disables the checks.

## What's new in v1.9.1

- **Relax Coach is back.** The full app and the four-addon bundle return after the app-only 1.9.0 retirement release.
- Scoring a full raid night can use several GB of RAM; close the game first.
- **Automatic restore on native app startup:** verified entries in `RelaxCoachRetired` return to their recorded paths. Existing files are never overwritten; changed copies stay in quarantine for manual inspection. Nothing in quarantine is deleted. A notice shows restored, deferred, conflict and mismatch counts.
- Addon folders can return while WoW is running. Any quarantined saved-variable files wait until WoW is confirmed closed; close WoW and start Relax Coach again if the notice says deferred. Interrupted moves are recovered only from verified inventory and hashes.
- **Saved settings:** 1.9.0 used Lua-global names as save filenames, not the addon filenames WoW writes. Real saves such as `RelaxRaid.lua` normally stayed in place. This release restores exactly the recorded paths; it does not migrate save names or change the officer lock.
- **On 1.9.0:** use **Check App Update → Update App**. That updater replaces only the app, not a bundle. The new app restores verified quarantined entries at startup; use **Updates → Check → Update** afterward for the current bundle. **On 1.8.x:** use **Updates → Update everything**, or update the app first, then the bundle. No quarantine is required if you never ran 1.9.0. Apps before 1.8.0 still need the app update before the raid bundle.
- Coach and the Windows app are **1.9.1**. Relax Raid is unchanged at **0.3.0**, as are Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`). Restart WoW after restoring addon folders so the client discovers them.
- **Not tested in game: alpha, owner's decision.** Offline restore, mutation, updater and bundle tests do not establish native Windows or game acceptance.

## What's new in v1.8.2 (combined bundle)

- **Relax Raid 0.3.0, Death Recap:** after any death, including battlegrounds, arenas and combat, a window shows the hits that killed you (up to twelve of the hits the game recorded, five at a time; no heals), who killed you in PvP, and the last three deaths as tabs. `/recap`, the **[You died: details]** chat link or **Detailed recap** under the death pop-up. Local only; nothing is sent or scored.
- **Officer Raids page (app):** for the guild's top two ranks on the selected account (rank read by Relax Raid within the last 14 days; a convenience lock, not security). Open a combat log, pick the night and review the ranking, the five-part night table, per-fight evidence, wipes and deaths, and compare with an officer ranking file. Local only. **First raid: scores are provisional; tuning after raid 1.**
- **Farming (app):** missing names for items in AH Profit's price history from Wowhead (item IDs only sent, cached on this PC, **Settings → Look up missing item names online (Wowhead)** to turn off) and Wowhead links on item names.
- **Update on app 1.8.0 or 1.8.1:** **Updates → Update everything** (or **Update App** first), then restart WoW once for the new Relax Raid files.
- Coach and the app are **1.8.2**; Relax Raid **0.3.0**; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.**

## What's new in v1.8.1 (combined bundle)

- **Relax Raid 0.2.0, preparation reports:** in a raid group your Relax Raid sends everyone in your raid running Relax Raid a short report on your own character (class, level, consumables, better gear you own per Relax Coach, time played at your level, at level 60 only) when you join, at ready checks and after boss fights; hidden addon channel only, never chat, never in combat. Guild members' copies are kept (every guild member logs raids by default; the last 3 nights, within fixed size limits) and the officers' tools read them. It is information, not a score; there is no switch to stop sending it. The game's time-played lines may show in chat when you join a raid, and after a login or `/reload` while in one.
- **Hot items (app, Farming page):** item names and quality colours instead of numbers (update Relax Coach and visit the auction house to name more), a new **Down since yesterday** list, and at least 10 units listed with **listed / usual** shown.
- **Update on app 1.8.0:** **Updates → Update everything** (or **Update App** first), then restart WoW once for the new Relax Raid files.
- Coach and the app are **1.8.1**; Relax Raid **0.2.0**; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.**

## What's new in v1.8.0 (combined bundle)

- **Relax Raid 0.1.0, the raid logger:** turns the game's combat log and Advanced Combat Logging on when you enter a raid. Raids log for every guild member; dungeons only for officer ranks. **Don't delete your combat log** (several hundred MB a night); the guild needs it for raid reports. `/rraid status`, `/rraid logger on|off|default`.
- **App first:** apps before 1.8.0 need **Check App Update → Update App** first; the download is now `RelaxCoach-RaidBundle-1.8.0.zip`. Exit WoW and start it again after the update (new addon folder).
- **Guide content 4.00.12** (127 guides, adds Riverglades 43/44). **Alliance guides 30–60 stop on 18 December 2026** until a newer content update ships; Horde guides are not affected.
- **Relax Quest Planner 0.4.0:** dungeon chains tailored to each character; dungeon steps come last, split into **Before you go**, **Inside <dungeon>**, **After the run** and **Next run**.
- **Hot items (app, Farming page):** per auction house, up to 10 items clearly up since the previous recorded day (and, once there is enough history, against their usual price), from AH Profit's saved scans, with a small chart and a spike marker for real spikes.
- Coach and the app are **1.8.0**; Relax Journey (`4.00.04`) is unchanged.
- **Not tested in game: alpha, owner's decision.**

## What's new in v1.7.2 (combined bundle)

- **Gear advice works again on current GearQuest** (it reads GearQuest's new packed layout as well as the old one; a future format change is reported as such).
- **No battleground or honor rewards** in gear advice, and a suggestion must be worth the trip: about 1% of your set nearby, 3% for a dungeon, 5% for a zone more than 6 levels behind you.
- **Level 60:** no route wording, no vendor items without a known seller or place, and no raid loot until Forever opens raids (first raid 9 December).
- Coach and the app are **1.7.2**; Relax Journey (`4.00.04`), guide content (`4.00.08`) and Relax Quest Planner (`0.3.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline tests do not validate native Forever behavior or the Windows update flow.

## What's new in v1.7.1 (combined bundle)

- **Relax Quest Planner 0.3.0 — Quest and item review:** open **Review** in the planner header or type `/rqp review`. It is read-only, shows **KEEP** / **UNCERTAIN-KEEP** reasons and source details, and never deletes items or abandons quests. Missing data is not permission to remove anything.
- **On app 1.7.0:** use **Updates → Update everything**, or **Check App Update → Update App** first and then **Updates → Check → Update**; app 1.7.0 updates itself before it installs the newer addons. On older apps, use **Check App Update → Update App** first as before. Follow the app's restart advice for the new planner files.
- Coach and the app are **1.7.1**; Relax Journey (`4.00.04`) and guide content (`4.00.08`) are unchanged. The flight sound already shipped in 1.7.0.
- **Not tested in game: alpha, owner's decision.** Offline tests do not validate native Forever behavior or the Windows update flow.

## Known limits

- AH Profit files dated more than one day ahead of the PC clock are ignored locally or refused as downloads; existing files are left untouched. Correct the PC clock if it is wrong. A slow clock alone does not invalidate every file.

- A process running with your own Windows rights that swaps folders inside your game folder during the restore could redirect a move; existing links are refused. Hardening remains deferred; this release does not fix that race.

## Install

Download the latest available Coach ZIP from [the releases list](https://github.com/thegamersvibe/relax-coach/releases); app-only releases do not contain an addon ZIP. For the app, use `RelaxCoach.exe` from [the latest release](https://github.com/thegamersvibe/relax-coach/releases/latest). Older apps need this one-time executable replacement with Relax Coach closed; app v1.4.1+ has separate **Check App Update** and **Update App** controls. App updates can run while WoW stays open.

- Copy `ForeverCoach` into your game's `_forever_\Interface\AddOns` folder. It appears in game as **Relax Coach**. The internal folder/save IDs intentionally remain unchanged to retain existing settings.
- Run **RelaxCoach.exe** for the Windows app. Choose **Coach Report** or **Updates** inside the application window (app 1.5.1 and later also has **Get started**, which installs the current bundle from the app). Microsoft WebView2 Runtime is required; Windows installations commonly already include it.
- Set the game folder when prompted. Your game may be on any drive.
- **Using CurseForge, Wago/WowUp or Journey Guide Manager?** Remove Journey from its list or turn off its auto-update: it can overwrite Relax Journey. When the Journey folder is not Relax Journey, the app says so (Updates and Get started) and, if Journey is loaded, Coach mentions it once per session in chat. **Repair** installs Relax Journey again and keeps the other copy in `RelaxCoachBackups`; it needs a published Relax Coach release (Check must find one). If you keep the normal Journey on purpose, you can ignore the note.
- **On app 1.7.x:** use **Check App Update → Update App** first, then **Updates → Check → Update** (or **Updates → Update everything**) for the 1.8.0 raid bundle; apps before 1.8.0 report it as app-only until they have updated themselves, because it adds the Relax Raid folder. Apps older than 1.7.0 also need **Update App** first.
- App 1.4.1 supports **Update App**; older apps need one manual EXE replacement. From 1.8.0 the combined bundle is `RelaxCoach-RaidBundle-<version>.zip` and needs **app 1.8.0**; older apps report it as an app-only release until **Update App** has run (1.5.0 to 1.7.2 used `RelaxCoach-Bundle-<version>.zip`). The bundle installs and updates Coach, Journey, Relax Quest Planner, Relax Raid and guide content together, with checksum verification, backup and rollback. From app 1.5.2 WoW can stay open; the app then says whether `/reload` is enough or WoW must be restarted (new files), and asks you to close WoW only if a file is in use (usually nothing is changed then; if the way back is blocked as well, the earlier folders stay in `RelaxCoachBackups` and **Repair**/**Update** finishes it after WoW is closed). Older apps and the PowerShell installer need WoW closed. Unrelated addons, SavedVariables and the running app are not replaced by this action. From app 1.6.0, **Update everything** on the Updates page does the app, the bundle and the installed More addons in that order with one click (the app first, so it always knows the files it installs), and after an app update the new app updates the addons by itself when WoW is closed.

The Windows executable is unsigned. Follow your usual antivirus review process; do not disable protection globally. The addon works without the Windows app.

## In game

- `/coach` — open/close the advice window.
- `/coach top` — show the top three findings.
- `/coach spec <id|auto>` — select your intended specialization.
- `/coach macros` — create/update matching `FC ` macro templates for your class, out of combat. Ctrl is the primary modifier. Matching template names may be overwritten: rename customized macros first. Drag new macros to your own action bars.

Coach provides gear, build, training, class-quest and leveling advice plus session estimates. Current talent data contains 28 standard plans; specialty/hybrid gaps remain. Usability and movement-derived metrics are estimates, not a combat log.

## Report

Use `/reload` or logout in WoW to write current data, then **Refresh** in the app. Refresh rereads the save; it cannot force WoW to save. Coach's `ForeverCoach.lua` and AH Profit's `AHProfit.lua` SavedVariables, AH Profit's bundled data files, and optional installed GearQuest generated name/quality tables are parsed (read-only, never executed); AH Profit's data appears on the **Farming** page when the account has both saves.

Legacy folder discovery settings remain supported (`FOREVER_COACH_GAME` and `%AppData%\ForeverCoach\config.json`).

## Optional integrations

- **GearQuest Forever** and the module for your class: gear-source checks.
- **Journey / Relax Journey**: current guide/step context.
- **ForeverDungeonJournal**: dungeon preparation and quest context.

None is required for Coach to load. The smaller **Coach-only archive** contains only our Coach addon and application. It does not include Journey source, guides, or local Journey modifications, but a current app's explicit combined addon update can install them. The combined guild archive separately includes Relax Journey and guide content.

## Development and releases

The technical source paths remain `addon/ForeverCoach` and `desktop`.

- `python3 scripts/build_rules_lua.py`
- `uv run --with lupa python test/harness.py` (also run with provider fixtures)
- `cd desktop && go vet ./... && go test -race -timeout 20m ./...`

The legacy Coach-only asset is `RelaxCoach-<version>.zip`; it is deliberately not published for 1.4.2 and later. Current app addon updates require `RelaxCoach-RaidBundle-<version>.zip` (1.8.0 and later; it adds Relax Raid, so apps before 1.8.0 must use Update App first). Releases 1.5.0 to 1.7.2 used `RelaxCoach-Bundle-<version>.zip`. Releases 1.4.2 to 1.4.x used `RelaxCoach-Guild-<version>.zip`. App-only releases provide just `RelaxCoach.exe` and `SHA256SUMS.txt`; addon and combined guild ZIPs are included only when those packages are being released. The addon updater consumes published stable releases, not raw pushes to `main`; publishing a tested new release makes it available to players. Keep Journey and guide content out of the smaller Coach-only archive. Never include personal SavedVariables in either archive or this repository.

MIT-licensed Coach code by **TheGamersVibe**. Original upstream projects retain their own authorship and licenses.
