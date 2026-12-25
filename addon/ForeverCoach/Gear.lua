-- Forever Coach: gear audit. Reads GearQuest Forever's data from the player's own install at runtime,
-- then ranks upgrades by how practical they are for this character (route, faction, reputation, profession, race).
local _, FC = ...
local safe, num, plain = FC.safe, FC.num, FC.plain
local G = {}
FC.Gear = G

G.SLOTS = { -- inventory slot id -> GearQuest slot name
    [1] = "Head", [2] = "Neck", [3] = "Shoulder", [15] = "Back", [5] = "Chest", [9] = "Wrist", [10] = "Hands",
    [6] = "Waist", [7] = "Legs", [8] = "Feet", [11] = "Finger", [12] = "Finger", [13] = "Trinket", [14] = "Trinket",
    [16] = "MainHand", [17] = "SecondaryHand", [18] = "Ranged",
}
G.LABELS = { [1] = "Head", [2] = "Neck", [3] = "Shoulder", [15] = "Back", [5] = "Chest", [9] = "Wrist", [10] = "Hands",
    [6] = "Waist", [7] = "Legs", [8] = "Feet", [11] = "Ring 1", [12] = "Ring 2", [13] = "Trinket 1", [14] = "Trinket 2",
    [16] = "Main Hand", [17] = "Off Hand", [18] = "Ranged" }
local JEWELRY = { [2] = true, [11] = true, [12] = true, [13] = true, [14] = true }
G.LOC_SLOTS = {
    INVTYPE_HEAD = { 1 }, INVTYPE_NECK = { 2 }, INVTYPE_SHOULDER = { 3 }, INVTYPE_CLOAK = { 15 }, INVTYPE_CHEST = { 5 },
    INVTYPE_ROBE = { 5 }, INVTYPE_WRIST = { 9 }, INVTYPE_HAND = { 10 }, INVTYPE_WAIST = { 6 }, INVTYPE_LEGS = { 7 },
    INVTYPE_FEET = { 8 }, INVTYPE_FINGER = { 11, 12 }, INVTYPE_TRINKET = { 13, 14 }, INVTYPE_WEAPON = { 16 },
    INVTYPE_2HWEAPON = { 16 }, INVTYPE_WEAPONMAINHAND = { 16 }, INVTYPE_SHIELD = { 17 }, INVTYPE_HOLDABLE = { 17 },
    INVTYPE_WEAPONOFFHAND = { 17 }, INVTYPE_RANGED = { 18 }, INVTYPE_RANGEDRIGHT = { 18 }, INVTYPE_THROWN = { 18 },
    INVTYPE_RELIC = { 18 },
}
local TAB_SPEC = {
    WARRIOR = { "arms", "fury", "protection" }, PALADIN = { "holy", "protection", "retribution" },
    HUNTER = { "beast_mastery", "marksmanship", "survival" }, ROGUE = { "assassination", "combat", "subtlety" },
    PRIEST = { "discipline", "holy", "shadow" }, SHAMAN = { "elemental", "enhancement", "restoration" },
    MAGE = { "arcane", "fire", "frost" }, WARLOCK = { "affliction", "demonology", "destruction" },
    DRUID = { "balance", "feral", "restoration" },
}
local PREFIX = { WARRIOR = "warrior", PALADIN = "paladin", HUNTER = "hunter", ROGUE = "rogue", PRIEST = "priest",
    SHAMAN = "shaman", MAGE = "mage", WARLOCK = "warlock", DRUID = "druid" }

function G:Status()
    local GQ = _G.GearQuest
    if type(GQ) ~= "table" or type(GQ.Data) ~= "table" then return "missing" end
    return "ok"
end

function G:SpecOptions(class)
    local GQ = _G.GearQuest
    local ids = {}
    if GQ and GQ.Spec and GQ.Spec.GetOptions then
        for _, o in ipairs(safe(GQ.Spec.GetOptions, GQ.Spec, class) or {}) do if type(o) == "table" and type(o.id) == "string" then ids[#ids + 1] = o.id end end
    end
    if #ids == 0 then for _, s in ipairs(TAB_SPEC[class] or {}) do ids[#ids + 1] = s end end
    return ids
end

function G:ValidSpec(class, spec)
    for _, id in ipairs(self:SpecOptions(class)) do if id == spec then return true end end
    return false
end

-- The spec the player picked in GearQuest, or nil. GearQuest keeps it per character; what it shows without a pick is
-- its own guess or default. Its preview mode is not the player's spec.
local function gearQuestPick(class, tree)
    local GQ = _G.GearQuest
    if not (GQ and GQ.Spec and GQ.Spec.GetDisplaySpec) then return end
    if GQ.IsPreviewEnabled and safe(GQ.IsPreviewEnabled, GQ) then return end
    local s = safe(GQ.Spec.GetDisplaySpec, GQ.Spec, class)
    if type(s) ~= "string" then return end
    local db = _G.GearQuestForeverCharDB
    local picks = type(db) == "table" and db.specPick
    if type(picks) == "table" and picks[class] == s then return s end
    -- no stored pick found: only a spec that is neither its default nor the tree with the most points can be one
    local def = GQ.Spec.GetDefaultSpec and safe(GQ.Spec.GetDefaultSpec, GQ.Spec, class)
    if s ~= def and s ~= tree then return s end
end

-- How many of the player's points are not in the guide's first steps (as many steps as points).
local function pointsOff(order, ranks, points)
    local want, off = {}, points
    for i = 1, math.min(points, #order) do
        local name = order[i][2]
        want[name] = (want[name] or 0) + 1
        if (ranks[name] or 0) >= want[name] then off = off - 1 end
    end
    return off
end

-- From the talents: the specs that fit (in tree order), and "talents" or, without points, "default".
-- The nearest guide counts while at most a quarter of the points are off it; past that, the tree with the most points.
-- Bear and Feral have the same guide, so talents only ever say feral.
local function specsFromTalents(snap, tree)
    local t, specs = snap.talents, TAB_SPEC[snap.class] or {}
    local ranks, points = type(t.ranks) == "table" and t.ranks or {}, 0
    for _, r in pairs(ranks) do points = points + r end
    if points == 0 then
        if tree then return { tree }, "talents" end -- only the points per tree are known
        if t.why then return { specs[1] }, "default" end
        return specs, "default"
    end
    local builds, off, least = FC:Rules().talentBuilds or {}, {}, math.huge
    for _, s in ipairs(specs) do
        local b = builds[snap.class .. ":" .. s]
        off[s] = type(b) == "table" and type(b.order) == "table" and pointsOff(b.order, ranks, points) or math.huge
        least = math.min(least, off[s])
    end
    local fits = {}
    if least <= math.floor(points / 4) then
        for _, s in ipairs(specs) do if off[s] == least then fits[#fits + 1] = s end end
        return fits, "talents"
    end
    local most, best = 0, nil
    for i, s in ipairs(specs) do
        local spent = snap.talents.tabs[i] and snap.talents.tabs[i].spent or 0
        if spent > most or (spent == most and best and off[s] < off[best]) then most, best = spent, s end
    end
    return { best or specs[1] }, best and "talents" or "default"
end

-- spec, source, fits. source: manual | gearquest (player's own pick) | talents | unclear (several guides fit) | default
-- fits: only when Coach can't tell, the specs it can be; spec is then the one gear is scored for meanwhile.
function G:Spec(snap)
    local c = FC:Char()
    if c.specOverride and self:ValidSpec(snap.class, c.specOverride) then return c.specOverride, "manual" end
    local most, tree = 0, nil
    for i, t in ipairs(snap.talents.tabs) do
        if (t.spent or 0) > most then most, tree = t.spent, (TAB_SPEC[snap.class] or {})[i] end
    end
    local pick = gearQuestPick(snap.class, tree)
    if pick then return pick, "gearquest" end
    local fits, source = specsFromTalents(snap, tree)
    if #fits < 2 then return fits[1], source end
    local spec = fits[1]
    for _, s in ipairs(fits) do if s == tree then spec = s end end
    return spec, source == "default" and "default" or "unclear", fits
end

function G.SpecName(id)
    return (tostring(id):gsub("_", " "):gsub("(%a)(%a*)", function(a, b) return a:upper() .. b end))
end

-- "Type /coach spec ...": no "|" between the names, the game reads "|r" and the like as codes.
function G:AskSpec(class, fits)
    local ids = {}
    for _, s in ipairs(fits or self:SpecOptions(class)) do
        ids[#ids + 1] = s
        if fits and s == "feral" and self:ValidSpec(class, "bear") then ids[#ids + 1] = "bear" end
    end
    return "Type /coach spec followed by one of: " .. table.concat(ids, ", ")
end

-- GearQuest's packed pick list: slots, specs, and rows[faction] = one text line per pick,
-- "item slotIdx lo hi rank specIdx score extraIdx". Read with our own parser (written from the format),
-- once per table, faction and spec. Malformed lines are skipped and counted.
local packedCache = setmetatable({}, { __mode = "k" })
local KNOWN_SLOT = {}
for _, s in pairs(G.SLOTS) do KNOWN_SLOT[s] = true end
function G.Unpack(packed, faction, spec)
    if type(packed) ~= "table" or type(packed.slots) ~= "table" or type(packed.specs) ~= "table"
        or type(packed.rows) ~= "table" then return nil end
    local cache = packedCache[packed]
    if not cache then cache = {}; packedCache[packed] = cache end
    local key = tostring(faction) .. "|" .. tostring(spec)
    if cache[key] then return cache[key].rows, cache[key].bad end
    local specIdx
    for i, s in ipairs(packed.specs) do if s == spec then specIdx = i end end
    local rows, bad = {}, 0
    local text = packed.rows[faction]
    if type(text) == "string" then
        for line in text:gmatch("[^\r\n]+") do
            local id, si, lo, hi, rank, sp, score, ex = line:match("^(%d+) (%d+) (%d+) (%d+) (%d+) (%d+) (%d+%.?%d*) (%d+)$")
            local slot = si and packed.slots[tonumber(si)]
            local n = tonumber(score)
            ex = tonumber(ex)
            -- a usable row: a slot we score, a known spec, a finite score, and an extras index that exists (0 = none)
            if not (id and type(slot) == "string" and KNOWN_SLOT[slot] and packed.specs[tonumber(sp)] and n and n < 1e9
                and (ex == 0 or (type(packed.extras) == "table" and packed.extras[ex] ~= nil))) then bad = bad + 1
            elseif specIdx and tonumber(sp) == specIdx then
                rows[#rows + 1] = { tonumber(id), slot, tonumber(lo), tonumber(hi), tonumber(rank), spec, faction, tonumber(score) }
            end
        end
    end
    cache[key] = { rows = rows, bad = bad }
    return rows, bad
end

-- pickTables, factTables, layout ("array" | "packed" | "layout": class data loaded in a shape we can't read), malformed
function G:Tables(class, faction, spec)
    local GQ = _G.GearQuest
    local p = PREFIX[class]
    if not (GQ and GQ.Data and p) then return end
    if GQ.Data.EnsureClassLoaded then safe(GQ.Data.EnsureClassLoaded, GQ.Data, class) end
    local D = GQ.Data
    local facts = D[p .. "ItemFacts"] or (class == "PALADIN" and D.itemFacts)
    local factTables = { facts, D[p .. "Early1to9Facts"] }
    -- levels 1-9 ship packed the same way (<class>Early1to9Packed); an older class file has the row array
    local early, earlyBad = G.Unpack(D[p .. "Early1to9Packed"], faction, spec)
    early, earlyBad = early or D[p .. "Early1to9"], earlyBad or 0
    -- packed first: an old or stub array beside it must not hide the real data
    local packed = D[p .. "PicksPacked"]
    if packed ~= nil then
        local rows, bad = G.Unpack(packed, faction, spec)
        if rows then return { rows, early }, factTables, "packed", bad + earlyBad end
    end
    if type(D[p .. "Picks"]) == "table" then return { D[p .. "Picks"], early }, factTables, "array", earlyBad end
    if facts or packed ~= nil then return nil, nil, "layout" end
end

-- One display rule for a gain percentage, shared with the app: above 100 it reads ">100%".
function G.PctText(n)
    n = tonumber(n) or 0
    if n > 100 then return ">100%" end
    return tostring(math.floor(n + 0.5)) .. "%"
end

function G.Short(s)
    s = tostring(s or "")
    s = s:gsub("&nbsp;", " "):gsub("&lt;", "<"):gsub("&gt;", ">"):gsub("&amp;", "&"):gsub("&#39;", "'"):gsub("&quot;", '"')
    -- GearQuest writes "requires skill 1" where it doesn't know the crafting rank; the notes name the real one
    s = s:gsub("%s*%(requires skill %d+%)", "")
    s = s:gsub("%s*Objective:.*$", ""):gsub("%s+", " ")
    if #s > 170 then s = s:sub(1, 167) .. "..." end
    return s
end

local function fact(factTables, id)
    for _, t in ipairs(factTables) do if type(t) == "table" and t[id] then return t[id] end end
end

-- The item's name, or nil when the entry has none that is text.
local function factName(f)
    local name = f and f.name
    return type(name) == "string" and name or nil
end

local function raceKey(r) return (type(r) == "string" and r or ""):gsub("%s", ""):gsub("Undead", "Scourge") end

local KNOWN_SOURCE = { world_drop = true, quest_reward = true, vendor = true, boss_drop = true, profession = true,
    unsourced = true, rare_npc = true, raid_trash = true, object_drop = true, container = true, fishing = true }
-- The skill rank an item asks for before it can be worn (reqSkills), however the player gets the item.
-- Returns the reason he can't wear it, or nil plus a note when that skill could not be read. On a client in another language
-- a skill that isn't found proves nothing: GearQuest doesn't translate every name (Mining, for one).
local function wearSkill(f, snap)
    local note
    local unread = snap.skillsUnknown or not tostring(safe(GetLocale) or "en"):find("^en")
    for _, rs in ipairs(f and type(f.reqSkills) == "table" and f.reqSkills or {}) do
        local name, need = type(rs) == "table" and rs[1], type(rs) == "table" and tonumber(rs[2])
        if type(name) == "string" and need then
            local have = FC.Route:Skill(snap.skills, name)
            local text = "needs " .. name .. " " .. need .. " to wear it"
            if have and have.rank < need then return text end
            if not have and not unread then return text end
            if not have then note = text .. "; check your rank" end
        end
    end
    return nil, note
end

-- Hard blocks: the player can't get or wear this item (now). Returns reason or nil, plus soft notes.
function G:Eligibility(f, snap, id)
    if not f then return "unknown item" end
    local rules = FC:Rules()
    local ins = (f.instructions or "") .. " " .. (f.zone or "")
    local race = raceKey(snap.race)
    for q, races in pairs(rules.raceOnlyQuests or {}) do
        if ins:find("'" .. q .. "'", 1, true) then
            local ok = false
            for _, r in ipairs(races) do if r == race then ok = true end end
            if not ok then return q .. " is a " .. table.concat(races, "/") .. " quest" end
        end
    end
    for _, pat in ipairs(rules.unavailablePatterns or {}) do
        if ins:find(pat, 1, true) then return "not in Forever" end
    end
    for pat, why in pairs(rules.flagPatterns or {}) do
        if race ~= "Skyborne" and ins:find(pat, 1, true) then return why end
    end
    if f.sourceType == "unsourced" then return "no known source" end
    -- fail closed on a source kind we don't know ("raid" is handled by the raid rule below)
    if f.sourceType ~= "raid" and not KNOWN_SOURCE[f.sourceType] then return "unknown source kind" end
    -- Battleground and honor rewards are never trip advice (they need battleground reputation or honor).
    local pvp = rules.pvpVendors or {}
    for _, z in ipairs(pvp.zones or {}) do if f.zone == z then return "battleground reward" end end
    for _, npc in ipairs(pvp.npcs or {}) do
        -- any mention: a second seller in the text counts as much as the first
        if f.npc == npc or FC.Route.HasWord(ins, npc) then return "battleground reward" end
    end
    for _, pat in ipairs(pvp.patterns or {}) do if ins:find(pat, 1, true) then return "battleground reward" end end
    -- A record with no zone (a vendor with or without a seller) is blocked in Route:Place ("location unknown").
    -- Raid drops only for raids marked open in Forever.
    local raid = FC.Route:Raid(f.zone, f)
    if raid and not FC.Route:RaidOpen(raid) then
        return raid == ((rules.raids or {}).worldBossName or "World bosses") and "world boss: not open in Forever yet" or "raid not open in Forever yet"
    end
    local notes = {}
    if type(f.reqRep) == "table" then
        for _, rr in ipairs(f.reqRep) do
            local name, need = rr[1], rr[2]
            local needIdx
            for i, s in ipairs(FC.STANDING) do if s == need then needIdx = i end end
            local have = snap.reps and snap.reps[name]
            if needIdx and have and have < needIdx then
                return "needs " .. tostring(name) .. " " .. tostring(need) .. " (you're " .. (FC.STANDING[have] or "?") .. ")"
            elseif needIdx and not have and snap.repsClosed then
                notes[#notes + 1] = "asks for " .. tostring(name) .. " " .. tostring(need) .. "; check your standing"
            elseif needIdx and not have then
                return "needs " .. tostring(name) .. " " .. tostring(need)
            end
        end
    end
    if f.sourceType == "profession" and f.profession then
        local _, short, need = FC.Route:CanCraft(id, snap.skills)
        if short then notes[#notes + 1] = short .. " " .. need .. " needed to craft it" end
    end
    local cantWear, unread = wearSkill(f, snap)
    if cantWear then return cantWear end
    notes[#notes + 1] = unread
    return nil, notes
end

-- A reputation group is closed and a faction the reward asks for isn't in the list, or the skill to wear it could not be
-- read: the player may not be able to get or wear it.
local function unreadNeed(f, snap)
    if select(2, wearSkill(f, snap)) then return true end
    if not snap.repsClosed or type(f.reqRep) ~= "table" then return false end
    for _, rr in ipairs(f.reqRep) do if not (snap.reps and snap.reps[rr[1]]) then return true end end
    return false
end

-- One of Eligibility's notes says that a standing could not be read.
local function standingUnread(notes)
    for _, n in ipairs(notes or {}) do if n:find("^asks for ") then return true end end
    return false
end

local function rowFields(r) -- generated rows: {id, slot, lo, hi, rank, spec, faction, score}
    if type(r[5]) == "number" then return r[1], r[2], r[3], r[4], r[5], r[6], r[7], r[8] end
    return r[1], r[2], r[3], r[4], r.rank or 4, r[5], r[6], r[8]
end

local function minLevel(f, id)
    local req = f and tonumber(f.reqLevel)
    if req then return req end
    if C_Item and C_Item.GetItemInfo then
        local _, _, _, _, ml = safe(C_Item.GetItemInfo, id)
        if num(ml) then return ml end
    elseif GetItemInfo then
        local _, _, _, _, ml = safe(GetItemInfo, id)
        if num(ml) then return ml end
    end
end

function G:Audit(snap)
    local out = { status = self:Status(), slots = {}, owned = {}, assessed = 0, unknown = 0 }
    local spec, specSource, fits = self:Spec(snap)
    out.spec, out.specSource, out.fits = spec, specSource, fits
    if out.status ~= "ok" then return out end
    local lvl, fac = snap.level, snap.faction and snap.faction:sub(1, 1) == "H" and "Horde" or "Alliance"
    local pickTables, factTables, layout, malformed = self:Tables(snap.class, fac, spec)
    out.layout, out.malformed = layout, malformed
    if layout == "layout" then out.status = "layout"; return out end
    if not pickTables or type(pickTables[1]) ~= "table" then out.status = "classdata"; return out end
    local route = FC.Route:ForPlayer(snap)
    out.routeZones = 0
    for _ in pairs(route) do out.routeZones = out.routeZones + 1 end

    local cands, scoreOf, rows = {}, {}, 0
    for _, list in ipairs(pickTables) do
        if type(list) == "table" then
            for i = 1, #list do
                local r = list[i]
                if type(r) == "table" then
                    local id, slot, lo, hi, rank, rspec, rfac, score = rowFields(r)
                    if rspec == spec and rfac == fac and type(score) == "number" and type(id) == "number"
                        and type(lo) == "number" and type(hi) == "number" then
                        rows = rows + 1
                        if not scoreOf[id] or score > scoreOf[id] then scoreOf[id] = score end
                        if lo <= lvl and lvl <= hi then
                            cands[slot] = cands[slot] or {}
                            if not cands[slot][id] then cands[slot][id] = { id = id, score = score, rank = rank } end
                        end
                    end
                end
            end
        end
    end
    out.rows = rows
    if rows == 0 then out.status = "nodata"; return out end

    -- Evaluate every candidate once: eligibility + practicality.
    FC.Route:LearnRaidNpcs(factTables)
    local ranked = {}
    for slot, set in pairs(cands) do
        local list = {}
        for id, cnd in pairs(set) do
            local f = fact(factTables, id)
            local req = minLevel(f, id) or 0
            if req <= lvl then
                local blocked, notes = self:Eligibility(f, snap, id)
                local kind, factor, label, deny = FC.Route:Place(f, snap, route, id)
                if not blocked and not deny then
                    -- the bar's kind: an off-route dungeon is still a dungeon, a crafted item is still crafted
                    local barKind = kind
                    if kind == "offroute" and type(label) == "string" and label:sub(1, 8) == "dungeon:" then barKind = "dungeon"
                    elseif f and f.sourceType == "profession" then barKind = "craft" end
                    list[#list + 1] = {
                        id = id, score = cnd.score, rank = cnd.rank, practical = cnd.score * factor, kind = kind, where = label, barKind = barKind,
                        name = factName(f), source = f and f.sourceType, how = G.Short(f and f.instructions), notes = notes,
                        unread = unreadNeed(f, snap) or nil,
                        loc = FC:EquipLoc(id),
                    }
                end
            end
        end
        table.sort(list, function(a, b)
            if a.practical ~= b.practical then return a.practical > b.practical end
            return a.id < b.id
        end)
        ranked[slot] = list
    end

    local function equippedScore(eq)
        if not eq then return nil end
        local s = scoreOf[eq.id]
        if s then return s, "known" end
        -- Compare:ScoreItemStats uses provider preview/spec context and
        -- different units from generated pipeline scores. It is not a valid
        -- fallback for an upgrade percentage; preserve unknown instead.
        return nil, "unknown"
    end

    -- A trip must be worth it: the gain must reach a share of the total score of the scored equipped items.
    local GA = FC:Rules().gearAdvice or {}
    local total, scored = 0, 0
    for inv in pairs(self.SLOTS) do
        local eq = snap.equipped[inv]
        local s = eq and scoreOf[eq.id]
        if s then total, scored = total + s, scored + 1 end
    end
    out.totalScore, out.scoredSlots = total, scored
    -- The bar applies whenever something is scored; with fewer than minScoredSlots only the percentage is hidden.
    local barOn = scored > 0 and total > 0
    local pctHidden = scored < (GA.minScoredSlots or 8)
    local average = scored > 0 and total / scored or 0
    -- gain * 100 >= bar * total, with a little slack so a decimal exactly on the bar is not lost to rounding
    local function clears(gain, bar) return gain * 100 >= bar * total - 1e-6 * math.max(1, total) end
    local function worthIt(c, have, eqId)
        if not barOn or c.id == eqId then return true end
        local bar = (GA.tripPct or {})[c.barKind or c.kind] or GA.tripDefault or 5
        return clears(c.score - (have or 0), bar)
    end
    local taken, named = {}, {}
    -- An item the player can surely get goes before one whose standing or skill can't be read, however good that is.
    -- Second value: the rewards that would go before the pick and score higher, if only their standing could be read.
    local function pick(slot, exclude, have, eqId)
        local unsure
        local rewards = {}
        for _, c in ipairs(ranked[slot] or {}) do
            if not (exclude and exclude[c.id]) and worthIt(c, have, eqId) then
                if c.id == eqId then return unsure or c end
                if not c.unread then
                    local better = {}
                    for _, r in ipairs(rewards) do if r.score > c.score then better[#better + 1] = r end end
                    return c, better
                end
                unsure = unsure or c
                if standingUnread(c.notes) and not named[c.id] then rewards[#rewards + 1] = c end
            end
        end
        return unsure
    end

    local rewardsFor = {} -- slot -> pick's second value
    local function nameReward(entry, r)
        named[r.id] = true
        entry.better = { id = r.id, text = (r.name or ("item " .. r.id)) .. " scores higher: " .. table.concat(r.notes, "; ") }
    end

    -- weapons as a set: a two-hander main hand means no off-hand recommendation
    local order = { 1, 2, 3, 15, 5, 9, 10, 6, 7, 8, 16, 17, 18, 11, 12, 13, 14 }
    local mhBest
    for _, inv in ipairs(order) do
        local slot = self.SLOTS[inv]
        local eq = snap.equipped[inv]
        local entry = { slot = slot, label = self.LABELS[inv], inv = inv }
        if eq then
            entry.id = eq.id; entry.score, entry.scoreStatus = equippedScore(eq)
        elseif snap.equipmentState and snap.equipmentState[inv] == "empty" then
            entry.scoreStatus = "empty"
        else
            entry.scoreStatus = "unreadable"
            entry.note = "Equipment could not be read; this slot is not confirmed empty."
        end
        local exclude = {}
        if inv == 12 or inv == 14 then -- second ring/trinket: never the same item as the first
            local other = snap.equipped[inv - 1]
            if other then exclude[other.id] = true end
            if taken[inv - 1] then exclude[taken[inv - 1]] = true end
        elseif inv == 11 or inv == 13 then
            local other = snap.equipped[inv + 1]
            if other then exclude[other.id] = true end
        end
        local have = entry.score or (entry.scoreStatus == "empty" and 0) or nil
        -- an equipped item without a score is unknown, not nothing: count it as an average scored slot
        if have == nil and entry.scoreStatus == "unknown" then have = average end
        local best, rewards = pick(slot, exclude, have, eq and eq.id)
        if inv == 16 then mhBest = best end
        if inv == 17 then
            local mhLoc = (snap.equipped[16] and snap.equipped[16].loc)
            local planned2H = mhBest and mhBest.loc == "INVTYPE_2HWEAPON"
            -- one the player may not be able to get doesn't hide an off-hand he can
            if planned2H and mhBest.unread and best and not best.unread and mhLoc ~= "INVTYPE_2HWEAPON" then planned2H = false end
            if planned2H or (not mhBest and mhLoc == "INVTYPE_2HWEAPON") then best = nil; entry.note = "two-hander in main hand" end
        end
        entry.best = best
        rewardsFor[inv] = rewards
        if best and rewards and rewards[1] and entry.scoreStatus ~= "unknown" then -- without a score the slot has no tip to put it in
            nameReward(entry, rewards[1])
        end
        if best then taken[inv] = best.id end
        if best and eq and eq.id == best.id then
            entry.gapPct = 0
        elseif best and entry.score then
            -- gain over the equipped item; shown only when enough slots are scored to judge the whole set
            entry.gapPct = entry.score > 0 and math.max(0, math.floor((best.score - entry.score) / entry.score * 100 + 0.5)) or 100
            entry.pctHidden = pctHidden or nil
        elseif best and entry.scoreStatus == "empty" then
            entry.gapPct = 100
        end
        if entry.scoreStatus == "known" or entry.scoreStatus == "estimated" then out.assessed = out.assessed + 1
        elseif entry.scoreStatus == "unknown" then out.unknown = out.unknown + 1 end
        -- Core requests genuinely uncached inventory links once. A missing
        -- provider score is not an item-cache miss; do not create a load-event loop.
        entry.jewelry = JEWELRY[inv] or nil
        out.slots[inv] = entry
    end

    -- Upgrades already in the bags (never auto-equipped)
    for _, it in ipairs(snap.bags or {}) do
        local s = scoreOf[it.id]
        local targets = it.loc and self.LOC_SLOTS[it.loc]
        if s and targets then
            local f = fact(factTables, it.id)
            local req = minLevel(f, it.id)
            local cantWear, unread = wearSkill(f, snap)
            if req and req <= lvl and not cantWear then
                local worst, worstScore
                for _, inv in ipairs(targets) do
                    local e = out.slots[inv]
                    local have = e and (e.scoreStatus == "empty" and 0 or e.score)
                    if have and (not worstScore or have < worstScore) then worst, worstScore = inv, have end
                end
                -- an upgrade in the bags must pass the same total-score bar as a trip (bags: 1%)
                local worth = not barOn or clears(s - (worstScore or 0), (GA.tripPct or {}).bags or 1)
                if worst and worstScore and s > worstScore * 1.03 and worth and not (out.slots[worst].id == it.id) then
                    local gain = worstScore > 0 and math.floor((s - worstScore) / worstScore * 100 + 0.5) or 100
                    out.owned[#out.owned + 1] = { id = it.id, link = it.link, inv = worst, label = self.LABELS[worst], gain = gain, note = unread,
                        pctHidden = pctHidden or nil, name = factName(f) or (it.link and it.link:match("%[(.-)%]")) }
                end
            end
        end
    end
    table.sort(out.owned, function(a, b)
        if not a.note ~= not b.note then return not a.note end -- what he can surely wear first
        return a.gain > b.gain
    end)
    -- no line for a reward that is worn, listed from the bags, or the pick for another slot
    local has, inBags, picked = {}, {}, {}
    for _, eq in pairs(snap.equipped) do has[eq.id] = true end
    for _, o in ipairs(out.owned) do has[o.id] = true end
    for _, it in ipairs(snap.bags or {}) do inBags[it.id] = true end -- listed or not
    for _, e in pairs(out.slots) do if e.best then picked[e.best.id] = true end end
    for _, inv in ipairs(order) do
        local e = out.slots[inv]
        if e.better and (has[e.better.id] or picked[e.better.id]) then
            e.better = nil
            for _, r in ipairs(rewardsFor[inv]) do
                if has[r.id] or inBags[r.id] then break end -- he owns a better one than the rest
                -- the pick for another slot (the second ring): the next reward takes the line
                if not picked[r.id] then nameReward(e, r); break end
            end
        end
    end
    return out
end
