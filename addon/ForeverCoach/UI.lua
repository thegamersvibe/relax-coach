-- Relax Coach: /coach window and slash commands.
local _, FC = ...
local UI = {}
FC.UI = UI

local COLORS = { Build = "ffd54f", Gear = "81c784", Play = "4fc3f7", Next = "b0bec5" }

local function line(f)
    local col = COLORS[f.area] or "ffffff"
    local s = string.format("|cff%s%s|r  %s", col, f.area, f.text)
    if f.where then s = s .. "  |cff8899aa[" .. f.where .. "]|r" end
    if f.fix and f.fix ~= "" then s = s .. "\n      |cffaaaaaa" .. f.fix .. "|r" end
    return s
end

function UI:Build()
    if self.frame then return end
    local f = CreateFrame("Frame", "ForeverCoachFrame", UIParent, BackdropTemplateMixin and "BackdropTemplate" or nil)
    f:SetSize(500, 420); f:SetPoint("CENTER"); f:SetFrameStrata("DIALOG")
    f:SetMovable(true); f:EnableMouse(true); f:RegisterForDrag("LeftButton")
    f:SetScript("OnDragStart", f.StartMoving); f:SetScript("OnDragStop", f.StopMovingOrSizing)
    if f.SetBackdrop then
        f:SetBackdrop({ bgFile = "Interface\\Tooltips\\UI-Tooltip-Background", edgeFile = "Interface\\Tooltips\\UI-Tooltip-Border", edgeSize = 14,
            insets = { left = 3, right = 3, top = 3, bottom = 3 } })
        f:SetBackdropColor(0.05, 0.06, 0.08, 0.94)
    end
    f.title = f:CreateFontString(nil, "OVERLAY", "GameFontNormalLarge"); f.title:SetPoint("TOPLEFT", 14, -12)
    f.sub = f:CreateFontString(nil, "OVERLAY", "GameFontHighlightSmall"); f.sub:SetPoint("TOPLEFT", 14, -32)
    local close = CreateFrame("Button", nil, f, "UIPanelCloseButton"); close:SetPoint("TOPRIGHT", -2, -2)
    local sf = CreateFrame("ScrollFrame", nil, f, "UIPanelScrollFrameTemplate")
    sf:SetPoint("TOPLEFT", 12, -52); sf:SetPoint("BOTTOMRIGHT", -30, 12)
    local body = CreateFrame("Frame", nil, sf); body:SetSize(450, 10); sf:SetScrollChild(body)
    f.text = body:CreateFontString(nil, "OVERLAY", "GameFontHighlight")
    f.text:SetPoint("TOPLEFT"); f.text:SetWidth(450); f.text:SetJustifyH("LEFT"); f.text:SetSpacing(3)
    f.body = body
    f:Hide()
    tinsert(UISpecialFrames, "ForeverCoachFrame")
    self.frame = f
end

function UI:Update()
    if not self.frame or not self.frame:IsShown() then return end
    local c = FC:Char()
    local s = c.snapshot or {}
    local g = c.gear or {}
    local z = s.zone and s.zone.zone or "?"
    self.frame.title:SetText("Relax Coach")
    self.frame.sub:SetText(string.format("%s  level %s %s %s  |  %s  |  spec: %s (%s)  |  rules %s", s.name or "?", s.level or "?", s.race or "",
        s.class or "", z, tostring(g.spec or "?"), tostring(g.specSource or "?"), (FC:Rules().version or "none")))
    local out = {}
    for i, f in ipairs(c.findings or {}) do
        if i > 12 then break end
        out[#out + 1] = line(f)
    end
    if #out == 0 then out[1] = "Nothing found yet. Play a bit, then /reload or /coach." end
    local tp = c.talentPlan
    if tp and tp.upcoming and tp.upcoming[1] then
        local up = {}
        for _, u in ipairs(tp.upcoming) do up[#up + 1] = u.level .. ": " .. u.name end
        out[#out + 1] = "|cffffd54fTalents next|r  " .. table.concat(up, ", ") .. "\n      |cff888888" .. tostring(tp.source) .. "|r"
    end
    if c.stale and next(c.stale) then
        local keys = {}
        for k in pairs(c.stale) do keys[#keys + 1] = k end
        out[#out + 1] = "|cffffb454Out of date (failed to refresh):|r " .. table.concat(keys, ", ")
    end
    if c.lastError and c.lastError.version == FC.VERSION then
        out[#out + 1] = "|cffff6b6bInternal error (please report):|r " .. tostring(c.lastError.where) .. ": " .. tostring(c.lastError.err)
    end
    if c.xpPerHour then out[#out + 1] = "\n|cff888888Recent pace: " .. c.xpPerHour .. " XP per active hour|r" end
    self.frame.text:SetText(table.concat(out, "\n\n"))
    self.frame.body:SetHeight(self.frame.text:GetStringHeight() + 10)
end

function UI:Toggle()
    self:Build()
    if self.frame:IsShown() then self.frame:Hide() return end
    FC:Refresh("open")
    self.frame:Show(); self:Update()
end

-- Relax Coach: level-up checklist. Right after you level, one small window lists what to do now:
-- talent point, training, best gear upgrade and the next dungeon/guide. Built from the findings
-- Audit already computes (tagged with `kind`), so it adds no extra scanning. Once per level, never
-- in combat, and /coach levelup off turns it off.
local L = {}
FC.LevelUp = L

local MAX_TRAIN, MAX_GEAR = 2, 2

local function db() ForeverCoachDB = ForeverCoachDB or {}; return ForeverCoachDB end
function L:Enabled() return db().levelUpChecklist ~= false end -- on by default
function L:SetEnabled(on) db().levelUpChecklist = on and true or false end

local function inCombat()
    return UnitAffectingCombat and FC.plain(FC.safe(UnitAffectingCombat, "player")) == true
end

-- Pure: findings -> checklist rows { kind, text, fix, where }
function L:Build(c)
    local rows, train, gear = {}, 0, 0
    local talent, dungeon
    for _, f in ipairs(c.findings or {}) do
        if f.kind == "talent" and not talent then
            talent = f
        elseif (f.kind == "train" or f.kind == "classquest") and train < MAX_TRAIN then
            train = train + 1; rows[#rows + 1] = f
        elseif f.kind == "gear" and gear < MAX_GEAR then
            gear = gear + 1; rows[#rows + 1] = f
        elseif f.kind == "dungeon" and not dungeon then
            dungeon = f
        end
    end
    local out = {}
    if talent then out[#out + 1] = talent end
    for _, f in ipairs(rows) do if f.kind ~= "gear" then out[#out + 1] = f end end
    for _, f in ipairs(rows) do if f.kind == "gear" then out[#out + 1] = f end end
    if dungeon then out[#out + 1] = dungeon end
    return out
end

local LABEL = { talent = "Talent", train = "Train", classquest = "Class quest", gear = "Gear", dungeon = "Next" }
local COLOR = { talent = "ffd54f", train = "ffd54f", classquest = "ffd54f", gear = "81c784", dungeon = "b0bec5" }

function L:Text(rows)
    local out = {}
    for _, f in ipairs(rows) do
        local s = string.format("|cff%s%s|r  %s", COLOR[f.kind] or "ffffff", LABEL[f.kind] or "", f.text)
        if f.where then s = s .. "  |cff8899aa[" .. f.where .. "]|r" end
        if f.fix and f.fix ~= "" then s = s .. "\n      |cffaaaaaa" .. f.fix .. "|r" end
        out[#out + 1] = s
    end
    return table.concat(out, "\n\n")
end

local function plannerAvailable()
    return type(SlashCmdList) == "table" and type(SlashCmdList.RELAXQUESTPLANNER) == "function"
end

function L:Frame()
    if self.frame then return self.frame end
    local f = CreateFrame("Frame", "ForeverCoachLevelUpFrame", UIParent, BackdropTemplateMixin and "BackdropTemplate" or nil)
    f:SetSize(420, 260); f:SetPoint("TOP", 0, -140); f:SetFrameStrata("DIALOG")
    f:SetMovable(true); f:EnableMouse(true); f:RegisterForDrag("LeftButton")
    f:SetScript("OnDragStart", f.StartMoving); f:SetScript("OnDragStop", f.StopMovingOrSizing)
    if f.SetBackdrop then
        f:SetBackdrop({ bgFile = "Interface\\Tooltips\\UI-Tooltip-Background", edgeFile = "Interface\\Tooltips\\UI-Tooltip-Border", edgeSize = 14,
            insets = { left = 3, right = 3, top = 3, bottom = 3 } })
        f:SetBackdropColor(0.05, 0.06, 0.08, 0.94)
    end
    f.title = f:CreateFontString(nil, "OVERLAY", "GameFontNormalLarge"); f.title:SetPoint("TOPLEFT", 14, -12)
    local close = CreateFrame("Button", nil, f, "UIPanelCloseButton"); close:SetPoint("TOPRIGHT", -2, -2)
    f.text = f:CreateFontString(nil, "OVERLAY", "GameFontHighlight")
    f.text:SetPoint("TOPLEFT", 14, -40); f.text:SetWidth(392); f.text:SetJustifyH("LEFT"); f.text:SetSpacing(3)
    local function button(label, x, onClick)
        local b = CreateFrame("Button", nil, f, "UIPanelButtonTemplate")
        b:SetSize(120, 22); b:SetPoint("BOTTOMLEFT", x, 12); b:SetText(label)
        b:SetScript("OnClick", function() local ok, err = pcall(onClick); if not ok then FC:Char().lastError = { where = "levelup:" .. label, err = tostring(err), time = time(), version = FC.VERSION } end end)
        return b
    end
    f.coach = button("Open Coach", 14, function() f:Hide(); if FC.UI and not (FC.UI.frame and FC.UI.frame:IsShown()) then FC.UI:Toggle() end end)
    f.guide = button("Pick my guide", 146, function() f:Hide(); SlashCmdList.RELAXQUESTPLANNER("guide") end)
    f.ok = button("Got it", 278, function() f:Hide() end)
    f:Hide()
    tinsert(UISpecialFrames, "ForeverCoachLevelUpFrame")
    self.frame = f
    return f
end

-- Show the checklist for the current level. force=true ignores the once-per-level/off checks (slash command).
function L:Show(force)
    local c = FC:Char()
    local lvl = c.snapshot and c.snapshot.level
    if not lvl then return false end
    if not force then
        if not self:Enabled() or c.levelUpShown == lvl then return false end
        if inCombat() then self.pending = true; return false end
    end
    self.pending = nil
    c.levelUpShown = lvl
    local rows = self:Build(c)
    if #rows == 0 then
        FC:Print("Level " .. lvl .. ": all set, nothing to do right now.")
        return false
    end
    local f = self:Frame()
    f.title:SetText("Level " .. lvl .. "! Do these now")
    f.text:SetText(self:Text(rows))
    if plannerAvailable() then f.guide:Show() else f.guide:Hide() end
    f:SetHeight(math.max(160, (f.text:GetStringHeight() or 0) + 90))
    f:Show()
    self.rows = rows
    return true
end

-- Called by Core after the post-level-up refresh.
function L:OnLevelRefresh() return self:Show(false) end

local ev = CreateFrame("Frame")
ev:RegisterEvent("PLAYER_REGEN_ENABLED")
ev:SetScript("OnEvent", function()
    if L.pending then
        local ok, err = pcall(L.Show, L, false)
        if not ok then FC:Char().lastError = { where = "levelup", err = tostring(err), time = time(), version = FC.VERSION } end
    end
end)

-- Relax Coach: /relax export (/relax sim is the same). A copy box with the character for the website, as one line of plain text:
--   RELAXSIM:2:<CLASS>:<raceToken>:<level>:<talents>:<gear>:<bags>:<bank>:<check>
-- talents: three trees joined by "-", each one rank digit per talent in tier/column order, then "." and the check
--   value of the talent names in that order ("|" between talents, "/" between trees); empty when unreadable, and the box
--   says why.
-- gear: equipped slots 1-18 joined by ";": "" empty, "?" unreadable, else itemID,enchantID,suffixID,gem1..gem4 from the
--   item link with trailing zero fields dropped.
-- bags: the gear in the bags, same item fields, joined by ";", each different item once.
-- bank: "-" when this character's bank has never been read, else <unix seconds of that read>.<items as in bags>, with the
--   account bank's items after the character bank's.
-- check: (h * 31 + byte) mod 16777213 over every byte before the last ":", six hex digits; the site refuses a string
--   whose check doesn't match (cut short or edited).
-- Client reads only: nothing is moved, used or bought. One thing is saved: the last bank read, per character, because the
--   client only shows the bank while it is open. FC:Char().bank = { char = <read>, account = <read> }, each
--   { at = <unix seconds>, items = { "<item fields>", ... }, unknown = <items with no readable equip slot> }.
-- Forever 1.60.1.71619 has the tab bank: container -1 is the keyring and 5 the reagent bag, so the tab ids are always
--   asked for (C_Bank), never written here (Blizzard_UIPanels_Game BankFrame.lua, GetNumPagesForBankType).
local S = {}
FC.SimExport = S
S.PREFIX = "RELAXSIM:2:"
S.BANK_MAX = 400 -- items kept from one bank read
S.BANK_TRIES = 5 -- reads after the last bank event while the client is still loading

function S.Check(text)
    local h = 0
    for i = 1, #text do h = (h * 31 + string.byte(text, i)) % 16777213 end
    return string.format("%06x", h)
end

local function token(v) return (type(v) == "string" and v:gsub("[^%a]", "")) or "" end

-- The active talent group's talents, or "" and why not. Forever keeps them in C_Traits (its talent window reads them the
-- same way: Blizzard_PlayerSpells Camelot/ClassTalents); GetTalentInfo is not loaded there.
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

local LAYOUT = "unknown talent layout"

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
    if (type(name) ~= "string" or name == "") and type(spell) == "number" then name = FC.plain((FC.safe(FC.SpellName, FC, spell))) end
    if type(name) ~= "string" or name == "" then stop("a talent has no name") end
    return name
end

local function traitTalents()
    local group = ask(C_SpecializationInfo, "GetActiveSpecGroup")
    if type(group) ~= "number" then stop("no active talent group") end
    local config = ask(C_SpecializationInfo, "GetCombatConfigIDForSpecGroup", group)
    if type(config) ~= "number" then stop("no talent setup") end
    if ask(C_Traits, "ConfigHasStagedChanges", config) then stop("talent changes not applied yet") end
    local treeIDs = field(askTable("no talent setup", C_Traits, "GetConfigInfo", config), "treeIDs", "table", "no talent tree")
    local treeID = field(treeIDs, 1, "number", "no talent tree")

    local tabs, byGroup = {}, {}
    local headers = askTable(LAYOUT, C_Traits, "GetGroupDisplayInfoByTreeID", treeID)
    for i = 1, #headers do
        tabs[i] = { list = {}, left = math.huge }
        byGroup[field(field(headers, i, "table", LAYOUT), "groupID", "number", LAYOUT)] = tabs[i]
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
                name = talentName(config, node) }
            tab.list[#tab.list + 1] = t
            tab.left, top = math.min(tab.left, t.x), math.min(top, t.y)
        elseif shown(node.isVisible) then
            stop("a talent is in no tree")
        end
    end

    -- the website's order: trees from left to right, in a tree row by row
    table.sort(tabs, function(a, b) return a.left < b.left end)
    local digits, names = {}, {}
    for i, tab in ipairs(tabs) do
        if #tab.list == 0 then stop(LAYOUT) end
        local taken, d, n = {}, {}, {}
        for _, t in ipairs(tab.list) do
            local row, column = square(t.y, top), square(t.x, tab.left)
            t.at = row * 100 + column
            if taken[t.at] then stop(LAYOUT) end
            taken[t.at] = true
        end
        table.sort(tab.list, function(a, b) return a.at < b.at end)
        for k, t in ipairs(tab.list) do d[k], n[k] = string.format("%d", t.rank), t.name end
        digits[i], names[i] = table.concat(d), table.concat(n, "|")
    end
    return table.concat(digits, "-") .. "." .. S.Check(table.concat(names, "/"))
end

local function readTalents()
    local ok, v = pcall(traitTalents)
    if ok then return v, nil end
    return "", type(v) == "table" and v.why or "unexpected error"
end

-- One slot from its item link: itemID,enchant,suffix,gem1..gem4 (link fields 1, 2, 7, 3-6), trailing zeros dropped.
local function slotFields(link, id)
    local f = {}
    local body = link:match("item:([%-%d:]*)") or ""
    for v in (body .. ":"):gmatch("([^:]*):") do f[#f + 1] = tonumber(v) or 0 end
    local out = { id, f[2] or 0, f[7] or 0, f[3] or 0, f[4] or 0, f[5] or 0, f[6] or 0 }
    while #out > 1 and out[#out] == 0 do out[#out] = nil end
    for k = 1, #out do out[k] = string.format("%d", out[k]) end
    return table.concat(out, ",")
end

-- Equip slots that hold gear: no shirts, tabards, ammo, bags or quivers.
local GEAR = {}
for loc in ("HEAD NECK SHOULDER CLOAK CHEST ROBE WRIST HAND WAIST LEGS FEET FINGER TRINKET WEAPON 2HWEAPON WEAPONMAINHAND"
    .. " WEAPONOFFHAND HOLDABLE SHIELD RANGED RANGEDRIGHT THROWN RELIC"):gmatch("%S+") do GEAR["INVTYPE_" .. loc] = true end

local function container(name, ...)
    return FC.safe((C_Container and C_Container[name]) or _G[name], ...)
end

local function requestItem(id)
    if not (C_Item and C_Item.RequestLoadItemDataByID) then return end
    FC._itemRequests = FC._itemRequests or {}
    if FC._itemRequests[id] then return end
    FC._itemRequests[id] = true
    FC.safe(C_Item.RequestLoadItemDataByID, id)
end

-- Adds one container's gear to list (each different item once, seen = what is already in it).
-- Returns its slot count (nil or 0: the client shows no such container now), how many items are still loading and how
-- many have no readable equip slot, and whether it holds anything (gear or not).
local function readContainer(bag, list, seen)
    local slots, loading, unknown, any = FC.num((container("GetContainerNumSlots", bag))), 0, 0, false
    for slot = 1, slots or 0 do
        local link = FC.plain((container("GetContainerItemLink", bag, slot)))
        local id = FC.itemIdFromLink(link)
        local filled = id ~= nil
        if not id then
            -- no link: empty only when the client doesn't report an item either (a hidden id is still an item)
            local raw = container("GetContainerItemID", bag, slot)
            local info = container("GetContainerItemInfo", bag, slot)
            id = FC.num(raw)
            filled = type(raw) ~= "nil" or type(info) ~= "nil"
        end
        if filled then
            any = true
            local loc = id and FC.plain(FC:EquipLoc(id))
            if loc and not GEAR[loc] then
                -- not gear, whether or not its link has loaded
            elseif not FC.itemIdFromLink(link) then
                loading = loading + 1
                if id then requestItem(id) end
            elseif not loc then
                unknown = unknown + 1
            else
                local fields = slotFields(link, id)
                if not seen[fields] then seen[fields] = true; list[#list + 1] = fields end
            end
        end
    end
    return slots, loading, unknown, any
end

local function readBags()
    local list, seen, loading, unknown = {}, {}, 0, 0
    for bag = 0, 4 do
        local _, l, u = readContainer(bag, list, seen)
        loading, unknown = loading + l, unknown + u
    end
    return list, loading, unknown
end

-- One saved item: 1-7 whole numbers as slotFields writes them.
local function validItem(v)
    if type(v) ~= "string" or #v > 90 then return false end
    local n = 0
    for part in (v .. ","):gmatch("([^,]*),") do
        n = n + 1
        if #part > 11 or not (part == "0" or part:match("^%-?[1-9]%d*$")) then return false end
        if n == 1 and not part:match("^[1-9]") then return false end
    end
    return n <= 7 and (n == 1 or not v:match(",0$"))
end

-- The saved read of one bank ("char" or "account"), or nil when there is none this version can use.
local function savedBank(key)
    local b = FC:Char().bank
    b = type(b) == "table" and b[key]
    local at = type(b) == "table" and FC.num(b.at)
    if not at or at <= 0 or at % 1 ~= 0 or at > 99999999999 or type(b.items) ~= "table" then return nil end
    local items, seen = {}, {}
    for _, v in ipairs(b.items) do
        if #items >= S.BANK_MAX then break end
        if validItem(v) and not seen[v] then seen[v] = true; items[#items + 1] = v end
    end
    local unknown = FC.num(b.unknown)
    return { at = at, items = items, unknown = unknown and unknown >= 1 and unknown < 10000 and math.floor(unknown) or 0 }
end

-- One open bank's gear. nil: a part of it can't be read right now. false: no account bank to read on this visit.
local function readBank(key)
    local bank, kinds = C_Bank, Enum and Enum.BankType
    if type(bank) ~= "table" or type(kinds) ~= "table" then return nil end
    local kind, result = kinds.Character, nil
    if key == "account" then kind, result = kinds.Account, false end
    if kind == nil or FC.plain(FC.safe(bank.CanViewBank, kind)) ~= true then return result end
    local tabs = FC.plain(FC.safe(bank.FetchPurchasedBankTabIDs, kind))
    if type(tabs) ~= "table" then return nil end
    local read = { items = {}, seen = {}, unknown = 0, blank = false, any = false }
    for _, raw in ipairs(tabs) do
        local tab = FC.num(raw)
        if not tab then return nil end
        local slots, loading, unknown, any = readContainer(tab, read.items, read.seen)
        -- a bought tab always has slots: none means its contents aren't here (yet)
        if not slots or slots < 1 or loading > 0 then return nil end
        if any then read.any = true else read.blank = true end
        read.unknown = read.unknown + unknown
        result = read
    end
    return result -- no tab in the list: tabs can't be sold, so that is no reason to forget saved items
end

local function holdsAll(read, items)
    for _, v in ipairs(items) do if not read.seen[v] then return false end end
    return true
end

local function sameRead(a, b) return a.unknown == b.unknown and holdsAll(a, b.items) and holdsAll(b, a.items) end

-- True when every saved item this read lacks is in the bags or worn now: moved out, not late.
local function restIsCarried(read, items)
    local have = {}
    for _, v in ipairs((readBags())) do have[v] = true end
    for _, it in pairs((FC:Equipped())) do if it.link then have[slotFields(it.link, it.id)] = true end end
    for _, v in ipairs(items) do if not read.seen[v] and not have[v] then return false end end
    return true
end

-- Save each bank at once if all saved items are present or carried; otherwise require two matching reads.
-- Wait for the last try if more equip slots are unreadable, all tabs are blank on a first visit, or a blank tab
-- could explain missing items that aren't carried.
function S:SaveBank()
    if not self.bankOpen or FC._loggingOut then return true end
    local at, before, done = FC.num(FC.safe(time)), self.bankLook or {}, true
    local lastTry = self.bankTries + 1 >= self.BANK_TRIES
    self.bankLook = {}
    for _, key in ipairs({ "char", "account" }) do
        local read = at and readBank(key)
        if read then
            local saved = savedBank(key)
            local kept = saved and (holdsAll(read, saved.items) or restIsCarried(read, saved.items))
            local trusted = kept or (before[key] and sameRead(read, before[key]))
            local late = not kept and ((saved and read.blank) or not read.any)
            if trusted and (lastTry or (not late and read.unknown <= (saved and saved.unknown or 0))) then
                local c, items = FC:Char(), {}
                for i = 1, math.min(#read.items, S.BANK_MAX) do items[i] = read.items[i] end
                if type(c.bank) ~= "table" then c.bank = {} end
                c.bank[key] = { at = at, items = items, unknown = read.unknown }
            else
                self.bankLook[key], done = read, false
            end
        elseif read == nil then
            done = false
        end
    end
    return done
end

-- One read for a burst of events; while a bank is still loading or needs a second look, a few more on a timer.
local function readSoon(sec)
    FC.later(sec, "bank", function()
        if S:SaveBank() then return end
        S.bankTries = S.bankTries + 1
        if S.bankTries < S.BANK_TRIES then readSoon(1) else S.bankLook = nil end
    end)
end

local bankEvents = CreateFrame("Frame")
for _, e in ipairs({ "BANKFRAME_OPENED", "BANKFRAME_CLOSED", "BANK_TABS_CHANGED", "PLAYERBANKSLOTS_CHANGED", "BAG_UPDATE_DELAYED" }) do
    pcall(bankEvents.RegisterEvent, bankEvents, e) -- a client without one of them keeps the others
end
bankEvents:SetScript("OnEvent", function(_, event)
    if event == "BANKFRAME_CLOSED" then S.bankOpen, S.bankLook = false, nil return end -- the contents may already be gone
    if event == "BANKFRAME_OPENED" then
        FC._itemRequests = nil
        S.bankOpen, S.bankLook = true, nil
    end
    if not S.bankOpen then return end
    S.bankTries = 0
    readSoon(event == "BANKFRAME_OPENED" and 0.3 or 0.1) -- a change is read sooner: the bank may close right after it
end)

-- Both saved banks as one list: the character bank's time, the items, the account bank's time (nil when never read) and how
-- many items were left out. nil when this character's bank was never read.
function S:Bank()
    local char, account = savedBank("char"), savedBank("account")
    if not char then return nil end
    local items, seen = {}, {}
    for _, b in ipairs({ char, account }) do
        for _, v in ipairs(b.items) do
            if #items >= S.BANK_MAX then break end
            if not seen[v] then seen[v] = true; items[#items + 1] = v end
        end
    end
    return char.at, items, account and account.at, char.unknown + (account and account.unknown or 0)
end

local function when(at) return (tostring(FC.plain(FC.safe(date, "%d %b %H:%M", at)) or "?"):gsub("^0", "")) end

function S:BankLine()
    local at, items, accountAt = self:Bank()
    if not at then return "Bank: not read yet. Open your bank once, then run this again." end
    local line = "Bank: read " .. when(at)
    if accountAt and accountAt < at and when(accountAt) ~= when(at) then line = line .. " (account bank " .. when(accountAt) .. ")" end
    return line .. (#items >= S.BANK_MAX and " (first " .. S.BANK_MAX .. " items)" or "")
end

local function count(n, what) return n .. " " .. what .. (n == 1 and "" or "s") end

-- The export string, or nil and why not.
function S:Build()
    local items, states = FC:Equipped()
    local gear, loading = {}, 0
    for slot = 1, 18 do
        local it = items[slot]
        if it and it.link then
            gear[slot] = slotFields(it.link, it.id)
        elseif it then
            loading = loading + 1
        else
            gear[slot] = states[slot] == "empty" and "" or "?"
        end
    end
    local bags, bagsLoading, unknown = readBags()
    if bagsLoading > 0 and FC._itemRequests then
        -- A request can fill in a missing link right away. Check again without requesting it twice.
        bags, bagsLoading, unknown = readBags()
    end
    if loading > 0 or bagsLoading > 0 then
        local what = {}
        if loading > 0 then what[1] = count(loading, "slot") end
        if bagsLoading > 0 then what[#what + 1] = count(bagsLoading, "bag item") end
        return nil, "item details are still loading for " .. table.concat(what, " and ") .. "; try /relax export again in a moment"
    end
    local at, items = self:Bank()
    local _, class = FC.safe(UnitClass, "player")
    local _, race = FC.safe(UnitRace, "player")
    local level = FC.num(FC.safe(UnitLevel, "player")) or 0
    local talents, noTalents = readTalents()
    local body = S.PREFIX .. token(FC.plain(class)):upper() .. ":" .. token(FC.plain(race)) .. ":" .. string.format("%d", level)
        .. ":" .. talents .. ":" .. table.concat(gear, ";") .. ":" .. table.concat(bags, ";")
        .. ":" .. (at and string.format("%.0f", at) .. "." .. table.concat(items, ";") or "-")
    self.unknown = unknown -- bag items the client gives no equip slot for; the box says so
    self.noTalents = noTalents -- why there are no talents, or nil; the box says so
    return body .. ":" .. S.Check(body), nil
end

function S:Frame()
    if self.frame then return self.frame end
    local f = CreateFrame("Frame", "ForeverCoachSimFrame", UIParent, BackdropTemplateMixin and "BackdropTemplate" or nil)
    f:SetSize(480, 202); f:SetPoint("CENTER"); f:SetFrameStrata("DIALOG")
    f:SetMovable(true); f:EnableMouse(true); f:RegisterForDrag("LeftButton")
    f:SetScript("OnDragStart", f.StartMoving); f:SetScript("OnDragStop", f.StopMovingOrSizing)
    if f.SetBackdrop then
        f:SetBackdrop({ bgFile = "Interface\\Tooltips\\UI-Tooltip-Background", edgeFile = "Interface\\Tooltips\\UI-Tooltip-Border", edgeSize = 14,
            insets = { left = 3, right = 3, top = 3, bottom = 3 } })
        f:SetBackdropColor(0.05, 0.06, 0.08, 0.94)
    end
    f.title = f:CreateFontString(nil, "OVERLAY", "GameFontNormalLarge"); f.title:SetPoint("TOPLEFT", 14, -12)
    f.title:SetText("Relax Coach: export for the website")
    f.sub = f:CreateFontString(nil, "OVERLAY", "GameFontHighlightSmall"); f.sub:SetPoint("TOPLEFT", 14, -32)
    f.sub:SetJustifyH("LEFT") -- a line more for items left out, and for unread talents
    f.hint = f:CreateFontString(nil, "OVERLAY", "GameFontHighlightSmall"); f.hint:SetPoint("BOTTOMLEFT", 14, 12)
    f.hint:SetText("Press Ctrl+C, then paste it on the website: My BiS, Import from addon.")
    local close = CreateFrame("Button", nil, f, "UIPanelCloseButton"); close:SetPoint("TOPRIGHT", -2, -2)
    local sf = CreateFrame("ScrollFrame", nil, f, "UIPanelScrollFrameTemplate")
    sf:SetPoint("TOPLEFT", 12, -64); sf:SetPoint("BOTTOMRIGHT", -30, 30)
    f.scroll = sf
    local eb = CreateFrame("EditBox", nil, sf)
    eb:SetMultiLine(true); eb:SetMaxLetters(0); eb:SetAutoFocus(false); eb:SetFontObject("ChatFontNormal"); eb:SetWidth(420)
    sf:SetScrollChild(eb)
    -- read-only: any edit puts the export back, selected
    eb:SetScript("OnTextChanged", function(box, user)
        if user and S.text and box:GetText() ~= S.text then box:SetText(S.text); box:HighlightText() end
    end)
    eb:SetScript("OnEscapePressed", function() f:Hide() end)
    eb:SetScript("OnEditFocusGained", function(box) box:HighlightText() end)
    f.edit = eb
    f:Hide()
    tinsert(UISpecialFrames, "ForeverCoachSimFrame")
    self.frame = f
    return f
end

function S:Show()
    FC._itemRequests = nil
    local text, err = self:Build()
    if not text then
        if self.frame then self.frame:Hide() end
        FC:Print(err)
        return false
    end
    self.text = text
    local f = self:Frame()
    local bags, _, _, _, bank = self.unknown, self:Bank()
    bank = bank or 0
    local out = {}
    if bags > 0 then out[1] = count(bags, "bag item") end
    if bank > 0 then out[#out + 1] = count(bank, "bank item") end
    local lines = { self:BankLine() }
    if #out > 0 then
        lines[2] = table.concat(out, " and ") .. " could not be read and " .. (bags + bank == 1 and "is" or "are") .. " left out."
    end
    if self.noTalents then lines[#lines + 1] = "Talents could not be read (" .. self.noTalents .. ")" end
    f.sub:SetText(table.concat(lines, "\n"))
    local more = #lines > 2 and 14 or 0 -- a third line pushes the text box down
    f:SetSize(480, 202 + more)
    f.scroll:SetPoint("TOPLEFT", 12, -64 - more)
    f:Show()
    f.edit:SetText(text)
    f.edit:SetFocus()
    f.edit:HighlightText(0, -1)
    return true
end

SLASH_RELAXCOACH1 = "/relax"
SlashCmdList.RELAXCOACH = function(msg)
    msg = (msg or ""):lower():gsub("^%s+", ""):gsub("%s+$", "")
    if msg == "export" or msg == "sim" then S:Show() else FC:Print("/relax export: copy your gear, bags and bank for the website") end
end

SLASH_FOREVERCOACH1 = "/coach"
SlashCmdList.FOREVERCOACH = function(msg)
    msg = (msg or ""):lower():gsub("^%s+", ""):gsub("%s+$", "")
    local cmd, arg = msg:match("^(%S*)%s*(.*)$")
    if cmd == "spec" then
        local c = FC:Char()
        local _, cls = UnitClass("player")
        if arg == "" or arg == "auto" then
            c.specOverride = nil
        elseif FC.Gear:ValidSpec(cls, arg) then
            c.specOverride = arg
        else
            FC:Print("unknown spec '" .. arg .. "'. Options: " .. table.concat(FC.Gear:SpecOptions(cls), ", ") .. ", auto")
            return
        end
        FC:Refresh("spec")
        FC:Print("gear spec: " .. tostring(c.gear and c.gear.spec) .. (c.specOverride and " (manual)" or " (auto)"))
    elseif cmd == "top" then
        FC:Refresh("top")
        for i, f in ipairs(FC:Char().findings or {}) do
            if i > 3 then break end
            FC:Print(f.area .. ": " .. f.text .. (f.where and (" [" .. f.where .. "]") or "") .. (f.fix and (" -> " .. f.fix) or ""))
        end
    elseif cmd == "macros" then
        local _, cls = UnitClass("player")
        local made, skipped, full, err, updated = FC.Macros:Install(cls)
        if err then FC:Print(err) return end
        if #made > 0 then FC:Print("created: " .. table.concat(made, ", ")) end
        if #updated > 0 then FC:Print("updated: " .. table.concat(updated, ", ")) end
        if #skipped > 0 then FC:Print("already up to date: " .. table.concat(skipped, ", ")) end
        if #full > 0 then FC:Print("couldn't create (no free character macro slot?): " .. table.concat(full, ", ")) end
        FC:Print("Open /macro, Character Specific tab, and drag them to a bar that doesn't swap with stance.")
        if ShowMacroFrame then pcall(ShowMacroFrame) end
    elseif cmd == "fun" then
        arg = arg:gsub("%s+", " ")
        if arg == "on" or arg == "off" then
            FC.Reactions:SetEnabled(arg == "on")
        elseif arg == "flight on" or arg == "flight off" then
            FC.Reactions:SetFlightSound(arg == "flight on")
        elseif arg ~= "" and arg ~= "status" then
            FC:Print("usage: /coach fun on|off|status; /coach fun flight on|off")
            return
        end
        FC:Print("fun extras: " .. (FC.Reactions:Enabled() and "on" or "off")
            .. "; flight sound: " .. (ForeverCoachDB and ForeverCoachDB.flightSound and "on" or "off"))
    elseif cmd == "levelup" then
        if arg == "on" or arg == "off" then
            FC.LevelUp:SetEnabled(arg == "on")
            FC:Print("level-up checklist: " .. arg)
        elseif arg == "" or arg == "show" then
            FC:Refresh("levelup-show")
            FC.LevelUp:Show(true)
        else
            FC:Print("usage: /coach levelup [show|on|off]")
        end
    elseif cmd == "export" or cmd == "sim" then
        S:Show()
    elseif cmd == "help" then
        FC:Print("/coach (window), /coach top (top 3 in chat), /coach spec <id|auto>, /coach macros, /coach fun <on|off|status>, /coach fun flight <on|off>, /coach levelup [show|on|off], /relax export (copy your gear, bags and bank for the website)")
    else
        UI:Toggle()
    end
end
