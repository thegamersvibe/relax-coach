-- Forever Coach: compare the character's talents with a guide's leveling order (rules.talentBuilds).
-- Only the order (level -> talent name) is stored; credit and a link to the guide are shown with every tip.
local _, FC = ...
local T = {}
FC.Talents = T

-- Returns nil when there's no build for this class/spec or the talents can't be read, else a plan:
-- { source, url, next = {level, name}, upcoming = { {level, name}, ... }, timeline = {...}, offPlan = n, unspent, gaps, early }
-- gaps: the guide names a talent (or rank) this client doesn't have. The plan ends before that step, since the later ones
-- can need its points, and what the player took instead is not called a mistake.
-- The place in the guide is the number of talent points, not the level: the legacy perk Talented gives points early.
-- early: by how many levels. A step's level is the one this player reaches it at; the guide's own is level + early.
function T:Plan(snap, spec, fits)
    if type(fits) == "table" and #fits > 1 then return self:Shared(snap, fits) end
    if not spec then return nil end
    local key = tostring(snap.class) .. ":" .. tostring(spec)
    local b = (FC:Rules().talentBuilds or {})[key]
    if type(b) ~= "table" or type(b.order) ~= "table" then return nil end
    local t = snap.talents or {}
    if t.why then return nil end
    local ranks, detailed = t.ranks or {}, t.detailed
    local order, asked, gaps = {}, {}, false -- one step per talent point
    for _, step in ipairs(b.order) do
        local name = step[2]
        asked[name] = (asked[name] or 0) + 1
        if detailed and name ~= "*" and (not ranks[name] or asked[name] > (t.max and t.max[name] or math.huge)) then
            gaps = true
            break
        end
        order[#order + 1] = step
    end
    local byLevel = math.max(0, (snap.level or 1) - 9) -- the points a level gives without the perk
    local points = 0
    for _, tab in ipairs(t.tabs or {}) do points = points + (tab.spent or 0) end
    if detailed and type(t.unspent) == "number" then points = points + t.unspent else points = math.max(points, byLevel) end
    -- how many levels ahead of the guide the points come; a point that is late after a level-up moves nothing
    local early = points > 0 and math.max(0, points - ((snap.level or 1) - 9)) or 0
    -- expected ranks per talent with these points
    local want, wantAny = {}, 0
    local timeline = {}
    local totals, seen = {}, {}
    for _, step in ipairs(order) do totals[step[2]] = (totals[step[2]] or 0) + 1 end
    for i, step in ipairs(order) do
        local L, name = step[1], step[2]
        local state = (i <= points) and "due" or "later"
        seen[name] = (seen[name] or 0) + 1
        local label = name == "*" and ("any " .. (b.tree or "") .. " talent")
            or (totals[name] > 1 and (name .. " " .. seen[name] .. "/" .. totals[name]) or name)
        timeline[#timeline + 1] = { level = L - early, name = label, raw = name, state = state }
        if i <= points then
            if name == "*" then wantAny = wantAny + 1 else want[name] = (want[name] or 0) + 1 end
        end
    end
    -- mark which due steps are satisfied, in order
    local used = {}
    local treeSpent = 0
    for _, tab in ipairs(t.tabs or {}) do if tab.name == b.tree then treeSpent = tab.spent or 0 end end
    local namedSpent = 0
    for name, n in pairs(want) do namedSpent = namedSpent + math.min(n, ranks[name] or 0) end
    local freeTree = math.max(0, treeSpent - namedSpent)
    local nextStep
    for _, s in ipairs(timeline) do
        if s.state == "due" then
            local raw = s.raw
            if raw == "*" then
                if freeTree > 0 then freeTree = freeTree - 1; s.state = "done" else s.state = "todo" end
            else
                used[raw] = (used[raw] or 0) + 1
                if detailed and (ranks[raw] or 0) >= used[raw] then s.state = "done"
                elseif not detailed then s.state = "unknown"
                else s.state = "todo" end
            end
            if s.state == "todo" and not nextStep then nextStep = s end
        end
    end
    -- points in talents the guide doesn't list up to this point (only when talent detail is readable)
    local offPlan = 0
    if detailed and not gaps then
        local guideNames = {}
        for _, step in ipairs(order) do if step[2] ~= "*" then guideNames[step[2]] = true end end
        local anySlack = wantAny
        for name, r in pairs(ranks) do
            local extra = r - (want[name] or 0)
            if extra > 0 then
                if not guideNames[name] and anySlack > 0 then
                    local use = math.min(extra, anySlack); anySlack = anySlack - use; extra = extra - use
                end
                offPlan = offPlan + math.max(0, extra)
            end
        end
    end
    -- what's next after the current points
    local upcoming = {}
    for _, s in ipairs(timeline) do if s.state == "later" and #upcoming < 3 then upcoming[#upcoming + 1] = s end end
    return { source = b.source, url = b.url, note = b.note, next = nextStep, upcoming = upcoming, offPlan = offPlan,
        detailed = detailed, gaps = gaps, early = early, unspent = t.unspent, timeline = timeline }
end

-- Several guides fit: a plan with only the coming steps they all agree on. unclear = the specs that fit; forks: the
-- guides part before the third coming step. No timeline (the app then shows no talent plan) and nothing to correct.
function T:Shared(snap, fits)
    local plans, open = {}, {}
    for i, s in ipairs(fits) do
        local p = self:Plan(snap, s)
        if not p then return nil end
        plans[i], open[i] = p, {}
        for _, step in ipairs(p.timeline) do
            if step.state == "todo" or step.state == "later" then open[i][#open[i] + 1] = step end
        end
    end
    local first = plans[1]
    local out = { source = first.source, url = first.url, unclear = fits, upcoming = {}, timeline = {}, offPlan = 0,
        detailed = first.detailed, gaps = false, early = first.early, unspent = first.unspent, forks = false }
    for _, p in ipairs(plans) do out.gaps = out.gaps or p.gaps end
    local names = {}
    for i = 2, #fits do names[#names + 1] = FC.Gear.SpecName(fits[i]) end
    out.source = first.source .. "; the " .. table.concat(names, " and ") .. (#names > 1 and " guides say" or " guide says") .. " the same"
    local n = 1
    while #out.upcoming < 3 do
        local a, same, label = open[1][n], true, nil
        for i = 2, #open do
            local b = open[i][n]
            if (a and a.raw) ~= (b and b.raw) or (a and a.state) ~= (b and b.state) then same = false break end
            if a and a.name ~= b.name then label = a.raw end -- the same talent, but the guides want a different number of ranks
        end
        if not same then out.forks = true break end
        if not a then break end
        local step = { level = a.level, name = label or a.name, raw = a.raw, state = a.state }
        if a.state == "later" then out.upcoming[#out.upcoming + 1] = step elseif not out.next then out.next = step end
        n = n + 1
    end
    return out
end
