# Relax Coach — guild bundle

Four **separate WoW Forever addons**, plus a native Windows report app:

- **Relax Coach** — leveling, equipment, talent, dungeon and session advice. Works without Journey.
- **Relax Journey** — the rebranded Journey guide UI and the included guide-content pack. Can be enabled independently of Coach.
- **Relax Quest Planner** (from v1.5.0) — dungeon quest chains, quest prerequisites and a guide picker (`/rqp`). Works without Coach; Journey is optional.
- **Relax Raid** (from v1.8.0) — the guild raid logger: turns on the game's combat log in raids (`/rraid`) and, from v1.8.1, sends a short preparation report to the raid; from v1.8.2 it adds a Death Recap window (`/recap`). Works without the other addons.
- **RelaxCoach.exe** — a real Windows app window with account selection, saved-character reports and explicit app and addon/content updates.

## Download

**[Download release v1.9.16](https://github.com/thegamersvibe/relax-coach/releases/tag/v1.9.16)**:

- `RelaxCoach-RaidBundle-1.9.16.zip` — the four independent addons (Coach, Journey, Relax Quest Planner 0.4.0, Relax Raid 0.3.4), Journey guide content **4.00.14**, the Windows app and optional installer/restore scripts. From v1.8.0 the combined download is named `RelaxCoach-RaidBundle-<version>.zip` because it adds the Relax Raid folder; v1.5.0 to v1.7.2 used `RelaxCoach-Bundle-<version>.zip`, and earlier releases `RelaxCoach-Guild-<version>.zip`.
- `RelaxCoach.exe` — app-only download, for updating the application separately.
- `SHA256SUMS.txt` — checksums for these release assets.

**On app 1.9.0?** Use **Check App Update → Update App**; only the executable is updated by 1.9.0. The new app restores verified quarantined files at startup. Close WoW and restart the app if saved settings are deferred, then use **Updates → Check → Update** for the current bundle.

**On app 1.9.15, 1.9.14, 1.9.13, 1.9.12, 1.9.11, 1.9.10, 1.9.9, 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x?** Use **Updates → Update everything**, or **Check App Update → Update App** first and then **Updates → Check → Update**. Because this release includes a new app, the app updates itself before it installs the newer addons. Restart WoW after adding or restoring addon folders so the client discovers them.

**On app 1.7.x?** Run **Check App Update → Update App** first, then **Updates → Check → Update** (or use **Updates → Update everything**). Apps before 1.8.0 do not know the new Relax Raid folder: they report this release as app-only and do not install it until the app has updated itself. After the addon update, exit WoW completely and start it again, because Relax Raid is a new addon folder.

**On an app older than 1.7.0?** Run **Check App Update → Update App** first, then **Update Addon** (**Updates → Check → Update** on recent apps). App 1.6.0/1.6.1 also offers **Updates → Update everything**, which does the app first. From 1.8.0 the bundle has a new name (`RelaxCoach-RaidBundle-<version>.zip`), so older apps report the release as app-only until the app has updated itself. Update the app even if an earlier app-update failure lets you try the addon update directly.

**On app 1.5.0 to 1.5.6?** Use **Check App Update → Update App** first (app 1.6.0 brings Update everything, the installed copy with shortcuts and the automatic addon update; app 1.5.6 is needed to install the campfire songs; the new look and the launch update notice come with app 1.5.5; the Farming page with 1.5.3; installing while WoW is open with 1.5.2; Get started and the repair with 1.5.1), then **Updates → Check → Update**.

**On app 1.4.x?** Use **Check App Update → Update App** first, then close WoW and use **Check for updates → Update Addon**. Apps before 1.5.0 cannot install the bundle (from 1.5.0) and report it as an app-only release until the app is updated. App 1.4.0 needs one manual EXE replacement with Relax Coach closed before it can update itself.

There is deliberately no Coach-only `RelaxCoach-1.9.16.zip`: older apps must not report a completed addon update while leaving the guide content behind. The previous app-only v1.4.1 release remains unchanged.

## What's new in v1.9.16

- **Guide content 4.00.14:** the 44 Alliance guides for levels 30 to 60 open again. In 4.00.12 the cutoff for opening them was 17:06 UTC on 18 December 2026. No guide in 4.00.14 has a validity date.
- **Mount Hyjal, levels 56–59:** Alliance players get a new guide. The Horde listing is a placeholder. The catalog now lists 129 guides, up from 127.
- This update changes 44 of the 201 guide files. Relax Journey code stays `4.00.04`.
- **Update from 1.9.15, 1.9.14, 1.9.13, 1.9.12, 1.9.11, 1.9.10, 1.9.9, 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- The new guides come with the addon update. If WoW is open, follow the app's advice: type `/reload` in game if only existing files changed, or exit WoW completely and start it again if the update added a file or addon folder.
- Coach and the Windows app are **1.9.16**. Coach changes only its version number. Relax Raid stays **0.3.4**, byte-for-byte unchanged. Relax Quest Planner stays **0.4.0**.
- **Scoring stays at 1.10.5.** Scoring on the guild site is unchanged. Its scoring service needs no update for this release.

## What's new in v1.9.15

- **Healer Output counts healing that answered damage.** A healer's Output now counts his heals and absorbs that answered damage the player had taken in that pull, as a share of all the healers' answered healing. Before, it counted only healing on players last seen at half health or below.
- **An unhealed death needs a healer who could have saved the player.** An unhealed death now charges the healers only when one of them could have rescued the player: alive, within 40 yards, not busy, and with time for a global cooldown plus a 1-second reaction before the death. A burst nobody could have healed charges no one.
- **Utility for healers.** A healer's Utility now credits needed dispels (weight 50), mana help (30) and accepted battle resurrections (20), each capped at a fair share. Dispels count once there were 3 chances to dispel; mana help and battle resurrections count from the first. When several healers remove the same debuff, only the first removal counts. Utility can only add: it is left out of a fight when it would lower that fight's score. A healer's own Utility can't lower his night score, change his scored or provisional state, or leave him unranked; it counts only on a fight that has a score without it. His place in the ranking can still move when another healer's Utility lifts that healer.
- **Mana is a sixth healer part.** Healer rows get a mana part with weight 10; the other healer weights are the 1.10.4 ones times 0.9. A healer is dry when his mana stays at or below 10% for at least a global cooldown plus the reaction time while a player in heal range is at or below 90% health. Using a mana potion or Dark Rune while dry, when one was off cooldown, earns credit. Overhealing is compared with healers of the same spec, and only on a pull where a dry spell came with a death or with damage on a living player in range. The Why shows a mana line: recoveries used, lowest and last mana, and dry time with a recovery ready.
- **Healer Activity follows the need for healing.** A healer's Activity is now his active time while someone needed healing, less the dry time when every recovery was on cooldown. A pull with less than 45 seconds of such time leaves Activity out; a pull with no health readings keeps the old Activity.
- **Kills only.** A new night switch, off by default. When it is on, the night score counts confirmed boss kills alone; a boss pull with an unknown outcome is not a kill. A night with no confirmed kill is unranked ("no boss kill counted tonight"), and the Why says how many pulls had an unknown outcome. The raid rules page on the guild site doesn't offer it yet.
- **Every new healer measure has an off switch.** Output can go back to the 1.10.4 measure, and the unhealed-death charge on the healers, each Utility measure, the dispel credit for a chosen debuff and each mana signal can be switched off. In the raid rules these switches sit under **healer** and Kills only under **night**. The raid rules page on the guild site doesn't offer them yet, so the built-in rules apply: every new healer measure on, Kills only off. A switched-off measure is left out, never scored 0 or 100, and the Why names every switch that changed a score. With every new healer measure off, Output on the 1.10.4 measure, the rescue check off and Kills only off, a night scores as under 1.10.4, except for the one-shot death rule below.
- **One-shot deaths, every role.** The one-shot check now adds up the damage before overkill is taken off, so a death that read "unresolved" can now read "unavoidable". On the raid night these rules were replayed on, this happened on 4 dps and tank fight rows, and their scores didn't change. Apart from this rule, dps and tank rows are unchanged.
- **Scoring version 1.10.5.** The scoring rules move from **1.10.4** to **1.10.5**, so a night file shows which rules scored it. Nights already saved on this PC keep their scores until the combat log is scored again. Nights scored on the guild site use 1.10.5 once its scoring service is updated.
- **Update from 1.9.14, 1.9.13, 1.9.12, 1.9.11, 1.9.10, 1.9.9, 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.15**; Coach changes only its version number. Relax Raid stays **0.3.4**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.14

- **A lone tank can be ranked.** A tank with no second tank to compare against used to keep his score for the night but was never ranked. Now, when his output on a boss he tanked to a kill was compared with outside figures for that boss, he was measured against someone, so he is ranked like any other tank: the usual coverage rule decides. A lone tank who tanked only wipes, or only bosses without outside figures, stays unranked as before. Dungeons are not affected.
- **Every boss counts on two Hyjal fights.** On Sylvestris and Stormwraith both bosses, and on the Time-Lost Battalion all three commanders, now count as the boss. Before, only one of them did, so damage on the others counted as damage on adds and their swings did not count as boss melee. Boss damage, output, boss melee and tank roles on these fights now read every one of them. The Battalion's troops still count as adds.
- **The tank of each boss stays a tank.** On a raid boss fight with more than one boss, a player that one boss swung at 5 times in a row (hits and misses) is a tank for that fight, whatever his share of all the boss melee. So the tank who holds the smaller boss no longer shows up as a dps, as could happen to the tank of Kathris, the smaller of the two bosses on Gharalis the Abyssal, and a dps who takes one stray hit stays a dps.
- **Healing a boss pull counts.** When a dps or a tank healed a raid boss pull, that pull now counts in his night at the healer weights, the same way a boss pull he tanked already did. His role for the night is still the one he played in the most boss fights. Trash and dungeon pulls are unchanged.
- **Coming back after a death.** After a death, a player counts as alive again from the first log line that shows him above 0 health, whether or not the log shows a resurrect, for example after a soulstone or self-resurrect the log did not record. Before, he stayed dead for the rest of the pull, which lowered his activity. A heal or bleed that the log credits to him at the moment of death does not bring him back on its own. Deaths, avoidable damage and aggro are judged as before.
- **Scoring version 1.10.4.** The scoring rules move from **1.10.3** to **1.10.4**, so a night file shows which rules scored it. Raid nights change where the cases above occur. Nights already saved on this PC keep their scores until the combat log is scored again. Nights scored on the guild site use 1.10.4 once its scoring service is updated.
- **Update from 1.9.13, 1.9.12, 1.9.11, 1.9.10, 1.9.9, 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.14**; Coach changes only its version number. Relax Raid stays **0.3.4**, byte-for-byte unchanged; Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

## What's new in v1.9.13

- **Khalith the Dreadspinner has a real tank.** On Khalith the Dreadspinner in The Barrow Deeps the listed boss only casts; all of the boss-side melee comes from a second creature. Its swings now count as boss melee for the tank role, so the player who takes them holds the boss and scores as a tank instead of sitting in the dps group. That creature is never a damage target: boss damage, output, aggro and deaths still read the boss only. The other dps on such a pull are compared without the tank, so their output and activity can move. A Khalith pull where nobody took its swings scores as before.
- **No false "pack not built" note.** The Raids page no longer says a night's browse pack was not built when the older pack format could not hold the night but the current format built the pack.
- **/relaxraid status shows your Relax Raid version.** Its first line now names the installed Relax Raid version and today's preparation counts: reports started, sent and stored for tonight, and the most frequent reason a send was blocked. It names no player.
- **The Raids page warns about an old Relax Raid.** When the Relax Raid in your game folder is older than the one this app ships, the Raids page says so and what that build misses: before 0.2.0 it sends no preparation reports at all; later builds still send them but lack the newer status line and fixes. Update the addons on the Updates page, then restart WoW before the raid. If the Updates page shows no update, download `RelaxCoach-RaidBundle-1.9.13.zip` from the Releases page and copy its RelaxRaid folder into `Interface\AddOns`. The warning only reads the addon's TOC file and never installs anything.
- **Scoring version 1.10.3.** The scoring rules move from **1.10.2** to **1.10.3**, so a night file shows which rules scored it. Raid nights change only on Khalith pulls where a player took that creature's swings. Nights already saved on this PC keep their scores until the combat log is scored again. Nights scored on the guild site use 1.10.3 once its scoring service is updated.
- **Update from 1.9.12, 1.9.11, 1.9.10, 1.9.9, 1.9.8, 1.9.7, 1.9.6, 1.9.5, 1.9.4, 1.9.3, 1.9.2, 1.9.1 or 1.8.x:** use **Updates → Update everything**, or **Check App Update → Update App** first, then **Updates → Check → Update**. On **1.9.0**, update the app first; it restores verified quarantined entries at startup. Close WoW and restart the app if saves are deferred, then update the bundle. Apps before 1.8.0 still need the app update first.
- Coach and the Windows app are **1.9.13**; Coach changes only its version number. Relax Raid moves to **0.3.4**; its only change is the status line above. Restart WoW after updating so the game loads it. Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Not tested in game: alpha, owner's decision.** Offline checks do not establish native Windows or game acceptance.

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

- **AH Profit prices stay current (Windows app).** When AH Profit is installed (`Interface/AddOns/AHProfit` with AH Profit's TOC), the app downloads AH Profit's three generated data files, `Data.lua` (prices), `FarmData.lua` (farm planner data) and `History.lua` (price history), from the public feed at `https://alsubaie.io/ahprofit/`: once when the app starts, every hour while it runs, and right after you change the game folder. This replaces the standalone `AHProfitUpdater.exe` and needs no invite link.
  - A file is replaced only when the download has the exact shape AH Profit's generator writes (numbers and plain names, nothing else) and is newer than the usable copy on disk (a copy dated more than one day ahead is not usable); otherwise the current file stays. Each file is written to a temporary file in the same folder and then renamed into place. Unchanged files are not downloaded again (the app sends the feed time it already has).
  - It never creates the AHProfit folder, never installs or changes AH Profit's code (`.toc` and other `.lua` files), never writes through a link and touches no SavedVariables or other addon. Installing or updating AH Profit itself stays on **Updates → More addons → AH Profit**.
  - The **Farming** page and **Updates → More addons** show the last check, how old the prices on disk are, and the last error. After new data is written, `/reload` in game to use it. `-no-update` turns it off.

## What's new in v1.9.1

- **Relax Coach is back.** The full app and the four-addon bundle return after the app-only 1.9.0 retirement release.
- Scoring a full raid night can use several GB of RAM; close the game first.
- **Automatic restore on native app startup:** verified entries in `RelaxCoachRetired` return to their recorded paths. Existing files are never overwritten; changed copies stay in quarantine for manual inspection. Nothing in quarantine is deleted. A notice shows restored, deferred, conflict and mismatch counts.
- Addon folders can return while WoW is running. Any quarantined saved-variable files wait until WoW is confirmed closed; close WoW and start Relax Coach again if the notice says deferred. Interrupted moves are recovered only from verified inventory and hashes.
- **Saved settings:** 1.9.0 used Lua-global names as save filenames, not the addon filenames WoW writes. Real saves such as `RelaxRaid.lua` normally stayed in place. This release restores exactly the recorded paths; it does not migrate save names or change the officer lock.
- **On 1.9.0:** use **Check App Update → Update App**. That updater replaces only the app, not a bundle. The new app restores verified quarantined entries at startup; use **Updates → Check → Update** afterward for the current bundle. **On 1.8.x:** use **Updates → Update everything**, or update the app first, then the bundle. No quarantine is required if you never ran 1.9.0. Apps before 1.8.0 still need the app update before the raid bundle.
- Coach and the Windows app are **1.9.1**. Relax Raid is unchanged at **0.3.0**, as are Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`). Restart WoW after restoring addon folders so the client discovers them.
- **Not tested in game: alpha, owner's decision.** Offline restore, mutation, updater and bundle tests do not establish native Windows or game acceptance.

## What's new in v1.8.2

- **Relax Raid 0.3.0 — Death Recap.** After any death (open world, dungeons, raids, battlegrounds and arenas, in combat too) a **Death Recap** window shows the hits that killed you: amount, spell, attacker, time before death and your health. It shows up to twelve of the hits the game recorded for that death, five at a time; the game records no heals, and if it recorded nothing the window says so. In player-versus-player deaths a **who killed you** block shows each attacker's share of the damage (top three, then **+X more**). In raids, hits from mechanics on the guild's avoidable list get an avoidable icon (the list is still empty, so for now only the game's own flag shows).
  - Open it with **Detailed recap** under the death pop-up, the **[You died: details]** chat link, or `/recap` (`/recap 2`, `/recap 3` for older deaths). The last three deaths are tabs, newest first.
  - It opens on death and closes on release or revive by default: `/recap auto on|off`, `/recap autoclose on|off`, also under **Options → AddOns → Relax Raid**. `/recap keep on` keeps the last three recaps after logout (off by default); `/recap reset` puts the window back in place.
  - It stays on your PC: nothing is sent and nothing is scored.
- **Relax Raid now saves each character's guild rank** on your PC (refreshed at login, on entering the world and on guild updates). The app uses it for the officer lock below.
- **Officer Raids page (app).** Officers can review a raid night on their own PC.
  - **Who sees it:** the **Raids** menu appears only when the **selected account** has a character in the guild's top two ranks, read by Relax Raid no more than 14 days ago. Otherwise the menu and page are not there at all. This is a **convenience lock, not security**: the rank comes from a local save that can be edited or go stale.
  - **Opening a night:** open the newest combat log, choose a log file or paste its path, then pick the night. The raid rules are built into the app.
  - **What it shows:** the night header (instance, date, boss pulls, wipes and kills, duration), the ranked list, the five-part night table (output, activity, mechanics with deaths inside, utility, preparation) and per-fight evidence, plus wipes and deaths (all, avoidable, unknown). Preparation shows the reported consumables and better items in bags.
  - **Officer comparison:** pick an officer ranking file and the page compares it with the app's ranking, with reasons. The file is read fresh each time and never stored.
  - Everything stays on the PC; nothing is uploaded or changed.
  - **First raid: scores are provisional.** The scoring will be tuned after raid 1.
- **Farming page (app): names from Wowhead and Wowhead links.** Items in AH Profit's price history that no local source names (AH Profit, Relax Coach, GearQuest) are looked up on Wowhead's Forever item service in the background. Only item IDs are sent; names and quality are cached on this PC for 30 days, and a local name always wins. Turn it off under **Settings → Look up missing item names online (Wowhead)** (on by default). Item names in **Sell now**, **Up since yesterday** and **Down since yesterday** open their Wowhead Forever page in your browser.
- **Clarifications to the 1.8.1 notes:**
  - Prep reports are kept by every raid member whose Relax Raid logs. By default that is every guild member in a raid, but a character's own `/rraid logger` choice overrides the default.
  - The storage limits count the stored report bodies, not the whole save file.
  - Names and quality colours also arrived in **Sell now**, not only in hot items.
- Coach and the Windows app move to **1.8.2**; Relax Raid moves to **0.3.0**. Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Update:** on app 1.8.0 or 1.8.1 use **Updates → Update everything**, or **Check App Update → Update App** first and then **Updates → Check → Update**; then restart WoW once to be safe (new Relax Raid files). Apps before 1.8.0 update the app first, as for 1.8.0.
- **Not tested in game: alpha, owner's decision.** Offline tests do not validate native Forever behavior or the Windows update flow.

## What's new in v1.8.1

- **Relax Raid 0.2.0 — raid preparation reports.** In a raid group, your Relax Raid sends a short report about your own character to the raid: class and level, the consumables in your bags (by type and count), better gear you already own (from Relax Coach's equipment advice when Coach is installed, otherwise "not checked"), and your time played at your level (at level 60 only; below 60 it is sent as unreadable). It is sent when you join the raid, at a ready check and after each boss fight; never in combat, during a boss fight, or in battlegrounds and arenas. It goes over the hidden addon channel to your raid only and never posts in chat. To read your time played, Relax Raid asks the game when you join a raid, and again after a login or `/reload` while in one, so the game's time-played lines may appear in your chat then. It goes to everyone in your raid running Relax Raid; guild members' copies are kept (every guild member logs raids by default) and the officers' tools read them. It is information, not a score. There is no switch to stop sending it.
- **Kept copies have fixed limits:** the last 3 raid nights, 80 report windows and 40 players per window, at most 100,000 bytes per character per night and 4,000,000 bytes per night in total. A report that has not changed is not stored twice. Reports saved by a newer Relax Raid are left untouched.
- **Hot items: names, colours, supply and fallers (app, Farming page).**
  - Items show their **names and quality colours** instead of item numbers. Relax Coach now notes the names of the items in AH Profit's price history (at login and after you close the auction house, paused in combat, up to 10,000 items). If you see **(update Relax Coach and visit the auction house to name more)**, update Relax Coach, open and close the auction house in game, then `/reload` and press **Refresh** in the app.
  - A new **Down since yesterday** list sits next to **Up since yesterday**: up to 10 items each, rises in green and falls in red. **dump** marks a fall with at least twice the usual number listed.
  - Both lists now need at least 10 units listed on the scan day and show **listed / usual**; a rise on a collapsed supply is left out.
- Coach and the Windows app move to **1.8.1**; Relax Raid moves to **0.2.0**. Relax Journey (`4.00.04`), guide content (`4.00.12`) and Relax Quest Planner (`0.4.0`) are unchanged.
- **Update:** on app 1.8.0 use **Updates → Update everything**, or **Check App Update → Update App** first and then **Updates → Check → Update**; then restart WoW once (new Relax Raid files). Apps before 1.8.0 update the app first, as for 1.8.0.
- **Not tested in game: alpha, owner's decision.** Offline tests do not validate native Forever behavior or the Windows update flow.

## What's new in v1.8.0

- **New addon: Relax Raid 0.1.0 — the raid logger.** When you enter a raid, Relax Raid turns on the game's combat log and Advanced Combat Logging for you, so the guild has a full record of every raid night. By default raids log for **every guild member**, five-player dungeons only for the officer ranks, and characters outside a guild do not log; your own `/rraid logger` choice always wins.
- **Don't delete your combat log.** It is large (several hundred MB a raid night) and is the raw material for later raid reports. Keep `WoWCombatLog` files until the guild has collected them.
- **`/rraid`** (or `/relaxraid`): `/rraid status` shows whether this character logs and whether logging is on now; `/rraid logger on`, `off` or `default` changes it for this character. `off` only stops Relax Raid from starting the log; it never turns off a log that is already running. The same switch is in **Options → AddOns → Relax Raid**. If the game could not turn logging on, Relax Raid tells you to type `/combatlog` yourself.
- **App first:** this release adds the Relax Raid folder, so apps before 1.8.0 must run **Check App Update → Update App** first, then **Updates → Check → Update** (or **Updates → Update everything**). The download is now `RelaxCoach-RaidBundle-1.8.0.zip`.
- **Guide content 4.00.12:** 74 of the 201 guide files updated; the catalog now lists 127 guides (was 125), adding Riverglades 43 (Alliance) and 44 (Horde). Relax Journey code stays `4.00.04`.
- **Alliance guides 30–60 stop on 18 December 2026.** The 44 Alliance guides for levels 30 to 60 carry the content's validity date of 18 December 2026; after that date Journey no longer opens them until a newer guide-content update ships. Horde guides and Alliance guides below 30 have no such date.
- **Relax Quest Planner 0.4.0 — dungeon chains:** dungeon quest chains are tailored to each character (finished, faction, class and race filters; level-locked quests stay under later), using ForeverDungeonJournal pages when that addon is installed. Dungeon steps come last in the route, split into **Before you go**, **Inside <dungeon>**, **After the run** and **Next run**, and class, crafting or set quests that merely use a dungeon sit behind a count you can click. It plans only; it never accepts, completes or turns in quests. Details in the [planner README](https://github.com/thegamersvibe/relax-coach/blob/v1.8.0/addon/RelaxQuestPlanner/README.md).
- **Hot items on the Farming page (app):** for each auction house, up to 10 items that are clearly up: usually at least 20% above the previous recorded day (yesterday, or the day before if a day is missing) and at least 20% above their usual price. While an auction house has too little history for a usual price, the list compares one day with the previous one only. Each item has a small chart, and a **spike** marker when the price is well above usual and the highest seen. The list comes from AH Profit's own saved scans; without a scan today it shows the last scan day's list with its date. Guild-only members see a note until AH Profit keeps a guild price history.
- Coach and the Windows app move to **1.8.0**. Relax Journey (`4.00.04`) is unchanged.
- **Not tested in game: alpha, owner's decision.** Offline tests do not validate native Forever behavior or the Windows update flow.

## What's new in v1.7.2

- **Gear advice works again on current GearQuest.** GearQuest now ships its pick lists in a packed layout; Coach 1.7.1 could not read it and said GearQuest had no data for your class. Coach reads both the packed and the old layout. If GearQuest changes its format again, Coach and the app say so ("GearQuest changed its data format") instead of asking you to enable it.
- **No battleground rewards in gear advice.** Items from battleground quartermasters and honor vendors (for example Outrunner's Bow from Illiyana Moonblaze in Ashenvale, which needs Silverwing Sentinels reputation) are no longer suggested.
- **A trip must be worth it.** A suggestion must gain enough against your whole equipped set: about 1% for something nearby or on your route, 3% for a dungeon, 5% for a zone behind you (more than 6 levels below you) or off your route. Small upgrades far away are dropped. Percentages are now the gain over the item you wear, and are shown once at least 8 slots can be scored.
- **Level 60:** no route wording, no vendor items with no known seller or place, and raid loot only for raids open on Forever. None are open yet (the first raid opens 9 December), so raid drops, raid-boss loot and raid-kill reward quests are not suggested for now.
- Coach and the Windows app move to **1.7.2**. Relax Journey (`4.00.04`), guide content (`4.00.08`) and Relax Quest Planner (`0.3.0`) are unchanged. Rules data moves to **1.3.0**.
- **Update:** on app 1.7.0 or 1.7.1 use **Updates → Update everything**, or **Check App Update → Update App** first and then **Updates → Check → Update**.
- **Not tested in game: alpha, owner's decision.** Offline tests do not validate native Forever behavior or the Windows update flow.

## What's new in v1.7.1

- **Relax Quest Planner 0.3.0 — Quest and item review:** open **Review** in the planner header or type `/rqp review`. The separate window reviews current quests and quest-associated items in your carried bags; no active route, Journey or Coach is required.
- **Read-only:** rows show **KEEP** or **UNCERTAIN-KEEP**, with reasons and source details. Missing or incomplete data is not permission to remove anything. The window never deletes items, abandons quests or takes action for you.
- **Update:** on app 1.7.0 use **Updates → Update everything**, or update the app first (**Check App Update → Update App**) and then the addons. App 1.7.0 asks for the app update first because this release includes a new app. The release gate also checks that the published app **v1.7.0's installer accepts this bundle**, the fallback if an app update fails. On older apps, use **Check App Update → Update App** first as before. Follow the app's restart advice for the new planner files.
- Coach and the Windows app move to **1.7.1**. Relax Journey (`4.00.04`) and guide content (`4.00.08`) are unchanged. The flight sound already shipped in 1.7.0; it is not new in this release.
- **Not tested in game: alpha, owner's decision.** Offline tests do not validate native Forever behavior or the Windows update flow.

## What's new in v1.7.0

- Expanded Fun Mode, with an independent `/coach fun flight on|off` sound switch (on by default). `/coach fun status` shows both controls; `/coach fun off` remains the master mute.
- **App first:** apps older than 1.7.0 must run **Check App Update → Update App** first, then **Update Addon** (**Updates → Check → Update** on recent apps). This bundle adds one media file; older apps refuse it. After the addon update, follow the app's restart advice for the new file.
- **Release check:** for **1.7.0 only**, the last published app must refuse the real bundle for exactly the new media path and accept the new `RelaxCoach.exe`. Both existing-backup and no-prior-backup installs are checked: all installed files and existing backups stay unchanged; only a newly created, empty `RelaxCoachBackups` directory is allowed, with no leftover stage, transaction or lock. Every other version keeps the old-app acceptance check. The old installer's fallback message names the unknown file and links a manual app download, rather than saying "Update the app first"; see [App updates](desktop/APP_UPDATES.md#app-first-release-170) for the exact text.
- Relax Journey (`4.00.04`), guide content (`4.00.08`) and Relax Quest Planner (`0.2.2`) are unchanged.
- **Validation limit:** native Forever playback, event timing and Windows update behavior have not been tested for this change.

## What's new in v1.6.1

- **Relax Quest Planner 0.2.2:** quest-state checks and changed-route replanning stay active while the planner is hidden, including map pins and the Journey handoff. Opening the planner checks current state without rebuilding an unchanged route; turning auto-pin on also checks current state.
- Duplicate or out-of-order level-up events no longer lower the planner's session level while the client level API lags.
- Quest turn-in schedules extra state checks after 1 and 3 seconds. These are best effort: a silent completion after those checks can remain unseen until another game event or opening the planner. There is no periodic recovery timer.
- **More addons:** LayerEnemies is available as an optional **Alpha** entry, downloaded from its own repository only when you choose to install it. It is not part of the Relax Coach bundle.
- **Update:** on app 1.6.0 use **Updates → Update everything**, or update the app first and then the addons. After the addon update, follow the app's `/reload` or restart advice.
- Coach's addon only changes its version. Relax Journey (`4.00.04`), guide content (`4.00.08`), signed catalog, media and bundle file set are unchanged.
- **Validation limit:** these are correctness fixes, not a performance improvement claim. Offline tests do not verify native Forever event timing, combat/taint or the live Journey cursor; those remain untested for this change.

## What's new in v1.6.0

- **Install on this PC:** Get started, step 1 copies Relax Coach to its own folder and adds Start menu and Desktop shortcuts. If a shortcut goes missing, **Settings → Repair shortcuts** puts it back; an existing shortcut that points somewhere else is only replaced after you confirm.
- **Update everything:** one button on Updates updates the app first, then the Relax Coach addons, then the More addons you have installed. It only updates what you have, never installs something new, and stops at the first problem with a note of what was done.
- **Automatic after an app update:** when the app has just updated itself, it updates your addons by itself once, if WoW is closed. If WoW is open, Update everything is marked instead.
- **App first:** when a release comes with a new app, the app updates itself before it installs the new addons. If the app cannot update itself, the message links the manual download.
- The window fits your screen, and only one copy of Relax Coach runs at a time: opening it again brings the open window to the front.
- Plainer wording, readable release notes, and better keyboard and screen-reader support.
- **On app 1.5.6:** **Check App Update → Update App** gets you all of this; **Updates → Check → Update** also works for the addons, which have the same files as 1.5.6.
- Relax Journey (`4.00.04`), the guide content (`4.00.08`) and Relax Quest Planner (`0.2.1`) are unchanged.

## What's new in v1.5.6

- Campfire: two new songs that take turns, and the campfire reaction can play again after 30 minutes instead of 1 hour.
- **On app 1.5.5 or older:** click **Check App Update → Update App** first, then **Updates → Check → Update**. Older apps refuse this addon update (it has new song files their safety list doesn't know) and leave your addons untouched.
- Relax Journey (`4.00.04`), the guide content (`4.00.08`) and Relax Quest Planner (`0.2.1`) are unchanged.

## What's new in v1.5.5

- **New look ("night campfire"):** the Windows app has a new dark theme with a "Do these next" panel first, an icon sidebar, a compact account bar and the report in columns on wide windows.
- **Update notice at launch:** when you open the app, it checks GitHub for a newer Relax Coach release and highlights **Updates** if one exists. It only reads the release information: nothing downloads or installs until you click **Update App**. If you're offline, it stays quiet. Start the app with `-no-update` to turn release checks off.
- **Application manifest:** `RelaxCoach.exe` now declares that it runs as the normal user (no administrator rights, Windows 10 or newer). That should mean fewer antivirus false alarms, but it's no guarantee: the app is still unsigned.
- **On app 1.5.0 to 1.5.4:** click **Check App Update → Update App** once to get this release. The launch notice only exists from 1.5.5 on, so older apps don't tell you about it themselves.
- Coach's addon only changes its version; Relax Journey (`4.00.04`), the guide content (`4.00.08`) and Relax Quest Planner (`0.2.1`) are unchanged.

## What's new in v1.5.4

- **Relax Quest Planner 0.2.1: Pick my guide works again with newer QuestieDB.** QuestieDB 1.0.16 (installed with Questie 12.8.0) lists a few quests that have no name, such as quests Questie marks as not in the game. Pick my guide then failed with "Guide scan failed: …Core/Engine.lua:70: attempt to index local 'r' (a nil value)", and the route panel showed it as a route issue. The planner now skips any quest it can't name.
- Update with **Updates → Check → Update** (on app 1.5.0 to 1.5.3, **Check App Update → Update App** first), then `/reload` in game.
- Coach's addon only changes its version; Relax Journey (`4.00.04`) and the guide content (`4.00.08`) are unchanged.

## What's new in v1.5.3

- **Farming page (Windows app):** when the selected account has AH Profit's save next to Coach's, a **Farming** page appears with five sections:
  - **Sell now:** your bank items at your auction house's lowest price after the cut, against the vendor price where it is known, the most valuable first.
  - **Gathering:** the nodes you and your guild picked, per map, with when they were last picked and by whom.
  - **Auctions:** what you have listed and what it brings after the cut, and sold/expired counts per item.
  - **Gold:** earned, spent and net for today, 7, 30 and 180 days, plus the last 30 days by source (vendor, repairs, auction house, mail, quests, loot…) and by character.
  - **Sessions:** your stopped farming sessions with zone, time, gold net and gold per hour.
- **Read-only:** the page reads AH Profit's SavedVariables and its bundled data files as data; it never runs them and never writes to them.
- **Gold and Sessions need AH Profit 0.6.0 or newer** (its gold ledger and session archive). With an older AH Profit those two sections say to update it; Sell now, Gathering and Auctions work with the AH Profit you have.
- **Getting AH Profit 0.6.0:** **Updates → More addons → AH Profit → Check → Install / Update** installs AH Profit's latest release. Then play once with it enabled and `/reload` (or log out) so it writes its save.
- Coach's addon only changes its version; Relax Journey (`4.00.04`), the guide content (`4.00.08`) and Relax Quest Planner (`0.2.0`) are unchanged.

## What's new in v1.5.2

- **Guide content 4.00.08:** 47 of the 201 guide files updated; the catalog now lists 125 guides (was 123). Relax Journey code stays `4.00.04`; the content's validity date is still **18 December 2026**.
- **A Journey that is not Relax Journey:** CurseForge, Wago/WowUp or Journey Guide Manager can overwrite Relax Journey. The app now says when the Journey folder is not Relax Journey (Updates and Get started) and offers **Repair**, which installs Relax Journey again and keeps the other copy in the backup; Repair needs a published Relax Coach release. If Journey is loaded, Coach mentions it once per session in chat. Remove Journey from those updaters or turn off its auto-update; if you keep the normal Journey on purpose, ignore the note. A Journey.toc the app cannot read is reported as unknown, with nothing offered.
- **WoW can stay open:** Install and Update (Get started, Updates and More addons) no longer ask you to close WoW first. Afterwards the app says **Type /reload in game** when only existing files changed, or **Exit WoW completely and start it again** when a new addon folder or file was added. If Windows refuses to replace a file that is in use, the app asks you to close WoW: usually the install is undone and nothing is changed; if Windows also blocks undoing it, the earlier folders stay safe in `RelaxCoachBackups` and **Repair** (or **Update**) finishes the job after WoW is closed. The ZIP and the PowerShell installer still need WoW closed.
- Relax Quest Planner (`0.2.0`) is unchanged.

## What's new in v1.5.1

- **First install from the app:** a new player needs only `RelaxCoach.exe`. The app opens on **Get started**: choose the game folder, close WoW, click **Install**. It installs Coach, Journey with its guide content and Relax Quest Planner through the same verified transaction as updates, and creates `Interface\AddOns` if it is missing. The bundle and **More addons** buttons now say **Install** or **Update** depending on what is installed. See *From the app* below.
- **Optional app copy:** when the app runs from somewhere else (for example Downloads), it offers to copy itself to `%USERPROFILE%\RelaxCoach` and add a **Relax Coach** desktop shortcut. It never replaces an existing copy or shortcut.
- **Repair at the same version:** if some Relax Coach folders are missing or an install was interrupted (the app closed or the PC lost power), **Check** offers **Install** again for the current release and finishes it; the folders that were there are kept in `RelaxCoachBackups`. A complete install is never reinstalled.
- **Interrupted installs no longer lock the updater:** a lock left by a crash mid-install is recovered on the next attempt after 15 minutes; folders that were moved aside are put back where they are missing, and nothing is deleted.
- **Higher spell ranks count as learned (Coach):** a trained higher rank no longer shows "not learned" for the rank-1 spell (for example Sunder Armor on a level 35 warrior), for every class. Confirmed in the Forever client.
- **More addons (Windows app):** **AH Profit** (`buiden/AHProfit`) joins RankUp and Forever Maps on the Updates page: vendor price, auction house price and AH profit on item tooltips. Shared and bundled prices are estimates until you scan your own auction house.
- Relax Quest Planner (`0.2.0`), Relax Journey (`4.00.04`) and the guide content (`4.00.06`) with its signed catalog are unchanged.

## What's new in v1.5.0

- **Level-up checklist (Coach):** after a level-up, a small window lists what to do now: an unspent talent point, up to two training or class-quest items, up to two gear upgrades and the next dungeon, with **Open Coach**, **Pick my guide** (when Relax Quest Planner is loaded) and **Got it**. It shows once per level, waits until combat ends, is on by default and can be controlled with `/coach levelup [show|on|off]`.
- **More addons (Windows app):** the Updates page can install and update two optional addons from their own GitHub repositories, **RankUp** (`buiden/RankUp`) and **Forever Maps** (`buiden/ForeverMaps`). See *More addons* under Updates for the checks it makes.
- **Relax Quest Planner 0.2.0 ships in the bundle:** plans dungeon quest chains and quest goals with their prerequisites, and picks a fitting Journey guide (`/rqp`, see `addon/RelaxQuestPlanner/README.md`). It never accepts, completes or turns in quests for you. **Update Addon** installs it as a fourth folder; an existing `RelaxQuestPlanner` folder (for example a test version you copied in) is moved into the backup, not deleted. Relax Journey gains a planner button on the guide header (left-click opens/closes the planner, right-click opens dungeon quests). The planner has passed the offline test suites only; it has not been validated in the native Forever client yet.
- **Review fixes:** Coach and planner fixes from independent code reviews, including secret-value checks before comparisons, fewer per-event and per-call allocations, tolerance for incomplete GearQuest data and best-item candidates without a name, and planner fixes for route refresh, Journey route synchronisation, skips, level limits and error reporting.
- The Journey guide content (`4.00.06`) and its signed catalog are unchanged.

## Install or upgrade

### From the app (app 1.5.1 and later)

A new player needs only `RelaxCoach.exe`: no ZIP to extract, no PowerShell.

1. Download `RelaxCoach.exe` from the release and run it. It needs Microsoft Edge WebView2 Runtime (current Windows includes it). The executable is unsigned: if security software flags it, verify the checksum in `SHA256SUMS.txt` or build from source; do not exclude your game folder.
2. The app opens on **Get started**. Step 1, **Install Relax Coach on this PC**: click **Install and add shortcuts**. The app copies itself to `%USERPROFILE%\RelaxCoach\RelaxCoach.exe`, adds **Relax Coach** shortcuts on the Desktop and in the Start menu, and reopens from there; you can then delete the downloaded file. It never replaces an existing installed copy: a second download offers **Open the installed Relax Coach** instead. If a shortcut is missing later, or points somewhere else, **Settings → Repair shortcuts** fixes it (it asks before replacing one). From app 1.6.0; older apps offered **Copy to my user folder** in a box at the bottom of the window.
3. Step 2: click **Choose folder…** and select your `_forever_` game folder (or paste it under **Game folder**).
4. Step 3: click **Install** (WoW can stay open). The app takes the stable GitHub release, verifies the bundle's SHA256 checksum and manifest, and installs **Relax Coach**, **Relax Journey** with its guide content and **Relax Quest Planner** in one transaction. A folder of the same name that is already there (for example a normal Journey) is moved into `RelaxCoachBackups`, not deleted; a failed install is undone where Windows allows it, and the earlier folders are never deleted. A missing `Interface\AddOns` folder is created. From app 1.5.2 WoW can stay open: afterwards the app says **Type /reload in game** when only existing files changed, or **Exit WoW completely and start it again** when a new addon folder or file was added. It asks you to close WoW only if Windows refuses to replace a file that is in use. Usually the install is then undone and nothing is changed; if Windows also blocks the way back, the earlier folders are kept in `RelaxCoachBackups` and the app says so: close WoW, then **Check** and **Repair** (or **Update**). Older apps require WoW to be closed.
5. Start WoW (if it was open while installing, exit it completely and start it again so the new addons load), enable **Relax Coach**, **Relax Journey** and **Relax Quest Planner** on the AddOns screen, log in and type `/reload` once. Use `/coach`, `/journey` and `/rqp`; your report appears under **Coach Report**.

**Using CurseForge, Wago/WowUp or Journey Guide Manager?** Remove Journey from its list or turn off its auto-update: it can overwrite Relax Journey. When the Journey folder is not Relax Journey, the app says so (Updates and Get started) and, if Journey is loaded, Coach mentions it once per session in chat. **Repair** installs Relax Journey again and keeps the other copy in `RelaxCoachBackups`; it needs a published Relax Coach release (Check must find one). If you keep the normal Journey on purpose, you can ignore the note.

Later releases: **Updates → Check → Update**. The optional **More addons** (RankUp, Forever Maps, AH Profit, LayerEnemies — Alpha) use the same **Check → Install / Update** buttons and the same checks. If some Relax Coach folders are missing, or an install was interrupted (the app closed or the PC lost power), **Check** offers **Install** again even when Coach is already on the latest version: it finishes the interrupted install, puts every folder in place through the same verified transaction and keeps the folders that were there in `RelaxCoachBackups`. A complete install is never reinstalled.

### Fallback: bundle ZIP and PowerShell

The ZIP and `Install-RelaxCoach.ps1` always need WoW closed. Use this with an app older than 1.5.1, without network access in the app, or to restore missing folders by hand. `Install-RelaxCoach.ps1` only works on a client that already has `Interface\AddOns` and `WTF` folders (it stops with "Not a game folder" otherwise), so on a completely fresh client, before the first game start, use the app's **Get started → Install** instead; it creates `Interface\AddOns` itself.

1. Close WoW and extract the bundle ZIP outside the game folder.
2. For an upgrade, back up the folders listed below outside the game, then remove only those old folders so obsolete files do not remain.
3. **Merge** the bundled `Interface` folder into `_forever_`. Never delete or replace your whole existing `Interface` folder.
4. Run `RelaxCoach.exe` from a writable folder. Select your game folder and account. The app remembers your explicit account choice and never switches automatically.
5. In WoW, enable **Relax Coach**, **Relax Journey** and **Relax Quest Planner** separately. Use `/coach` and `/journey`. Use `/reload` or logout before refreshing the desktop report.

**Optional automated installation:** the included PowerShell installer verifies files, creates backups and installs the app/desktop shortcut:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\Install-RelaxCoach.ps1 -Game "C:\Program Files (x86)\World of Warcraft\_forever_"
```

Use your actual game path. Manual copying does not perform the installer's checksum, backup or shortcut steps. If your game directory denies writes, run the optional installer as administrator; do not disable antivirus.

### Installing over normal Journey

This is an **in-place replacement**, not a second side-by-side Journey install. The app's **Install** / **Update** and the PowerShell installer back up and replace:

- `Interface\AddOns\ForeverCoach`
- `Interface\AddOns\Journey`
- `Interface\Content\Journey-Content`
- `Interface\AddOns\RelaxQuestPlanner` (bundles from 1.5.0; an existing planner folder, such as a manually installed test version, is backed up first)

It **does not overwrite or delete `WTF`**. The technical addon IDs, `ForeverCoachDB`, `Journey_Account` and `Journey_Character` remain unchanged so existing saves can be reused. Save preservation is verified; compatibility with every newer/older upstream Journey save format is not guaranteed.

Use the included `Restore-RelaxCoach.ps1 -Backup <backup-folder>` with WoW closed to restore the previous addon/content/app files after a PowerShell install. The install output records the backup folder. After an install from the app, the previous folders are in the `RelaxCoachBackups` folder the app names in its result. Avoid letting another addon manager overwrite `Journey` unless you intend to return to upstream Journey.

## Updates

- **Update everything** (app 1.6.0+): one button at the top of **Updates**. It updates the app first (Relax Coach restarts and carries on by itself), then the Relax Coach addons, then the **More addons** you already installed, each with its own checked, verified and backed-up transaction; it stops at the first failure and says what was done and what is left. It never installs anything you have not installed, and leaves a first install, a **Repair** or a Journey that is not Relax Journey to its own button. After an app update (also one started from an older app's **Update App**) the new app updates the addons by itself when WoW is closed and the addons only need a normal update; otherwise it highlights **Update everything** and says why (for example "WoW is open"). From 1.6.0 the app installs an addon release newer than itself only after updating itself, so the app always knows the files it installs.
- **Update App** (app v1.4.1+): check explicitly, then confirm the update. It verifies the executable checksum, restarts only Relax Coach, and supports backup/rollback. WoW can stay running; addons, guides and saves are untouched.
- **One-time bootstrap from an older app:** close only Relax Coach and replace its `RelaxCoach.exe` with the latest release asset. Subsequent app releases can use **Update App**.
- **Install / Update** for the Relax Coach addons (labelled **Check for updates → Update Addon** before app 1.5.1; app 1.8.0+ for current bundles): installs **Coach + Relax Journey + the bundled guide content together**. The button says **Install** while Coach is not installed in the selected game folder and **Update** afterwards; both use the same transaction. It verifies the release ZIP and manifest, stages the fixed directories, retains backups and undoes a failed transaction (if a file in use blocks that, the earlier folders stay in the backup and **Repair**/**Update** finishes it after WoW is closed). From **1.5.0** the bundle is named `RelaxCoach-Bundle-<version>.zip` and also installs **Relax Quest Planner** as a fourth folder; apps older than 1.5.0 report it as an app-only release, so use **Update App** first. From **1.8.0** it is named `RelaxCoach-RaidBundle-<version>.zip` and adds **Relax Raid** as a fifth folder; apps older than 1.8.0 report it as an app-only release, so use **Update App** first. From app 1.5.2 WoW can stay open: afterwards the app says **Type /reload in game** when only existing files changed, or **Exit WoW completely and start it again** when a new addon folder or file was added. It asks you to close WoW only if Windows refuses to replace a file that is in use. Usually the install is then undone and nothing is changed; if Windows also blocks the way back, the earlier folders are kept in `RelaxCoachBackups` and the app says so: close WoW, then **Check** and **Repair** (or **Update**). Older apps require WoW to be closed. Unrelated addons, `WTF`, settings and the running app are unchanged. The bundled EXE and scripts are not executed by this action.
- **More addons** (RankUp, Forever Maps, AH Profit, LayerEnemies — Alpha): optional addons from their own GitHub repositories (`buiden/RankUp`, `buiden/ForeverMaps`, `buiden/AHProfit`, `buiden/LayerEnemies`). Each has its own **Check** and **Install / Update** button on the Updates page, with the same wording as the Relax Coach addons. It installs only that addon's folder from its latest stable release, verifies the release `SHA256SUMS.txt`, checks the archive and TOC title/version, refuses reinstalls/downgrades and folders it can't identify, and backs up the previous version in `RelaxCoachBackups`. WoW can stay open (app 1.5.2+), with the same /reload or restart advice. A release must contain `<Folder>-<version>.zip` (one top-level `RankUp/`, `ForeverMaps/`, `AHProfit/` or `LayerEnemies/` folder) and `SHA256SUMS.txt`.
- **The addons remain independent:** updating them together does not make either one a required dependency of the other.
- **Future guide pushes:** publish a tested new guild release and increment its Coach/package version, even for guide-only changes. The updater consumes release assets, not raw Git pushes. Missing required assets are reported as unavailable—not as proof that your content is current.
- The app reads saves on disk. Use `/reload` or log out in WoW, then **Refresh**. Refresh cannot force WoW to write its saves.
- **Farming page (AH Profit):** the app reads ForeverCoach and AH Profit SavedVariables, and AH Profit's bundled data files (`FarmData.lua`, `History.lua`, `Data.lua` in its addon folder), parsed as data, never executed. The app writes nothing there except the AH Profit price sync, which replaces only those three data files with newer valid ones from the public feed (see **Unreleased**). When the selected account has both the Coach save (`ForeverCoach.lua`) and `AHProfit.lua`, a **Farming** page appears: bank items at your auction house's price after the cut (and against a vendor where the vendor price is known), gathering nodes per map, and your auctions' sold/expired counts. It uses the same account as the Coach report, never another one, and shows the auction house of your most recently saved character first (others are one choice away). A bank character's auction house is known only once Coach has saved that character; until then its items are listed without a price. Prices follow AH Profit's own order (your scan under 2 hours old, a newer guild scan, your older scan, then AH Profit's bundled prices), with guild prices more than 12 hours old or timed ahead of your clock ignored; at most 150 rows per auction house are listed. Saves over 16 MB are not read. Gathering node names are matched by AH Profit's own name hash (the save stores the hash, not the name), so a node missing from AH Profit's list could, rarely, show the name of a listed node with the same hash; names whose hashes collide within the list are not shown. With an AH Profit that writes saved-data version 3, the page also shows **Gold** (earned, spent and net for today, 7, 30 and 180 days, and the last 30 days by source and by character, all characters of the account; days are UTC days, as AH Profit counts them) and **Sessions** (the farming sessions you stopped, newest first: character, zone, time, coin net and per hour, nodes; at most 100), and uses the save's item names. With an older AH Profit the page says to update it; a save from a newer AH Profit still shows the other sections, with a note.
  Item names: AH Profit's save and bundled files first, then Coach's client cache, then installed GearQuest data. For history IDs still unnamed, the desktop app can fill gaps from Wowhead's Forever tooltip service; local names always win. Remaining unknowns show item IDs. Quality colours use the best-known quality by item ID, from Coach first, then GearQuest, and from Wowhead when it supplies a missing name; unknown quality keeps the default colour. Rows without an item ID cannot be matched to a quality. Coach fills missing history-item names at login and after the auction house closes, pauses in combat, and keeps at most 10,000 entries (no new entries when full); save with `/reload` or logout before refreshing the app. While names are missing, **X of Y item names known** counts distinct valid history item IDs for this account (Y) and those named by any source (X). If the account has no `ForeverCoachDB.itemNames` cache, it adds **(update Relax Coach and visit the auction house to name more)**; an existing cache, even empty or full, has no suffix. When history is empty or all its IDs are named, the line is hidden. This is name coverage, not a live queue or a promise that every item can resolve.
  **Online fallback (on by default):** sends item IDs only to Wowhead, not characters, accounts, prices or saves. It runs in the background (at most 200 requests per refresh, at most one per second), stops and backs off on server/network errors, and honours Retry-After. Only names and quality, plus fetch times or not-found markers, are cached on this PC in the app's configuration directory (`ForeverCoach/wowhead-names-16.json`); no tooltip text or stats, no bundled data and no cache uploads. Names expire after 30 days; not-found entries after 24 hours. Turn requests off under **Settings → Look up missing item names online (Wowhead)**; the choice is remembered and already-cached names can still display until they expire. Names with known item IDs in **Sell now**, **Up since yesterday** and **Down since yesterday** are links to Wowhead Forever, opened in your default browser rather than inside the app. Name-only auction statistics and hashed gathering kinds have no item IDs to link. No Wowhead scripts are embedded in the app.
- **Hot items (Farming page):** per auction house, separate **Up since yesterday** and **Down since yesterday** lists, each with up to 10 items, never padded. Items must move at least 20% since the previous recorded day and at least 20% against their usual price, ranked by the smaller move. Usual means the median of earlier recorded days in AH Profit's 21-day own-scan history: at least 5 earlier days, a usual price of at least 5 silver and usual listed supply of at least 5 units. Both lists require at least 10 units listed on the scan day and show **listed (scan day) / usual**. Risers also need at least half their usual supply; rejected thin-supply rises are counted separately, and the existing 10-times price cap remains. Fallers have no thin-supply filter or 10-times cap, but must cost at least 1 copper; **dump** marks at least twice the usual listed supply. Risers retain the **spike** marker for a price well above usual and above every earlier high. While no item in a house has enough earlier days, ranking uses only the previous-day change; supply medians use the earlier days available, no price spike is marked, and dump still follows supply. An item with no earlier day is not compared or counted as thin supply. Each item has a small chart and signed percentages, green for rises and red for falls, with names and quality colours from the same sources as bank items. The count is the scan day's highest listed units, not a live count or a count of sellers. Without a scan today both lists use the last scan day, labelled with its date. Guild-only members see a note until AH Profit keeps guild price history; unnamed items are shown by id.

## Death recap

Relax Raid adds a local **Death Recap**, available everywhere, including combat.
It reads the game's recorded damage hits (up to twelve, five at a time),
not a ten-second combat-log window; heals and duel losses have no recap. The
window shows readable damage, source, spell, time before death, health, overkill
and avoidable flags. Its hostile-player shares use **all retained damage for this
death** as the denominator; pets remain separate and missing identity is labelled unknown.
The guild avoidable list is generated from enabled raid mechanics (currently
empty); the game's own avoidable flag still works. Nothing is sent or scored.

Use `/recap`, `/recap 2`, `/recap 3`, the local **[You died: details]** chat link,
or **Detailed recap** beside the death popup. Blizzard's buttons are unchanged.
The three newest deaths have tabs. Close with X, Close or Escape; drag the title
to move the window and use `/recap reset` to reset its character-specific position.
Options are under **Options > AddOns > Relax Raid**, or `/recap auto on|off`,
`/recap autoclose on|off`, `/recap keep on|off`. Automatic opening and closing on
release/revive default on; keeping recaps after logout defaults off. Kept data
contains player names, stays local in the existing character settings, and is
capped at three deaths with twelve rows each. Even with keep off, one numeric
last-recap timestamp is always saved to reject earlier-life hits after reload.
No new SavedVariables are added.
If another addon carries this shared module, the highest version owns one window
and the saved history; both addons can register hooks. This change includes only
the Relax Raid hook, not LayerEnemies tracking. If the game supplies no data, the
window says so; missing popup callbacks leave `/recap` and the chat link working.
Rows at or below the newest previously recorded recap timestamp are never
assigned to a new death; mixed snapshots keep only newer rows. If none remain,
it shows **no recap data for this death** until newer rows arrive within two
seconds, even after a quick release (without reopening the window). If retry
timers are missing or fail, the recap is finished and saved immediately.
Unreadable hits or invalid damage blank the shares and show **some hits unreadable**. The attacker
block shows three sources plus **+X more** so the window fits a 600-pixel-tall
screen; all retained hits remain scrollable and all readable damage counts.
See [API evidence and offline validation](docs/raid/DEATH-RECAP.md).

## Guild-rank readings

Relax Raid keeps each character's latest settled guild-rank reading, readable guild name and server time in the account's existing save. It refreshes on login, world entry and guild updates; a still-loading rank leaves the previous reading alone.

## Raids officer view

The local Raids menu and page exist only when the **selected account's**
Relax Raid save contains a validated, current `officer` reading. Its server
stamp must be no more than 14 days old or one day ahead of the PC's UTC clock;
missing/invalid times never admit. More than 50 raw rank entries, malformed
`Name-Realm` string keys or repeated save keys lock the whole page. Invalid row
values cannot unlock it. Without an eligible officer, both menu and page stay
absent, and every native route also refuses access. A stale refresh cannot undo
a newer lock verdict. This is a **convenience lock, not security**: local saves
can be edited or stale. Guild uploads separately require a linked device and the site's membership and officer checks.

Admitted officers can open the newest combat log, choose a log file or paste a
path, select a night, and inspect score groups, the five-part night table,
per-fight evidence, wipes and deaths. Raid-1 rules are **embedded in the exe**:
one app version means one config, with no disk override or rule-update channel.
A startup config error is shown on the page instead of a night. Officer ranking
files are chosen by path, read afresh and validated before comparison; they are
never stored in a night file. Preparation shows reported stock and better items
in bags, not unsupported claims about consumable use or being new at 60.
Scoring saves local reports and eligible night files. With a linked device and
uploads enabled, eligible nights and their source log enter the upload queue;
officer browse packs follow only after the night is accepted. Original combat
logs are never changed or deleted. Settings can disable uploads. See the
[guild upload behavior and limits](docs/raid/UPLOAD.md) and the
[resolved R8 rulings and test boundaries](docs/raid/R8-OPEN-QUESTIONS.md).

## Coverage and known limits

- AH Profit files dated more than one day ahead of the PC clock are ignored locally or refused as downloads; existing files are left untouched. Correct the PC clock if it is wrong. A slow clock alone does not invalidate every file.

- A process running with your own Windows rights that swaps folders inside your game folder during the restore could redirect a move; existing links are refused. Hardening remains deferred; this release does not fix that race.

- Optional installed providers: GearQuest Forever for comparable item scores, ForeverDungeonJournal for dungeon information. Unknown or incomparable gear is shown as unscored, not assigned an invented score.
- Included Journey code: `4.00.04`; Relax package/Coach version: `1.9.16`; guide-content version: `4.00.14`. The original signed catalog and guide bytes are retained. No guide in 4.00.14 has a validity date. Journey still checks dates when a guide has one.
- This is not a claim of complete coverage for every custom Forever class/spec/item or every leveling route. Some route entries are stubs.
- The 1.9.16 offline suites exercise night-file writing, automatic upload queues, browse-pack upload and format fallback, per-fight admission, future-dated local feed recovery and restore safety. Real-asset updater/bundle checks run separately after release assets are built. Native Windows restore/update behavior and in-game behavior remain untested.
- An intermittent blank native window occurred during earlier development. That earlier candidate passed ten restart/Refresh cycles and a more-than-three-minute minimize/restore test, but the root cause was not conclusively identified. This is not native acceptance evidence for 1.9.16. If the window is blank, close and reopen it and report the issue.

## Privacy and credits

Release bundles contain addon/program/guide files, **not player WTF saves, account credentials, local reports or private test evidence**. Reading and rendering your saves happens locally. Linking the app to the guild site enables queued raid-log uploads by default; officers can also publish scored nights and fight details. Only officers can read uploaded logs. Turn uploads off in Settings; an unlinked app makes no background guild-site requests. Original logs stay on your PC. Version checks and explicit updates contact GitHub. When AH Profit is installed, the app also checks `alsubaie.io` hourly for AH Profit's price files; that request carries the feed time of your copy as `If-None-Match`, a User-Agent with the app version, and your IP address as any web request does.

Relax branding and Coach are maintained by **TheGamersVibe**. Coach is MIT-licensed (`LICENSE`). Journey and its guide content retain their original authorship, upstream credits and separate license; see [`addon/Journey/license.txt`](addon/Journey/license.txt) and [Journey](https://www.getjourney.gg/). The root MIT license does not relicense Journey or its content.

## Development

```sh
python3 scripts/build_rules_lua.py
uv run --with lupa python test/harness.py
(cd desktop && go test -race -timeout 20m ./... && go vet ./...)
# Windows build; Go must support the version specified by desktop/go.mod.
# 1.9.8+ releases build with -tags serverscoringlive (as scripts/release.sh does):
(cd desktop && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags serverscoringlive -trimpath -ldflags '-H windowsgui' -o ../dist/RelaxCoach.exe .)
python3 scripts/build_guild_bundle.py --exe dist/RelaxCoach.exe
python3 test/test_guild_bundle.py
```

The packaging scripts build local artifacts only; they do not publish, push or tag.
