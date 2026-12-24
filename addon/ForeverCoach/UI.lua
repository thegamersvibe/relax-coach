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
    local why = s.talents and s.talents.why
    if why then out[#out + 1] = "|cffffb454Talents could not be read (" .. tostring(why) .. ")|r" end
    local tp = c.talentPlan
    local ask = tp and tp.unclear and tp.forks and FC.Gear:AskSpec(s.class, tp.unclear)
    if tp and tp.upcoming and tp.upcoming[1] then
        local up = {}
        for _, u in ipairs(tp.upcoming) do up[#up + 1] = u.level .. ": " .. u.name end
        out[#out + 1] = "|cffffd54fTalents next|r  " .. table.concat(up, ", ") .. "\n      |cff888888" .. tostring(tp.source) .. "|r"
            .. (ask and ("\n      After that it depends on your spec. " .. ask) or "")
    elseif ask then
        out[#out + 1] = "|cffffd54fTalents next|r  Coach can't tell your spec yet. " .. ask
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
        local why = c.snapshot.talents and c.snapshot.talents.why
        if why then
            FC:Print("Level " .. lvl .. ": your talents could not be read (" .. tostring(why) .. "). Nothing else to do right now.")
            return false
        end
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
--   { at = <unix seconds>, items = { "<item fields>", ... }, unknown = <items with no readable equip slot>,
--     added = { { tab = <id>, slot = <n>, item = "<item fields>" }, ... } }: added is what later, unfinished reads saw on top
--   of items, each with its slot; it is part of the bank until a trusted read replaces both, or the item leaves its slot.
-- Forever 1.60.1.71619 has the tab bank: container -1 is the keyring and 5 the reagent bag, so the tab ids are always
--   asked for (C_Bank), never written here (Blizzard_UIPanels_Game BankFrame.lua, GetNumPagesForBankType).
local S = {}
FC.SimExport = S
S.PREFIX = "RELAXSIM:2:"
S.BANK_MAX = 400 -- items kept from one bank read
S.BANK_TRIES = 5 -- reads of a bank, a second apart, while the client may still be loading it

function S.Check(text)
    local h = 0
    for i = 1, #text do h = (h * 31 + string.byte(text, i)) % 16777213 end
    return string.format("%06x", h)
end

local function token(v) return (type(v) == "string" and v:gsub("[^%a]", "")) or "" end

-- The talent field, or "" and why not.
local function talentField()
    local trees, why = FC:TalentTrees()
    if not trees then return "", why end
    local digits, names = {}, {}
    for i, tab in ipairs(trees) do
        local d, n = {}, {}
        for k, t in ipairs(tab.list) do d[k], n[k] = string.format("%d", t.rank), t.name end
        digits[i], names[i] = table.concat(d), table.concat(n, "|")
    end
    return table.concat(digits, "-") .. "." .. S.Check(table.concat(names, "/"))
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
-- many have no readable equip slot, and how many slots are filled (gear or not).
-- where, when given, gets every filled slot: its item fields, true when they can't be read now, false when it isn't gear.
local function readContainer(bag, list, seen, where)
    local slots, loading, unknown, held = FC.num((container("GetContainerNumSlots", bag))), 0, 0, 0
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
            held = held + 1
            local now = true
            local loc = id and FC.plain(FC:EquipLoc(id))
            if loc and not GEAR[loc] then
                now = false -- not gear, whether or not its link has loaded
            elseif not FC.itemIdFromLink(link) then
                loading = loading + 1
                if id then requestItem(id) end
            elseif not loc then
                unknown = unknown + 1
            else
                local fields = slotFields(link, id)
                if not seen[fields] then seen[fields] = true; list[#list + 1] = fields end
                now = fields
            end
            if where then where[slot] = now end
        end
    end
    return slots, loading, unknown, held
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
    local added = {}
    for _, a in ipairs(type(b.added) == "table" and b.added or {}) do
        if #items + #added >= S.BANK_MAX then break end
        if type(a) == "table" and FC.num(a.tab) and FC.num(a.slot) and validItem(a.item) and not seen[a.item] then
            added[#added + 1] = { tab = a.tab, slot = a.slot, item = a.item }
        end
    end
    local unknown = FC.num(b.unknown)
    return { at = at, items = items, added = added, unknown = unknown and unknown >= 1 and unknown < 10000 and math.floor(unknown) or 0 }
end

-- Everything a saved bank holds, each different item once: the last trusted read, then what was added since.
local function savedItems(saved)
    local out, seen = {}, {}
    for _, v in ipairs(saved.items) do seen[v] = true; out[#out + 1] = v end
    for _, a in ipairs(saved.added) do
        if not seen[a.item] then seen[a.item] = true; out[#out + 1] = a.item end
    end
    return out
end

-- One open bank's gear; partial: some of it can't be read right now. nil: none of it can. false: no account bank to read
-- on this visit.
local function readBank(key)
    local bank, kinds = C_Bank, Enum and Enum.BankType
    if type(bank) ~= "table" or type(kinds) ~= "table" then return nil end
    local kind, result = kinds.Character, nil
    if key == "account" then kind, result = kinds.Account, false end
    if kind == nil or FC.plain(FC.safe(bank.CanViewBank, kind)) ~= true then return result end
    local tabs = FC.plain(FC.safe(bank.FetchPurchasedBankTabIDs, kind))
    if type(tabs) ~= "table" then return nil end
    local read = { items = {}, seen = {}, unknown = 0, blank = 0, held = 0, partial = false, tabs = {} }
    for _, raw in ipairs(tabs) do
        local tab = FC.num(raw)
        local slots, loading, unknown, held
        local where = {}
        if tab then slots, loading, unknown, held = readContainer(tab, read.items, read.seen, where) end
        if slots and slots > 0 then read.tabs[#read.tabs + 1] = { id = tab, slots = slots, where = where } end
        -- a bought tab always has slots: none means its contents aren't here (yet)
        if not slots or slots < 1 or loading > 0 then read.partial = true end
        if (held or 0) < 1 then read.blank = read.blank + 1 end
        read.held = read.held + (held or 0)
        read.unknown = read.unknown + (unknown or 0)
        result = read
    end
    return result -- no tab in the list: tabs can't be sold, so that is no reason to forget saved items
end

local function holdsAll(read, items)
    for _, v in ipairs(items) do if not read.seen[v] then return false end end
    return true
end

local function sameRead(a, b)
    return a.unknown == b.unknown and a.partial == b.partial and a.blank == b.blank and a.held == b.held
        and holdsAll(a, b.items) and holdsAll(b, a.items)
end

-- True when every saved item this read lacks is in the bags or worn now: moved out, not late.
local function restIsCarried(read, items)
    local have = {}
    for _, v in ipairs((readBags())) do have[v] = true end
    for _, it in pairs((FC:Equipped())) do if it.link then have[slotFields(it.link, it.id)] = true end end
    for _, v in ipairs(items) do if not read.seen[v] and not have[v] then return false end end
    return true
end

local placed = {} -- the last item seen in each bank slot on this visit

-- Brings the added items in line with a read. One leaves when its slot shows something else, or is empty after the item was
-- seen there on this visit. An empty slot alone proves nothing: its tab may be late.
local function dropMoved(saved, read)
    local tabs, kept = {}, {}
    for _, t in ipairs(read.tabs) do tabs[t.id] = t.where end
    for _, a in ipairs(saved.added) do
        local where = tabs[a.tab]
        local now = where and where[a.slot]
        local gone = where and now ~= a.item and now ~= true and (now ~= nil or placed[a.tab .. ":" .. a.slot] == a.item)
        if not gone then kept[#kept + 1] = a end
    end
    saved.added = kept
end

local function remember(read)
    for _, t in ipairs(read.tabs) do
        for slot, v in pairs(t.where) do if v ~= true then placed[t.id .. ":" .. slot] = v end end
    end
end

-- Adds what a read saw on top of the last trusted items, which stay as they are, like their date: the read isn't trusted as
-- a whole.
local function addNew(key, saved, read)
    local have, added = {}, saved.added
    for _, v in ipairs(saved.items) do have[v] = true end
    for _, a in ipairs(added) do have[a.tab .. ":" .. a.slot] = true end
    for _, t in ipairs(read.tabs) do
        for slot = 1, t.slots do
            local v, at = t.where[slot], t.id .. ":" .. slot
            if type(v) == "string" and not have[v] and not have[at] and #saved.items + #added < S.BANK_MAX then
                added[#added + 1] = { tab = t.id, slot = slot, item = v }
            end
        end
    end
    FC:Char().bank[key] = saved
end

local accountHere -- this visit's last look at the account bank found one, readable or not

-- One look at one bank, by its own retry or for an event. b is what this visit knows of it: look = the last read,
-- age = the retries due since the bank first looked like that, tries = those since the wait (re)started: opened, or changed with
-- an event or at the last try.
-- True when there is nothing left to look at.
-- Saves the bank at once if all saved items are present or carried; otherwise requires two matching reads a second apart
-- (two seconds when an event asked for this one: something may be arriving right now).
-- Waits for the last try if more equip slots are unreadable, all tabs are blank on a first visit, or a blank tab
-- could explain missing items that aren't carried. Until then new items are kept apart and none of the trusted ones leaves.
local function saveBank(key, b, retry)
    local at, done = FC.num(FC.safe(time)), false
    local read = at and readBank(key)
    if not (read and b.look and sameRead(read, b.look)) then
        b.look, b.age = read or nil, 0
        if not retry then b.tries, b.wait = 0, nil end
    end
    if read then
        local saved = savedBank(key)
        if saved then dropMoved(saved, read) end
        remember(read)
        local known = saved and savedItems(saved)
        local kept = known and (holdsAll(read, known) or restIsCarried(read, known))
        local trusted = not read.partial and (kept or b.age >= (retry and 1 or 2))
        local late = not kept and ((saved and read.blank > 0) or read.held < 1)
        local lastTry = b.tries + 1 >= S.BANK_TRIES
        if trusted and (lastTry or (not late and read.unknown <= (saved and saved.unknown or 0))) then
            local c, items = FC:Char(), {}
            for i = 1, math.min(#read.items, S.BANK_MAX) do items[i] = read.items[i] end
            if type(c.bank) ~= "table" then c.bank = {} end
            c.bank[key] = { at = at, items = items, unknown = read.unknown }
            -- what is carried may be a twin of an item that is still loading: look once more
            done = not known or holdsAll(read, known)
        else
            if saved then addNew(key, saved, read) end
        end
    elseif read == false then
        done = true
    end
    if key == "account" then accountHere = read ~= false end
    local bank = FC:Char().bank
    -- after a look at the character bank too: its first save may come when the account bank is already given up
    if accountHere and type(bank) == "table" then
        bank.accountMissed = not savedBank("account") or nil -- there is an account bank here and no read of it: the box says so
    end
    return done
end

-- One read of both banks for a burst of events. A bank that is still loading or needs a second look is then read a few
-- more times on its own timer; one that has its trusted read is left alone until the next event. Events don't restart that
-- timer unless the bank's contents changed. A retry due just before an event's read is left to that read.
local banks, eventWaits, timers = {}, nil, 0
local function newBank() return { age = 0, tries = 0 } end
local function after(sec, fn)
    timers = timers + 1
    FC.later(sec, "bank" .. timers, fn)
end

local function look(key, b, retry)
    if not S.bankOpen or FC._loggingOut then return end
    local done = saveBank(key, b, retry)
    if not done and retry and b.tries + 1 >= S.BANK_TRIES then
        if b.look and b.age == 0 then
            b.tries = 0 -- the last try is the first to see this: still loading, so the wait starts again
        else
            done = true
        end
    end
    if done then
        banks[key] = newBank() -- read, or given up: the next event starts over
        return
    end
    if b.wait then return end
    local mine = {}
    b.wait = mine
    after(1, function()
        if banks[key] ~= b or b.wait ~= mine then return end -- another visit, or the contents changed
        b.wait, b.age, b.tries = nil, b.age + 1, b.tries + 1
        if not eventWaits then look(key, b, true) end
    end)
end

local function readSoon(sec)
    if eventWaits then return end -- nothing replaces an event's read
    local mine = {}
    eventWaits = mine
    after(sec, function()
        if eventWaits ~= mine then return end
        eventWaits = nil
        for _, key in ipairs({ "char", "account" }) do look(key, banks[key]) end
    end)
end

local bankEvents = CreateFrame("Frame")
for _, e in ipairs({ "BANKFRAME_OPENED", "BANKFRAME_CLOSED", "BANK_TABS_CHANGED", "PLAYERBANKSLOTS_CHANGED", "BAG_UPDATE_DELAYED" }) do
    pcall(bankEvents.RegisterEvent, bankEvents, e) -- a client without one of them keeps the others
end
bankEvents:SetScript("OnEvent", function(_, event)
    local opened = event == "BANKFRAME_OPENED"
    if opened or event == "BANKFRAME_CLOSED" then
        eventWaits = nil -- a read still in line belongs to the last visit
        S.bankOpen = opened -- closed: the contents may already be gone
        banks = { char = newBank(), account = newBank() }
        accountHere, placed = nil, {}
    end
    if opened then FC._itemRequests = nil end
    if not S.bankOpen then return end
    readSoon(opened and 0.3 or 0.1) -- a change is read sooner: the bank may close right after it
end)

-- Both saved banks as one list: the character bank's time, the items, the account bank's time (nil when never read) and how
-- many items were left out. nil when this character's bank was never read.
function S:Bank()
    local char, account = savedBank("char"), savedBank("account")
    if not char then return nil end
    local items, seen = {}, {}
    for _, b in ipairs({ char, account }) do
        for _, v in ipairs(savedItems(b)) do
            if #items >= S.BANK_MAX then break end
            if not seen[v] then seen[v] = true; items[#items + 1] = v end
        end
    end
    return char.at, items, account and account.at, char.unknown + (account and account.unknown or 0)
end

local function when(at) return (tostring(FC.plain(FC.safe(date, "%d %b %H:%M", at)) or "?"):gsub("^0", "")) end

function S:BankLine()
    local at, items, accountAt = self:Bank()
    if not at and savedBank("account") then return "Bank: left out, only the account bank was read. Open your bank for 5 seconds." end
    if not at then return "Bank: not read yet. Open your bank once, then run this again." end
    local line = "Bank: read " .. when(at)
    if accountAt and accountAt < at and when(accountAt) ~= when(at) then line = line .. " (account bank " .. when(accountAt) .. ")" end
    if not accountAt and FC:Char().bank.accountMissed == true then line = line .. " (account bank not read)" end
    return line .. (#items >= S.BANK_MAX and " (first " .. S.BANK_MAX .. " items)" or "")
end

local function count(n, what) return n .. " " .. what .. (n == 1 and "" or "s") end

-- The worn gear, slots 1-18, and how many of them are still loading.
local function readWorn()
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
    return gear, loading
end

-- The export string, or nil and why not.
function S:Build()
    local gear, loading = readWorn()
    local bags, bagsLoading, unknown = readBags()
    if (loading > 0 or bagsLoading > 0) and FC._itemRequests then
        -- A request can fill in a missing link right away. Check again without requesting it twice.
        gear, loading = readWorn()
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
    local talents, noTalents = talentField()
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
        if c.gear and c.gear.fits then
            FC:Print("Coach can't tell your spec yet; gear is scored for " .. FC.Gear.SpecName(c.gear.spec) .. ". " .. FC.Gear:AskSpec(cls, c.gear.fits))
            return
        end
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
