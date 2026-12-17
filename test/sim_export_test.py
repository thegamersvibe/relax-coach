#!/usr/bin/env python3
"""/relax sim: the RELAXSIM:1 export for the website's sim tab. Real TOC modules, mocked client, synthetic data only.

The fixed inventory below is the addon test vector: the website's importer test pastes VECTOR verbatim
(wow-forever-hub src/lib/bis/sim/import/simImportRelax.test.ts), so a change to the format breaks both sides.
The Mage talent trees (names, tier, column) are the website's client talent table (1.60.1.71427) in tier/column order;
the mock hands them out in reverse index order so the export's own sort is what puts them in order."""
import ast
from pathlib import Path
import unittest
import lupa.lua51 as lupa

ROOT = Path(__file__).resolve().parents[1]
ADDON = ROOT / 'addon' / 'ForeverCoach'
TREE = ast.parse((ROOT / 'test' / 'harness.py').read_text())
MOCK = next(ast.literal_eval(n.value) for n in TREE.body
            if isinstance(n, ast.Assign) and any(isinstance(t, ast.Name) and t.id == 'MOCK' for t in n.targets))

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
'''

# The exact export of the fixed inventory above. Pasted verbatim into the website's importer test.
VECTOR = ('RELAXSIM:1:MAGE:Gnome:60:'
          '230025000000000000-50500231200000000-050000000000000000.afa15e:'
          '10024,1503;16335;16415,929;45;16413,1900;11662;16414,2543;22231,2588;19595,1888;14146;17045;17063;'
          '17691;17744;16336,0,5;16890,2504;11262;10766:9cfd4d')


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
        text, err = ns.SimExport.Build(ns.SimExport)
        self.assertIsNone(err)
        self.assertEqual(text, VECTOR)
        self.assertLess(len(text), 2048)

    def test_slash_relax_sim_opens_the_copy_box_selected(self):
        _, g, ns = client()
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
        self.assertIn('/relax sim', last_chat(g))
        self.assertIsNone(ns.SimExport.frame)
        g.SlashCmdList.FOREVERCOACH('help')
        self.assertIn('/relax sim', last_chat(g))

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
        self.assertTrue(text.startswith('RELAXSIM:1:MAGE:NightElfrx:60:'), text[:40])

    def test_worst_case_stays_under_two_kilobytes(self):
        big = '; '.join(f'[{s}] = {{ 2147483647, 2147483647, -2147483647, 2147483647, 2147483647, 2147483647, 2147483647 }}' for s in range(1, 20))
        _, g, ns = client('SIMGEAR = {' + big.replace('; ', ', ') + '}')
        text, _ = ns.SimExport.Build(ns.SimExport)
        self.assertLess(len(text), 2048, len(text))


if __name__ == '__main__':
    unittest.main()
