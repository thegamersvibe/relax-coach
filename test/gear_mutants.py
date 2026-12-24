#!/usr/bin/env python3
"""Behavioral mutants for the 1.7.2 gear fixes: each must turn test/gear_test.py red.

  python -I -B test/gear_mutants.py

Each mutant edits a scratch copy of addon/ and test/; the tree itself is never changed."""
import os, shutil, subprocess, sys, tempfile

ROOT = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), '..'))
MUTANTS = [
    ('packed layout ignored', 'addon/ForeverCoach/Gear.lua',
     'local packed = D[p .. "PicksPacked"]', 'local packed = nil'),
    ('quartermaster block removed', 'addon/ForeverCoach/Gear.lua',
     'if f.npc == npc or FC.Route.HasWord(ins, npc) then return "battleground reward" end', ''),
    ('trip bar zero', 'addon/ForeverCoach/Gear.lua',
     'local bar = (GA.tripPct or {})[c.barKind or c.kind] or GA.tripDefault or 5', 'local bar = 0'),
    ('route wording at 60', 'addon/ForeverCoach/Route.lua',
     'if maxLevel then return "zone", P.here or 1, zone, nil end', ''),
    ('closed raids allowed', 'addon/ForeverCoach/Gear.lua',
     'if raid and not FC.Route:RaidOpen(raid) then', 'if false then'),
    ('sourceless vendor allowed', 'addon/ForeverCoach/Route.lua',
     'return "unknown", 0, "location unknown", "no zone: nowhere to travel"', 'return "unknown", 0.7, "location unknown", nil'),
    ('raid bosses ignored', 'addon/ForeverCoach/Route.lua',
     '    for boss, raid in pairs(rl.bosses or {}) do if source(boss) then return raid end end\n', ''),
    ('raid quests ignored', 'addon/ForeverCoach/Route.lua',
     'if text:find("quest \'" .. quest .. "\'", 1, true) then return raid end', ''),
    ('layout status lost', 'addon/ForeverCoach/Gear.lua',
     'if facts or packed ~= nil then return nil, nil, "layout" end', ''),
    ('dungeon base names ignored', 'addon/ForeverCoach/Route.lua',
     '        if zone == name or hasWord(zone, name) then return true end', '        if false then return true end'),
    ('world bosses ignored', 'addon/ForeverCoach/Route.lua',
     '        if source(boss) then return rl.worldBossName or "World bosses" end', '        if false then return rl.worldBossName or "World bosses" end'),
    ('raid boss in text ignored', 'addon/ForeverCoach/Route.lua',
     '    local function source(name) name = name:lower(); return drops[name] or npc == name end', '    local function source(name) name = name:lower(); return npc == name end'),
    ('raid mobs ignored', 'addon/ForeverCoach/Route.lua',
     '    for mob, raid in pairs(rl.mobs or {}) do if hasWord(text, mob) then return raid end end', ''),
    ('learned raid npcs ignored', 'addon/ForeverCoach/Route.lua',
     '    for name, raid in pairs(self._raidNpcs or {}) do if source(name) then return raid end end', ''),
    ('raid zone in text ignored', 'addon/ForeverCoach/Route.lua',
     '    for _, z in ipairs(rl.zones or {}) do if hasWord(text, z) then return z end end', ''),
    ('raid source kind ignored', 'addon/ForeverCoach/Route.lua',
     '    if f.sourceType == "raid" then return', '    if false then return'),
    ('unknown source kind allowed', 'addon/ForeverCoach/Gear.lua',
     'if f.sourceType ~= "raid" and not KNOWN_SOURCE[f.sourceType] then return "unknown source kind" end', 'if false then return "unknown source kind" end'),
    ('honor-text filter removed', 'addon/ForeverCoach/Gear.lua',
     '    for _, pat in ipairs(pvp.patterns or {}) do if ins:find(pat, 1, true) then return "battleground reward" end end', ''),
    ('second seller ignored', 'addon/ForeverCoach/Gear.lua',
     'if f.npc == npc or FC.Route.HasWord(ins, npc) then return "battleground reward" end', 'if f.npc == npc or ins:find("Bought from " .. npc, 1, true) then return "battleground reward" end'),
    ('bar off under eight slots', 'addon/ForeverCoach/Gear.lua',
     '    local barOn = scored > 0 and total > 0', '    local barOn = scored >= (GA.minScoredSlots or 8) and total > 0'),
    ('unknown equipped counts as zero', 'addon/ForeverCoach/Gear.lua',
     '        if have == nil and entry.scoreStatus == "unknown" then have = average end', ''),
    ('bag upgrades skip the bar', 'addon/ForeverCoach/Gear.lua',
     'local worth = not barOn or clears(s - (worstScore or 0), (GA.tripPct or {}).bags or 1)', 'local worth = true'),
    ('array before packed', 'addon/ForeverCoach/Gear.lua',
     '    -- packed first: an old or stub array beside it must not hide the real data\n', '    if type(D[p .. "Picks"]) == "table" then return { D[p .. "Picks"], D[p .. "Early1to9"] }, factTables, "array", 0 end\n'),
    ('extras index unchecked', 'addon/ForeverCoach/Gear.lua',
     'and (ex == 0 or (type(packed.extras) == "table" and packed.extras[ex] ~= nil))', 'and true'),
    ('packed 1-9 picks ignored', 'addon/ForeverCoach/Gear.lua',
     'G.Unpack(D[p .. "Early1to9Packed"], faction, spec)', 'nil'),
    ('packed main drops the 1-9 malformed count', 'addon/ForeverCoach/Gear.lua',
     'factTables, "packed", bad + earlyBad end', 'factTables, "packed", bad end'),
    ('array main drops the 1-9 malformed count', 'addon/ForeverCoach/Gear.lua',
     'return { D[p .. "Picks"], early }, factTables, "array", earlyBad end',
     'return { D[p .. "Picks"], early }, factTables, "array", 0 end'),
    ('array main reads only the old 1-9 array', 'addon/ForeverCoach/Gear.lua',
     'return { D[p .. "Picks"], early }, factTables', 'return { D[p .. "Picks"], D[p .. "Early1to9"] }, factTables'),
    ('old 1-9 array preferred over packed', 'addon/ForeverCoach/Gear.lua',
     'early, earlyBad = early or D[p .. "Early1to9"], earlyBad or 0', 'early, earlyBad = D[p .. "Early1to9"] or early, earlyBad or 0'),
    ('display clamp removed', 'addon/ForeverCoach/Gear.lua',
     '    if n > 100 then return ">100%" end\n', ''),
    ('off-route dungeon uses the off-route bar', 'addon/ForeverCoach/Gear.lua',
     'then barKind = "dungeon"', 'then barKind = kind'),
    ('crafted item uses its place bar', 'addon/ForeverCoach/Gear.lua',
     '    elseif f and f.sourceType == "profession" then barKind = "craft" end', '    end'),
    ('boss matched anywhere in text', 'addon/ForeverCoach/Route.lua',
     '    local function source(name) name = name:lower(); return drops[name] or npc == name end', '    local function source(name) return hasWord(text, name) end'),
    ('npc contains the boss', 'addon/ForeverCoach/Route.lua',
     '    local function source(name) name = name:lower(); return drops[name] or npc == name end', '    local function source(name) name = name:lower(); return drops[name] or (npc and npc:find(name, 1, true)) end'),
    ('apostrophe splits words', 'addon/ForeverCoach/Route.lua',
     '    return text:find("%f[%w\']" .. esc(name) .. "%f[^%w\']") ~= nil', '    return text:find("%f[%w]" .. esc(name) .. "%f[^%w]") ~= nil'),
    ('drop list keeps places', 'addon/ForeverCoach/Route.lua',
     '            part = part:gsub("^%s*from%s+", ""):gsub("%s+in%s+.*$", ""):gsub("^%s+", ""):gsub("%s+$", "")', '            part = part:gsub("^%s*from%s+", ""):gsub("^%s+", ""):gsub("%s+$", "")'),
    ('Waking Legends not a world-boss quest', 'addon/ForeverCoach/Rules.lua',
     '      ["Waking Legends"] = "World bosses",\n', ''),
    ('unread standing ranked like any other', 'addon/ForeverCoach/Gear.lua',
     '                if not c.unread then return c end\n', '                if true then return c end\n'),
    ('worn item hides an unread reward', 'addon/ForeverCoach/Gear.lua',
     'if c.id == eqId then return unsure or c end', 'if c.id == eqId then return c end'),
    ('worn unread reward passed over', 'addon/ForeverCoach/Gear.lua',
     'if c.id == eqId then return unsure or c end', 'if c.id == eqId and not c.unread then return unsure or c end'),
    ('second unread reward taken', 'addon/ForeverCoach/Gear.lua',
     'unsure = unsure or c\n', 'unsure = c\n'),
    ('unread reward dropped', 'addon/ForeverCoach/Gear.lua',
     '        return unsure\n', '        return nil\n'),
    ('unread two-hander hides a known off-hand', 'addon/ForeverCoach/Gear.lua',
     'if planned2H and mhBest.unread and best', 'if false and best'),
    ('off-hand advised beside a worn two-hander', 'addon/ForeverCoach/Gear.lua',
     ' and mhLoc ~= "INVTYPE_2HWEAPON" then planned2H = false', ' then planned2H = false'),
    ('off-hand advised beside a two-hander that is available', 'addon/ForeverCoach/Gear.lua',
     'if planned2H and mhBest.unread and best', 'if planned2H and best'),
    ('one rank below is enough to craft', 'addon/ForeverCoach/Route.lua',
     'if have.rank >= need then', 'if have.rank >= need - 1 then'),
    ('the exact rank is not enough to craft', 'addon/ForeverCoach/Route.lua',
     'if have.rank >= need then', 'if have.rank > need then'),
    ('any rank can craft', 'addon/ForeverCoach/Route.lua',
     'if have.rank >= need then', 'if true then'),
    ('the profession comes from the item, not the table', 'addon/ForeverCoach/Route.lua',
     'self:Skill(skills, craft.profession)', 'self:Skill(skills, "Blacksmithing")'),
    ('an entry without a rank counts as rank 1', 'addon/ForeverCoach/Route.lua',
     'tonumber(craft.skill)', '(tonumber(craft.skill) or 1)'),
    ('an entry that is no table is read', 'addon/ForeverCoach/Route.lua',
     'type(craft) == "table" and tonumber', 'craft and tonumber'),
    ('without the table everything can be crafted', 'addon/ForeverCoach/Route.lua',
     'if not have then return false end', 'if not have then return type(all) ~= "table" end'),
    ('the recipe is taken for granted', 'addon/ForeverCoach/Route.lua',
     '"you can craft it if you know the recipe"', '"you can craft it"'),
    ('note for a low rank lost', 'addon/ForeverCoach/Gear.lua',
     'if short then notes[#notes + 1] = short .. " " .. need .. " needed to craft it" end', ''),
    ('GearQuest\'s "requires skill 1" shown', 'addon/ForeverCoach/Gear.lua',
     '    s = s:gsub("%s*%(requires skill %d+%)", "")\n', ''),
    ('a rank too low to wear it is ignored', 'addon/ForeverCoach/Gear.lua',
     'if have and have.rank < need then return text end', ''),
    ('the exact rank is not enough to wear it', 'addon/ForeverCoach/Gear.lua',
     'have.rank < need then', 'have.rank <= need then'),
    ('a missing skill to wear it is ignored', 'addon/ForeverCoach/Gear.lua',
     'if not have and not unread then return text end', ''),
    ('an unread skill counts as missing', 'addon/ForeverCoach/Gear.lua',
     'if not have and not unread then', 'if not have then'),
    ('note for an unread skill lost', 'addon/ForeverCoach/Gear.lua',
     '    notes[#notes + 1] = unread\n', ''),
    ('the rank to wear it counts only for crafted items', 'addon/ForeverCoach/Gear.lua',
     '    if cantWear then return cantWear end', '    if cantWear and f.sourceType == "profession" then return cantWear end'),
    ('an unread skill ranked like a known one', 'addon/ForeverCoach/Gear.lua',
     '    if select(2, wearSkill(f, snap)) then return true end\n', ''),
    ("upgrade in the bags that he can't wear", 'addon/ForeverCoach/Gear.lua',
     ' and not wearSkill(f, snap) then', ' then'),
    ('an unreadable reqSkills entry is read', 'addon/ForeverCoach/Gear.lua',
     'if type(name) == "string" and need then', 'if true then'),
    ('skill names are not translated', 'addon/ForeverCoach/Route.lua',
     'if FC.safe(log.EnglishProfession, log, shown) == name then return have end', ''),
    ('a GearQuest without translations is not expected', 'addon/ForeverCoach/Route.lua',
     'if type(log) ~= "table" then return nil end', ''),
    ('a skill missing under its English name counts as missing on every client', 'addon/ForeverCoach/Gear.lua',
     'local unread = snap.skillsUnknown or not tostring(safe(GetLocale) or "en"):find("^en")', 'local unread = snap.skillsUnknown'),
    ('a closed group is forgotten on an English client', 'addon/ForeverCoach/Gear.lua',
     'local unread = snap.skillsUnknown or not tostring', 'local unread = not tostring'),
    ("Forever's dungeons missing", 'addon/ForeverCoach/Rules.lua',
     '      "Alcaz Prison",\n', ''),
]


def main():
    killed = 0
    for name, path, old, new in MUTANTS:
        with tempfile.TemporaryDirectory(prefix='gear-mut-') as d:
            for sub in ('addon', 'test'):
                shutil.copytree(os.path.join(ROOT, sub), os.path.join(d, sub))
            target = os.path.join(d, path)
            src = open(target, encoding='utf-8').read()
            if src.count(old) != 1:
                print(f'BROKEN {name}: anchor found {src.count(old)} times')
                return 1
            open(target, 'w', encoding='utf-8').write(src.replace(old, new))
            r = subprocess.run([sys.executable, '-I', '-B', os.path.join(d, 'test', 'gear_test.py')],
                               capture_output=True, text=True, timeout=300)
            ok = r.returncode != 0 and 'FAIL ' in r.stdout
            killed += ok
            print(('KILLED ' if ok else 'SURVIVED ') + name)
    print(f'RESULT: {killed}/{len(MUTANTS)} gear mutants killed')
    return 0 if killed == len(MUTANTS) else 1


if __name__ == '__main__':
    sys.exit(main())
