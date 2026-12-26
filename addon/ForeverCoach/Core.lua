-- Relax Coach: core state, snapshot of the character, saved data.
local ADDON, FC = ...
FC = FC or {}
_G.ForeverCoach = FC
FC.VERSION = "2.1.0"
FC.SCHEMA = 1

local function safe(f, ...)
    if type(f) ~= "function" then return nil end
    local ok, a, b, c, d, e, g, h, i, j, k = pcall(f, ...)
    if ok then return a, b, c, d, e, g, h, i, j, k end
end
FC.safe = safe

-- Forever hides some values from addons ("secret values"); never do math or comparisons on one.
local function num(v)
    -- Ask issecretvalue first: even `v == nil` is a comparison on a possibly secret value.
    if (issecretvalue and issecretvalue(v)) or type(v) ~= "number" then return nil end
    return v
end
local function plain(v)
    if issecretvalue and issecretvalue(v) then return nil end
    return v
end
FC.num, FC.plain = num, plain

local EMPTY_RULES = { thresholds = {}, raceOnlyQuests = {}, spellMilestones = {}, procSpells = {}, routes = {},
    zoneParents = {}, factionZoneDeny = {}, talentBuilds = {}, practicality = {} }
function FC:Rules()
    local r = _G.ForeverCoach_Rules
    if type(r) ~= "table" or r.schema ~= 1 then return EMPTY_RULES end
    return r
end

function FC:Print(msg) DEFAULT_CHAT_FRAME:AddMessage("|cff4fc3f7Relax Coach|r: " .. tostring(msg)) end

-- CurseForge, Wago/WowUp and Journey's Guide Manager can auto-update the
-- Journey folder and overwrite Relax Journey; a player may also keep the
-- normal Journey on purpose. Read-only metadata calls under pcall (C_AddOns
-- first, then the old globals); one neutral line per session, only when a
-- loaded Journey's Title is not ours.
local function addonCall(name, ...)
    local api = C_AddOns and C_AddOns[name]
    if type(api) == "function" then
        local ok, v = pcall(api, ...)
        if ok and v ~= nil then return v end
    end
    local legacy = _G[name]
    if type(legacy) == "function" then
        local ok, v = pcall(legacy, ...)
        if ok then return v end
    end
end

function FC:CheckJourney()
    if self.journeyWarned or not addonCall("IsAddOnLoaded", "Journey") then return end
    local title = addonCall("GetAddOnMetadata", "Journey", "Title")
    if type(title) ~= "string" then return end
    title = title:gsub("|c%x%x%x%x%x%x%x%x", ""):gsub("|r", "")
    if title == "Relax Journey" then return end
    self.journeyWarned = true
    self:Print("|cffff8800The Journey loaded here is not Relax Journey|r (another updater such as CurseForge, Wago or Journey Guide Manager may have replaced it)."
        .. " To install Relax Journey, open the Relax Coach app and click Repair; if you use the normal Journey on purpose, you can ignore this.")
end

function FC:CharKey()
    local name = UnitName("player") or "?"
    local realm = (GetRealmName and GetRealmName()) or "?"
    return name .. "-" .. realm
end

function FC:Char()
    ForeverCoachDB = ForeverCoachDB or {}
    local db = ForeverCoachDB
    db.schema = FC.SCHEMA
    db.addonVersion = FC.VERSION
    db.chars = db.chars or {}
    local key = self:CharKey()
    db.chars[key] = db.chars[key] or { sessions = {} }
    return db.chars[key]
end

-- true / false / nil (nil = the client gave no usable answer)
local function knownBy(f, id)
    if type(f) ~= "function" then return nil end
    local ok, r = pcall(f, id)
    if not ok then return nil end
    return plain(r)
end
local function knowsSpellID(id)
    -- Same API order as before, without building a table of functions per call.
    local book = C_SpellBook
    local a = knownBy(IsPlayerSpell, id); if a == true then return true end
    local b = knownBy(IsSpellKnown, id); if b == true then return true end
    local c = knownBy(book and book.IsSpellKnown, id); if c == true then return true end
    local d = knownBy(book and book.IsSpellKnownOrInSpellBook, id); if d == true then return true end
    if a == false or b == false or c == false or d == false then return false end
    return nil
end

-- The player's spellbook as { [lower-case name] = highest rank seen (0 = no rank text) }, or
-- false when the client gives no usable answer. One pass over the book; no protected calls.
-- A bounded loop: a broken offset can't make it spin. A book that is only partly readable (a
-- tab whose offset/count is secret or missing, a slot without a readable name) is not used at
-- all: a spell missing from half a book is unknown, not "not learned".
local BOOK_LIMIT = 1024
local function scanSpellBook()
    local names, count, partial = {}, 0, false
    local function add(name, sub)
        if issecretvalue and (issecretvalue(name) or issecretvalue(sub)) then partial = true; return end
        if type(name) ~= "string" or name == "" then partial = true; return end
        local key = string.lower(name)
        local rank = type(sub) == "string" and tonumber(string.match(sub, "(%d+)")) or 0
        if not names[key] or rank > names[key] then names[key] = rank end
        count = count + 1
    end
    local function last(offset, n)
        offset, n = num(offset), num(n)
        if offset and n and offset >= 0 and n >= 0 then return offset + n end
        partial = true
        return 0
    end
    local total = 0
    if GetNumSpellTabs and GetSpellTabInfo and GetSpellBookItemName then
        -- Classic / Forever: tabs carry an offset and a count; skip spells not learned yet.
        local tabs = num(GetNumSpellTabs())
        if not tabs then return false end
        for t = 1, math.min(tabs, 32) do
            local _, _, offset, n = GetSpellTabInfo(t)
            total = math.max(total, last(offset, n))
        end
        local bookType = BOOKTYPE_SPELL or "spell"
        for i = 1, math.min(total, BOOK_LIMIT) do
            local kind = GetSpellBookItemInfo and GetSpellBookItemInfo(i, bookType)
            if kind ~= "FUTURESPELL" then add(GetSpellBookItemName(i, bookType)) end
        end
    elseif C_SpellBook and C_SpellBook.GetNumSpellBookSkillLines and C_SpellBook.GetSpellBookSkillLineInfo
        and C_SpellBook.GetSpellBookItemName then
        -- Newer clients: the same walk through C_SpellBook.
        local bank = Enum and Enum.SpellBookSpellBank and Enum.SpellBookSpellBank.Player or 0
        local future = Enum and Enum.SpellBookItemType and Enum.SpellBookItemType.FutureSpell
        local lines = num(C_SpellBook.GetNumSpellBookSkillLines())
        if not lines then return false end
        for t = 1, math.min(lines, 32) do
            local info = C_SpellBook.GetSpellBookSkillLineInfo(t)
            if type(info) == "table" then total = math.max(total, last(info.itemIndexOffset, info.numSpellBookItems)) else partial = true end
        end
        for i = 1, math.min(total, BOOK_LIMIT) do
            local info = C_SpellBook.GetSpellBookItemInfo and C_SpellBook.GetSpellBookItemInfo(i, bank)
            if not (future and type(info) == "table" and info.itemType == future) then add(C_SpellBook.GetSpellBookItemName(i, bank)) end
        end
    else
        return false
    end
    if partial or total > BOOK_LIMIT then return false end
    return count > 0 and names or false
end

-- Cached for a second. fresh = true (snapshots, SPELLS_CHANGED) always reads the current book,
-- so a spell learned a moment ago is never missed. A failed scan (false) is reused for that
-- second even when fresh, so a client without a usable book is not rescanned on every event.
function FC:SpellBook(fresh)
    local now = GetTime and num(GetTime())
    local cached, at = self.spellBookCache, self.spellBookAt
    if cached ~= nil and now and at then
        local age = now - at
        if age >= 0 and age < 1 and (cached == false or not fresh) then return cached end
    end
    local ok, res = pcall(scanSpellBook)
    if not ok then res = false end
    self.spellBookCache, self.spellBookAt = res, now
    return res
end

-- true / false / nil (nil = the client gave no usable answer).
-- The ID is asked first. Classic-style clients answer false for the rank-1 ID once a higher rank
-- replaced it, so a false from the ID is checked by name in the spellbook (book: from
-- FC:SpellBook, false = no usable book). label is the rules name; "Name (Rank N)" needs rank N.
-- Forever uses custom IDs for some spells, so the name is the truth when the ID says no.
local function knowsByName(self, id, book, label)
    if not book then return nil end
    local base, need = nil, nil
    if type(label) == "string" then
        base, need = string.match(label, "^(.-) %(Rank (%d+)%)$")
        need = tonumber(need)
        base = base or label
    end
    local names = {}
    local own = plain(self:SpellName(id))
    if type(own) == "string" then names[#names + 1] = own end
    if base then names[#names + 1] = base end
    if #names == 0 then return nil end
    local unsure = false
    for _, name in ipairs(names) do
        local rank = book[string.lower(name)]
        if rank then
            if not need or rank >= need then return true end
            if rank == 0 then unsure = true end
        end
    end
    if unsure then return nil end
    return false
end
-- A failing name lookup leaves only that spell unanswered (nil), never the whole snapshot.
local function knowsByNameSafe(self, id, book, label)
    local ok, r = pcall(knowsByName, self, id, book, label)
    if ok then return r end
    return nil
end
function FC:KnowsSpell(id, book, label)
    if knowsSpellID(id) == true then return true end
    if book == nil then book = self:SpellBook() end
    return knowsByNameSafe(self, id, book, label)
end

function FC:SpellName(id)
    if C_Spell and C_Spell.GetSpellInfo then
        local info = safe(C_Spell.GetSpellInfo, id)
        if type(info) == "table" and type(info.name) == "string" then return info.name end
    end
    if GetSpellInfo then
        local n = safe(GetSpellInfo, id)
        if type(n) == "string" then return n end
    end
end

local function itemIdFromLink(link)
    return type(link) == "string" and tonumber(link:match("item:(%d+)")) or nil
end
FC.itemIdFromLink = itemIdFromLink

function FC:EquipLoc(id)
    if not id then return nil end
    if C_Item and C_Item.GetItemInfoInstant then
        local _, _, _, loc = safe(C_Item.GetItemInfoInstant, id)
        if type(loc) == "string" then return loc end
    end
    if GetItemInfoInstant then
        local _, _, _, loc = safe(GetItemInfoInstant, id)
        if type(loc) == "string" then return loc end
    end
end

-- The talents, read in one place for Coach's advice and /relax export. Forever keeps them in C_Traits (its talent window
-- reads them the same way: Blizzard_PlayerSpells Camelot/ClassTalents); GetTalentInfo and the like are not loaded there.
local GRID = 600 -- units between two talent squares; a few squares sit 10 units off, the website allows 30

local function stop(why) error({ why = why }, 0) end

-- v, unless the game hides it from addons
local function shown(v)
    if issecretvalue and issecretvalue(v) then stop("the game hides them") end
    return v
end

local function ask(space, name, ...)
    local f = type(space) == "table" and space[name]
    if type(f) ~= "function" then stop(name .. " is missing") end
    local ok, v = pcall(f, ...)
    if not ok then stop(name .. " failed") end
    return shown(v)
end

local function askTable(why, ...)
    local v = ask(...)
    if type(v) ~= "table" then stop(why) end
    return v
end

local function field(t, key, kind, why)
    local v = shown(t[key])
    if type(v) ~= kind then stop(why) end
    return v
end

local LAYOUT, STAGED = "unknown talent layout", "talent changes not applied yet"

-- The square a position is on, counted from edge (0 = the first).
local function square(pos, edge)
    local n = math.floor((pos - edge) / GRID + 0.5)
    if math.abs(pos - edge - n * GRID) > 30 then stop(LAYOUT) end
    return n
end

local function talentName(config, node)
    local entry = field(node.entryIDs, 1, "number", LAYOUT)
    if #node.entryIDs ~= 1 then stop(LAYOUT) end
    local def = field(askTable(LAYOUT, C_Traits, "GetEntryInfo", config, entry), "definitionID", "number", LAYOUT)
    local info = askTable(LAYOUT, C_Traits, "GetDefinitionInfo", def)
    local name, spell = shown(info.overrideName), shown(info.spellID)
    if (type(name) ~= "string" or name == "") and type(spell) == "number" then name = plain((safe(FC.SpellName, FC, spell))) end
    if type(name) ~= "string" or name == "" then stop("a talent has no name") end
    return name
end

local function traitTalents()
    local group = ask(C_SpecializationInfo, "GetActiveSpecGroup")
    if type(group) ~= "number" then stop("no active talent group") end
    local config = ask(C_SpecializationInfo, "GetCombatConfigIDForSpecGroup", group)
    if type(config) ~= "number" then stop("no talent setup") end
    if ask(C_Traits, "ConfigHasStagedChanges", config) then stop(STAGED) end
    local treeIDs = field(askTable("no talent setup", C_Traits, "GetConfigInfo", config), "treeIDs", "table", "no talent tree")
    local treeID = field(treeIDs, 1, "number", "no talent tree")

    local tabs, byGroup = {}, {}
    local headers = askTable(LAYOUT, C_Traits, "GetGroupDisplayInfoByTreeID", treeID)
    for i = 1, #headers do
        local header = field(headers, i, "table", LAYOUT)
        tabs[i] = { list = {}, left = math.huge, name = plain(header.displayName) }
        byGroup[field(header, "groupID", "number", LAYOUT)] = tabs[i]
    end
    if #tabs ~= 3 then stop(LAYOUT) end

    local top = math.huge
    local ids = askTable(LAYOUT, C_Traits, "GetTreeNodes", treeID)
    for i = 1, #ids do
        local node = askTable(LAYOUT, C_Traits, "GetNodeInfo", config, field(ids, i, "number", LAYOUT))
        local groups, tab = field(node, "groupIDs", "table", LAYOUT), nil
        for k = 1, #groups do
            local t = byGroup[field(groups, k, "number", LAYOUT)]
            if t and tab and t ~= tab then stop("a talent is in two trees") end
            tab = t or tab
        end
        if tab then
            field(node, "entryIDs", "table", LAYOUT)
            -- the points spent: currentRank also counts ranks from items
            local rank = field(node, "ranksPurchased", "number", "a talent rank is wrong")
            if rank < 0 or rank > 9 or rank % 1 ~= 0 then stop("a talent rank is wrong") end
            local t = { x = field(node, "posX", "number", LAYOUT), y = field(node, "posY", "number", LAYOUT), rank = rank,
                max = num(node.maxRanks), name = talentName(config, node) }
            tab.list[#tab.list + 1] = t
            tab.left, top = math.min(tab.left, t.x), math.min(top, t.y)
        elseif shown(node.isVisible) then
            stop("a talent is in no tree")
        end
    end

    -- the website's order: trees from left to right, in a tree row by row
    table.sort(tabs, function(a, b) return a.left < b.left end)
    for _, tab in ipairs(tabs) do
        if #tab.list == 0 then stop(LAYOUT) end
        local taken = {}
        for _, t in ipairs(tab.list) do
            local row, column = square(t.y, top), square(t.x, tab.left)
            t.at = row * 100 + column
            if taken[t.at] then stop(LAYOUT) end
            taken[t.at] = true
        end
        table.sort(tab.list, function(a, b) return a.at < b.at end)
    end
    return { trees = tabs, config = config, treeID = treeID }
end

-- The three trees from left to right, each { name, list = { { name, rank, max }, ... } } row by row, and the points left
-- to spend (nil: unreadable). Or nil and why not: it is all of the applied talents or nothing.
function FC:TalentTrees()
    local ok, v = pcall(traitTalents)
    if not ok then return nil, type(v) == "table" and v.why or "unexpected error" end
    -- the client's talent window shows the first currency as the points left
    local okPoints, points = pcall(function()
        local list = askTable(LAYOUT, C_Traits, "GetTreeCurrencyInfo", v.config, v.treeID, true)
        return field(field(list, 1, "table", LAYOUT), "quantity", "number", LAYOUT)
    end)
    return v.trees, okPoints and points or nil
end

-- For the snapshot: tabs = points per tree, ranks and max by talent name (every talent of the class, 0 when not taken),
-- detailed = they were read; else why. Before level 10 most players have no
-- talents yet, so nothing to read needs no reason there.
function FC:ReadTalents()
    local t = { tabs = {}, unspent = nil, ranks = {}, max = {}, detailed = false }
    local trees, more = self:TalentTrees()
    if not trees then
        if more ~= STAGED and (num(UnitLevel("player")) or 1) < 10 then return t end
        t.why = more
        if more == STAGED then
            -- the applied talents still count: gear stays scored for the tree split of the last whole read
            local old = self:Char().snapshot
            old = type(old) == "table" and old.talents
            if type(old) == "table" and type(old.tabs) == "table" then
                t.tabs = old.tabs
                if type(old.ranks) == "table" then t.ranks = old.ranks end -- for the spec only: with why set there is no plan
            end
        end
        return t
    end
    t.unspent, t.detailed = more, true
    for i, tree in ipairs(trees) do
        local spent = 0
        for _, talent in ipairs(tree.list) do
            local name = talent.name
            spent = spent + talent.rank
            t.ranks[name] = (t.ranks[name] or 0) + talent.rank
            t.max[name] = talent.max
        end
        t.tabs[i] = { name = type(tree.name) == "string" and tree.name or ("Tree " .. i), spent = spent }
    end
    return t
end

-- Forever keeps the skill lines in C_SkillInfo, one table per line (its skill window reads them the same way:
-- Blizzard_UIPanels_Game Camelot/SkillsFrame); GetNumSkillLines and GetSkillLineInfo are not loaded there.
-- Also returns two flags. unknown: a missing skill proves nothing, because the player closed a group (its rows may not be
-- listed) or the read is unfinished. unfinished: a row can't be read, or there is no skill at all and no closed group that
-- could hide one, so it is worth another look.
function FC:Skills()
    local out, closed, unfinished, C = {}, false, false, C_SkillInfo or {}
    for i = 1, num((safe(C.GetNumSkillLines))) or 0 do
        local d = plain((safe(C.GetSkillLineInfo, i)))
        local name = type(d) == "table" and plain(d.name)
        if type(name) ~= "string" or name == "" then
            unfinished = true
        else
            if plain(d.isCollapsed) == true then closed = true end
            if not plain(d.isHeader) then
                local rank = num(d.rank)
                if rank then out[name] = { rank = rank, max = num(d.maxRank) } else unfinished = true end
            end
        end
    end
    if not closed and not next(out) then unfinished = true end -- every character has skills
    return out, closed or unfinished, unfinished
end

FC.STANDING = { "Hated", "Hostile", "Unfriendly", "Neutral", "Friendly", "Honored", "Revered", "Exalted" }
-- C_Reputation on Forever; the global GetNumFactions and GetFactionInfo are not loaded there.
-- Also returns true when the player closed a group, as Skills does.
function FC:Reputations()
    local out, closed, C = {}, false, C_Reputation or {}
    for i = 1, num(safe(C.GetNumFactions)) or 0 do
        local d = plain(safe(C.GetFactionDataByIndex, i))
        if type(d) == "table" then
            if plain(d.isCollapsed) == true then closed = true end
            local name, standing = plain(d.name), num(d.reaction)
            if type(name) == "string" and standing then out[name] = standing end
        end
    end
    return out, closed
end

function FC:Equipped()
    local out, states = {}, {}
    for slot = 1, 19 do
        local link = plain(safe(GetInventoryItemLink, "player", slot))
        -- A failed/secret read is not the same as a successful empty slot.
        local readable, inventoryID = false, nil
        if type(GetInventoryItemID) == "function" then
            local ok, value = pcall(GetInventoryItemID, "player", slot)
            if ok and not (issecretvalue and issecretvalue(value)) then
                if value == nil or value == 0 then
                    readable = true
                elseif num(value) and value > 0 and value % 1 == 0 then
                    readable, inventoryID = true, value
                end
            end
        end
        -- Identity is available before the cached hyperlink/name.
        local id = inventoryID or itemIdFromLink(link)
        states[slot] = id and "equipped" or (readable and "empty" or "unreadable")
        if id then
            if itemIdFromLink(link) ~= id then link = nil end
            out[slot] = { id = id, link = link, loc = self:EquipLoc(id) }
            if not link and C_Item and C_Item.RequestLoadItemDataByID then
                self._itemRequests = self._itemRequests or {}
                if not self._itemRequests[id] then
                    self._itemRequests[id] = true
                    safe(C_Item.RequestLoadItemDataByID, id)
                end
            end
        end
    end
    return out, states
end

function FC:Bags()
    local items, info = {}, { free = 0, slots = 0, bagSlotsEmpty = 0, known = false }
    local C = C_Container
    for bag = 0, 4 do
        local n = (C and C.GetContainerNumSlots and num(safe(C.GetContainerNumSlots, bag))) or (GetContainerNumSlots and num(safe(GetContainerNumSlots, bag))) or 0
        if bag > 0 and n == 0 then info.bagSlotsEmpty = info.bagSlotsEmpty + 1 end
        info.slots = info.slots + n
        local free = (C and C.GetContainerNumFreeSlots and num((safe(C.GetContainerNumFreeSlots, bag)))) or (GetContainerNumFreeSlots and num((safe(GetContainerNumFreeSlots, bag))))
        if free then info.free = info.free + free; info.known = true end
        for s = 1, n do
            local link = (C and C.GetContainerItemLink and plain(safe(C.GetContainerItemLink, bag, s))) or (GetContainerItemLink and plain(safe(GetContainerItemLink, bag, s)))
            local id = itemIdFromLink(link)
            if id then items[#items + 1] = { id = id, link = link, bag = bag, slot = s, loc = self:EquipLoc(id) } end
        end
    end
    return items, info
end

function FC:Zone()
    local zone = plain(GetRealZoneText and safe(GetRealZoneText)) or plain(GetZoneText and safe(GetZoneText))
    local sub = plain(GetSubZoneText and safe(GetSubZoneText))
    if type(zone) ~= "string" or zone == "" then return {} end
    local P = self:Rules().zoneParents or {}
    return { zone = zone, sub = (type(sub) == "string" and sub ~= "") and sub or nil, parent = P[zone] or zone }
end

function FC:Journey()
    local j = _G.Journey_Character
    if type(j) ~= "table" then return nil end
    local g = j.lastGuide
    local bm = g and type(j.bookmarks) == "table" and j.bookmarks[g]
    local out = { guide = g, step = type(bm) == "table" and bm.stepID or nil }
    for _, r in ipairs(self:Rules().routes or {}) do
        if r.id == g then out.zone = table.concat(r.zones, " / "); out.from = r.from; out.to = r.to end
    end
    return out
end

function FC:QuestDone(id)
    if not id then return nil end
    if C_QuestLog and C_QuestLog.IsQuestFlaggedCompleted then
        local r = plain(safe(C_QuestLog.IsQuestFlaggedCompleted, id))
        if r ~= nil then return r == true end
    end
    if IsQuestFlaggedCompleted then
        local r = plain(safe(IsQuestFlaggedCompleted, id))
        if r ~= nil then return r == true end
    end
end

function FC:OnQuest(id)
    if id and C_QuestLog and C_QuestLog.IsOnQuest then return plain(safe(C_QuestLog.IsOnQuest, id)) == true end
    return false
end

function FC:Snapshot()
    local _, classFile = UnitClass("player")
    local _, raceFile = UnitRace("player")
    local faction = UnitFactionGroup("player")
    local bags, baginfo = self:Bags()
    local equipped, equipmentState = self:Equipped()
    local skills, skillsUnknown, skillsUnfinished = self:Skills()
    local reps, repsClosed = self:Reputations()
    local s = {
        time = time(), name = UnitName("player"), realm = GetRealmName and GetRealmName(),
        class = classFile, race = raceFile, faction = faction, level = num(UnitLevel("player")) or 1,
        xp = num(UnitXP("player")) or 0, xpMax = num(UnitXPMax("player")) or 0,
        rested = (GetXPExhaustion and num(GetXPExhaustion())) or 0,
        resting = (IsResting and plain(safe(IsResting)) == true) or false,
        money = (GetMoney and num(GetMoney())) or 0,
        talents = self:ReadTalents(), skills = skills, skillsUnknown = skillsUnknown, reps = reps, repsClosed = repsClosed,
        equipped = equipped, equipmentState = equipmentState,
        bags = bags, baginfo = baginfo, zone = self:Zone(), journey = self:Journey(), spells = {},
    }
    local book -- read once per snapshot, only if a milestone needs it
    for _, m in ipairs(self:Rules().spellMilestones or {}) do
        if m.class == classFile then
            for _, id in ipairs(m.spellIds or { m.spellId }) do
                local k = knowsSpellID(id)
                if k ~= true then
                    if book == nil then book = self:SpellBook(true) end
                    k = knowsByNameSafe(self, id, book, m.name)
                end
                if k ~= nil then s.spells[id] = k end
            end
        end
    end
    return s, skillsUnfinished
end

-- Each section is computed on its own; a failing section keeps its last good result and is marked stale.
local function section(c, key, fn, ...)
    c.stale = c.stale or {}
    local ok, res = pcall(fn, ...)
    if ok then c[key] = res; c.stale[key] = nil; return true end
    c.stale[key] = true
    c.lastError = { where = key, err = tostring(res), time = time(), version = FC.VERSION }
    return false
end

local skillTries = 0 -- refreshes in a row that found the skill list unfinished
function FC:RefreshUnsafe(reason)
    if self._loggingOut then return end -- late timers must not sample torn-down client APIs
    local c = self:Char()
    c.stale = c.stale or {}
    if type(IsPlayerInWorld) == "function" and plain(safe(IsPlayerInWorld)) ~= true then
        c.stale.snapshot = true
        return
    end
    local okSnap, snap, skillsUnfinished = pcall(self.Snapshot, self)
    if not okSnap then
        c.lastError = { where = "snapshot", err = tostring(snap), time = time(), version = FC.VERSION }
        return
    end
    c.snapshot = snap
    c.stale.snapshot = nil
    skillTries = skillsUnfinished and skillTries + 1 or 0
    if skillsUnfinished and skillTries <= 5 then FC.later(5, "skills", function() FC:Refresh("skills") end) end
    if FC.Gear then section(c, "gear", FC.Gear.Audit, FC.Gear, snap) end
    if FC.Talents then section(c, "talentPlan", FC.Talents.Plan, FC.Talents, snap, c.gear and c.gear.spec, c.gear and c.gear.fits) end
    if FC.Dungeons then section(c, "dungeons", FC.Dungeons.Plan, FC.Dungeons, snap) end
    if FC.Audit then section(c, "findings", FC.Audit.Run, FC.Audit, c) end
    c.updated = time()
    c.reason = reason
    if FC.UI and FC.UI.Update then FC.UI:Update() end
end

function FC:Refresh(reason)
    local ok, err = pcall(self.RefreshUnsafe, self, reason)
    if not ok then
        local c = self:Char()
        c.lastError = { where = "Refresh:" .. tostring(reason), err = tostring(err), time = time(), version = FC.VERSION }
    end
end

local function later(sec, key, fn)
    if not C_Timer then fn() return end
    FC._pending = FC._pending or {}
    if FC._pending[key] then return end
    FC._pending[key] = true
    C_Timer.After(sec, function() FC._pending[key] = nil; fn() end)
end
FC.later = later

local function scanTrainer()
    local trade = IsTradeskillTrainer and plain(safe(IsTradeskillTrainer))
    if trade == true then return end -- profession trainers don't count as class training
    local types = Enum and Enum.TrainerType or {}
    local trainer = C_Trainer and num(safe(C_Trainer.GetTrainerType))
    if trainer and (trainer == types.Tradeskills or trainer == types.Pet) then return end -- the same by type; nor do pet trainers
    local avail, names = 0, {}
    for i = 1, ((GetNumTrainerServices and num(safe(GetNumTrainerServices))) or 0) do
        local name, kind = safe(GetTrainerServiceInfo, i) -- name, type, texture, required level, ...
        if plain(kind) == "available" then
            avail = avail + 1
            if type(name) == "string" and #names < 6 then names[#names + 1] = name end
        end
    end
    FC:Char().trainer = { level = num(UnitLevel("player")), time = time(), available = avail, names = names }
end

local f = CreateFrame("Frame")
FC.frame = f
for _, e in ipairs({ "ADDON_LOADED", "PLAYER_LOGIN", "PLAYER_LEVEL_UP", "PLAYER_LOGOUT", "TRAINER_SHOW", "TRAINER_UPDATE",
    "TRAINER_CLOSED", "PLAYER_EQUIPMENT_CHANGED", "ZONE_CHANGED_NEW_AREA", "SPELLS_CHANGED", "BAG_UPDATE_DELAYED",
    "QUEST_TURNED_IN", "GET_ITEM_INFO_RECEIVED", "ITEM_DATA_LOAD_RESULT", "PLAYER_ENTERING_WORLD",
    "TRAIT_CONFIG_UPDATED", "ACTIVE_COMBAT_CONFIG_CHANGED" }) do -- talents applied, talent group switched
    f:RegisterEvent(e)
end
-- One shared handler: no closure is built per event (BAG_UPDATE_DELAYED and friends fire often).
local function onEvent(event, arg1)
        if event == "ADDON_LOADED" and arg1 == ADDON then
            FC:Char()
        elseif event == "PLAYER_LOGIN" then
            pcall(FC.CheckJourney, FC)
            later(5, "refresh", function() FC:Refresh("login") end)
            if FC.Session then FC.Session:Start() end
        elseif event == "PLAYER_LEVEL_UP" then
            if FC.Session then FC.Session:LevelUp() end
            later(2, "levelup", function()
                FC:Refresh("levelup")
                -- the checklist must never break the rest of the level-up handling
                if FC.LevelUp and FC.LevelUp:Enabled() then
                    local ok, err = pcall(FC.LevelUp.OnLevelRefresh, FC.LevelUp)
                    if not ok then FC:Char().lastError = { where = "levelup", err = tostring(err), time = time(), version = FC.VERSION } end
                end
            end)
        elseif event == "TRAINER_SHOW" or event == "TRAINER_UPDATE" then
            scanTrainer()
        elseif event == "TRAINER_CLOSED" then
            -- no scan: the list and the kind of trainer may already be gone; SHOW and UPDATE have read them
            later(1, "refresh", function() FC:Refresh("trainer") end)
        elseif event == "SPELLS_CHANGED" then
            if FC.Session then FC.Session:SyncSpells(true) end -- read the current book, not a cached one
            later(3, "refresh", function() FC:Refresh("spells") end)
        elseif event == "GET_ITEM_INFO_RECEIVED" or event == "ITEM_DATA_LOAD_RESULT" then
            later(5, "refresh", function() FC:Refresh("iteminfo") end)
        elseif event == "PLAYER_LOGOUT" then
            -- On Forever, inventory/XP/bag APIs can already be cleared here.
            -- Save the last in-world capture; only finalize derived session stats.
            FC._loggingOut = true
            if FC.Session then FC.Session:Finish() end
            local c = FC:Char()
            if c.snapshot and FC.Audit then section(c, "findings", FC.Audit.Run, FC.Audit, c) end
            c.savedAt = time()
        elseif event ~= "ADDON_LOADED" then
            later(3, "refresh", function() FC:Refresh(event) end)
        end
end
f:SetScript("OnEvent", function(_, event, arg1)
    local ok, err = pcall(onEvent, event, arg1)
    if not ok then FC:Char().lastError = { where = event, err = tostring(err), time = time(), version = FC.VERSION } end
end)

-- Keep this self-contained module in Core: the updater deliberately has an
-- exact file allowlist. Adding a TOC file would break existing 1.8.x installers.
do
-- Farming item labels. AHProfitDB is read-only; only our own save is written.
-- Forever API evidence: Gethe/wow-ui-source eac30af597e5aaa43a60f6675ef5fdcea100375f,
-- Interface/AddOns/Blizzard_APIDocumentationGenerated/:
-- SystemDocumentation.lua:136,153 (PLAYER_ENTERING_WORLD, PLAYER_LOGIN);
-- AuctionHouseDocumentation.lua:1159 (AUCTION_HOUSE_CLOSED);
-- UnitDocumentation.lua:3893 (PLAYER_REGEN_ENABLED);
-- ItemDocumentation.lua:626-640 (GetItemInfo: name, link, quality),
-- :906-917 (GetItemQualityByID), :1710-1717 (RequestLoadItemDataByID),
-- :1857-1863 (ITEM_DATA_LOAD_RESULT: itemID, success).
-- APIs are optional and called under pcall, as in Core's inventory reader.
local _, FC = ...
local safe, plain = FC.safe, FC.plain
local MAX, INTERVAL = 10000, 0.1
local cache, count
local queue, head, tail, states, work = {}, 1, 0, {}, 0
local dirty, scheduled, stopped = false, false, false

local function tbl(v)
    v = plain(v)
    if type(v) == "table" then return v end
end
local function idOf(v)
    v = plain(v)
    if type(v) == "string" then
        if not v:match("^[1-9]%d*$") or #v > 8 then return nil end
        v = tonumber(v)
    end
    if type(v) == "number" and v > 0 and v <= 10000000 and v % 1 == 0 then return v end
end
local function nameOf(v)
    v = plain(v)
    -- Preserve localized UTF-8; reject controls, formatting/link escapes and blank names.
    if type(v) == "string" and #v > 0 and #v <= 128
        and not v:find("[%c|]") and v:find("%S")
        and not v:lower():match("^item #?%d+$") and not v:match("^%d+$") then return v end
end
local function qualityOf(v)
    v = plain(v)
    if type(v) == "number" and v >= 0 and v <= 8 and v % 1 == 0 then return v end
end
local function blocked()
    -- Unreadable combat state fails closed; old clients may have only one API.
    local have = false
    for _, fn in ipairs({ InCombatLockdown or false, UnitAffectingCombat or false }) do
        if type(fn) == "function" then
            have = true
            local ok, v = pcall(fn, "player")
            if not ok or plain(v) ~= false then return true end
        end
    end
    return not have
end
local function init()
    if cache then return true end
    local db = tbl(ForeverCoachDB)
    if not db then return false end
    local schema = plain(rawget(db, "schema"))
    if type(schema) == "number" and schema > FC.SCHEMA then return false end
    local old = tbl(rawget(db, "itemNames"))
    cache, count = {}, 0
    if old then
        for key, row in pairs(old) do
            if count >= MAX then break end
            local id, r = idOf(key), tbl(row)
            local name = nameOf(r and rawget(r, "n") or row)
            if id and name and not cache[id] then
                cache[id] = { n = name, q = r and qualityOf(rawget(r, "q")) or nil }
                count = count + 1
            end
        end
    end
    db.itemNames = cache
    return true
end
local function enqueue(id, ready)
    tail = tail + 1
    queue[tail], states[id] = id, ready and "ready" or "queued"
end
local function scan()
    dirty = false
    local db = tbl(AHProfitDB)
    local hist = db and tbl(rawget(db, "hist"))
    if not hist or count >= MAX then return end
    -- AH Profit keeps at most 8 houses and 10,000 history items per house.
    -- Read keys/packed strings only, never decode or modify any donor table.
    local houses = 0
    for key, raw in pairs(hist) do
        houses = houses + 1
        if houses > 8 then break end
        local house = tbl(raw)
        if type(plain(key)) == "string" and house then
            local seen = 0
            for k, value in pairs(house) do
                seen = seen + 1
                if seen > MAX or work >= MAX then break end
                local id = idOf(k)
                if id and type(plain(value)) == "string" and not cache[id] and not states[id] then
                    work = work + 1
                    enqueue(id)
                end
            end
        end
    end
end
local schedule
local function tick()
    scheduled = false
    if stopped or FC._loggingOut or blocked() or not init() then return end
    if dirty then scan() end
    if count >= MAX then
        -- Full means no new entries, no eviction and no further item lookups.
        queue, head, tail, states, work = {}, 1, 0, {}, 0
        return
    end
    if head <= tail then
        local id = queue[head]
        queue[head], head = nil, head + 1
        local ready = states[id] == "ready"
        states[id], work = nil, work - 1
        if not cache[id] then
            local api = tbl(C_Item)
            local info = api and plain(rawget(api, "GetItemInfo"))
            if type(info) ~= "function" then info = GetItemInfo end
            local name, _, quality = safe(info, id)
            name = nameOf(name)
            if name then
                quality = qualityOf(quality)
                if quality == nil and api then quality = qualityOf(safe(rawget(api, "GetItemQualityByID"), id)) end
                cache[id] = { n = name, q = quality }
                count = count + 1
            elseif not ready and api and type(plain(rawget(api, "RequestLoadItemDataByID"))) == "function" then
                -- Mark waiting before calling: the result event may be synchronous.
                states[id], work = "waiting", work + 1
                local ok = pcall(rawget(api, "RequestLoadItemDataByID"), id)
                if not ok and states[id] == "waiting" then states[id], work = nil, work - 1 end
            end
        end
    end
    if head > tail then queue, head, tail = {}, 1, 0 end
    if head <= tail or dirty then schedule() end
end
schedule = function()
    if scheduled or stopped or FC._loggingOut or blocked() then return end
    -- One item every 0.1s, including load completions. No catch-up bursts:
    -- at most 10 name lookups and 10 optional quality/load calls per second.
    if type(C_Timer) ~= "table" or type(C_Timer.After) ~= "function" then return end
    scheduled = true
    if not pcall(C_Timer.After, INTERVAL, function() pcall(tick) end) then scheduled = false end
end
local f = CreateFrame("Frame")
for _, event in ipairs({ "PLAYER_LOGIN", "PLAYER_ENTERING_WORLD", "AUCTION_HOUSE_CLOSED",
    "ITEM_DATA_LOAD_RESULT", "PLAYER_REGEN_ENABLED", "PLAYER_LOGOUT" }) do
    pcall(f.RegisterEvent, f, event)
end
f:SetScript("OnEvent", function(_, event, id, success)
    if event == "PLAYER_LOGOUT" then stopped = true; return end
    if event == "PLAYER_LOGIN" or event == "PLAYER_ENTERING_WORLD" or event == "AUCTION_HOUSE_CLOSED" then
        dirty = true
    elseif event == "ITEM_DATA_LOAD_RESULT" then
        id = idOf(id)
        if not id or states[id] ~= "waiting" then return end
        if plain(success) == true then enqueue(id, true)
        else states[id], work = nil, work - 1 end
    end
    schedule()
end)
end
