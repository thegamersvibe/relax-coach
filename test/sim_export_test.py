#!/usr/bin/env python3
"""/relax export (and /relax sim): the RELAXSIM:2 export for the website: worn gear, talents, bags and the last bank read.
Real TOC modules, mocked client, synthetic data only.

The fixed inventory below is the addon test vector: the website's importer test pastes VECTOR verbatim
(wow-forever-hub src/lib/bis/sim/import/simImportRelax.test.ts), so a change to the format breaks both sides.
The Mage talent trees (names, tier, column) are the website's client talent table (1.60.1.71427) in tier/column order.
forever_talents.json is that table for all nine classes, written by the website's own code: per talent the name, row, column,
ranks in a level 60 build, highest rank and spell, and per class the talent field the website expects for that build.
The talent mock offers what the Forever client offers (Blizzard's 1.60.1.71619 interface code): C_SpecializationInfo and
C_Traits, no GetTalentInfo. It hands trees and talents out in reverse, so the export's own sort is what puts them in order.

The bank mock is the tab kind (Blizzard's Forever 1.60.1.71619 interface code): container -1 is the keyring, 5 the reagent
bag, character tabs 6-14, account tabs 15-23, and a tab has slots only while the bank is open. A mock can't prove when the
real client fills the tabs or in which order it sends its events."""
import ast
import json
from pathlib import Path
import time
import unittest
import lupa.lua51 as lupa

ROOT = Path(__file__).resolve().parents[1]
ADDON = ROOT / 'addon' / 'ForeverCoach'
TREE = ast.parse((ROOT / 'test' / 'harness.py').read_text())
MOCK = next(ast.literal_eval(n.value) for n in TREE.body
            if isinstance(n, ast.Assign) and any(isinstance(t, ast.Name) and t.id == 'MOCK' for t in n.targets))
SERIALIZE = next(ast.literal_eval(n.value) for n in TREE.body
                 if isinstance(n, ast.Assign) and any(isinstance(t, ast.Name) and t.id == 'SERIALIZE' for t in n.targets))

MAGE_TREES = r'''
SIMTREES = {
  { "Arcane", {
    { "Wand Specialization", 1, 1, 2, 2 },
    { "Improved Channeling", 1, 2, 3, 5 },
    { "Arcane Resilience", 1, 3, 0, 3 },
    { "Arcane Subtlety", 2, 1, 0, 2 },
    { "Magic Absorption", 2, 2, 2, 2 },
    { "Arcane Concentration", 2, 3, 5, 5 },
    { "Missile Barrage", 2, 4, 0, 2 },
    { "Arcane Geometry", 3, 1, 0, 2 },
    { "Arcane Impact", 3, 2, 0, 3 },
    { "Arcane Blast", 3, 4, 0, 1 },
    { "Arcane Shielding", 4, 1, 0, 2 },
    { "Improved Counterspell", 4, 2, 0, 2 },
    { "Arcane Meditation", 4, 3, 0, 3 },
    { "Arcane Wrath", 4, 4, 0, 1 },
    { "Presence of Mind", 5, 2, 0, 1 },
    { "Arcane Mind", 5, 3, 0, 5 },
    { "Arcane Instability", 6, 3, 0, 3 },
    { "Arcane Power", 7, 2, 0, 1 },
  } },
  { "Fire", {
    { "Incineration", 1, 2, 5, 5 },
    { "Accelerant", 1, 3, 0, 5 },
    { "Ignite", 2, 1, 5, 5 },
    { "Flame Throwing", 2, 2, 0, 2 },
    { "Impact", 2, 3, 0, 3 },
    { "Burning Soul", 3, 1, 2, 3 },
    { "Improved Flamestrike", 3, 2, 3, 3 },
    { "Pyroblast", 3, 3, 1, 1 },
    { "Improved Fire Blast", 3, 4, 2, 2 },
    { "Improved Scorch", 4, 1, 0, 3 },
    { "Improved Fire Ward", 4, 2, 0, 2 },
    { "Heating Up", 4, 3, 0, 1 },
    { "Master of Elements", 4, 4, 0, 3 },
    { "Critical Mass", 5, 2, 0, 3 },
    { "Blast Wave", 5, 3, 0, 1 },
    { "Fire Power", 6, 3, 0, 3 },
    { "Combustion", 7, 2, 0, 1 },
  } },
  { "Frost", {
    { "Frost Warding", 1, 1, 0, 2 },
    { "Improved Frostbolt", 1, 2, 5, 5 },
    { "Precision", 1, 3, 0, 3 },
    { "Ice Shards", 2, 1, 0, 5 },
    { "Frostbite", 2, 2, 0, 3 },
    { "Improved Frost Nova", 2, 3, 0, 2 },
    { "Permafrost", 2, 4, 0, 3 },
    { "Frost Channeling", 3, 1, 0, 3 },
    { "Improved Blizzard", 3, 2, 0, 3 },
    { "Ice Lance", 3, 3, 0, 1 },
    { "Arctic Reach", 4, 1, 0, 2 },
    { "Ice Block", 4, 2, 0, 1 },
    { "Shatter", 4, 4, 0, 3 },
    { "Improved Cone of Cold", 5, 1, 0, 3 },
    { "Cold Snap", 5, 2, 0, 1 },
    { "Fingers of Frost", 5, 3, 0, 2 },
    { "Winter's Chill", 6, 3, 0, 5 },
    { "Ice Barrier", 7, 2, 0, 1 },
  } },
}
'''

# Slot -> {itemID, enchantID, suffixID, gem1..gem4}. 4 is the shirt (carried, the site ignores it); 19 the tabard (not exported).
FIXED_GEAR = r'''
SIMGEAR = {
  [1] = { 10024, 1503 }, [2] = { 16335 }, [3] = { 16415, 929 }, [4] = { 45 }, [5] = { 16413, 1900 }, [6] = { 11662 },
  [7] = { 16414, 2543 }, [8] = { 22231, 2588 }, [9] = { 19595, 1888 }, [10] = { 14146 }, [11] = { 17045 }, [12] = { 17063 },
  [13] = { 17691 }, [14] = { 17744 }, [15] = { 16336, 0, 5 }, [16] = { 16890, 2504 }, [17] = { 11262 }, [18] = { 10766 },
  [19] = { 5976 },
}
'''

CLIENT = r'''
STATE.class, STATE.race, STATE.level = "MAGE", "Gnome", 60
function UnitRace() return "Gnome", STATE.race end
-- Talents: node id = 1000 * tree + 100 - k, so the client's ascending ids are the reverse of the wanted order. Positions
-- are the client's: 600 units between squares, the three trees next to each other, a few squares 10 units off.
SPECGROUP, CONFIGS, RANKS, NODES, HEADERS, STAGED, UNSPENT = 1, { [1] = 501 }, { [501] = {} }, {}, {}, false, 0
local LEFT = { 1020, 5020, 9080 }
function TALENTS(trees)
  NODES, HEADERS = {}, {}
  for tab, tree in ipairs(trees) do
    table.insert(HEADERS, 1, { groupID = 10 + tab, treeID = 77, skillLineID = 0, orderIndex = tab - 1, displayName = tree[1], icon = 1 })
    for k, t in ipairs(tree[2]) do
      local id = 1000 * tab + 100 - k
      local spell = 900000 + id
      SPELLNAMES[spell] = t[1]
      NODES[id] = { ID = id, posX = LEFT[tab] + (t[3] - 1) * 600, posY = 2130 + (t[2] - 1) * 600 - (k % 7 == 3 and 10 or 0),
        entryIDs = { 20000 + id }, groupIDs = { 30 + t[2], 10 + tab }, isVisible = true, maxRanks = t[5], spell = spell }
      RANKS[501][id] = t[4]
    end
  end
end
TALENTS(SIMTREES)
C_SpecializationInfo = {
  GetActiveSpecGroup = function() return SPECGROUP end,
  GetCombatConfigIDForSpecGroup = function(group) return CONFIGS[group] end,
}
C_Traits = {
  ConfigHasStagedChanges = function() return STAGED end,
  GetConfigInfo = function(config) if RANKS[config] then return { ID = config, treeIDs = { 77 } } end end,
  GetGroupDisplayInfoByTreeID = function(tree) assert(tree == 77); return HEADERS end,
  -- the points left to spend: the first currency, as in the client's talent window
  GetTreeCurrencyInfo = function(config, tree, exclude)
    assert(RANKS[config] and tree == 77 and type(exclude) == "boolean")
    return { { traitCurrencyID = 1, quantity = UNSPENT, spent = 0 }, { traitCurrencyID = 2, quantity = 99, spent = 0 } }
  end,
  GetTreeNodes = function(tree)
    assert(tree == 77)
    local ids = {}
    for id in pairs(NODES) do ids[#ids + 1] = id end
    table.sort(ids)
    return ids
  end,
  GetNodeInfo = function(config, id)
    local n = {}
    for k, v in pairs(NODES[id]) do n[k] = v end
    n.spell, n.ranksPurchased = nil, RANKS[config][id] or 0
    -- a rank from an item counts here, and is no talent point
    n.ranksIncreased = 1
    n.currentRank = n.ranksPurchased == SECRET and SECRET or n.ranksPurchased + 1
    n.activeRank = n.currentRank
    return n
  end,
  GetEntryInfo = function(config, entry) assert(RANKS[config]); return { definitionID = 30000 + entry, maxRanks = 5 } end,
  GetDefinitionInfo = function(def) local n = NODES[def - 50000]; return { spellID = n.spell, overrideName = n.name } end,
}
LINKLESS = {}
function GetInventoryItemID(_, slot)
  if UNREADABLE == slot then return SECRET end
  local g = SIMGEAR[slot]; return g and g[1] or nil
end
function GetInventoryItemLink(_, slot)
  local g = SIMGEAR[slot]
  if not g or LINKLESS[slot] or UNREADABLE == slot then return nil end
  local f = { g[1], g[2] or "", g[4] or "", g[5] or "", g[6] or "", g[7] or "", g[3] or "", "", "60", "", "", "", "" }
  for k = 1, #f do f[k] = tostring(f[k]) end
  return "|cff1eff00|Hitem:" .. table.concat(f, ":") .. "|h[Item " .. g[1] .. "]|h|r"
end
-- record what the copy box does with its edit box
local base = CreateFrame
function CreateFrame(kind, name, parent, template)
  local f = base(kind, name, parent, template)
  f.kind = kind
  f.HighlightText = function(self, a, b) self.highlighted = { a or 0, b or -1 } end
  f.SetFocus = function(self) self.focused = true end
  f.SetMaxLetters = function(self, n) self.maxLetters = n end
  if kind == "EditBox" then EDITBOXES[#EDITBOXES + 1] = f end
  return f
end
EDITBOXES = {}
-- bags and bank: CONT[container] = { slots, { [slot] = item fields } }; a bank tab answers only while BANKOPEN
CONT = {
  [0] = { 16, { [1] = { 12930 }, [2] = { 2589 }, [3] = { 22339 }, [16] = { 12930 } } },
  [1] = { 14, { [2] = { 22335, 2504 }, [5] = { 45 }, [6] = { 5976 }, [7] = { 4500 }, [8] = { 2515 }, [9] = { 2101 }, [14] = { 17045 } } },
  [-1] = { 32, { [1] = { 18403 } } },
  [5] = { 36, { [1] = { 18679 } } },
  [6] = { 98, { [1] = { 12930 }, [2] = { 2589 }, [98] = { 18397 } } },
  [7] = { 98, { [1] = { 18397 }, [40] = { 14558 } } },
  [15] = { 98, { [3] = { 13001, 0, 5 } } },
}
for id, loc in pairs({ [12930] = "INVTYPE_TRINKET", [22339] = "INVTYPE_FINGER", [17045] = "INVTYPE_FINGER", [22335] = "INVTYPE_2HWEAPON",
  [18403] = "INVTYPE_FINGER", [18679] = "INVTYPE_FINGER", [18397] = "INVTYPE_NECK", [14558] = "INVTYPE_NECK", [13001] = "INVTYPE_FINGER",
  [45] = "INVTYPE_BODY", [5976] = "INVTYPE_TABARD", [4500] = "INVTYPE_BAG", [2515] = "INVTYPE_AMMO", [2101] = "INVTYPE_QUIVER",
  [2589] = "" }) do LOCS[id] = loc end
BANKOPEN, CHARTABS, ACCTABS, ACCVIEW = false, { 6, 7 }, { 15 }, true
LATE, SLOTREADS, REQUESTS = {}, {}, {}
Enum = { BankType = { Character = 0, Guild = 1, Account = 2 } }
C_Bank = {
  CanViewBank = function(kind) if kind == 2 then return BANKOPEN and ACCVIEW end; return BANKOPEN end,
  FetchPurchasedBankTabIDs = function(kind) return kind == 2 and ACCTABS or CHARTABS end,
}
local function cont(bag) if bag >= 6 and not BANKOPEN then return nil end; return CONT[bag] end
C_Container.GetContainerNumSlots = function(bag) SLOTREADS[bag] = (SLOTREADS[bag] or 0) + 1; local c = cont(bag); return c and c[1] or 0 end
C_Container.GetContainerItemID = function(bag, slot) local c = cont(bag); local g = c and c[2][slot]; return g and g[1] or nil end
C_Container.GetContainerItemLink = function(bag, slot)
  local c = cont(bag); local g = c and c[2][slot]
  if not g or LATE[g[1]] then return nil end
  local f = { g[1], g[2] or "", g[4] or "", g[5] or "", g[6] or "", g[7] or "", g[3] or "", "", "60", "", "", "", "" }
  for k = 1, #f do f[k] = tostring(f[k]) end
  return "|cff1eff00|Hitem:" .. table.concat(f, ":") .. "|h[Item " .. g[1] .. "]|h|r"
end
C_Item.RequestLoadItemDataByID = function(id) REQUESTS[id] = (REQUESTS[id] or 0) + 1 end
CLOCK = 1766440000
function time() return CLOCK end
function date(fmt, at) return DATEFMT and DATEFMT(fmt, at) or ("22 Dec 21:46<" .. at .. ">") end
-- timers wait until RUN(), as in the client (a burst of events before it is one read)
TIMERS = {}
C_Timer.After = function(sec, fn) TIMERS[#TIMERS + 1] = fn; LASTWAIT = sec end
function RUN() local due = TIMERS; TIMERS = {}; for _, fn in ipairs(due) do fn() end; return #due end
function OPENBANK() BANKOPEN = true; FIRE("BANKFRAME_OPENED") end
function CLOSEBANK() BANKOPEN = false; FIRE("BANKFRAME_CLOSED") end
-- a tab whose slots are known and whose contents have not arrived: every slot looks empty
function EMPTYTAB(...) for _, bag in ipairs({ ... }) do CONT[bag] = { CONT[bag][1], {} } end end
'''

# The first request fails. The second makes the link available straight away.
RETRY_LOAD = r'''
local request = C_Item.RequestLoadItemDataByID
C_Item.RequestLoadItemDataByID = function(id)
  request(id)
  if REQUESTS[id] == 2 then LATE[id] = nil end
  FIRE("ITEM_DATA_LOAD_RESULT", id, not LATE[id])
end
'''

# For tests about seconds: from here on every timer fires at its own time, as WAIT(seconds) passes.
TIMED = r'''
NOW, DUE = 0, {}
C_Timer.After = function(sec, fn) DUE[#DUE + 1] = { NOW + sec, fn } end
function WAIT(sec)
  local stop = NOW + sec
  while true do
    local k
    for i, t in ipairs(DUE) do if t[1] <= stop and (not k or t[1] < DUE[k][1]) then k = i end end
    if not k then break end
    local t = table.remove(DUE, k)
    NOW = t[1]
    t[2]()
  end
  NOW = stop
end
'''

# The exact export of the fixed inventory above. Pasted verbatim into the website's importer test.
VECTOR = ('RELAXSIM:2:MAGE:Gnome:60:'
          '230025000000000000-50500231200000000-050000000000000000.afa15e:'
          '10024,1503;16335;16415,929;45;16413,1900;11662;16414,2543;22231,2588;19595,1888;14146;17045;17063;'
          '17691;17744;16336,0,5;16890,2504;11262;10766:'
          '12930;22339;22335,2504;17045:'
          '1766440000.12930;18397;14558;13001,0,5:97d161')

MAGE_FIELD = VECTOR.split(':')[5]
NOT_READ = 'Bank: not read yet. Open your bank once, then run this again.'
TALENT_TABLE = json.loads((ROOT / 'test' / 'forever_talents.json').read_text(encoding='utf-8'))


def check_hash(text):
    """Independent copy of the format's check value: h = (h * 31 + byte) mod 16777213 over the UTF-8 bytes, 6 hex digits."""
    h = 0
    for b in text.encode('utf-8'):
        h = (h * 31 + b) % 16777213
    return '%06x' % h


def client(setup=''):
    lua = lupa.LuaRuntime(unpack_returned_tuples=True)
    lua.execute(MOCK)
    lua.execute(MAGE_TREES)
    lua.execute(FIXED_GEAR)
    lua.execute(CLIENT)
    lua.execute(setup)
    ns = lua.table()
    for entry in (ADDON / 'ForeverCoach.toc').read_text().splitlines():
        if entry.strip().endswith('.lua') and not entry.startswith('#'):
            lua.execute('return function(...) ' + (ADDON / entry.strip()).read_text() + '\nend')('ForeverCoach', ns)
    g = lua.globals()
    g.FIRE('ADDON_LOADED', 'ForeverCoach')
    g.FIRE('PLAYER_LOGIN')
    return lua, g, ns


def bank_read(g):
    """The player opens the bank, the bundled read and the second look run, the bank is closed."""
    g.OPENBANK()
    g.RUN()
    g.RUN()
    g.CLOSEBANK()


def short_visit(g):
    """The bank is closed after half a second: one read, no second look."""
    g.OPENBANK()
    g.RUN()
    g.CLOSEBANK()
    g.RUN()


def open_bank(setup=''):
    """A client whose bank was read in full on an earlier visit and is open again, with nothing left to look at."""
    lua, g, ns = client(setup)
    g.RUN()
    lua.execute(TIMED)
    for _ in range(2):
        g.CLOCK = g.CLOCK + 60
        g.CLOSEBANK()
        g.OPENBANK()
        g.WAIT(10)
    return lua, g, ns


def change_and_close(lua, g, change, sec):
    """One change in the open bank, which is closed that many seconds later."""
    lua.execute('CLOCK = CLOCK + 60; ' + change)
    g.FIRE('PLAYERBANKSLOTS_CHANGED')
    g.FIRE('BAG_UPDATE_DELAYED')
    g.WAIT(sec)
    g.CLOSEBANK()
    g.WAIT(10)


def bank_at(ns):
    """The time of the saved bank read, as the export gives it."""
    return ns.SimExport.Bank(ns.SimExport)[0]


def bank_line(ns):
    return ns.SimExport.BankLine(ns.SimExport)


def box(g, ns):
    """The text above the copy box."""
    g.SlashCmdList.RELAXCOACH('export')
    return ns.SimExport.frame.sub.GetText(ns.SimExport.frame.sub)


def build(ns):
    text, err = ns.SimExport.Build(ns.SimExport)
    assert text, err
    return text


def fields(text):
    """The export's bags and bank fields."""
    part = text.split(':')
    assert len(part) == 10, text
    return part[7], part[8]


def saved_char(bank):
    """A save whose character has this bank field (Lua text)."""
    return f'ForeverCoachDB = {{ schema = 1, chars = {{ ["Testwarrior-TestRealm"] = {{ sessions = {{}}, bank = {bank} }} }} }}'


def talents(ns):
    return build(ns).split(':')[5]


def class_trees(cls):
    """Lua that gives the client this class's trees and build from the website's table."""
    trees = ', '.join('{ %s, { %s } }' % (json.dumps(t['name']), ', '.join(
        '{ %s, %d, %d, %d, %d }' % (json.dumps(name), row + 1, col + 1, rank, most) for name, row, col, rank, most, _ in t['talents']))
        for t in TALENT_TABLE[cls]['trees'])
    return f'RANKS[501] = {{}}; TALENTS({{ {trees} }})'


def last_chat(g):
    return g.CHAT[len(g.CHAT)] if len(g.CHAT) else ''


class SimExportTests(unittest.TestCase):
    def test_vector_is_self_consistent(self):
        body, _, tail = VECTOR.rpartition(':')
        self.assertEqual(check_hash(body), tail, 'the vector carries its own check value')
        names = '/'.join('|'.join(n for n in tree) for tree in [
            ['Wand Specialization', 'Improved Channeling', 'Arcane Resilience', 'Arcane Subtlety', 'Magic Absorption',
             'Arcane Concentration', 'Missile Barrage', 'Arcane Geometry', 'Arcane Impact', 'Arcane Blast', 'Arcane Shielding',
             'Improved Counterspell', 'Arcane Meditation', 'Arcane Wrath', 'Presence of Mind', 'Arcane Mind',
             'Arcane Instability', 'Arcane Power'],
            ['Incineration', 'Accelerant', 'Ignite', 'Flame Throwing', 'Impact', 'Burning Soul', 'Improved Flamestrike',
             'Pyroblast', 'Improved Fire Blast', 'Improved Scorch', 'Improved Fire Ward', 'Heating Up', 'Master of Elements',
             'Critical Mass', 'Blast Wave', 'Fire Power', 'Combustion'],
            ['Frost Warding', 'Improved Frostbolt', 'Precision', 'Ice Shards', 'Frostbite', 'Improved Frost Nova', 'Permafrost',
             'Frost Channeling', 'Improved Blizzard', 'Ice Lance', 'Arctic Reach', 'Ice Block', 'Shatter',
             'Improved Cone of Cold', 'Cold Snap', 'Fingers of Frost', "Winter's Chill", 'Ice Barrier']])
        self.assertIn('.' + check_hash(names) + ':', VECTOR, 'talent fingerprint = check value of the names in tier/column order')

    def test_fixed_inventory_encodes_to_the_vector(self):
        _, g, ns = client()
        bank_read(g)
        text, err = ns.SimExport.Build(ns.SimExport)
        self.assertIsNone(err)
        self.assertEqual(text, VECTOR)
        self.assertLess(len(text), 2048)

    def test_slash_relax_sim_opens_the_copy_box_selected(self):
        _, g, ns = client()
        bank_read(g)
        self.assertEqual(g.SLASH_RELAXCOACH1, '/relax')
        g.SlashCmdList.RELAXCOACH('  SIM ')
        f = ns.SimExport.frame
        self.assertTrue(f is not None and f.IsShown(f), '/relax sim shows the copy box')
        eb = f.edit
        self.assertEqual(eb.GetText(eb), VECTOR)
        self.assertEqual(tuple(eb.highlighted.values()), (0, -1), 'whole text selected on open')
        self.assertTrue(eb.focused, 'edit box focused so Ctrl+C copies at once')
        self.assertEqual(eb.maxLetters, 0, 'no length cap on the edit box')
        self.assertIn('ForeverCoachSimFrame', list(g.UISpecialFrames.values()), 'Escape closes it')
        # an edit in the box is undone and the text re-selected
        eb.SetText(eb, 'oops')
        eb.scripts.OnTextChanged(eb, True)
        self.assertEqual(eb.GetText(eb), VECTOR)
        eb.highlighted = None
        eb.scripts.OnEscapePressed(eb)
        self.assertFalse(f.IsShown(f))
        # /coach sim is the same command; /coach still toggles the window
        g.SlashCmdList.FOREVERCOACH('sim')
        self.assertTrue(f.IsShown(f))
        self.assertEqual(tuple(eb.highlighted.values()), (0, -1), 're-opening re-selects')
        self.assertEqual(g.SLASH_FOREVERCOACH1, '/coach')

    def test_relax_without_sim_prints_usage(self):
        _, g, ns = client()
        g.SlashCmdList.RELAXCOACH('')
        self.assertIn('/relax export', last_chat(g))
        self.assertIsNone(ns.SimExport.frame)
        g.SlashCmdList.FOREVERCOACH('help')
        self.assertIn('/relax export', last_chat(g))

    def test_empty_slots_and_an_unreadable_slot(self):
        _, g, ns = client('SIMGEAR[4] = nil; SIMGEAR[17] = nil; SIMGEAR[18] = nil; UNREADABLE = 2')
        text, err = ns.SimExport.Build(ns.SimExport)
        self.assertIsNone(err)
        gear = text.split(':')[6].split(';')
        self.assertEqual(len(gear), 18)
        self.assertEqual(gear[1], '?', 'a slot the client hides is "?", not empty')
        self.assertEqual((gear[3], gear[16], gear[17]), ('', '', ''), 'empty slots are empty fields')
        body, _, tail = text.rpartition(':')
        self.assertEqual(check_hash(body), tail)

    def test_gems_and_negative_suffix(self):
        _, g, ns = client('SIMGEAR[1] = { 10024, 1503, -7, 0, 2, 0, 3 }')
        text, _ = ns.SimExport.Build(ns.SimExport)
        self.assertEqual(text.split(':')[6].split(';')[0], '10024,1503,-7,0,2,0,3', 'gems kept in place, trailing zero fields dropped')

    def test_item_link_still_loading_does_not_open_a_partial_export(self):
        _, g, ns = client('LINKLESS[5] = true')
        text, err = ns.SimExport.Build(ns.SimExport)
        self.assertIsNone(text)
        self.assertIn('loading', err)
        g.SlashCmdList.RELAXCOACH('sim')
        self.assertIsNone(ns.SimExport.frame, 'no box with an export that would lose an enchant')
        self.assertIn('loading', last_chat(g))

    def test_failed_export_hides_the_old_gear(self):
        lua, g, ns = client()
        g.SlashCmdList.RELAXCOACH('export')
        f = ns.SimExport.frame
        self.assertTrue(f.IsShown(f))
        self.assertEqual(f.edit.GetText(f.edit).split(':')[6].split(';')[10], '17045')
        lua.execute('SIMGEAR[11] = { 18403 }; LATE[22339] = true')
        g.SlashCmdList.RELAXCOACH('export')
        self.assertIn('still loading for 1 bag item', last_chat(g))
        self.assertFalse(f.IsShown(f), 'the previous ring must not be ready to copy')
        g.LATE[22339] = None
        g.SlashCmdList.RELAXCOACH('export')
        self.assertTrue(f.IsShown(f))
        self.assertEqual(f.edit.GetText(f.edit).split(':')[6].split(';')[10], '18403')

    def test_tokens_are_plain(self):
        _, g, ns = client('STATE.race = "Night Elf|r:x"; STATE.class = "ma:ge"')
        text, _ = ns.SimExport.Build(ns.SimExport)
        self.assertTrue(text.startswith('RELAXSIM:2:MAGE:NightElfrx:60:'), text[:40])

    def test_worn_gear_alone_stays_under_two_kilobytes(self):
        big = '; '.join(f'[{s}] = {{ 2147483647, 2147483647, -2147483647, 2147483647, 2147483647, 2147483647, 2147483647 }}' for s in range(1, 20))
        _, g, ns = client('CONT = {}; SIMGEAR = {' + big.replace('; ', ', ') + '}')
        text, _ = ns.SimExport.Build(ns.SimExport)
        self.assertLess(len(text), 2048, len(text))

    # ---- talents ------------------------------------------------------------------------------------------------

    def unread(self, setup, why):
        """No talents, one line that says why, and the rest of the export unchanged."""
        with self.subTest(setup=setup):
            _, g, ns = client(setup)
            bank_read(g)
            self.assertEqual(box(g, ns), f'Bank: read 22 Dec 21:46<1766440000>\nTalents could not be read ({why})')
            text = ns.SimExport.frame.edit.GetText(ns.SimExport.frame.edit)
            body, _, tail = text.rpartition(':')
            self.assertEqual(body, VECTOR.rpartition(':')[0].replace(MAGE_FIELD, ''))
            self.assertEqual(check_hash(body), tail)

    def test_every_class_gives_the_talent_field_the_website_expects(self):
        self.assertEqual(len(TALENT_TABLE), 9)
        for cls, c in TALENT_TABLE.items():
            with self.subTest(cls=cls):
                _, g, ns = client(f'STATE.class = "{cls}"; {class_trees(cls)}')
                self.assertEqual(talents(ns), c['field'])
                self.assertEqual(box(g, ns), NOT_READ, 'nothing to say about the talents')

    def test_the_second_talent_group_is_exported_when_it_is_active(self):
        second = 'CONFIGS[2] = 502; RANKS[502] = { [3099] = 2, [3098] = 5 }'
        _, _, ns = client(second + '; SPECGROUP = 2')
        self.assertEqual(talents(ns), '000000000000000000-00000000000000000-250000000000000000.afa15e')
        _, _, ns = client(second)
        self.assertEqual(talents(ns), MAGE_FIELD)

    def test_no_points_spent_is_a_row_of_zeros(self):
        _, g, ns = client('RANKS[501] = {}')
        self.assertEqual(talents(ns), '000000000000000000-00000000000000000-000000000000000000.afa15e')
        self.assertEqual(box(g, ns), NOT_READ)

    def test_ranks_are_the_points_the_player_spent(self):
        # the mock adds one rank from an item to every talent's current rank
        for rank in range(6):
            _, _, ns = client(f'RANKS[501][1098] = {rank}')
            self.assertEqual(talents(ns)[1], str(rank))

    def test_trees_go_left_to_right_whatever_the_header_order(self):
        _, _, ns = client('HEADERS = { HEADERS[2], HEADERS[1], HEADERS[3] }; for i, h in ipairs(HEADERS) do h.orderIndex = i end')
        self.assertEqual(talents(ns), MAGE_FIELD)

    def test_an_override_name_is_the_talent_name(self):
        _, _, ns = client('NODES[1099].name = "Wand Specialization"; SPELLNAMES[901099] = "Another name"')
        self.assertEqual(talents(ns), MAGE_FIELD)
        _, _, ns = client('NODES[1099].name = ""')
        self.assertEqual(talents(ns), MAGE_FIELD, 'an empty override is none')

    def test_a_hidden_talent_of_a_tree_counts_and_one_outside_does_not(self):
        _, _, ns = client('NODES[1099].isVisible = false')
        self.assertEqual(talents(ns), MAGE_FIELD, 'the website lists every talent of a tree')
        extra = 'NODES[4000] = { ID = 4000, posX = 0, posY = 0, entryIDs = {}, groupIDs = { 99 }, isVisible = %s }'
        _, _, ns = client(extra % 'false')
        self.assertEqual(talents(ns), MAGE_FIELD)
        self.unread(extra % 'true', 'a talent is in no tree')

    def test_talents_that_cannot_be_read_say_why(self):
        self.unread('CONFIGS = {}', 'no talent setup')
        self.unread('SPECGROUP = nil', 'no active talent group')
        self.unread('RANKS = {}', 'no talent setup')
        self.unread('C_Traits.GetConfigInfo = function() return { treeIDs = {} } end', 'no talent tree')
        self.unread('STAGED = true', 'talent changes not applied yet')
        self.unread('HEADERS = { HEADERS[2] }; for id in pairs(NODES) do if id < 2000 or id > 3000 then NODES[id] = nil end end',
                    'unknown talent layout')
        self.unread('NODES[1099].groupIDs = { 11, 12 }', 'a talent is in two trees')
        # 30 units off a square is still that square, as on the website; more is not
        for axis in ('posX', 'posY'):
            _, _, ns = client(f'NODES[2090].{axis} = NODES[2090].{axis} + 30')
            self.assertEqual(talents(ns), MAGE_FIELD)
            self.unread(f'NODES[2090].{axis} = NODES[2090].{axis} + 40', 'unknown talent layout')
        self.unread('for id, n in pairs(NODES) do if id > 3000 then n.groupIDs, n.isVisible = {}, false end end', 'unknown talent layout')
        self.unread('NODES[1099].posX = NODES[1098].posX', 'unknown talent layout')
        self.unread('NODES[1099].entryIDs = { 21099, 21098 }', 'unknown talent layout')
        self.unread('NODES[1099].entryIDs = {}', 'unknown talent layout')
        self.unread('SPELLNAMES[901099] = nil', 'a talent has no name')
        self.unread('SPELLNAMES[901099] = ""', 'a talent has no name')
        for rank in ('10', '-1', '1.5'):
            self.unread(f'RANKS[501][1099] = {rank}', 'a talent rank is wrong')

    def test_a_missing_or_failing_function_is_named(self):
        self.unread('C_Traits, C_SpecializationInfo = nil, nil', 'GetActiveSpecGroup is missing')
        for space, names in [('C_SpecializationInfo', ['GetActiveSpecGroup', 'GetCombatConfigIDForSpecGroup']),
                             ('C_Traits', ['ConfigHasStagedChanges', 'GetConfigInfo', 'GetGroupDisplayInfoByTreeID', 'GetTreeNodes',
                                           'GetNodeInfo', 'GetEntryInfo', 'GetDefinitionInfo'])]:
            for name in names:
                self.unread(f'{space}.{name} = nil', f'{name} is missing')
                self.unread(f'{space}.{name} = function() error("x") end', f'{name} failed')

    def test_a_value_the_game_hides_is_never_used(self):
        hidden = 'the game hides them'
        for name in ['GetActiveSpecGroup', 'GetCombatConfigIDForSpecGroup']:
            self.unread(f'C_SpecializationInfo.{name} = function() return SECRET end', hidden)
        for name in ['ConfigHasStagedChanges', 'GetConfigInfo', 'GetGroupDisplayInfoByTreeID', 'GetTreeNodes', 'GetNodeInfo',
                     'GetEntryInfo', 'GetDefinitionInfo']:
            self.unread(f'C_Traits.{name} = function() return SECRET end', hidden)
        self.unread('RANKS[501][1099] = SECRET', hidden)
        for field in ['posX', 'posY', 'entryIDs', 'groupIDs', 'name', 'spell']:
            self.unread(f'NODES[1099].{field} = SECRET', hidden)
        self.unread('NODES[1099].groupIDs = { 99 }; NODES[1099].isVisible = SECRET', hidden)
        self.unread('NODES[1099].groupIDs = { SECRET, 11 }', hidden)
        self.unread('NODES[1099].entryIDs = { SECRET }', hidden)
        self.unread('C_Spell.GetSpellInfo = function() return SECRET end', 'a talent has no name')
        self.unread('HEADERS[1].groupID = SECRET', hidden)
        self.unread('C_Traits.GetTreeNodes = function() return { SECRET } end', hidden)
        self.unread('C_Traits.GetConfigInfo = function() return { treeIDs = { SECRET } } end', hidden)
        self.unread('C_Traits.GetEntryInfo = function() return { definitionID = SECRET } end', hidden)

    def test_a_third_line_gets_its_own_room(self):
        lua, _, ns = client('CONFIGS = {}; LOCS[22339] = nil')
        # the shared mock keeps no sizes: record the last size and corner of the window and its scroll frame
        ns.SimExport.Frame(ns.SimExport)
        spy = lua.eval("""function(f)
          f.SetSize = function(_, w, h) f.size = w .. "x" .. h end
          f.scroll.SetPoint = function(_, corner, x, y) f.corner = corner .. " " .. x .. " " .. y end
        end""")
        f = ns.SimExport.frame
        spy(f)
        ns.SimExport.Show(ns.SimExport)
        self.assertEqual((f.size, f.corner), ('480x216', 'TOPLEFT 12 -78'))
        lua.execute('CONFIGS = { 501 }')
        ns.SimExport.Show(ns.SimExport)
        self.assertEqual((f.size, f.corner), ('480x202', 'TOPLEFT 12 -64'))

    def test_the_talent_line_joins_the_other_lines_and_goes_away(self):
        lua, g, ns = client('CONFIGS = {}; LOCS[22339] = nil')
        left_out = NOT_READ + '\n1 bag item could not be read and is left out.'
        self.assertEqual(box(g, ns), left_out + '\nTalents could not be read (no talent setup)')
        lua.execute('CONFIGS = { 501 }')
        self.assertEqual(box(g, ns), left_out)
        self.assertEqual(talents(ns), MAGE_FIELD)

    # ---- bags and bank ------------------------------------------------------------------------------------------

    def test_relax_export_opens_the_same_box_with_the_bank_line(self):
        _, g, ns = client()
        g.SlashCmdList.RELAXCOACH(' Export ')
        f = ns.SimExport.frame
        self.assertTrue(f is not None and f.IsShown(f))
        self.assertEqual(f.title.GetText(f.title), 'Relax Coach: export for the website')
        self.assertEqual(f.sub.GetText(f.sub), 'Bank: not read yet. Open your bank once, then run this again.')
        self.assertEqual(fields(f.edit.GetText(f.edit)), ('12930;22339;22335,2504;17045', '-'), 'works with no bank read')
        bank_read(g)
        g.SlashCmdList.FOREVERCOACH('export')
        self.assertEqual(f.sub.GetText(f.sub), 'Bank: read 22 Dec 21:46<1766440000>')
        self.assertEqual(f.edit.GetText(f.edit), VECTOR)

    def test_bank_line_date_has_no_leading_zero(self):
        _, g, ns = client('DATEFMT = function(fmt) assert(fmt == "%d %b %H:%M"); return "02 Jan 09:05" end')
        bank_read(g)
        self.assertEqual(ns.SimExport.BankLine(ns.SimExport), 'Bank: read 2 Jan 09:05')

    def test_keyring_and_reagent_bag_are_never_read(self):
        _, g, ns = client()
        bank_read(g)
        text = build(ns)
        self.assertNotIn('18403', text, 'container -1 is the keyring')
        self.assertNotIn('18679', text, 'container 5 is the reagent bag')
        self.assertIsNone(g.SLOTREADS[-1])

    def test_tab_ids_come_from_the_client(self):
        _, g, ns = client('CHARTABS = { 41 }; ACCTABS = {}; CONT[41] = CONT[7]')
        bank_read(g)
        self.assertEqual(fields(build(ns))[1], '1766440000.18397;14558')

    def test_account_tabs_only_when_viewable(self):
        _, g, ns = client('ACCVIEW = false')
        bank_read(g)
        self.assertEqual(fields(build(ns))[1], '1766440000.12930;18397;14558')
        self.assertIsNone(g.SLOTREADS[15])

    def test_the_box_says_when_only_the_account_bank_was_read(self):
        _, g, ns = client('C_Bank.CanViewBank = function(kind) return BANKOPEN and kind == 2 end')
        bank_read(g)
        self.assertEqual(box(g, ns), 'Bank: left out, only the account bank was read. Open your bank for 5 seconds.')
        self.assertEqual(fields(ns.SimExport.text)[1], '-', 'the format has no bank without the character bank')

    def test_the_box_says_when_the_account_bank_was_not_read(self):
        lua, g, ns = client('LATE[13001] = true')
        g.OPENBANK()
        while g.RUN():
            pass
        g.CLOSEBANK()
        line = 'Bank: read 22 Dec 21:46<1766440000> (account bank not read)'
        self.assertEqual(box(g, ns), line)
        self.assertEqual(fields(ns.SimExport.text)[1], '1766440000.12930;18397;14558')
        saved = lua.eval(SERIALIZE)(g.ForeverCoachDB)
        _, g2, ns2 = client(saved)
        self.assertEqual(box(g2, ns2), line, 'after a reload too')
        bank_read(g2)
        self.assertEqual(box(g2, ns2), 'Bank: read 22 Dec 21:46<1766440000>')
        self.assertEqual(ns2.SimExport.text, VECTOR)
        # no account tab, or no account bank at this banker: nothing is missing
        for setup in ('ACCTABS = {}', 'ACCVIEW = false'):
            _, g, ns = client(setup)
            bank_read(g)
            self.assertEqual(box(g, ns), 'Bank: read 22 Dec 21:46<1766440000>', setup)

    def test_an_account_only_bank_keeps_the_characters_snapshot(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; C_Bank.CanViewBank = function(kind) return kind == 2 end')
        bank_read(g)
        self.assertEqual(build(ns), VECTOR)

    def test_shirts_tabards_ammo_bags_and_quivers_are_left_out(self):
        _, g, ns = client('for i, id in ipairs({ 45, 5976, 4500, 2515, 2101, 2589 }) do CONT[6][2][10 + i] = { id } end')
        bank_read(g)
        self.assertEqual(fields(build(ns)), fields(VECTOR))

    def test_every_gear_slot_type_is_kept(self):
        locs = ('HEAD NECK SHOULDER CLOAK CHEST ROBE WRIST HAND WAIST LEGS FEET FINGER TRINKET WEAPON 2HWEAPON WEAPONMAINHAND '
                'WEAPONOFFHAND HOLDABLE SHIELD RANGED RANGEDRIGHT THROWN RELIC').split()
        _, g, ns = client('CONT = { [0] = { 30, {} } }; ' + ' '.join(
            f'CONT[0][2][{i + 1}] = {{ {900 + i} }}; LOCS[{900 + i}] = "INVTYPE_{loc}";' for i, loc in enumerate(locs)))
        self.assertEqual(fields(build(ns))[0], ';'.join(str(900 + i) for i in range(len(locs))))

    def test_a_burst_of_events_is_one_read(self):
        lua, g, ns = client()
        g.OPENBANK()
        for e in ['BANK_TABS_CHANGED', 'PLAYERBANKSLOTS_CHANGED', 'BAG_UPDATE_DELAYED'] * 20:
            g.FIRE(e)
        self.assertIsNone(g.SLOTREADS[6], 'nothing is read inside the events')
        g.RUN()
        self.assertEqual(g.SLOTREADS[6], 1)
        g.RUN()
        self.assertEqual(g.SLOTREADS[6], 2, 'the second look of a first visit')
        self.assertEqual(g.RUN(), 0, 'then nothing is waiting')
        # a later change while open is read again
        lua.execute('CLOCK = CLOCK + 5; CONT[7][2] = {}')
        g.FIRE('BAG_UPDATE_DELAYED')
        for _ in range(4):
            g.RUN()
            self.assertEqual(build(ns), VECTOR, 'tab 7 is blank and 14558 is not carried')
        g.RUN()
        self.assertEqual(fields(build(ns))[1], '1766440005.12930;18397;13001,0,5')

    def test_events_with_the_bank_closed_read_nothing(self):
        _, g, ns = client()
        for e in ['BANK_TABS_CHANGED', 'PLAYERBANKSLOTS_CHANGED', 'BAG_UPDATE_DELAYED', 'BANKFRAME_CLOSED']:
            g.FIRE(e)
        g.RUN()
        self.assertIsNone(g.SLOTREADS[6])
        self.assertIsNone(ns.Char(ns).bank)

    def test_closing_before_the_read_keeps_the_old_snapshot(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; CONT[6][2], CONT[7][2], CONT[15][2] = {}, {}, {}')
        g.OPENBANK()
        g.CLOSEBANK()
        g.BANKOPEN = True  # the slots still answer, but the bank window is closed
        g.RUN()
        self.assertEqual(build(ns), VECTOR)

    def test_late_links_wait_and_a_bounded_timer_reads_again(self):
        lua, g, ns = client()
        bank_read(g)
        while g.RUN():
            pass
        lua.execute('CLOCK = CLOCK + 60; LATE[14558] = true; CONT[6][2][5] = { 22339 }')
        g.OPENBANK()
        g.RUN()
        self.assertEqual(bank_at(ns), 1766440000, 'a link that has not loaded keeps the old snapshot')
        self.assertEqual(g.REQUESTS[14558], 1)
        g.LATE[14558] = None
        self.assertEqual(g.RUN(), 1, 'one timer is waiting')
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;22339;18397;14558;13001,0,5')
        # never loading: the timer gives up, the snapshot stays
        g.LATE[14558] = True
        g.CLOSEBANK()
        g.OPENBANK()
        n = 0
        while g.RUN() and n < 100:
            n += 1
        self.assertLess(n, 20, 'the timer is bounded')
        self.assertEqual(bank_at(ns), 1766440060)
        self.assertEqual(g.REQUESTS[14558], 2, 'asked for once per visit, not once per timer')
        # ... until the next event
        g.LATE[14558] = None
        g.CLOCK = g.CLOCK + 60
        g.FIRE('PLAYERBANKSLOTS_CHANGED')
        g.RUN()
        self.assertEqual(bank_at(ns), 1766440120)

    def test_a_bad_read_keeps_the_old_snapshot(self):
        for bad in ['CHARTABS = {}; ACCTABS = {}', 'CONT[6][1], CONT[7][1], CONT[15][1] = 0, 0, 0', 'CONT[7][1] = 0',
                    'C_Bank.FetchPurchasedBankTabIDs = function() return SECRET end',
                    'C_Bank.FetchPurchasedBankTabIDs = function() error("x") end',
                    'C_Container.GetContainerNumSlots = function() return SECRET end',
                    'C_Container.GetContainerItemLink = function() return SECRET end',
                    'time = function() return SECRET end']:
            lua, g, ns = client()
            bank_read(g)
            lua.execute('CLOCK = CLOCK + 60; ' + bad)
            bank_read(g)
            at, items = ns.SimExport.Bank(ns.SimExport)[:2]
            self.assertEqual((at, len(items)), (1766440000, 4), bad)
            self.assertIsNone(ns.Char(ns).lastError, bad)

    def test_real_slots_with_no_gear_are_an_empty_bank(self):
        _, g, ns = client('CONT[6][2], CONT[7][2], CONT[15][2] = { [1] = { 2589 } }, {}, {}')
        bank_read(g)
        self.assertEqual(fields(build(ns))[1], '1766440000.')

    def test_a_client_without_the_bank_api(self):
        for gone in ['C_Bank = nil', 'C_Bank = {}', 'Enum = nil', 'Enum.BankType = nil', 'C_Container = nil']:
            _, g, ns = client(gone)
            bank_read(g)
            self.assertEqual(fields(build(ns))[1], '-', gone)
            self.assertIsNone(ns.Char(ns).lastError, gone)

    def test_each_character_has_its_own_bank(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('function UnitName() return "Testother" end')
        self.assertEqual(fields(build(ns))[1], '-', 'another character starts with no bank read')
        lua.execute('CLOCK = CLOCK + 60; CONT[6][2] = {}')
        bank_read(g)
        self.assertEqual(fields(build(ns))[1], '1766440060.18397;14558;13001,0,5')
        lua.execute('function UnitName() return "Testwarrior" end')
        self.assertEqual(build(ns), VECTOR)

    def test_a_broken_save_is_no_bank_read(self):
        for bad in ['true', '"x"', '{}', '{ at = 5 }', '{ at = "1766440000", items = {} }', '{ at = -1, items = {} }',
                    '{ at = 0, items = {} }', '{ at = 1.5, items = {} }', '{ at = 0/0, items = {} }',
                    '{ at = math.huge, items = {} }', '{ at = 1766440000, items = "x" }']:
            _, g, ns = client(saved_char(f'{{ char = {bad} }}'))
            self.assertEqual(fields(build(ns))[1], '-', bad)
            self.assertIn('not read yet', ns.SimExport.BankLine(ns.SimExport), bad)
            bank_read(g)
            self.assertEqual(build(ns), VECTOR, 'the next read repairs it: ' + bad)

    def test_junk_items_in_a_save_are_ignored(self):
        _, g, ns = client(saved_char(
            '{ char = { at = 1766440000, items = { "12930", "x", "1:2", "", "0", "-5", "1,2,3,4,5,6,7,8", "18397,,1", 7, true, {}, "12930", '
            '"13001,0,5", "99999999999999", ["k"] = "14558" } } }'))
        self.assertEqual(fields(build(ns))[1], '1766440000.12930;13001,0,5')

    def test_next_export_retries_a_failed_bag_item(self):
        _, g, ns = client(TIMED + RETRY_LOAD + 'LATE[22339] = true')
        g.SlashCmdList.RELAXCOACH('export')
        self.assertEqual(g.REQUESTS[22339], 1)
        self.assertIsNone(ns.SimExport.frame)
        self.assertIn('still loading for 1 bag item', last_chat(g))
        g.WAIT(30)
        g.SlashCmdList.RELAXCOACH('export')
        self.assertEqual(g.REQUESTS[22339], 2)
        f = ns.SimExport.frame
        self.assertTrue(f is not None and f.IsShown(f))
        self.assertEqual(fields(f.edit.GetText(f.edit))[0], fields(VECTOR)[0])

    def test_a_worn_item_that_loads_during_the_request_is_in_the_same_export(self):
        arrives = ('local ask = C_Item.RequestLoadItemDataByID; '
                   'C_Item.RequestLoadItemDataByID = function(id) ask(id); LATE[id] = nil end; ')
        # worn links in this mock don't know LATE: make them wait like the bag links
        worn = 'local link = GetInventoryItemLink; GetInventoryItemLink = function(u, s) ' \
               'local g = SIMGEAR[s]; if g and LATE[g[1]] then return nil end; return link(u, s) end; '
        for late in ('LATE[10024] = true', 'LATE[10024] = true; LATE[22339] = true'):
            with self.subTest(late=late):
                lua, g, ns = client(arrives + worn)
                lua.execute('REQUESTS = {}; ' + late)
                g.SlashCmdList.RELAXCOACH('export')
                f = ns.SimExport.frame
                self.assertTrue(f is not None and f.IsShown(f), last_chat(g))
                self.assertEqual(f.edit.GetText(f.edit).split(':')[6], VECTOR.split(':')[6])
                self.assertEqual(g.REQUESTS[10024], 1, 'asked for once')
        # still missing after the request: no partial export
        _, g, ns = client(worn + 'LATE[10024] = true')
        g.SlashCmdList.RELAXCOACH('export')
        self.assertIsNone(ns.SimExport.frame)
        self.assertIn('still loading for 1 slot', last_chat(g))

    def test_next_bank_visit_retries_a_failed_bank_item(self):
        _, g, ns = client(TIMED + RETRY_LOAD + 'LATE[14558] = true')
        g.OPENBANK()
        g.WAIT(5)
        g.CLOSEBANK()
        self.assertEqual(g.REQUESTS[14558], 1, 'one request across all tries on the first visit')
        self.assertEqual(bank_line(ns), 'Bank: left out, only the account bank was read. Open your bank for 5 seconds.')
        g.OPENBANK()
        g.WAIT(5)
        g.CLOSEBANK()
        self.assertEqual(g.REQUESTS[14558], 2)
        self.assertEqual(build(ns), VECTOR)

    def test_a_bag_item_still_loading_is_not_dropped(self):
        _, g, ns = client('LATE[22339] = true')
        text, err = ns.SimExport.Build(ns.SimExport)
        self.assertIsNone(text)
        self.assertIn('still loading for 1 bag item', err)
        self.assertEqual(g.REQUESTS[22339], 1)
        g.SlashCmdList.RELAXCOACH('export')
        self.assertIsNone(ns.SimExport.frame)
        # the id is hidden, or only GetContainerItemInfo knows the item: still not an empty slot
        for how in ['C_Container.GetContainerItemID = function(b, s) return CONT[b][2][s] and SECRET or nil end',
                    'local ids = C_Container.GetContainerItemID; C_Container.GetContainerItemID = nil; '
                    'C_Container.GetContainerItemInfo = function(b, s) local id = ids(b, s); return id and { itemID = id } or nil end']:
            _, g, ns = client('LATE[22339] = true; ' + how)
            self.assertIsNone(ns.SimExport.Build(ns.SimExport)[0], how)

    def test_a_bag_item_with_no_readable_slot_type_is_named_in_the_box(self):
        _, g, ns = client('LOCS[22339] = nil')
        g.SlashCmdList.RELAXCOACH('export')
        f = ns.SimExport.frame
        self.assertEqual(fields(f.edit.GetText(f.edit))[0], '12930;22335,2504;17045')
        self.assertIn('1 bag item could not be read and is left out', f.sub.GetText(f.sub))

    def test_full_bags_and_nine_full_tabs(self):
        big = '2147483647, -2147483647, 2147483647, 2147483647, 2147483647, 2147483647'
        _, g, ns = client(f'''
          CONT, CHARTABS, ACCTABS = {{}}, {{}}, {{}}
          local id = 2147480000
          local function fill(bag, n)
            CONT[bag] = {{ n, {{}} }}
            for s = 1, n do id = id + 1; CONT[bag][2][s] = {{ id, {big} }}; LOCS[id] = "INVTYPE_HEAD" end
          end
          for bag = 0, 4 do fill(bag, 36) end
          for tab = 6, 14 do CHARTABS[#CHARTABS + 1] = tab; fill(tab, 98) end''')
        t = time.perf_counter()
        bank_read(g)
        text = build(ns)
        took = time.perf_counter() - t
        bags, bank = fields(text)
        self.assertEqual(len(bags.split(';')), 180)
        self.assertEqual(len(bank.split(';')), 400, 'at most 400 bank items are kept')
        self.assertEqual(len(ns.Char(ns).bank.char['items']), 400, 'and saved')
        self.assertIn('first 400', ns.SimExport.BankLine(ns.SimExport), 'and the box says so')
        self.assertLess(len(text), 50000)
        self.assertLess(took, 1.0)
        body, _, tail = text.rpartition(':')
        self.assertEqual(check_hash(body), tail)
        self.assertTrue(text.isascii())

    def test_the_save_survives_a_reload_and_is_additive(self):
        lua, g, ns = client()
        bank_read(g)
        saved = lua.eval(SERIALIZE)(g.ForeverCoachDB)
        _, g2, ns2 = client(saved)
        self.assertEqual(build(ns2), VECTOR)
        self.assertEqual(g2.ForeverCoachDB.schema, 1, 'an older addon reads the same schema')
        bank = ns2.Char(ns2).bank
        self.assertEqual(sorted(bank.keys()), ['account', 'char'])
        self.assertEqual((list(bank.char['items'].values()), list(bank.account['items'].values())),
                         (['12930', '18397', '14558'], ['13001,0,5']))

    # ---- a bank that loads late, and one odd item ---------------------------------------------------------------

    def test_blank_bank_close_times_survive_reload(self):
        for sec in (0.5, 1.2, 1.5, 2, 4.2, 4.4, 5):
            with self.subTest(closed_after=sec):
                lua, g, ns = client(TIMED)
                g.OPENBANK()
                g.WAIT(2)
                g.CLOSEBANK()
                self.assertEqual(build(ns), VECTOR)
                lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(6, 7, 15)')
                g.OPENBANK()
                g.WAIT(sec)
                g.CLOSEBANK()
                g.WAIT(5)
                _, _, reloaded = client(lua.eval(SERIALIZE)(g.ForeverCoachDB))
                expected = fields(VECTOR)[1] if sec < 4.3 else '1766440060.'
                self.assertEqual((fields(build(ns))[1], fields(build(reloaded))[1]), (expected, expected))
                self.assertEqual(ns.Char(ns).bank.account.at, 1766440000 if sec < 4.3 else 1766440060)

    def test_one_blank_tab_fills_while_the_bank_is_open(self):
        for sec in (2, 5):
            with self.subTest(arrives_after=sec):
                lua, g, ns = client()
                bank_read(g)
                lua.execute(TIMED + 'CLOCK = CLOCK + 60; tab = CONT[7]; EMPTYTAB(7)')
                g.OPENBANK()
                g.WAIT(sec)
                expected = fields(VECTOR)[1] if sec == 2 else '1766440060.12930;18397;13001,0,5'
                self.assertEqual(fields(build(ns))[1], expected)
                lua.execute('CLOCK = CLOCK + 60; CONT[7] = tab')
                g.FIRE('BAG_UPDATE_DELAYED')
                g.WAIT(1)
                self.assertEqual(fields(build(ns))[1], '1766440120.12930;18397;14558;13001,0,5')

    def test_first_blank_bank_needs_the_last_try(self):
        for sec in (2, 5):
            with self.subTest(closed_after=sec):
                _, g, ns = client(TIMED + 'EMPTYTAB(6, 7, 15)')
                g.OPENBANK()
                g.WAIT(sec)
                g.CLOSEBANK()
                g.WAIT(5)
                self.assertEqual(box(g, ns), NOT_READ if sec == 2 else 'Bank: read 22 Dec 21:46<1766440000>')
                self.assertEqual(fields(ns.SimExport.text)[1], '-' if sec == 2 else '1766440000.')

    def test_first_visit_with_one_blank_tab_takes_two_looks(self):
        _, g, ns = client('EMPTYTAB(7)')
        g.OPENBANK()
        g.RUN()
        self.assertEqual(bank_line(ns), NOT_READ)
        g.RUN()
        self.assertEqual(fields(build(ns))[1], '1766440000.12930;18397;13001,0,5')
        self.assertEqual(g.RUN(), 0)

    def test_a_tab_with_only_cloth_is_not_blank(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(7); CONT[7][2][98] = { 2589 }')
        g.OPENBANK()
        g.RUN()
        self.assertEqual(build(ns), VECTOR)
        g.RUN()
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;18397;13001,0,5')

    def test_emptied_tab_is_saved_at_once_if_its_item_is_carried(self):
        for destination in ('CONT[0][2][5]', 'SIMGEAR[2]'):
            with self.subTest(destination=destination):
                lua, g, ns = client('CHARTABS = { 7 }; CONT[7][2][1] = nil; ACCVIEW = false')
                bank_read(g)
                self.assertEqual(fields(build(ns))[1], '1766440000.14558')
                lua.execute(f'CLOCK = CLOCK + 60; {destination} = CONT[7][2][40]; EMPTYTAB(7)')
                short_visit(g)
                self.assertEqual(fields(build(ns))[1], '1766440060.')

    def test_all_tabs_late_and_closed_keeps_the_saved_items(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(6, 7, 15)')
        for _ in range(3):
            short_visit(g)  # one look each: they never add up to a second look
            self.assertEqual(build(ns), VECTOR)
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440000>')
        # logging out with the bank open: nothing more is saved
        g.OPENBANK()
        g.RUN()
        g.FIRE('PLAYER_LOGOUT')
        g.RUN()
        self.assertEqual(build(ns), VECTOR)

    def test_a_late_account_tab_keeps_the_account_items(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(15)')
        short_visit(g)
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;18397;14558;13001,0,5', 'the time is the character bank\'s')
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440060> (account bank 22 Dec 21:46<1766440000>)')

    def test_an_account_item_still_loading_holds_back_only_the_account_bank(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; LATE[13001] = true; CONT[7][2][2] = { 22339 }')
        bank_read(g)
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;18397;22339;14558;13001,0,5')
        self.assertIn('(account bank 22 Dec 21:46<1766440000>)', bank_line(ns))

    def test_a_short_tab_list_is_a_smaller_read(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; CHARTABS = { 6 }; ACCTABS = {}')
        short_visit(g)
        self.assertEqual(build(ns), VECTOR)
        # the list stays short: the second look decides. No account tab at all is no account bank to read: tabs can't be sold
        bank_read(g)
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;18397;13001,0,5')
        self.assertIn('(account bank 22 Dec 21:46<1766440000>)', bank_line(ns))

    def test_a_visit_without_the_account_bank_keeps_its_items(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; ACCVIEW = false')
        g.OPENBANK()
        g.RUN()
        reads = g.SLOTREADS[6]
        while g.RUN():  # the account bank may still show up
            pass
        self.assertEqual(g.SLOTREADS[6], reads, 'the character bank has nothing to wait for')
        g.CLOSEBANK()
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;18397;14558;13001,0,5')
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440060> (account bank 22 Dec 21:46<1766440000>)')
        # both again: one date
        lua.execute('CLOCK = CLOCK + 60; ACCVIEW = true')
        bank_read(g)
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440120>')

    def test_a_blank_tab_with_an_uncarried_item_waits_for_the_last_try(self):
        for tab, left in [(7, '12930;18397;13001,0,5'), (15, '12930;18397;14558')]:
            lua, g, ns = client()
            g.OPENBANK()
            while g.RUN():
                pass
            self.assertEqual(build(ns), VECTOR)
            lua.execute(f'CLOCK = CLOCK + 60; CONT[{tab}][2] = {{}}')
            g.FIRE('BAG_UPDATE_DELAYED')
            self.assertEqual(g.LASTWAIT, 0.1)
            for _ in range(4):
                g.RUN()
                self.assertIn('.12930;18397;14558;13001,0,5:', build(ns), 'the tab may still be loading')
                self.assertEqual(g.LASTWAIT, 1)
            g.RUN()
            self.assertEqual(fields(build(ns))[1], '1766440060.' + left)
            self.assertEqual(g.RUN(), 0)

    def test_new_items_are_listed_before_missing_ones_leave(self):
        # another character emptied account tab 16; this one puts a ring in tab 15 and closes the bank
        for sec, date, left in [(0.2, 1766440000, True), (2, 1766440000, True), (5, 1766440060, False)]:
            with self.subTest(closed_after=sec):
                lua, g, ns = client(TIMED + 'ACCTABS = { 15, 16 }; CONT[16] = { 98, { [1] = { 18679 } } }')
                g.OPENBANK()
                g.WAIT(6)
                g.CLOSEBANK()
                lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(16)')
                g.OPENBANK()
                g.WAIT(0.5)
                lua.execute('CONT[15][2][9] = CONT[0][2][3]; CONT[0][2][3] = nil')
                g.FIRE('BAG_UPDATE_DELAYED')
                g.WAIT(sec)
                g.CLOSEBANK()
                g.WAIT(10)
                bags, bank = fields(build(ns))
                self.assertNotIn('22339', bags)
                self.assertIn('22339', bank.split(';'), 'the ring is in the export')
                self.assertEqual('18679' in bank.split(';'), left)
                self.assertEqual(ns.Char(ns).bank.account.at, date, 'the date moves only with a whole trusted read')

    def test_new_items_are_listed_while_another_link_is_loading(self):
        lua, g, ns = open_bank()
        change_and_close(lua, g, 'LATE[18397] = true; CONT[7][2][2] = { 22339 }; CONT[7][2][40] = nil', 2)
        self.assertEqual(fields(build(ns))[1], '1766440120.12930;18397;14558;22339;13001,0,5', 'one added, none removed, old date')

    def undo_client(self, late, slot='CONT[15][2][9]'):
        """A bank read in full, then a visit in which part of the account bank is late. The ring 22339 is only in the bags."""
        lua, g, ns = client(TIMED + 'ACCTABS = { 15, 16 }; CONT[16] = { 98, { [1] = { 18679 } } }')
        g.WAIT(10)
        g.OPENBANK()
        g.WAIT(5)
        g.CLOSEBANK()
        lua.execute('CLOCK = CLOCK + 60; TAB = CONT[16]; ' + late)
        g.OPENBANK()
        g.WAIT(0.5)

        def move():
            lua.execute(f'{slot}, CONT[0][2][3] = CONT[0][2][3], {slot}')
            g.FIRE('BAG_UPDATE_DELAYED')
            g.WAIT(0.4)
        return lua, g, ns, move

    def where(self, ns, item='22339'):
        bags, bank = fields(build(ns))
        return item in bags.split(';'), item in bank.split('.')[1].split(';')

    def test_a_deposit_taken_back_while_the_bank_is_loading_leaves_the_list(self):
        for late in ('', 'LATE[18679] = true', 'EMPTYTAB(16)', 'CONT[16] = nil', 'CONT[15][2] = {}; LATE[18679] = true'):
            with self.subTest(late=late):
                lua, g, ns, move = self.undo_client(late)
                move()
                self.assertEqual(self.where(ns), (False, True), 'put in: listed at once')
                move()
                self.assertEqual(self.where(ns), (True, False), 'taken back: only in the bags')
                self.assertTrue(self.where(ns, '18679')[1], 'the late tab keeps its item')
                g.WAIT(1)
                g.CLOSEBANK()
                g.WAIT(10)
                self.assertEqual(self.where(ns), (True, False))
                g.FIRE('PLAYER_LOGOUT')
                _, g, ns = client(lua.eval(SERIALIZE)(g.ForeverCoachDB))
                g.RUN()
                self.assertEqual(self.where(ns), (True, False), 'after a reload')
                self.assertTrue(self.where(ns, '18679')[1])

    def test_a_deposit_seen_while_loading_can_be_taken_back_on_a_later_visit(self):
        lua, g, ns, move = self.undo_client('LATE[18679] = true')
        move()
        g.CLOSEBANK()
        g.FIRE('PLAYER_LOGOUT')
        lua, g, ns = client(TIMED + lua.eval(SERIALIZE)(g.ForeverCoachDB) + '; ACCTABS = { 15, 16 }; CONT[16] = { 98, { [1] = { 18679 } } }; '
                            'LATE[18679] = true; CONT[15][2][9] = CONT[0][2][3]; CONT[0][2][3] = nil')
        g.WAIT(10)
        self.assertEqual(self.where(ns), (False, True), 'saved over a reload')
        g.OPENBANK()
        g.WAIT(0.5)
        lua.execute('CONT[0][2][3] = CONT[15][2][9]; CONT[15][2][9] = nil')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(0.4)
        g.CLOSEBANK()
        self.assertEqual(self.where(ns), (True, False))
        self.assertTrue(self.where(ns, '18679')[1])

    def test_a_deposit_seen_while_loading_stays_while_its_own_tab_is_late(self):
        # the next visit: everything of the last whole read is there, only the tab with the new ring is not
        for late in ('EMPTYTAB(17)', 'CONT[17] = nil', 'CONT[17] = { 98, { [2] = { 2589 } } }', 'LATE[22339] = true', 'ACCTABS = { 15, 16 }'):
            # a list or tab that stays short is trusted at the second look, like any other
            for sec in (0.5,) if '2589' in late or 'ACCTABS' in late else (0.5, 1.5):
                with self.subTest(late=late, closed_after=sec):
                    lua, g, ns = client(TIMED + 'ACCTABS = { 15, 16, 17 }; CONT[16] = { 98, { [1] = { 18679 } } }; CONT[17] = { 98, {} }')
                    g.WAIT(10)
                    g.OPENBANK()
                    g.WAIT(6)
                    lua.execute('LATE[18679] = true; CONT[17][2][9] = CONT[0][2][3]; CONT[0][2][3] = nil')
                    g.FIRE('BAG_UPDATE_DELAYED')
                    g.WAIT(0.4)
                    g.CLOSEBANK()
                    self.assertEqual(self.where(ns), (False, True))
                    lua.execute('LATE = {}; ' + late)
                    g.OPENBANK()
                    g.WAIT(sec)
                    g.CLOSEBANK()
                    g.WAIT(10)
                    self.assertEqual(self.where(ns), (False, True))

    def test_a_deposit_moved_or_swapped_while_loading_stays_until_it_is_carried(self):
        lua, g, ns, move = self.undo_client('LATE[18679] = true')
        move()
        for change, ring, neck in [('CONT[15][2][10] = CONT[15][2][9]; CONT[15][2][9] = nil', True, False),
                                   ('CONT[7][2][5] = CONT[15][2][10]; CONT[15][2][10] = nil', True, False),
                                   ('CONT[15][2][10], CONT[0][2][3], CONT[7][2][5] = { 17045, 9 }, CONT[7][2][5], nil', False, True),
                                   ('CONT[15][2][10] = { 2589 }', False, True)]:  # the neck is nowhere: no proof that it left
            lua.execute(change)
            g.FIRE('BAG_UPDATE_DELAYED')
            g.WAIT(0.4)
            self.assertEqual(self.where(ns)[1], ring, change)
            self.assertEqual(self.where(ns, '17045,9')[1], neck, change)
        g.CLOSEBANK()

    def test_a_deposit_another_character_took_leaves_with_the_next_whole_read(self):
        for other in ('{ 17045, 9 }', '{ 2589 }'):
            with self.subTest(other=other):
                lua, g, ns, move = self.undo_client('LATE[18679] = true')
                move()
                g.CLOSEBANK()
                lua.execute(f'CONT[15][2][9] = {other}')
                g.OPENBANK()
                g.WAIT(0.5)
                self.assertEqual(self.where(ns), (False, True), 'the other tab is still late: nothing leaves yet')
                lua.execute('LATE = {}')
                g.WAIT(6)
                g.CLOSEBANK()
                self.assertEqual(self.where(ns), (False, False))
                self.assertTrue(self.where(ns, '18679')[1])

    def reloaded(self, lua, g, setup=''):
        g.FIRE('PLAYER_LOGOUT')
        return client(lua.eval(SERIALIZE)(g.ForeverCoachDB) + setup)[2]

    def test_a_deposit_moved_to_a_slot_whose_link_is_late_stays(self):
        lua, g, ns, move = self.undo_client('LATE[18679] = true')
        move()
        lua.execute('CONT[15][2][10], CONT[15][2][9] = CONT[15][2][9], nil; LATE[22339] = true')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(1.5)
        self.assertEqual(g.C_Container.GetContainerItemID(15, 10), 22339)
        self.assertIsNone(g.C_Container.GetContainerItemLink(15, 10))
        g.CLOSEBANK()
        self.assertEqual(self.where(ns), (False, True))
        self.assertEqual(self.where(self.reloaded(lua, g, '; CONT[0][2][3] = nil')), (False, True))

    def test_a_deposit_swapped_back_for_an_item_whose_link_is_late_leaves(self):
        lua, g, ns, move = self.undo_client('LATE[18679] = true; CONT[0][2][4] = { 18403 }')
        move()
        lua.execute('CONT[0][2][3], CONT[15][2][9], CONT[0][2][4] = CONT[15][2][9], CONT[0][2][4], nil; LATE[18403] = true')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(0.4)
        self.assertEqual(g.C_Container.GetContainerItemID(15, 9), 18403)
        self.assertIsNone(g.C_Container.GetContainerItemLink(15, 9))
        g.CLOSEBANK()
        self.assertEqual(self.where(ns), (True, False))
        self.assertEqual(self.where(self.reloaded(lua, g)), (True, False))

    def test_a_deposit_moved_to_a_tab_that_is_late_on_the_next_visit_is_waited_for(self):
        lua, g, ns = client(TIMED + 'ACCTABS = { 15, 16, 17 }; CONT[16] = { 98, { [1] = { 18679 } } }; CONT[17] = { 98, {} }')
        g.WAIT(10)
        g.OPENBANK()
        g.WAIT(6)
        g.CLOSEBANK()
        lua.execute('CLOCK = CLOCK + 60; LATE[18679] = true')
        g.OPENBANK()
        g.WAIT(0.5)
        lua.execute('CONT[15][2][9], CONT[0][2][3] = CONT[0][2][3], nil')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(0.4)
        g.CLOSEBANK()
        lua.execute('CLOCK = CLOCK + 60; LATE = {}; CONT[17][2][1], CONT[15][2][9] = CONT[15][2][9], { 2589 }; tab = CONT[17]; EMPTYTAB(17)')
        g.OPENBANK()
        g.WAIT(2.5)
        self.assertEqual(self.where(ns), (False, True))
        self.assertEqual(ns.Char(ns).bank.account.at, 1766440000, 'not a whole read yet')
        lua.execute('CONT[17] = tab')  # no event says so
        g.WAIT(3)
        g.CLOSEBANK()
        self.assertEqual(self.where(ns), (False, True))
        self.assertEqual(ns.Char(ns).bank.account.at, 1766440120, 'the Coach looked again by itself')

    def test_a_deposit_whose_twin_is_carried_comes_back_with_its_tab(self):
        lua, g, ns, move = self.undo_client('LATE[18679] = true; CONT[0][2][4] = { 22339 }')
        move()
        self.assertEqual(self.where(ns), (True, True))
        g.CLOSEBANK()
        lua.execute('LATE = {}; tab = CONT[15]; EMPTYTAB(15)')
        g.OPENBANK()
        g.WAIT(0.8)
        lua.execute('CONT[15] = tab')
        g.WAIT(6)
        g.CLOSEBANK()
        self.assertEqual(self.where(ns), (True, True))

    def test_a_tab_that_cannot_be_read_for_a_moment_keeps_the_deposit(self):
        lua, g, ns, move = self.undo_client('LATE[18679] = true')
        move()
        lua.execute('CONT[15] = nil')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(0.4)
        g.CLOSEBANK()
        self.assertEqual(self.where(ns), (False, True))

    def test_a_deposit_is_saved_once_however_often_it_is_seen(self):
        lua, g, ns, move = self.undo_client('LATE[18679] = true')
        move()
        for _ in range(5):
            g.FIRE('BAG_UPDATE_DELAYED')
            g.WAIT(0.4)
        self.assertEqual(list(ns.Char(ns).bank.account.added.values()), ['22339'])

    def test_broken_additions_in_a_save_are_ignored(self):
        for bad in ('true', '"x"', '{ true, 5, {} }', '{ "bad", "12930" }', '{ { tab = 15, slot = 9, item = "22339" } }'):
            _, g, ns = client(saved_char(f'{{ char = {{ at = 1766440000, items = {{ "12930" }}, added = {bad} }} }}'))
            self.assertEqual(fields(build(ns))[1], '1766440000.12930', bad)

    def test_new_items_never_push_the_list_over_its_limit(self):
        lua, g, ns = client('CHARTABS, ACCVIEW = { 6 }, false; CONT[6] = { 500, {} }; '
                            'for i = 1, 400 do CONT[6][2][i] = { 50000 + i }; LOCS[50000 + i] = "INVTYPE_HEAD" end')
        bank_read(g)
        lua.execute('LATE[50001] = true; CONT[6][2][401] = { 22339 }')
        short_visit(g)
        self.assertEqual(len(ns.Char(ns).bank.char['items']), 400)
        self.assertEqual(len(ns.Char(ns).bank.char.added), 0)

    def test_the_limit_counts_different_items(self):
        # 398 saved; an unfinished read adds two identical rings and one ring of another kind
        lua, g, ns = client('CHARTABS, ACCVIEW = { 6 }, false; CONT[6] = { 500, {} }; '
                            'for i = 1, 398 do CONT[6][2][i] = { 50000 + i }; LOCS[50000 + i] = "INVTYPE_HEAD" end')
        bank_read(g)
        lua.execute('LATE[50001] = true; CONT[6][2][401], CONT[6][2][402], CONT[6][2][403] = { 22339 }, { 22339 }, { 18679 }')
        short_visit(g)
        bank = fields(build(ns))[1].split('.')[1].split(';')
        self.assertEqual((len(bank), len(set(bank))), (400, 400))
        self.assertIn('18679', bank)

    def test_two_smaller_reads_that_differ_are_not_saved(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(6, 7)')
        g.OPENBANK()
        g.RUN()
        lua.execute('CONT[6][2][1] = { 12930 }')
        g.RUN()
        self.assertIn('14558', build(ns), 'the second look found more than the first')
        for _ in range(3):  # the wait started again when the second look found more
            g.RUN()
            self.assertEqual(build(ns), VECTOR, 'the reads agree but tab 7 is still blank')
        g.RUN()
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;13001,0,5')
        # and the other way round: the second look finds less than the first
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(7)')
        g.OPENBANK()
        g.RUN()
        lua.execute('EMPTYTAB(6)')
        g.RUN()
        g.CLOSEBANK()
        self.assertIn('14558', build(ns))

    def test_a_first_visit_closed_after_half_a_second_is_no_read(self):
        _, g, ns = client('EMPTYTAB(7)')
        short_visit(g)
        self.assertEqual(fields(build(ns))[1], '-')
        self.assertEqual(bank_line(ns), 'Bank: not read yet. Open your bank once, then run this again.')
        bank_read(g)
        self.assertEqual(fields(build(ns))[1], '1766440000.12930;18397;13001,0,5')

    def test_a_bigger_read_is_saved_at_once_each_bank_on_its_own(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; CONT[7][2][2] = { 22339 }; EMPTYTAB(15)')
        short_visit(g)
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;18397;22339;14558;13001,0,5')

    def test_one_item_without_an_equip_slot_does_not_block_the_bank(self):
        lua, g, ns = client('LOCS[14558] = nil')
        g.OPENBANK()
        while g.RUN():
            pass
        self.assertEqual(g.SLOTREADS[6], 5, 'five tries')
        self.assertEqual(fields(build(ns))[1], '1766440000.12930;18397;13001,0,5')
        self.assertIn('1 bank item could not be read and is left out.', box(g, ns))
        _, g2, ns2 = client(lua.eval(SERIALIZE)(g.ForeverCoachDB))
        self.assertIn('1 bank item could not be read and is left out.', box(g2, ns2), 'after a reload too')
        # an item whose link has not loaded still keeps the old read
        lua.execute('CLOCK = CLOCK + 60; LATE[18397] = true')
        g.FIRE('BAG_UPDATE_DELAYED')
        while g.RUN():
            pass
        self.assertEqual(bank_at(ns), 1766440000)
        self.assertEqual(fields(build(ns))[1], '1766440000.12930;18397;13001,0,5')
        # readable again: nothing is left out
        lua.execute('LATE[18397] = nil; LOCS[14558] = "INVTYPE_NECK"')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.RUN()
        self.assertEqual(box(g, ns), 'Bank: read 22 Dec 21:46<1766440060>')

    def test_left_out_items_of_both_banks_and_the_bags_are_counted(self):
        _, g, ns = client('LOCS[14558] = nil; LOCS[13001] = nil; LOCS[22339] = nil')
        g.OPENBANK()
        while g.RUN():
            pass
        self.assertEqual(box(g, ns), 'Bank: read 22 Dec 21:46<1766440000>\n'
                                     '1 bag item and 2 bank items could not be read and are left out.')

    # ---- a change, and the bank closed at once -------------------------------------------------------------------

    def test_an_item_taken_into_the_bags_is_never_in_both_lists(self):
        for sec in (0.2, 1.2):
            for change, item, left in [('CONT[7][2][40] = nil; CONT[0][2][5] = { 14558 }', '14558', '12930;18397;13001,0,5'),
                                       ('CONT[15][2][3] = nil; CONT[0][2][5] = { 13001, 0, 5 }', '13001,0,5', '12930;18397;14558')]:
                with self.subTest(item=item, closed_after=sec):
                    lua, g, ns = open_bank()
                    change_and_close(lua, g, change, sec)
                    bags, bank = fields(build(ns))
                    self.assertIn(item, bags.split(';'))
                    self.assertEqual(bank.split('.')[1], left)

    def test_a_waiting_retry_does_not_swallow_the_fast_read(self):
        # an account item is still loading, so a read a second later is waiting when 14558 is taken out; closed right after
        for sec in (0.2, 0.5):
            with self.subTest(closed_after=sec):
                lua, g, ns = open_bank()
                g.CLOSEBANK()
                lua.execute('LATE[13001] = true')
                g.OPENBANK()
                g.WAIT(0.4)
                change_and_close(lua, g, 'CONT[7][2][40] = nil; CONT[0][2][5] = { 14558 }', sec)
                bags, bank = fields(build(ns))
                self.assertIn('14558', bags.split(';'))
                self.assertEqual(bank.split('.')[1], '12930;18397;13001,0,5')

    def test_a_change_never_makes_two_looks_count_a_moment_apart(self):
        # 14558 is missing at the first look; an event just before the next one must not bring two looks close together
        lua, g, ns = open_bank()
        g.CLOSEBANK()
        lua.execute('CLOCK = CLOCK + 60; CONT[7] = { 98, { [1] = { 18397 } } }')
        g.OPENBANK()
        g.WAIT(1.25)
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(0.5)
        g.CLOSEBANK()
        self.assertIn('14558', build(ns))

    def test_a_bank_with_its_trusted_read_is_not_read_again_for_the_other_one(self):
        # the character bank keeps retrying because of a blank tab; meanwhile the account ring is hidden for 1.2 s, no event
        for blank in ('7', '6, 7'):
            with self.subTest(blank=blank):
                if blank == '7':
                    lua, g, ns = open_bank('CONT[15][2][9] = { 2589 }')
                    g.CLOSEBANK()
                else:  # a first visit
                    lua, g, ns = client(TIMED + 'CONT[15][2][9] = { 2589 }')
                lua.execute(f'CLOCK = CLOCK + 60; EMPTYTAB({blank})')
                g.OPENBANK()
                g.WAIT(1.4)
                account = ns.Char(ns).bank.account
                self.assertEqual(list(account['items'].values()), ['13001,0,5'])
                reads = g.SLOTREADS[15]
                g.WAIT(0.8)
                lua.execute('ring = CONT[15][2][3]; CONT[15][2][3] = nil')
                g.WAIT(1.2)
                lua.execute('CONT[15][2][3] = ring')
                g.CLOSEBANK()
                self.assertEqual(list(ns.Char(ns).bank.account['items'].values()), ['13001,0,5'])
                self.assertEqual(g.SLOTREADS[15], reads)
                # a change is still seen: the ring is taken out
                g.OPENBANK()
                g.WAIT(2)
                change_and_close(lua, g, 'CONT[15][2][3] = nil; CONT[0][2][5] = ring', 0.5)
                self.assertEqual(len(ns.Char(ns).bank.account['items']), 0)

    def test_a_steady_run_of_events_is_still_read(self):
        lua, g, ns = open_bank()
        lua.execute('CONT[7][2][2] = { 22339 }')
        for _ in range(10):
            g.FIRE('BAG_UPDATE_DELAYED')
            g.WAIT(0.05)
        self.assertIn('22339', fields(build(ns))[1])

    def test_steady_events_do_not_put_off_the_last_try(self):
        # the character bank is empty; an event every 2 s for 20 s, closed 4 s after the last one
        _, g, ns = client(TIMED + 'EMPTYTAB(6, 7)')
        g.OPENBANK()
        for _ in range(10):
            g.WAIT(2)
            g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(4)
        g.CLOSEBANK()
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440000>')
        self.assertEqual(fields(build(ns))[1], '1766440000.13001,0,5')

    def test_a_short_first_visit_with_events_is_a_read(self):
        for events in (1, 3, 10):
            for sec in (0.5, 1):
                with self.subTest(events=events, closed_after=sec):
                    _, g, ns = client(TIMED)
                    g.OPENBANK()
                    for _ in range(events):
                        g.WAIT(0.9)
                        g.FIRE('BAG_UPDATE_DELAYED')
                    g.WAIT(sec)
                    g.CLOSEBANK()
                    self.assertEqual(build(ns), VECTOR)

    def test_an_item_taken_out_leaves_the_list_during_steady_events(self):
        for events in (3, 10):
            for sec in (0.1, 1):
                with self.subTest(events=events, closed_after=0.9 + sec):
                    lua, g, ns = open_bank()
                    lua.execute('CONT[7][2][40] = nil')
                    for _ in range(events):
                        g.FIRE('BAG_UPDATE_DELAYED')
                        g.WAIT(0.9)
                    g.WAIT(sec - 0.1)
                    g.CLOSEBANK()
                    self.assertEqual(fields(build(ns))[1].split('.')[1], '12930;18397;13001,0,5')

    def test_events_in_step_with_the_retries_do_not_hold_them_back(self):
        # the event is always just before the retry, or there is one all the time
        for first, every, count in ((1.25, 1, 5), (0.05, 0.05, 100)):
            with self.subTest(every=every):
                _, g, ns = client(TIMED + 'EMPTYTAB(6, 7)')
                g.OPENBANK()
                g.WAIT(first)
                for _ in range(count):
                    g.FIRE('BAG_UPDATE_DELAYED')
                    g.WAIT(every)
                g.CLOSEBANK()
                self.assertEqual(fields(build(ns))[1], '1766440000.13001,0,5')

    def test_a_late_bank_is_not_trusted_sooner_because_of_events(self):
        for every in (0.05, 0.3, 0.9, 1):
            for blank, sec in (('6, 7, 15', 4.2), ('7', 4.2), ('6, 7, 15', 2), ('6, 7, 15', 1.2)):
                with self.subTest(every=every, blank=blank, closed_after=sec):
                    lua, g, ns = open_bank()
                    before = fields(build(ns))[1].split('.')[1]
                    g.CLOSEBANK()
                    lua.execute(f'CLOCK = CLOCK + 60; EMPTYTAB({blank})')
                    g.OPENBANK()
                    opened = g.NOW
                    while g.NOW - opened + every <= sec:
                        g.WAIT(every)
                        g.FIRE('BAG_UPDATE_DELAYED')
                    g.WAIT(opened + sec - g.NOW)
                    g.CLOSEBANK()
                    g.WAIT(10)
                    self.assertEqual(sorted(fields(build(ns))[1].split('.')[1].split(';')), sorted(before.split(';')))

    def test_a_tab_that_arrives_starts_the_wait_for_the_others_again(self):
        for sec, kept in ((3.9, True), (4.2, False)):
            with self.subTest(closed_after=sec):
                lua, g, ns = open_bank()
                g.CLOSEBANK()
                lua.execute('CLOCK = CLOCK + 60; tab = CONT[6]; EMPTYTAB(6, 7)')
                g.OPENBANK()
                g.WAIT(3.5)
                lua.execute('CONT[6] = tab')
                g.FIRE('BAG_UPDATE_DELAYED')
                g.WAIT(sec)
                g.CLOSEBANK()
                self.assertEqual('14558' in build(ns), kept)

    def test_a_read_that_changed_needs_a_whole_second_again(self):
        # a first visit: tab 7 arrives with an event just before the retry
        _, g, ns = client(TIMED + 'tab = CONT[7]; EMPTYTAB(7)')
        g.OPENBANK()
        g.WAIT(1.15)
        g.CONT[7] = g.tab
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(1)
        self.assertEqual(bank_line(ns), 'Bank: left out, only the account bank was read. Open your bank for 5 seconds.')
        g.WAIT(0.2)
        self.assertEqual(build(ns), VECTOR)

    def test_every_sign_of_a_tab_arriving_starts_the_wait_again(self):
        # a first visit: what arrives without an event is first seen by the retry 1.3 s after opening
        for late, arrives in (('tab = CONT[7]; EMPTYTAB(7)', 'CONT[7] = tab'),
                              ('EMPTYTAB(7); CONT[7][1] = 0', 'CONT[7][1] = 98')):
            with self.subTest(arrives=arrives):
                lua, g, ns = client(TIMED + late)
                g.OPENBANK()
                g.WAIT(0.8)
                lua.execute(arrives)
                g.WAIT(1.4)
                self.assertIsNone(ns.Char(ns).bank.char, 'seen once')
                g.WAIT(0.2)
                self.assertIsNotNone(ns.Char(ns).bank.char)
        # only cloth arrives, with an event, after more than two seconds: the gear may be next
        lua, g, ns = client(TIMED + 'EMPTYTAB(6, 7)')
        g.OPENBANK()
        g.WAIT(3)
        lua.execute('CONT[6][2][2] = { 2589 }')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(0.9)
        self.assertIsNone(ns.Char(ns).bank.char)
        lua, g, ns = open_bank()
        g.CLOSEBANK()
        lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(7)')
        g.OPENBANK()
        g.WAIT(3)
        lua.execute('CONT[7][2][2] = { 2589 }')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(0.9)
        self.assertIn('14558', build(ns))

    def test_a_tab_without_gear_that_arrives_starts_the_wait_again(self):
        # the saved gear is in tabs 6 and 7; tabs 8 and 9 hold only cloth and arrive first, with an event each
        for sec, kept in ((3.5, True), (3.9, True), (4.2, False)):
            with self.subTest(closed_after=sec):
                lua, g, ns = open_bank('CHARTABS = { 6, 7, 8, 9 }; for b = 8, 9 do CONT[b] = { 98, { [1] = { 2589 } } } end')
                before = fields(build(ns))[1].split('.')[1]
                g.CLOSEBANK()
                lua.execute('CLOCK = CLOCK + 60; tabs = { [8] = CONT[8], [9] = CONT[9] }; EMPTYTAB(6, 7, 8, 9)')
                g.OPENBANK()
                for tab in (8, 9):
                    g.WAIT(2)
                    lua.execute(f'CONT[{tab}] = tabs[{tab}]')
                    g.FIRE('BAG_UPDATE_DELAYED')
                g.WAIT(sec)
                g.CLOSEBANK()
                self.assertEqual(fields(build(ns))[1].split('.')[1], before if kept else '13001,0,5')

    def test_more_cloth_in_the_same_tab_starts_the_wait_again(self):
        # the saved gear is in tabs 6 and 7; tab 8 gets one stack of cloth and then a second one, with an event each
        for sec, kept in ((2.3, True), (3.9, True), (4.2, False)):
            with self.subTest(closed_after=sec):
                lua, g, ns = open_bank('CHARTABS = { 6, 7, 8 }; CONT[8] = { 98, { [1] = { 2589 } } }')
                before = fields(build(ns))[1].split('.')[1]
                g.CLOSEBANK()
                lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(6, 7, 8)')
                g.OPENBANK()
                for slot in (1, 2):
                    g.WAIT(2)
                    lua.execute(f'CONT[8][2][{slot}] = {{ 2589 }}')
                    g.FIRE('BAG_UPDATE_DELAYED')
                g.WAIT(sec)
                g.CLOSEBANK()
                self.assertEqual(fields(build(ns))[1].split('.')[1], before if kept else '13001,0,5')

    def test_a_change_first_seen_by_the_last_try_gets_a_second_look(self):
        # a first visit: the last link is ready at 3.4 s without an event, the retry at 4.3 s is the first to see it
        for event in (None, 2):
            with self.subTest(event=event):
                lua, g, ns = client(TIMED + 'LATE[14558] = true')
                g.OPENBANK()
                g.WAIT(2)
                if event:
                    g.FIRE('BAG_UPDATE_DELAYED')
                g.WAIT(1.4)
                lua.execute('LATE[14558] = nil')
                g.WAIT(1.8)
                self.assertIsNone(ns.Char(ns).bank.char, 'seen once')
                g.WAIT(0.2)
                g.CLOSEBANK()
                self.assertEqual(build(ns), VECTOR)

    def test_a_tab_first_seen_by_the_last_try_starts_the_wait_for_the_others_again(self):
        # a later visit: tab 6 arrives without an event at 3.4 s and is first seen at 4.3 s, tab 7 is still blank
        for sec, kept in ((5.5, True), (8.2, True), (8.4, False)):
            with self.subTest(closed_after=sec):
                lua, g, ns = open_bank()
                g.CLOSEBANK()
                lua.execute('CLOCK = CLOCK + 60; tab = CONT[6]; EMPTYTAB(6, 7)')
                g.OPENBANK()
                g.WAIT(3.4)
                lua.execute('CONT[6] = tab')
                g.WAIT(sec - 3.4)
                g.CLOSEBANK()
                self.assertEqual('14558' in build(ns), kept)

    def test_a_tab_first_seen_by_any_retry_starts_the_wait_for_the_others_again(self):
        # a later visit: tab 6 arrives without an event, a retry is the first to see it; tab 7 arrives at 4.55 s without one
        # either and the bank closes before anyone looks again. 3.27 and 3.32 are the times from the review of 2.0.0.
        for arrives in (1.27, 2.27, 3.27):
            for event in (None, arrives + 0.02, arrives + 0.05, 4.25):
                with self.subTest(arrives=arrives, event=event):
                    lua, g, ns = open_bank()
                    g.CLOSEBANK()
                    lua.execute('CLOCK = CLOCK + 60; six, seven = CONT[6], CONT[7]; EMPTYTAB(6, 7)')
                    g.OPENBANK()
                    opened = g.NOW
                    for at, what in sorted([(arrives, 'CONT[6] = six'), (4.55, 'CONT[7] = seven')]
                                           + ([(event, "FIRE('BAG_UPDATE_DELAYED')")] if event else [])):
                        g.WAIT(opened + at - g.NOW)
                        lua.execute(what)
                    g.WAIT(opened + 4.65 - g.NOW)
                    g.CLOSEBANK()
                    g.WAIT(10)
                    self.assertIn('14558', build(ns))

    def test_an_account_bank_that_shows_up_late_is_read(self):
        # without a bank event, on a first visit and on one whose character bank is trusted at the first look
        for known in (False, True):
            for shows in (0.5, 2, 4.2):
                with self.subTest(known=known, shows=shows):
                    lua, g, ns = client(TIMED + 'ACCVIEW = false')
                    if known:
                        g.OPENBANK()
                        g.WAIT(6)
                        g.CLOSEBANK()
                        self.assertIsNone(ns.Char(ns).bank.account)
                    g.OPENBANK()
                    g.WAIT(shows)
                    g.ACCVIEW = True
                    g.WAIT(2.2)
                    g.CLOSEBANK()
                    self.assertEqual(build(ns), VECTOR)
                    self.assertEqual(box(g, ns), 'Bank: read 22 Dec 21:46<1766440000>')

    def test_an_account_bank_that_shows_up_late_and_stays_unread_is_named(self):
        _, g, ns = client(TIMED + 'ACCVIEW = false; LATE[13001] = true')
        g.OPENBANK()
        g.WAIT(2)
        g.ACCVIEW = True
        g.WAIT(1)
        g.CLOSEBANK()
        self.assertEqual(box(g, ns), 'Bank: read 22 Dec 21:46<1766440000> (account bank not read)')

    def test_an_account_bank_that_never_shows_up_is_not_asked_for_forever(self):
        lua, g, ns = client(TIMED + '''ACCVIEW = false; ASKED = 0
            local view = C_Bank.CanViewBank
            C_Bank.CanViewBank = function(kind) if kind == 2 then ASKED = ASKED + 1 end return view(kind) end''')
        g.OPENBANK()
        g.WAIT(30)
        self.assertEqual(g.ASKED, 5)
        self.assertEqual(box(g, ns), 'Bank: read 22 Dec 21:46<1766440000>')

    def test_a_tab_that_joins_the_list_starts_the_wait_again(self):
        # a first visit: tab 6 is blank, tab 7 is only listed after 3 s and holds cloth
        _, g, ns = client(TIMED + 'CHARTABS = { 6 }; EMPTYTAB(6); CONT[7] = { 98, { [1] = { 2589 } } }')
        g.OPENBANK()
        g.WAIT(3)
        g.CHARTABS[2] = 7
        g.FIRE('BANK_TABS_CHANGED')
        g.WAIT(0.9)
        self.assertIsNone(ns.Char(ns).bank.char)
        g.WAIT(0.3)
        self.assertIsNotNone(ns.Char(ns).bank.char)

    def test_a_bank_that_can_not_be_read_is_given_up_after_the_last_try(self):
        lua, g, ns = client(TIMED + 'view = C_Bank.CanViewBank; C_Bank.CanViewBank = function(kind) return kind == 2 end')
        g.OPENBANK()
        g.WAIT(6)
        lua.execute('C_Bank.CanViewBank = view')
        g.WAIT(6)
        self.assertIsNone(ns.Char(ns).bank.char)
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(1.2)
        self.assertEqual(build(ns), VECTOR)

    def test_an_account_bank_given_up_before_the_first_save_is_named(self):
        # a first visit: the account item never loads, the last link of the character bank is ready at 3.5 s
        lua, g, ns = client(TIMED + 'LATE[13001] = true; LATE[14558] = true')
        g.OPENBANK()
        g.WAIT(3.5)
        lua.execute('LATE[14558] = nil')
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(8)
        g.CLOSEBANK()
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440000> (account bank not read)')

    def test_an_account_bank_of_the_last_visit_is_not_named_in_the_next(self):
        # nothing is saved on the first visit, and the second one shows no account bank
        lua, g, ns = client(TIMED + 'LATE[13001] = true')
        g.OPENBANK()
        g.WAIT(0.5)
        g.CLOSEBANK()
        self.assertIsNone(ns.Char(ns).bank)
        lua.execute('ACCVIEW = false')
        g.OPENBANK()
        g.WAIT(8)
        g.CLOSEBANK()
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440000>')

    def test_looks_of_different_visits_never_add_up(self):
        lua, g, ns = open_bank()
        g.CLOSEBANK()
        lua.execute('CLOCK = CLOCK + 60; CONT[7] = { 98, { [1] = { 18397 } } }')
        for _ in range(4):
            g.OPENBANK()
            g.WAIT(0.5)
            g.CLOSEBANK()
            g.WAIT(5)
            self.assertIn('14558', build(ns))

    def test_an_event_after_the_last_try_starts_all_tries_again(self):
        lua, g, ns = open_bank()
        g.CLOSEBANK()
        lua.execute('CLOCK = CLOCK + 60; LATE[14558] = true')
        g.OPENBANK()
        g.WAIT(6)
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(2.5)
        lua.execute('LATE[14558] = nil')
        g.WAIT(1)
        self.assertEqual(ns.Char(ns).bank.char.at, g.CLOCK)

    def test_an_event_at_the_last_try_does_not_end_the_wait(self):
        # tab 7 arrives by itself and is first seen at 3.3 s; the event at 4.25 s takes the place of the last retry
        lua, g, ns = client(TIMED + 'tab = CONT[7]; EMPTYTAB(6, 7)')
        g.OPENBANK()
        g.WAIT(3)
        lua.execute('CONT[7] = tab')
        g.WAIT(1.25)
        g.FIRE('BAG_UPDATE_DELAYED')
        g.WAIT(1.2)
        self.assertEqual(fields(build(ns))[1], '1766440000.18397;14558;13001,0,5')

    def test_a_read_left_from_the_last_visit_does_not_run_in_the_next(self):
        lua, g, ns = open_bank()
        g.FIRE('BAG_UPDATE_DELAYED')
        g.CLOSEBANK()
        g.OPENBANK()
        reads = g.SLOTREADS[6]
        g.WAIT(0.2)
        self.assertEqual(g.SLOTREADS[6], reads, 'the first look comes 0.3 s after opening')
        g.WAIT(0.2)
        self.assertEqual(g.SLOTREADS[6], reads + 1)

    def test_a_retry_left_from_the_last_visit_does_not_run_in_the_next(self):
        # read at 0.3 s and closed: that visit's retry is due at 1.3 s, in the next visit, which first looks at 0.8 s
        _, g, ns = client(TIMED)
        g.OPENBANK()
        g.WAIT(0.5)
        g.CLOSEBANK()
        g.OPENBANK()
        g.WAIT(1.2)
        self.assertIsNone(ns.Char(ns).bank, 'only one look in this visit')
        g.WAIT(0.2)
        g.CLOSEBANK()
        self.assertEqual(build(ns), VECTOR)

    def test_an_item_taken_out_and_worn_is_not_in_the_bank_too(self):
        for sec in (0.2, 1.2):
            for slot, change, item, left in [(2, 'CONT[7][2][40] = nil; SIMGEAR[2] = { 14558 }', '14558', '12930;18397;13001,0,5'),
                                             (11, 'CONT[15][2][3] = nil; SIMGEAR[11] = { 13001, 0, 5 }', '13001,0,5', '12930;18397;14558')]:
                with self.subTest(item=item, closed_after=sec):
                    lua, g, ns = open_bank('SIMGEAR[2], SIMGEAR[11] = nil, nil')
                    change_and_close(lua, g, change, sec)
                    text = build(ns)
                    self.assertEqual(text.split(':')[6].split(';')[slot - 1], item)
                    self.assertEqual(fields(text)[1].split('.')[1], left)

    def test_one_item_put_in_and_one_taken_out(self):
        lua, g, ns = open_bank()
        change_and_close(lua, g, 'CONT[7][2][40] = { 22339 }; CONT[0][2][3] = { 14558 }', 0.5)
        bags, bank = fields(build(ns))
        self.assertEqual(bags, '12930;14558;22335,2504;17045')
        self.assertEqual(bank.split('.')[1], '12930;18397;22339;13001,0,5')

    def test_a_late_bank_keeps_its_items_whatever_is_carried(self):
        # 12930 is in the bags too and 14558 is worn too; both copies of 18397 are only in the bank
        for late in ('6, 7, 15', '6', '7'):
            for sec in (0.2, 0.5, 1.2):
                with self.subTest(late=late, closed_after=sec):
                    lua, g, ns = open_bank('SIMGEAR[2] = { 14558 }; CONT[7][2][1] = { 18397, 7 }')
                    before = '12930;18397;18397,7;14558;13001,0,5'
                    self.assertEqual(fields(build(ns))[1].split('.')[1], before)
                    g.CLOSEBANK()
                    lua.execute(f'CLOCK = CLOCK + 60; EMPTYTAB({late})')
                    g.OPENBANK()
                    g.WAIT(sec)
                    g.CLOSEBANK()
                    g.WAIT(10)
                    self.assertEqual(fields(build(ns))[1].split('.')[1], before)

    def test_the_bank_copy_of_a_carried_twin_comes_back(self):
        # one 14558 is worn, its exact twin is all the bank holds; the tab fills after the first look and no event says so
        for twin in ('SIMGEAR[2] = { 14558 }', 'CONT[0][2][5] = { 14558 }'):
            with self.subTest(twin=twin):
                lua, g, ns = open_bank(twin + '; CHARTABS, ACCVIEW = { 7 }, false; CONT[7][2][1] = nil')
                self.assertEqual(fields(build(ns))[1].split('.')[1], '14558')
                g.CLOSEBANK()
                lua.execute('tab = CONT[7]; EMPTYTAB(7)')
                g.OPENBANK()
                g.WAIT(0.8)
                lua.execute('CONT[7] = tab')
                g.WAIT(0.7)
                g.CLOSEBANK()
                g.WAIT(10)
                self.assertEqual(fields(build(ns))[1].split('.')[1], '14558')

    def test_the_same_item_with_another_enchant_is_not_the_missing_one(self):
        lua, g, ns = open_bank()
        change_and_close(lua, g, 'CONT[7][2][40] = nil; CONT[0][2][5] = { 14558, 7 }', 0.5)
        self.assertEqual(fields(build(ns))[1].split('.')[1], '12930;18397;14558;13001,0,5')

    def test_a_deposit_next_to_a_known_odd_item_is_saved_at_once(self):
        lua, g, ns = open_bank('LOCS[14558] = nil')
        change_and_close(lua, g, 'CONT[1][2][2] = nil; CONT[6][2][9] = { 22335, 2504 }', 0.5)
        self.assertEqual(fields(build(ns))[1].split('.')[1], '12930;22335,2504;18397;13001,0,5')
        self.assertIn('1 bank item could not be read and is left out.', box(g, ns))

    def test_one_more_odd_item_waits_for_the_last_try(self):
        for sec, left_out in [(3.5, '1 bank item could not be read and is'), (5, '2 bank items could not be read and are')]:
            lua, g, ns = open_bank('LOCS[14558] = nil')
            change_and_close(lua, g, 'CONT[6][2][9] = { 99001 }', sec)
            self.assertIn(left_out + ' left out.', box(g, ns))

    def test_the_old_save_shape_is_never_read(self):
        _, g, ns = client(saved_char('{ at = 1766440000, items = { "12930" } }'))
        self.assertEqual(fields(build(ns))[1], '-')
        self.assertIn('not read yet', bank_line(ns))
        bank_read(g)
        self.assertEqual(build(ns), VECTOR)

    def test_a_broken_account_field_is_never_read(self):
        for bad in ['true', '"x"', '{}', '{ at = 5 }', '{ at = -1, items = {} }', '{ at = 1766440000, items = "x" }']:
            _, g, ns = client(saved_char(f'{{ char = {{ at = 1766440000, items = {{ "12930" }}, unknown = "x" }}, account = {bad} }}'))
            self.assertEqual(fields(build(ns))[1], '1766440000.12930', bad)
            self.assertEqual(box(g, ns), 'Bank: read 22 Dec 21:46<1766440000>', bad)
            bank_read(g)
            self.assertEqual(build(ns), VECTOR, 'the next read repairs it: ' + bad)


RULES = json.loads((ROOT / 'rules' / 'rules.json').read_text(encoding='utf-8'))
SPECS = {'WARRIOR': 'arms fury protection', 'PALADIN': 'holy protection retribution', 'HUNTER': 'beast_mastery marksmanship survival',
         'ROGUE': 'assassination combat subtlety', 'PRIEST': 'discipline holy shadow', 'SHAMAN': 'elemental enhancement restoration',
         'MAGE': 'arcane fire frost', 'WARLOCK': 'affliction demonology destruction', 'DRUID': 'balance feral restoration'}


def spend(cls, picks):
    """Lua: this class's trees with one point in each talent named in picks."""
    lua = [class_trees(cls), 'RANKS[501] = {}']
    left = list(picks)
    for tab, tree in enumerate(TALENT_TABLE[cls]['trees'], 1):
        for k, t in enumerate(tree['talents'], 1):
            if t[0] in left:
                lua.append(f'RANKS[501][{1000 * tab + 100 - k}] = {left.count(t[0])}')
                left = [n for n in left if n != t[0]]
    assert not left, left
    return '; '.join(lua)


def coach(cls, level, setup):
    """A client whose first refresh has run, with the /coach window open."""
    lua, g, ns = client(f'STATE.class, STATE.level = "{cls}", {level}; {setup}')
    g.RUN()
    g.SlashCmdList.FOREVERCOACH('')
    return lua, g, ns, ns.Char(ns)


def window(ns):
    f = ns.UI.frame
    return f.sub.GetText(f.sub) + '\n' + f.text.GetText(f.text)


def order(key, upto):
    return [name for lvl, name in RULES['talentBuilds'][key]['order'] if lvl <= upto]


def step_label(key, level):
    """The guide's step at this level as Coach words it: 'Cruelty 2/5'."""
    names = [name for _, name in RULES['talentBuilds'][key]['order']]
    name, total = names[level - 10], names.count(names[level - 10])
    return f'{name} {names[:level - 9].count(name)}/{total}' if total > 1 else name


class CoachSkillTests(unittest.TestCase):
    """Advice to learn First Aid needs a whole read of the skill list."""
    MOCK = """STATE.skills = { ['First Aid'] = 40 }; MODE = 'ready'; READS = 0
        local C = C_SkillInfo
        local count, get = C.GetNumSkillLines, C.GetSkillLineInfo
        C.GetNumSkillLines = function()
          READS = READS + 1
          if MODE == 'zero' then return 0 elseif MODE == 'headers' then return 1 elseif MODE == 'count' then error('not ready') elseif MODE == 'nocount' then return nil end
          return count()
        end
        C.GetSkillLineInfo = function(i)
          if i == 2 and MODE == 'throw' then error('not ready') elseif i == 2 and MODE == 'nilrow' then return nil end
          local row = get(i)
          if i == 2 and MODE == 'noname' then row.name = nil elseif i == 2 and MODE == 'blankname' then row.name = '' elseif i == 2 and MODE == 'norank' then row.rank = SECRET end
          return row
        end"""

    def start(self, mode, extra=''):
        lua, g, ns = client(TIMED + self.MOCK + f"; MODE = '{mode}'; " + extra)
        ns.Char(ns).sessions = lua.table(lua.table(seconds=1200, recovery=700))
        return lua, g, ns

    def advice(self, g, ns):
        g.SlashCmdList.FOREVERCOACH('')
        text = window(ns)
        g.SlashCmdList.FOREVERCOACH('')
        self.assertIn('Standing still', text)
        self.assertIsNone(ns.Char(ns).lastError)
        return 'Learn First Aid' in text

    def test_an_unfinished_skill_list_gives_no_advice_and_is_read_again(self):
        for mode in ('zero', 'count', 'nocount', 'nilrow', 'throw', 'noname', 'blankname', 'norank', 'headers'):
            for known in (True, False):
                with self.subTest(mode=mode, known=known):
                    _, g, ns = self.start(mode, '' if known else "STATE.skills = { Mining = 75 }")
                    g.WAIT(6)
                    self.assertFalse(self.advice(g, ns))
                    g.MODE = 'ready'
                    g.WAIT(6)  # no event and no click: Coach looks again by itself
                    self.assertEqual(self.advice(g, ns), not known)

    def test_a_skill_list_that_never_comes_is_not_read_forever(self):
        _, g, ns = self.start('zero')
        g.WAIT(120)
        reads = g.READS
        self.assertGreater(reads, 2)
        g.WAIT(600)
        self.assertEqual(g.READS, reads)
        self.assertFalse(self.advice(g, ns))

    def test_a_whole_skill_list_is_read_once(self):
        for extra in ('', 'STATE.folded = true', 'STATE.skills = {}; STATE.folded = true'):
            _, g, ns = self.start('ready', extra)
            g.WAIT(6)
            reads = g.READS
            g.WAIT(120)
            self.assertEqual(g.READS, reads)
            self.assertFalse(self.advice(g, ns))


class CoachTalentTests(unittest.TestCase):
    """Coach's own talent advice on a client that offers only what Forever loads."""

    def test_the_spec_and_the_trees_of_every_class(self):
        for cls, c in TALENT_TABLE.items():
            with self.subTest(cls=cls):
                spent = [sum(t[3] for t in tree['talents']) for tree in c['trees']]
                _, _, ns, char = coach(cls, 60, class_trees(cls))
                self.assertIsNone(char.lastError)
                tabs = char.snapshot.talents.tabs
                self.assertEqual([(t.name, t.spent) for t in tabs.values()], list(zip([t['name'] for t in c['trees']], spent)))
                spec = SPECS[cls].split()[spent.index(max(spent))]
                self.assertIn(f'spec: {spec} (talents)', window(ns))

    def test_every_guide_followed_to_the_letter_has_nothing_to_correct(self):
        for key in RULES['talentBuilds']:
            for level in (10, 25, 60):
                with self.subTest(key=key, level=level):
                    cls, spec = key.split(':')
                    lua, _, ns, char = coach(cls, level, spend(cls, order(key, level)))
                    char.specOverride = spec
                    ns.Refresh(ns, 'test')
                    self.assertIsNone(char.lastError)
                    self.assertIsNone(char.talentPlan.next)
                    self.assertEqual(char.talentPlan.offPlan, 0)
                    self.assertNotIn('guide', window(ns).replace('leveling', ''))

    def test_unspent_points_name_the_next_talent_of_the_players_own_spec(self):
        _, g, ns, _ = coach('WARRIOR', 20, spend('WARRIOR', order('WARRIOR:fury', 18)) + '; UNSPENT = 2')
        step = [name for lvl, name in RULES['talentBuilds']['WARRIOR:fury']['order'] if lvl == 19][0]
        text = window(ns)
        self.assertIn('2 unspent talent points', text)
        self.assertRegex(text, 'Next per guide: ' + step)
        self.assertRegex(text, r'Talents next\|r  21: [^\n]+\n[^\n]*Fury')
        g.SlashCmdList.FOREVERCOACH('levelup')
        card = ns.LevelUp.frame.text.GetText(ns.LevelUp.frame.text)
        self.assertRegex(card, r'^\|cffffd54fTalent\|r  2 unspent talent points\n[^\n]*Next per guide: ' + step)

    def test_talents_off_the_guide_are_seen(self):
        picks = order('MAGE:frost', 12) + ['Incineration'] * 5
        _, _, ns, char = coach('MAGE', 17, spend('MAGE', picks))
        char.specOverride = 'frost'
        ns.Refresh(ns, 'test')
        self.assertIn('Talents differ from the guide at level 13', window(ns))
        self.assertIn("5 talent points outside the guide's plan", window(ns))

    def test_talent_changes_not_applied_yet_give_no_advice(self):
        lua, g, ns, char = coach('WARRIOR', 20, spend('WARRIOR', order('WARRIOR:fury', 18)) + '; UNSPENT = 2')
        self.assertIn('Next per guide', window(ns))
        # the player clicks ten points in another tree and does not apply them
        lua.execute('STAGED, UNSPENT = true, 0; for id = 3090, 3099 do RANKS[501][id] = 1 end')
        ns.Refresh(ns, 'test')
        text = window(ns)
        self.assertNotIn('unspent', text)
        self.assertNotIn('Talents next', text)
        self.assertNotIn('guide', text.replace('leveling', ''))
        self.assertIn('spec: fury (talents)', text, 'gear is still scored for the talents that count')
        self.assertIn('Talents could not be read (talent changes not applied yet)', text)
        self.assertIsNone(char.talentPlan)
        self.assertNotIn('Talent|r', str(ns.LevelUp.Text(ns.LevelUp, ns.LevelUp.Build(ns.LevelUp, char))))
        # ten more refreshes keep the spec, and a reload does
        for _ in range(10):
            ns.Refresh(ns, 'test')
        self.assertIn('spec: fury (talents)', window(ns))
        # applied: the client says so and the advice is back without opening the window again
        lua.execute('STAGED, UNSPENT = false, 2; for id = 3090, 3099 do RANKS[501][id] = nil end')
        g.RUN()
        g.FIRE('TRAIT_CONFIG_UPDATED', 501)
        g.RUN()
        self.assertIn('Next per guide', window(ns))
        self.assertNotIn('could not be read', window(ns))

    def test_switching_the_talent_group_refreshes_the_advice(self):
        lua, g, ns, _ = coach('WARRIOR', 20, spend('WARRIOR', order('WARRIOR:fury', 20)) + '; CONFIGS[2] = 502; RANKS[502] = { [3099] = 5 }')
        self.assertIn('spec: fury (talents)', window(ns))
        lua.execute('SPECGROUP = 2')
        g.FIRE('ACTIVE_COMBAT_CONFIG_CHANGED', 502)
        g.RUN()
        self.assertIn('spec: protection (talents)', window(ns))

    def test_unreadable_talents_say_so_instead_of_guessing(self):
        _, g, ns, char = coach('WARRIOR', 20, 'CONFIGS = {}')
        text = window(ns)
        self.assertIn('Talents could not be read (no talent setup)', text)
        self.assertNotIn('Talents next', text)
        self.assertIn('spec: arms (default)', text)
        char.findings = None
        ns.LevelUp.Show(ns.LevelUp, True)
        self.assertNotIn('all set', last_chat(g))
        self.assertIn('no talent setup', last_chat(g))

    def test_before_the_first_talent_point_nothing_is_missing(self):
        _, g, ns, char = coach('WARRIOR', 8, 'CONFIGS = {}')
        self.assertNotIn('could not be read', window(ns))
        self.assertIn("Talents next|r  Coach can't tell your spec yet. Type /coach spec followed by one of: arms, fury, protection", window(ns))
        char.findings = None
        ns.LevelUp.Show(ns.LevelUp, True)
        self.assertIn('all set', last_chat(g))

    def test_talents_unlocked_before_level_10_are_not_guessed_while_a_change_is_pending(self):
        # ranks in the legacy tree unlock talents earlier (Camelot GetTalentUnlockLevel)
        lua, _, ns, char = coach('WARRIOR', 8, 'RANKS[501] = { [3099] = 1 }')
        self.assertIn('spec: protection (talents)', window(ns))
        lua.execute('STAGED = true')
        ns.Refresh(ns, 'test')
        self.assertIn('spec: protection (talents)', window(ns))
        self.assertIn('Talents could not be read (talent changes not applied yet)', window(ns))
        self.assertIsNone(char.talentPlan)

    def test_unreadable_points_leave_the_talents_readable(self):
        for broken in ('nil', 'function() error("x") end', 'function() return {} end', 'function() return { { quantity = SECRET } } end'):
            with self.subTest(broken=broken):
                _, _, ns, char = coach('WARRIOR', 20, spend('WARRIOR', order('WARRIOR:fury', 18)) + f'; C_Traits.GetTreeCurrencyInfo = {broken}')
                self.assertIsNone(char.lastError)
                self.assertIn('spec: fury (talents)', window(ns))
                self.assertNotIn('unspent', window(ns))
                self.assertNotIn('Talents differ', window(ns), 'two points may simply be unspent')
                self.assertNotIn('Respec', window(ns))
                self.assertRegex(window(ns), r'Talents next\|r  21: ')
                self.assertEqual(talents(ns).count('-'), 2, 'the export does not need them')
        # further than the level allows: at least the points spent count
        _, _, ns, char = coach('WARRIOR', 20, spend('WARRIOR', order('WARRIOR:fury', 25)) + '; C_Traits.GetTreeCurrencyInfo = nil')
        self.assertNotIn('outside the guide', window(ns))
        self.assertIn('Talents next|r  21: ' + step_label('WARRIOR:fury', 26), window(ns))

    def test_a_guide_is_silent_from_the_first_step_the_client_lacks(self):
        # a client without the first talent of the Balance and Restoration orders
        gone = "for _, n in pairs(NODES) do if SPELLNAMES[n.spell] == 'Starlight Wrath' then SPELLNAMES[n.spell] = 'Other' end end"
        for spec in ('balance', 'restoration'):
            self.assertEqual(order('DRUID:' + spec, 10), ['Starlight Wrath'])
            for level, unspent in [(8, 0), (10, 1), (16, 7), (23, 6), (27, 1), (30, 0), (58, 0)]:
                with self.subTest(level=level, spec=spec):
                    lua, g, ns, char = coach('DRUID', level, spend('DRUID', []) + f'; RANKS[501][1099] = {5 if level > 20 else 0}; UNSPENT = {unspent}; ' + gone)
                    char.specOverride = spec
                    ns.Refresh(ns, 'test')
                    text = window(ns)
                    self.assertIsNone(char.lastError)
                    self.assertNotIn('Next per guide', text)
                    self.assertNotIn('Talents next', text)
                    self.assertNotIn("outside the guide's plan", text, 'the guide is for other trees')
                    self.assertNotIn('Talents differ', text, 'the guide is for other trees')
                    if unspent:
                        self.assertIn('Open talents (N) and spend them', text)

    def test_a_druid_without_a_talent_setup_sees_only_talents_of_the_trees(self):
        # the mock's empty setup; what the game returns below level 10 is not known
        most = {t[0]: t[4] for tree in TALENT_TABLE['DRUID']['trees'] for t in tree['talents']}
        self.assertNotIn('Improved Wrath', most)
        for level in (5, 9):
            for spec in (None, 'balance', 'feral', 'restoration'):
                with self.subTest(level=level, spec=spec):
                    _, g, ns, char = coach('DRUID', level, class_trees('DRUID') + '; CONFIGS = {}')
                    char.specOverride = spec
                    ns.Refresh(ns, 'test')
                    self.assertIsNone(char.lastError)
                    self.assertEqual(char.gear.spec, spec or 'balance', 'Balance is the default')
                    key = 'DRUID:' + char.gear.spec
                    text = window(ns)
                    if spec is None: # no points yet: the guides differ, so no talent is named
                        self.assertIn("Talents next|r  Coach can't tell your spec yet. Type /coach spec followed by one of: balance, feral, restoration", text)
                        self.assertEqual(len(char.talentPlan.timeline), 0)
                        self.assertNotIn('Improved Wrath', text)
                        continue
                    self.assertIn('Talents next|r  ' + ', '.join(f'{n}: {step_label(key, n)}' for n in (10, 11, 12)) + '\n', text)
                    # the whole plan is saved, and the desktop app shows it
                    names = [step.raw for step in char.talentPlan.timeline.values()]
                    self.assertEqual(len(names), 51)
                    for name in set(names):
                        self.assertIn(name, most)
                        self.assertLessEqual(names.count(name), most[name], name)
                    g.SlashCmdList.FOREVERCOACH('levelup')
                    card = str(ns.LevelUp.Text(ns.LevelUp, ns.LevelUp.Build(ns.LevelUp, char)))
                    self.assertNotIn('Improved Wrath', '\n'.join([text, card, *g.CHAT.values()]))

    def test_balance_and_restoration_druids_get_named_advice_at_every_level(self):
        for spec in ('balance', 'restoration'):
            key = 'DRUID:' + spec
            for level in range(10, 61):
                with self.subTest(spec=spec, level=level):
                    _, _, ns, char = coach('DRUID', level, spend('DRUID', order(key, level - 1)) + '; UNSPENT = 1')
                    char.specOverride = spec
                    ns.Refresh(ns, 'test')
                    text = window(ns)
                    self.assertIsNone(char.lastError)
                    self.assertFalse(char.talentPlan.gaps)
                    self.assertIn(f'Next per guide: {step_label(key, level)} (Icy Veins: {spec.capitalize()} Druid leveling)', text)
                    later = ', '.join(f'{n}: {step_label(key, n)}' for n in range(level + 1, min(level + 3, 60) + 1))
                    self.assertEqual('Talents next' in text, level < 60)
                    if later:
                        self.assertIn('Talents next|r  ' + later + '\n', text)

    def test_the_steps_before_a_gap_are_still_advised(self):
        # Fury: Cruelty 5, then Unbridled Wrath 5 (levels 15-19), then Furious Precision
        self.assertEqual(order('WARRIOR:fury', 20)[5:], ['Unbridled Wrath'] * 5 + ['Furious Precision'])
        gone = "for _, n in pairs(NODES) do if SPELLNAMES[n.spell] == 'Unbridled Wrath' then SPELLNAMES[n.spell] = 'Other' end end"
        fewer = "for _, n in pairs(NODES) do if SPELLNAMES[n.spell] == 'Unbridled Wrath' then n.maxRanks = 3 end end"
        for gap, level, spent, unspent, now, later in [
                (gone, 13, 3, 1, 'Cruelty 4/5', '14: Cruelty 5/5\n'), (gone, 14, 5, 0, None, None), (gone, 16, 5, 2, None, None),
                (fewer, 15, 5, 1, 'Unbridled Wrath 1/3', '16: Unbridled Wrath 2/3, 17: Unbridled Wrath 3/3\n'),
                (fewer, 18, 8, 1, None, None), (fewer, 25, 8, 8, None, None)]:
            with self.subTest(gap=gap[-30:], level=level):
                _, _, ns, char = coach('WARRIOR', level, spend('WARRIOR', order('WARRIOR:fury', 9 + spent)) + f'; UNSPENT = {unspent}; ' + gap)
                self.assertEqual(char.gear.spec, 'fury')
                text = window(ns)
                self.assertEqual('Next per guide: ' + str(now) in text, now is not None)
                self.assertEqual('Next per guide' in text, now is not None)
                self.assertEqual('Talents next' in text, later is not None)
                if later:
                    self.assertIn('Talents next|r  ' + later, text)

    def test_nobody_is_sent_back_to_a_guide_with_a_gap(self):
        gone = "for _, n in pairs(NODES) do if SPELLNAMES[n.spell] == 'Unbridled Wrath' then SPELLNAMES[n.spell] = 'Other' end end"
        _, _, ns, char = coach('WARRIOR', 20, spend('WARRIOR', ['Cruelty'] * 4 + ['Enrage'] * 5 + ['Booming Voice'] * 2) + '; ' + gone)
        char.specOverride = 'fury'
        ns.Refresh(ns, 'test')
        self.assertEqual(char.talentPlan.next.name, 'Cruelty 5/5')
        self.assertNotIn('Talents differ', window(ns))
        self.assertNotIn('outside the guide', window(ns))

    def test_points_that_came_early_are_on_the_guide(self):
        # the legacy perk Talented gives every talent point up to five levels early
        for level in (8, 20):
            for ahead in (1, 5):
                points = level - 9 + ahead
                for unspent in {0, min(2, points)}:
                    if points == 0:
                        continue
                    with self.subTest(level=level, ahead=ahead, unspent=unspent):
                        key = 'WARRIOR:fury'
                        _, g, ns, char = coach('WARRIOR', level, spend('WARRIOR', order(key, 9 + points - unspent)) + f'; UNSPENT = {unspent}')
                        char.specOverride = 'fury'
                        ns.Refresh(ns, 'test')
                        text = window(ns)
                        self.assertIsNone(char.lastError)
                        self.assertNotIn('outside the guide', text)
                        self.assertNotIn('Talents differ', text)
                        # the next point comes at the next level
                        self.assertIn('Talents next|r  ' + ', '.join(f'{level + n}: {step_label(key, 9 + points + n)}' for n in (1, 2, 3)) + '\n', text)
                        # the desktop app shows the saved timeline around the player's level
                        steps = list(char.talentPlan.timeline.values())
                        self.assertEqual([s.level for s in steps if s.state == 'later'][:3], [level + n for n in (1, 2, 3)])
                        self.assertEqual([s.level for s in steps if s.state != 'later'][-1], level)
                        self.assertEqual('unspent' in text, unspent > 0)
                        if unspent:
                            self.assertIn(f'{unspent} unspent talent point', text)
                            self.assertIn('Next per guide: ' + step_label(key, 10 + points - unspent), text)
                            g.SlashCmdList.FOREVERCOACH('levelup')
                            self.assertIn('unspent talent point', ns.LevelUp.frame.text.GetText(ns.LevelUp.frame.text))

    def test_early_points_off_the_guide_are_still_seen(self):
        _, _, ns, char = coach('MAGE', 12, spend('MAGE', order('MAGE:frost', 12) + ['Incineration'] * 5))
        char.specOverride = 'frost'
        ns.Refresh(ns, 'test')
        self.assertIn('Talents differ from the guide at level 13', window(ns))
        self.assertIn("5 talent points outside the guide's plan", window(ns))

    def test_a_plan_saved_by_an_older_version_is_still_worded_at_logout(self):
        _, _, ns, char = coach('MAGE', 17, spend('MAGE', order('MAGE:frost', 12) + ['Incineration'] * 5))
        char.specOverride = 'frost'
        ns.Refresh(ns, 'test')
        char.talentPlan.early = None
        findings = ns.Audit.Run(ns.Audit, char)
        self.assertIn('Talents differ from the guide at level 13', [f.text for f in findings.values()])

    def test_a_level_up_whose_point_is_not_there_yet_corrects_nothing(self):
        _, _, ns, _ = coach('WARRIOR', 21, spend('WARRIOR', order('WARRIOR:fury', 20)))
        self.assertNotIn('Talents differ', window(ns))
        self.assertIn('Talents next|r  21: ' + step_label('WARRIOR:fury', 21), window(ns))


if __name__ == '__main__':
    unittest.main()
