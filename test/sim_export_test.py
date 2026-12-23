#!/usr/bin/env python3
"""/relax export (and /relax sim): the RELAXSIM:2 export for the website: worn gear, talents, bags and the last bank read.
Real TOC modules, mocked client, synthetic data only.

The fixed inventory below is the addon test vector: the website's importer test pastes VECTOR verbatim
(wow-forever-hub src/lib/bis/sim/import/simImportRelax.test.ts), so a change to the format breaks both sides.
The Mage talent trees (names, tier, column) are the website's client talent table (1.60.1.71427) in tier/column order;
the mock hands them out in reverse index order so the export's own sort is what puts them in order.

The bank mock is the tab kind (Blizzard's Forever 1.60.1.71619 interface code): container -1 is the keyring, 5 the reagent
bag, character tabs 6-14, account tabs 15-23, and a tab has slots only while the bank is open. A mock can't prove when the
real client fills the tabs or in which order it sends its events."""
import ast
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
function GetNumTalentTabs() return SIMTREES and #SIMTREES or 0 end
function GetTalentTabInfo(tab) return SIMTREES[tab][1], "icon", 0, "bg" end
function GetNumTalents(tab) return #SIMTREES[tab][2] end
-- reverse index order: the export must sort by tier and column itself
function GetTalentInfo(tab, i)
  local list = SIMTREES[tab][2]
  local t = list[#list + 1 - i]
  if SIMTALENTSECRET then return t[1], "icon", t[2], t[3], SECRET, t[5] end
  return t[1], "icon", t[2], t[3], t[4], t[5]
end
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

    def test_unreadable_talents_export_no_talents(self):
        _, g, ns = client('SIMTALENTSECRET = true')
        text, err = ns.SimExport.Build(ns.SimExport)
        self.assertIsNone(err)
        self.assertEqual(text.split(':')[5], '')
        _, g, ns = client('SIMTREES = nil')
        text, _ = ns.SimExport.Build(ns.SimExport)
        self.assertEqual(text.split(':')[5], '')

    def test_tokens_are_plain(self):
        _, g, ns = client('STATE.race = "Night Elf|r:x"; STATE.class = "ma:ge"')
        text, _ = ns.SimExport.Build(ns.SimExport)
        self.assertTrue(text.startswith('RELAXSIM:2:MAGE:NightElfrx:60:'), text[:40])

    def test_worn_gear_alone_stays_under_two_kilobytes(self):
        big = '; '.join(f'[{s}] = {{ 2147483647, 2147483647, -2147483647, 2147483647, 2147483647, 2147483647, 2147483647 }}' for s in range(1, 20))
        _, g, ns = client('CONT = {}; SIMGEAR = {' + big.replace('; ', ', ') + '}')
        text, _ = ns.SimExport.Build(ns.SimExport)
        self.assertLess(len(text), 2048, len(text))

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
        g.RUN()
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
        self.assertEqual(g.REQUESTS[14558], 1, 'asked for once')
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
        self.assertEqual(g.RUN(), 0, 'nothing to wait for')
        g.CLOSEBANK()
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;18397;14558;13001,0,5')
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440060> (account bank 22 Dec 21:46<1766440000>)')
        # both again: one date
        lua.execute('CLOCK = CLOCK + 60; ACCVIEW = true')
        bank_read(g)
        self.assertEqual(bank_line(ns), 'Bank: read 22 Dec 21:46<1766440120>')

    def test_an_item_moved_out_is_saved_after_the_second_look(self):
        for tab, left in [(7, '12930;18397;13001,0,5'), (15, '12930;18397;14558')]:
            lua, g, ns = client()
            g.OPENBANK()
            while g.RUN():
                pass
            self.assertEqual(build(ns), VECTOR)
            lua.execute(f'CLOCK = CLOCK + 60; CONT[{tab}][2] = {{}}')
            g.FIRE('BAG_UPDATE_DELAYED')
            self.assertEqual(g.LASTWAIT, 0.1)
            g.RUN()
            self.assertIn('.12930;18397;14558;13001,0,5:', build(ns), 'one look is not enough')
            self.assertEqual(g.LASTWAIT, 1)
            g.RUN()
            self.assertEqual(fields(build(ns))[1], '1766440060.' + left)
            self.assertEqual(g.RUN(), 0)

    def test_two_smaller_reads_that_differ_are_not_saved(self):
        lua, g, ns = client()
        bank_read(g)
        lua.execute('CLOCK = CLOCK + 60; EMPTYTAB(6, 7)')
        g.OPENBANK()
        g.RUN()
        lua.execute('CONT[6][2][1] = { 12930 }')
        g.RUN()
        self.assertIn('14558', build(ns), 'the second look found more than the first')
        g.RUN()
        self.assertEqual(fields(build(ns))[1], '1766440060.12930;13001,0,5', 'the third look agrees with the second')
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


if __name__ == '__main__':
    unittest.main()
