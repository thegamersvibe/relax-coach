#!/usr/bin/env python3
"""Gear advice (1.7.2): both GearQuest layouts, battleground rewards, the trip-worth-it bar and level 60.

  python -I -B test/gear_test.py

Runs the real ForeverCoach files in Lua 5.1 (lupa) against the harness's mocked client. GearQuest data
here is synthetic (no GearQuest code or data is copied); the packed table follows the layout GearQuest
Forever 1.2.x ships. The real-shape case uses a level-51 warrior's equipped item ids from a saved
snapshot (names and realm removed) with synthetic scores. Exits non-zero on any failure."""
import ast, os, sys
try:
    import lupa.lua51 as lupa
except ImportError:
    import lupa

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..')
ADDON = os.path.join(ROOT, 'addon', 'ForeverCoach')
FILES = ['Rules', 'Core', 'Route', 'Session', 'Gear', 'Talents', 'Dungeons', 'Audit', 'Macros', 'Reactions', 'UI']
_tree = ast.parse(open(os.path.join(ROOT, 'test', 'harness.py'), encoding='utf-8').read())
MOCK = next(ast.literal_eval(n.value) for n in _tree.body
            if isinstance(n, ast.Assign) and getattr(n.targets[0], 'id', None) == 'MOCK')
SRC = {f: open(os.path.join(ADDON, f + '.lua'), encoding='utf-8').read() for f in FILES}
fails = []


def check(cond, msg):
    print(('PASS ' if cond else 'FAIL ') + msg)
    if not cond:
        fails.append(msg)


# Equipped items: slot -> (id, equip loc, score). Ids 274604 etc. are the real-snapshot shape below.
SLOT_LOC = {1: 'INVTYPE_HEAD', 2: 'INVTYPE_NECK', 3: 'INVTYPE_SHOULDER', 15: 'INVTYPE_CLOAK', 5: 'INVTYPE_CHEST',
            9: 'INVTYPE_WRIST', 10: 'INVTYPE_HAND', 6: 'INVTYPE_WAIST', 7: 'INVTYPE_LEGS', 8: 'INVTYPE_FEET',
            11: 'INVTYPE_FINGER', 12: 'INVTYPE_FINGER', 13: 'INVTYPE_TRINKET', 14: 'INVTYPE_TRINKET',
            16: 'INVTYPE_WEAPONMAINHAND', 17: 'INVTYPE_SHIELD', 18: 'INVTYPE_RANGEDRIGHT'}
GQ_SLOT = {1: 'Head', 2: 'Neck', 3: 'Shoulder', 15: 'Back', 5: 'Chest', 9: 'Wrist', 10: 'Hands', 6: 'Waist',
           7: 'Legs', 8: 'Feet', 11: 'Finger', 12: 'Finger', 13: 'Trinket', 14: 'Trinket', 16: 'MainHand',
           17: 'SecondaryHand', 18: 'Ranged'}
# A level-51 Dwarf protection warrior's equipped ids (from a saved snapshot; synthetic scores, total 960).
SNAPSHOT = {1: 275006, 2: 274385, 3: 287014, 5: 275005, 6: 10798, 7: 287013, 8: 10276, 9: 10282, 10: 287012,
            11: 12001, 12: 12002, 13: 17774, 14: 276743, 15: 17739, 16: 10837, 17: 279831, 18: 274604}
SCORE = {inv: 60.0 for inv in SNAPSHOT}
SCORE[18] = 13.2  # the ranged slot from the report (Frosty Blunderbuss)
PACKED_SLOTS = ["Back", "Chest", "Feet", "Finger", "Hands", "Head", "Legs", "MainHand", "Neck", "Ranged",
                "SecondaryHand", "Shoulder", "Trinket", "Waist", "Wrist"]
SPECS = ["arms", "fury", "protection"]


def lua_str(s):
    return '"' + s.replace('\\', '\\\\').replace('"', '\\"').replace('\n', '\\n') + '"'


def packed(rows, malformed=0):
    """rows: list of (id, slot, lo, hi, score, faction, spec). One packed table, both factions."""
    by = {'Alliance': [], 'Horde': []}
    rank = {}
    for (iid, slot, lo, hi, score, fac, spec) in rows:
        key = (fac, slot, spec)
        rank[key] = rank.get(key, 0) + 1
        by[fac].append('%d %d %d %d %d %d %s 0' % (iid, PACKED_SLOTS.index(slot) + 1, lo, hi, rank[key],
                                                  SPECS.index(spec) + 1, ('%g' % score)))
    for fac in by:
        by[fac][1:1] = ['not a row', '1 99 1 60 1 3 5 0', '7 1 1 60 1 9 5 0'][:malformed]
    rows_lua = ',\n'.join('["%s"] = %s' % (f, lua_str('\n'.join(by[f]) + '\n')) for f in by)
    return ('{ slots = {%s}, specs = {%s}, extras = { {suffix="of the Bear"} },\n rows = {\n%s\n} }'
            % (','.join(lua_str(s) for s in PACKED_SLOTS), ','.join(lua_str(s) for s in SPECS), rows_lua))


class Lua:
    """A fact value given as Lua source."""
    def __init__(self, src): self.src = src
    def __str__(self): return self.src


def array(rows):
    return '{' + ',\n'.join('{%d,%s,%d,%d,1,%s,%s,%g}' % (iid, lua_str(slot), lo, hi, lua_str(spec), lua_str(fac), score)
                            for (iid, slot, lo, hi, score, fac, spec) in rows) + '}'


def facts_lua(facts):
    out = []
    for iid, f in facts.items():
        out.append('[%d]={%s}' % (iid, ','.join('%s=%s' % (k, lua_str(v) if isinstance(v, str) else v)
                                                 for k, v in f.items())))
    return '{' + ',\n'.join(out) + '}'


def equipped_rows(level, fac='Alliance', spec='protection'):
    return [(iid, GQ_SLOT[inv], 1, 60, SCORE[inv], fac, spec) for inv, iid in SNAPSHOT.items()]


def client(level, rows, facts, layout='packed', zone="Un'Goro Crater", equipped=SNAPSHOT, malformed=0, fdj=None,
           early=None, early_facts=None, early_malformed=0, early_old=None, reps=None, folded=False, skills=None, crafts=None, locale=None):
    L = lupa.LuaRuntime(unpack_returned_tuples=True)
    L.execute(MOCK)
    G = L.globals()
    G.STATE.level = level
    G.STATE.zone = zone
    G.EMPTY_ROUTE = L.table()
    G.STATE.reps = L.table_from(reps or {})
    G.STATE.folded = folded
    if skills is not None:
        G.STATE.skills = L.table_from(skills)
    G.STATE.talents = L.eval('{ {"Arms", {}}, {"Fury", {}}, {"Protection", {}} }')
    eq = L.table()
    for inv, iid in equipped.items():
        eq[inv] = iid
    G.STATE.equipped = eq
    data = 'warriorPicksPacked = %s' % packed(rows, malformed) if layout == 'packed' else \
        'warriorPicks = %s' % array(rows)
    if layout == 'neither':
        data = 'warriorSomethingNew = {}'
    if early:  # (layout, rows): the class's level 1-9 table, packed (shipped) or the old row array
        data += ', warriorEarly1to9Packed = %s' % packed(early[1], early_malformed) if early[0] == 'packed' else \
            ', warriorEarly1to9 = %s' % array(early[1])
        data += ', warriorEarly1to9Facts = %s' % facts_lua(early_facts or {})
    if early_old:  # rows for an old warriorEarly1to9 array beside the packed 1-9 table (both names present)
        data += ', warriorEarly1to9 = %s' % array(early_old)
    L.execute('GearQuest = { Data = { %s, warriorItemFacts = %s } }' % (data, facts_lua(facts)))
    if crafts is not None:  # GearQuest's own table: item id -> profession and the rank that crafts it
        L.execute('GearQuest.CraftSkills = %s' % crafts)
    if locale:  # a client in another language, and GearQuest's own translation of profession names (it has none for Mining)
        L.execute('GetLocale = function() return "%s" end' % locale)
        L.execute('GearQuest.Log = { EnglishProfession = function(_, name)'
                  ' return ({ Ingenieurskunst = "Engineering", Schmiedekunst = "Blacksmithing",'
                  ' Lederverarbeitung = "Leatherworking", Drachenlederverarbeitung = "Leatherworking" })[name] or name end }')
    L.execute('SPEC_GQ = "protection"; GearQuest.Spec = { GetDisplaySpec = function() return SPEC_GQ end,'
              ' GetDefaultSpec = function() return "arms" end,'
              ' GetOptions = function() return {{id="arms"},{id="fury"},{id="protection"}} end }')
    for inv, iid in SNAPSHOT.items():
        G.LOCS[iid] = SLOT_LOC[inv]
    for (iid, slot, *_rest) in rows + list(early[1] if early else []) + list(early_old or []):
        if not G.LOCS[iid]:
            G.LOCS[iid] = SLOT_LOC[next(i for i, s in GQ_SLOT.items() if s == slot)]
    if fdj:
        L.execute('ForeverDungeonJournal_NS = { DB = %s }' % fdj)
    ns = L.table()
    for f in FILES:
        L.execute('return function(...) ' + SRC[f] + '\nend')('ForeverCoach', ns)
    G.FIRE('ADDON_LOADED', 'ForeverCoach')
    G.FIRE('PLAYER_LOGIN')
    FC = G.ForeverCoach
    FC.Refresh(FC, 'test')
    return L, G, FC, FC.Char(FC)


def texts(c):
    F = c.findings
    return [F[i].text + ' | ' + str(F[i].where or '') for i in range(1, len(F) + 1)] if F else []


def all_text(c):
    out = texts(c)
    for inv in range(1, 19):
        e = c.gear.slots[inv] if c.gear and c.gear.slots else None
        if e and e.best:
            out.append(str(e.best.where))
    return '\n'.join(out)


BOW, SHOTGUN, BEHIND_GUN, RAID_AXE, SOURCELESS, MARAUDON_GUN = 900001, 900002, 900003, 900004, 900005, 900006
OUTDOOR_RAID, RAID_QUEST, NOZONE_VENDOR, NOZONE_CRAFT = 900007, 900008, 900009, 900010
FACTS = {
    BOW: dict(name="Twin Outrunner's Bow", reqLevel=48, sourceType="vendor", npc="Illiyana Moonblaze",
              zone="Ashenvale", instructions="Bought from Illiyana Moonblaze."),
    SHOTGUN: dict(name="Near Shotgun", reqLevel=50, sourceType="quest_reward", zone="Un'Goro Crater",
                  instructions="Reward from quest 'A Near Test'."),
    BEHIND_GUN: dict(name="Behind Rifle", reqLevel=40, sourceType="vendor", npc="Synthetic Gunsmith",
                     zone="Ashenvale", instructions="Bought from Synthetic Gunsmith."),
    RAID_AXE: dict(name="Raid Axe", reqLevel=60, sourceType="boss_drop", zone="Naxxramas",
                   instructions="Drops from a raid boss."),
    SOURCELESS: dict(name="Mystery Plate", reqLevel=55, sourceType="vendor", instructions="Bought from a vendor."),
    OUTDOOR_RAID: dict(name="Glyph Trinket", reqLevel=60, sourceType="boss_drop", npc="Sapphiron",
                       zone="Eastern Plaguelands", instructions="Drops from Sapphiron."),
    RAID_QUEST: dict(name="Dragonslayer Neck", reqLevel=60, sourceType="quest_reward", zone="Stormwind City",
                     instructions="Reward from the quest 'The Lord of Blackrock'. Starts in Stormwind City."),
    NOZONE_VENDOR: dict(name="Zoneless Gizmo", reqLevel=60, sourceType="vendor", npc="Synthetic Goblin",
                        instructions="Bought from Synthetic Goblin."),
    NOZONE_CRAFT: dict(name="Crafted Helm", reqLevel=55, sourceType="profession", profession="Blacksmithing",
                       instructions="Crafted with Blacksmithing."),
    MARAUDON_GUN: dict(name="Maraudon Gun", reqLevel=45, sourceType="boss_drop", zone="Maraudon",
                       instructions="Drops from a dungeon boss."),
}
for inv, iid in SNAPSHOT.items():
    FACTS[iid] = dict(name="Equipped %d" % inv, reqLevel=40, sourceType="world_drop", zone="Tanaris",
                      instructions="Synthetic equipped item.")


def ranged(c):
    return c.gear.slots[18]


# 1. F1: both layouts give the same audit; malformed packed lines are skipped and counted.
print('== F1 packed and array layouts')
rows = equipped_rows(51) + [(SHOTGUN, 'Ranged', 50, 60, 30.0, 'Alliance', 'protection'),
                            (SHOTGUN, 'Ranged', 50, 60, 30.0, 'Horde', 'protection')]
_, _, _, cp = client(51, rows, FACTS, 'packed', malformed=3)
_, _, _, ca = client(51, rows, FACTS, 'array')
check(cp.gear.status == 'ok' and cp.gear.layout == 'packed', f'packed layout read ({cp.gear.status}/{cp.gear.layout})')
check(ca.gear.status == 'ok' and ca.gear.layout == 'array', f'array layout read ({ca.gear.status}/{ca.gear.layout})')
check(cp.gear.malformed == 3, f'three malformed Alliance lines counted, not fatal ({cp.gear.malformed})')
check(cp.gear.rows == ca.gear.rows and cp.gear.rows == len(SNAPSHOT) + 1, f'same usable rows ({cp.gear.rows}/{ca.gear.rows})')
check(ranged(cp).best and ranged(ca).best and ranged(cp).best.id == ranged(ca).best.id == SHOTGUN,
      'same ranged pick from both layouts')
_, _, _, ch = client(51, [(i, s, lo, hi, sc, 'Horde', sp) for (i, s, lo, hi, sc, f, sp) in rows],
                     FACTS, 'packed', zone='Tanaris')
L, G, FC, cx = client(51, rows, FACTS, 'packed')
G.STATE.faction = 'Horde'
FC.Refresh(FC, 'test')
check(cx.gear.status == 'ok' and cx.gear.rows > 0, 'Horde rows read from the packed table')
_, _, _, cn = client(51, rows, FACTS, 'neither')
check(cn.gear.status == 'layout', f'class module present, neither shape: status layout ({cn.gear.status})')
check(any('changed its data format' in t for t in texts(cn)) and not any('Enable' in t for t in texts(cn)),
      'layout message says the format changed, not "enable the module"')

# 2. F2 + F3: the bow case. Battleground reward blocked even with a huge gain; a small behind trip is not advice.
print('== F2/F3 bow case, warrior 51')
rows = equipped_rows(51) + [(BOW, 'Ranged', 48, 60, 24.9, 'Alliance', 'protection'),
                            (BEHIND_GUN, 'Ranged', 40, 60, 24.9, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS)
b = ranged(c).best
check(b and b.id == SNAPSHOT[18] and ranged(c).gapPct == 0,
      f'ranged stays on the equipped gun: bow is a battleground reward, the Ashenvale rifle a 1.2% behind-you trip ({b and b.name})')
check(not any('Bow' in t or 'Rifle' in t for t in texts(c)), 'no ranged finding printed')
check(c.gear.totalScore == 16 * 60 + 13.2 and c.gear.scoredSlots == 17, f'total over scored slots ({c.gear.totalScore})')
rows = equipped_rows(51) + [(BOW, 'Ranged', 48, 60, 400.0, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS)
check(ranged(c).best and ranged(c).best.id == SNAPSHOT[18], 'battleground reward blocked whatever its score')
rows = equipped_rows(51) + [(BEHIND_GUN, 'Ranged', 40, 60, 90.0, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS)
b = ranged(c).best
check(b and b.kind == 'behind' and 'behind you' in b.where, f'a large behind-you gain is still advice ({b and b.where})')
rows = equipped_rows(51) + [(MARAUDON_GUN, 'Ranged', 45, 60, 60.0, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS, fdj='{ ["Maraudon"] = { level = "40-49" } }')
b = ranged(c).best
check(b and b.kind == 'dungeon' and 'Maraudon' in b.where, f'behind-zone dungeon drop with a large gain still suggested ({b and b.where})')
pct = [t for t in texts(c) if 'Maraudon Gun' in t]
check(pct and '% better' in pct[0], f'percentage shown with 17 scored slots ({pct})')

# 3. F3: below 8 scored slots no bar and no percentage; the per-slot rule still applies.
print('== F3 few scored slots (level 20)')
few = {5: SNAPSHOT[5], 7: SNAPSHOT[7], 16: SNAPSHOT[16]}
rows = [(iid, GQ_SLOT[inv], 1, 60, 10.0, 'Alliance', 'protection') for inv, iid in few.items()] + \
       [(BEHIND_GUN, 'Chest', 15, 60, 20.0, 'Alliance', 'protection')]
FACTS[BEHIND_GUN]['reqLevel'] = 15
_, _, _, c = client(20, rows, FACTS, zone='Redridge Mountains', equipped=few)
e = c.gear.slots[5]
check(e.best and e.best.id == BEHIND_GUN and e.pctHidden, f'level 20: pick kept, percentage hidden ({e.best and e.best.where})')
check(any('Chest: Behind Rifle is better' in t for t in texts(c)), f'finding without a number ({[t for t in texts(c) if "Chest" in t]})')
FACTS[BEHIND_GUN]['reqLevel'] = 40

# 4. F4: level 60. No route wording anywhere; sourceless vendor and closed raid items are not advice.
print('== F4 level 60')
rows = equipped_rows(60) + [(SOURCELESS, 'Chest', 55, 60, 400.0, 'Alliance', 'protection'),
                            (RAID_AXE, 'MainHand', 60, 60, 400.0, 'Alliance', 'protection'),
                            (BEHIND_GUN, 'Ranged', 40, 60, 90.0, 'Alliance', 'protection'),
                            (OUTDOOR_RAID, 'Trinket', 60, 60, 400.0, 'Alliance', 'protection'),
                            (RAID_QUEST, 'Neck', 60, 60, 400.0, 'Alliance', 'protection'),
                            (NOZONE_VENDOR, 'Trinket', 60, 60, 900.0, 'Alliance', 'protection'),
                            (NOZONE_CRAFT, 'Head', 55, 60, 400.0, 'Alliance', 'protection')]
L, G, FC, c = client(60, rows, FACTS, zone='Winterspring')
check(not any(c.gear.slots[i].best and c.gear.slots[i].best.id == NOZONE_VENDOR for i in (13, 14)),
      'named seller with no zone is not a pick (location unknown)')
check('location unknown' not in all_text(c), 'no "location unknown" pick anywhere')
check(c.gear.slots[1].best and c.gear.slots[1].best.id == NOZONE_CRAFT, 'crafted item with no zone is still a pick')
check(not any(c.gear.slots[i].best and c.gear.slots[i].best.id == OUTDOOR_RAID for i in (13, 14)),
      'raid boss drop filed under an outdoor zone not suggested')
check(not (c.gear.slots[2].best and c.gear.slots[2].best.id == RAID_QUEST), 'raid-kill reward quest not suggested')
txt = all_text(c)
check('your route' not in txt and 'behind you' not in txt and 'off your route' not in txt, 'no route wording at 60')
check(not (c.gear.slots[5].best and c.gear.slots[5].best.id == SOURCELESS), 'sourceless vendor item not suggested')
check(not (c.gear.slots[16].best and c.gear.slots[16].best.id == RAID_AXE), 'closed raid drop not suggested')
check(ranged(c).best and ranged(c).best.where == 'Ashenvale', f'zone named plainly at 60 ({ranged(c).best and ranged(c).best.where})')
L.execute('table.insert(ForeverCoach_Rules.raids.open, "Naxxramas")')
FC.Refresh(FC, 'test')
mh = c.gear.slots[16].best
check(mh and mh.id == RAID_AXE and mh.where == 'raid: Naxxramas', f'one rules entry opens a raid ({mh and mh.where})')

# 4b. With the open-raids list empty, no pick at any level has a raid source; zero usable packed rows is nodata.
print('== F4 raids closed at every level; F1 nodata')
rows = equipped_rows(60) + [(RAID_AXE, 'MainHand', 1, 60, 900.0, 'Alliance', 'protection'),
                            (OUTDOOR_RAID, 'Trinket', 1, 60, 900.0, 'Alliance', 'protection'),
                            (RAID_QUEST, 'Neck', 1, 60, 900.0, 'Alliance', 'protection')]
saved = {i: FACTS[i]['reqLevel'] for i in (RAID_AXE, OUTDOOR_RAID, RAID_QUEST)}
for i in saved:
    FACTS[i]['reqLevel'] = 1
raid_picks = []
for lvl in (10, 20, 35, 51, 59, 60):
    _, _, _, c = client(lvl, rows, FACTS, zone='Tanaris')
    raid_picks += [(lvl, inv) for inv in range(1, 19) if c.gear.slots[inv] and c.gear.slots[inv].best
                   and c.gear.slots[inv].best.id in saved]
for i, v in saved.items():
    FACTS[i]['reqLevel'] = v
check(not raid_picks, f'no raid pick at levels 10-60 with the list empty ({raid_picks})')
_, _, _, c = client(51, [(SHOTGUN, 'Ranged', 50, 60, 30.0, 'Horde', 'protection')], FACTS)
check(c.gear.status == 'nodata' and c.gear.layout == 'packed', f'packed with zero Alliance rows: nodata ({c.gear.status})')

# 5. Real snapshot shape: level-51 warrior, protection, Un'Goro, packed data.
print('== real snapshot shape')
rows = equipped_rows(51) + [(BOW, 'Ranged', 48, 60, 24.9, 'Alliance', 'protection'),
                            (SHOTGUN, 'Ranged', 50, 60, 23.3, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS)
b = ranged(c).best
check(c.gear.status == 'ok' and b and b.id == SHOTGUN and b.kind == 'here',
      f'warrior 51: the bow is gone; the local quest shotgun is the ranged advice ({b and b.name} / {b and b.where})')
check(c.lastError is None, 'no addon error')

# 6. Review round 1.
def refresh(G, FC):
    FC.Refresh(FC, 'test')
    return FC.Char(FC)


def eligibility(G, FC, c, iid):
    f = G.GearQuest.Data.warriorItemFacts[iid]
    why = FC.Gear.Eligibility(FC.Gear, f, c.snapshot)
    return why[0] if isinstance(why, tuple) else why


def total_of(level=60, zone='Winterspring'):
    _, _, _, c = client(level, equipped_rows(level), FACTS, zone=zone)
    return c.gear.totalScore


print('== round 1: dungeon bar for dungeon base names (Blackrock Spire, Stratholme, Dire Maul, Scarlet Monastery)')
D_BRS, D_STRAT, D_UBRS, D_DM = 900101, 900102, 900103, 900104
FACTS[D_BRS] = dict(name="Twin Bloodmoon Cloak", reqLevel=58, sourceType="boss_drop", npc="The Beast", zone="Blackrock Spire",
                    instructions="Drops from The Beast.")
FACTS[D_STRAT] = dict(name="Twin Carapace Crossbow", reqLevel=58, sourceType="boss_drop", npc="Nerub'enkan", zone="Stratholme",
                      instructions="Drops from Nerub'enkan.")
FACTS[D_UBRS] = dict(name="Twin Draconian Deflector", reqLevel=58, sourceType="boss_drop", npc="General Drakkisath",
                     zone="Upper Blackrock Spire", instructions="Drops from General Drakkisath.")
FACTS[D_DM] = dict(name="Dire Maul Shoulders", reqLevel=58, sourceType="boss_drop", npc="Immol'thar", zone="Dire Maul East",
                   instructions="Drops from Immol'thar.")
T60 = total_of()
# the three level-60 picks from the review, as twins: 1.93%, 1.61% and 2.25% of the total, all under the 3% dungeon bar
rows = equipped_rows(60) + [(D_BRS, 'Back', 58, 60, SCORE[15] + 0.0193 * T60, 'Alliance', 'protection'),
                            (D_STRAT, 'Ranged', 58, 60, SCORE[18] + 0.0161 * T60, 'Alliance', 'protection'),
                            (D_UBRS, 'SecondaryHand', 58, 60, SCORE[17] + 0.0225 * T60, 'Alliance', 'protection'),
                            (D_DM, 'Shoulder', 58, 60, SCORE[3] + 0.032 * T60, 'Alliance', 'protection')]
L, G, FC, c = client(60, rows, FACTS, zone='Winterspring')
for inv, iid, what in ((15, D_BRS, 'Blackrock Spire 1.93%'), (18, D_STRAT, 'Stratholme 1.61%'), (17, D_UBRS, 'Upper Blackrock Spire 2.25%')):
    b = c.gear.slots[inv].best
    check(not (b and b.id == iid), f'{what} is under the 3% dungeon bar: hidden ({b and b.name})')
b = c.gear.slots[3].best
check(b and b.id == D_DM and b.kind == 'dungeon', f'Dire Maul East 3.2% passes as a dungeon ({b and b.kind} / {b and b.where})')
for z in ('Blackrock Spire', 'Upper Blackrock Spire', 'Lower Blackrock Spire', 'Dire Maul', 'Dire Maul: North', 'Stratholme',
          'Scarlet Monastery', 'Scarlet Monastery Armory'):
    check(FC.Route.IsDungeon(z), f'{z} is a dungeon without the Dungeon Journal')
for z in ('Blackrock Mountain', 'Searing Gorge', 'Ashenvale', 'Tirisfal Glades'):
    check(not FC.Route.IsDungeon(z), f'{z} is not a dungeon')

print('== round 1: raids and world bosses fail closed')
RAIDISH = {
    900201: dict(name="Twin Blazefury Medallion", reqLevel=1, sourceType="boss_drop", npc="Lord Kazzak", zone="The Tainted Scar",
                 instructions="Drops from Lord Kazzak."),
    900202: dict(name="Twin Jagged Obsidian Shield", reqLevel=1, sourceType="profession", profession="Blacksmithing",
                 instructions="Crafted with Blacksmithing (requires skill 300). Bought from Lieutenant General Andorov."),
    900203: dict(name="Twin Persuader", reqLevel=1, sourceType="profession", profession="Blacksmithing",
                 instructions="Crafted with Blacksmithing (requires skill 300). The Blacksmithing pattern drops from Hakkari Shadow Hunter and Vekniss Stinger."),
    900204: dict(name="Twin Hammer of Bestial Fury", reqLevel=1, sourceType="boss_drop", npc="Emeriss", zone="Duskwood",
                 instructions="Drops from Emeriss."),
    900205: dict(name="Outdoor Loatheb", reqLevel=1, sourceType="boss_drop", npc="Loatheb", zone="Eastern Plaguelands",
                 instructions="Drops from Loatheb."),
    900206: dict(name="Kel'Thuzad Reward", reqLevel=1, sourceType="quest_reward", zone="Eastern Plaguelands",
                 instructions="Reward from quest 'The Fall of Kel'Thuzad'."),
    900207: dict(name="Future Raid Kind", reqLevel=1, sourceType="raid", zone="Future Raid", instructions="Drops from the Future Raid boss."),
    900208: dict(name="Second Source Sapphiron", reqLevel=1, sourceType="boss_drop", npc="Field Scout", zone="Eastern Plaguelands",
                 instructions="Drops from Field Scout; Sapphiron (Naxxramas)."),
    900211: dict(name="Raid Zone Named Only", reqLevel=1, sourceType="boss_drop", npc="Field Scout", zone="Eastern Plaguelands",
                 instructions="Drops from Field Scout; also from a mob in Naxxramas."),
    900209: dict(name="Learned Raid Mob Pattern", reqLevel=1, sourceType="profession", profession="Blacksmithing",
                 instructions="Crafted with Blacksmithing. The pattern drops from Synthetic Plague Brute."),
}
FACTS.update(RAIDISH)
FACTS[900210] = dict(name="Inside Naxx", reqLevel=60, sourceType="raid_trash", npc="Synthetic Plague Brute", zone="Naxxramas",
                     instructions="Drops from Synthetic Plague Brute.")
for lvl in (10, 20, 35, 51, 59, 60):
    rows = equipped_rows(lvl) + [(iid, 'Trinket', 1, 60, 900.0, 'Alliance', 'protection') for iid in RAIDISH]
    L, G, FC, c = client(lvl, rows, FACTS, zone='Tanaris')
    picked = [c.gear.slots[i].best.id for i in (13, 14) if c.gear.slots[i].best and c.gear.slots[i].best.id in RAIDISH]
    check(not picked, f'level {lvl}: no raid or world-boss pick ({picked})')
for iid in RAIDISH:
    why = eligibility(G, FC, c, iid)
    check(why in ('raid not open in Forever yet', 'world boss: not open in Forever yet'), f'{FACTS[iid]["name"]}: blocked as raid ({why})')
check(eligibility(G, FC, c, 900201) == 'world boss: not open in Forever yet', 'Kazzak is a world boss')
L.execute('table.insert(ForeverCoach_Rules.raids.open, "Naxxramas")')
check(eligibility(G, FC, c, 900205) is None, 'opening Naxxramas opens its outdoor-filed Loatheb drop')
check(eligibility(G, FC, c, 900201) is not None, 'opening a raid does not open world bosses')
L.execute('table.insert(ForeverCoach_Rules.raids.open, "World bosses")')
check(eligibility(G, FC, c, 900201) is None, 'one entry opens the world bosses')

print('== round 1: honor and battleground sources, unknown source kinds')
FACTS[900301] = dict(name="Honor Text Item", reqLevel=1, sourceType="vendor", npc="Synthetic Officer", zone="Stormwind City",
                     instructions="Costs Honor Points and tokens.")
FACTS[900302] = dict(name="Second Seller", reqLevel=1, sourceType="vendor", npc="Synthetic Seller", zone="Ashenvale",
                     instructions="Bought from Synthetic Seller; Illiyana Moonblaze.")
FACTS[900303] = dict(name="Mystery Kind", reqLevel=1, sourceType="mystery_kind", zone="Tanaris", instructions="Somewhere.")
L, G, FC, c = client(51, equipped_rows(51), FACTS)
check(eligibility(G, FC, c, 900301) == 'battleground reward', f'honor text alone blocks ({eligibility(G, FC, c, 900301)})')
check(eligibility(G, FC, c, 900302) == 'battleground reward', f'a quartermaster as second seller blocks ({eligibility(G, FC, c, 900302)})')
check(eligibility(G, FC, c, 900303) == 'unknown source kind', f'unknown source kind fails closed ({eligibility(G, FC, c, 900303)})')

print('== round 1: bars by source, decimals, few slots, unknown equipped, bags')
OFF_D, CRAFT_Z, EXACT = 900401, 900402, 900403
FACTS[OFF_D] = dict(name="Off Dungeon", reqLevel=40, sourceType="boss_drop", npc="Boss", zone="Synthetic Dungeon",
                    instructions="Drops from a dungeon boss.")
FACTS[CRAFT_Z] = dict(name="Craft With Zone", reqLevel=40, sourceType="profession", profession="Blacksmithing", zone="Ashenvale",
                      instructions="Crafted with Blacksmithing.")
FACTS[EXACT] = dict(name="Exact Five", reqLevel=40, sourceType="quest_reward", zone="Ashenvale", instructions="Reward from quest 'X'.")
T51 = total_of(51, "Un'Goro Crater")
rows = equipped_rows(51) + [(OFF_D, 'Ranged', 40, 60, SCORE[18] + 0.04 * T51, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS, fdj='{ ["Synthetic Dungeon"] = { level = "40-49" } }')
b = ranged(c).best
check(b and b.id == OFF_D, f'off-route dungeon at 4% uses the 3% dungeon bar ({b and b.kind})')
rows = equipped_rows(51) + [(CRAFT_Z, 'Ranged', 40, 60, SCORE[18] + 0.02 * T51, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS)
b = ranged(c).best
check(b and b.id == CRAFT_Z, f'crafted item with a zone at 2% uses the 1% craft bar ({b and b.kind})')
rows = equipped_rows(51) + [(EXACT, 'Ranged', 40, 60, SCORE[18] + 0.05 * T51, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS)
b = ranged(c).best
check(b and b.id == EXACT, f'a gain exactly on the 5% bar passes despite decimals ({b and b.where}, total {T51})')
# fewer than 8 scored slots: the bar stays, only the percentage goes
few = {inv: SNAPSHOT[inv] for inv in (1, 2, 3, 5, 6, 18)}
rows_few = [(iid, GQ_SLOT[inv], 1, 60, SCORE[inv], 'Alliance', 'protection') for inv, iid in few.items()]
tot_few = sum(SCORE[inv] for inv in few)
HERE_R = 900406
FACTS[HERE_R] = dict(name="Here Rifle", reqLevel=40, sourceType="quest_reward", zone="Un'Goro Crater", instructions="Reward from quest 'Here'.")
rows = rows_few + [(HERE_R, 'Ranged', 40, 60, SCORE[18] + 0.005 * tot_few, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS, equipped=few)
check(not (ranged(c).best and ranged(c).best.id == HERE_R), 'six scored slots: a 0.5% gain here is under the 1% bar (the bar stays)')
rows = rows_few + [(HERE_R, 'Ranged', 40, 60, SCORE[18] + 0.02 * tot_few, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS, equipped=few)
check(ranged(c).best and ranged(c).best.id == HERE_R and c.gear.slots[18].pctHidden, 'six scored slots: 2% passes, percentage hidden')
# an equipped item with no score counts as an average scored slot, not as zero
UNSCORED = dict(SNAPSHOT); UNSCORED[13] = 700001
rows = [r for r in equipped_rows(51) if r[0] != SNAPSHOT[13]]
tot = sum(SCORE[inv] for inv in SNAPSHOT if inv != 13)
avg = tot / (len(SNAPSHOT) - 1)
NEAR_T = 900404
FACTS[NEAR_T] = dict(name="Near Trinket", reqLevel=40, sourceType="quest_reward", zone="Un'Goro Crater", instructions="Reward from quest 'Near'.")
_, _, _, c = client(51, rows + [(NEAR_T, 'Trinket', 40, 60, avg + 0.005 * tot, 'Alliance', 'protection')], FACTS, equipped=UNSCORED)
check(not (c.gear.slots[13].best and c.gear.slots[13].best.id == NEAR_T), 'unscored trinket: a 0.5% gain over an average slot is under the 1% bar')
_, _, _, c = client(51, rows + [(NEAR_T, 'Trinket', 40, 60, avg + 0.02 * tot, 'Alliance', 'protection')], FACTS, equipped=UNSCORED)
check(c.gear.slots[13].best and c.gear.slots[13].best.id == NEAR_T, 'unscored trinket: 2% over an average slot passes')
# bag upgrades must pass the 1% total bar
BAG = 900405
FACTS[BAG] = dict(name="Bag Chest", reqLevel=40, sourceType="quest_reward", zone="Un'Goro Crater", instructions="Reward from quest 'Bag'.")
for share, want in ((0.005, False), (0.02, True)):
    L, G, FC, c = client(51, equipped_rows(51) + [(BAG, 'Chest', 40, 60, SCORE[5] * 1.04 if share < 0.01 else SCORE[5] + share * T51,
                                                   'Alliance', 'protection')], FACTS)
    G.STATE.bags[1] = BAG
    c = refresh(G, FC)
    owned = [c.gear.owned[i].id for i in range(1, len(c.gear.owned) + 1)] if c.gear.owned else []
    check((BAG in owned) == want, f'bag upgrade at {share * 100:.1f}% of total: {"shown" if want else "not shown"} ({owned})')
    G.STATE.bags[1] = None

print('== round 1: packed first, malformed rows, display clamp')
L, G, FC, c = client(51, equipped_rows(51), FACTS)
L.execute('GearQuest.Data.warriorPicks = {}')
c = refresh(G, FC)
check(c.gear.layout == 'packed' and c.gear.status == 'ok', f'an empty array beside valid packed data: packed wins ({c.gear.layout} {c.gear.status})')
L.execute('BADP = { slots = {"Ranged","NotASlot"}, specs = {"protection"}, extras = {}, rows = { Alliance = '
          '"9001 1 1 60 1 1 140 0\\n9002 1 1 60 1 1 140 999\\n9003 2 1 60 1 1 140 0\\n9004 1 1 60 1 1 ' + '9' * 400 + ' 0\\n" } }')
rows_bad, bad = L.eval('ForeverCoach.Gear.Unpack(BADP, "Alliance", "protection")')
check(len(rows_bad) == 1 and bad == 3, f'extras 999, an unknown slot and a 400-digit score are malformed ({len(rows_bad)} rows, {bad} bad)')
check(FC.Gear.PctText(300) == '>100%' and FC.Gear.PctText(100) == '100%' and FC.Gear.PctText(45) == '45%', 'one clamp rule: >100%')
rows = equipped_rows(51) + [(SHOTGUN, 'Ranged', 50, 60, SCORE[18] * 4, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS)
check(any('>100% better' in t for t in texts(c)), f'the addon says ">100% better" ({[t for t in texts(c) if "Ranged" in t]})')

# 7. Review round 2: real GearQuest warrior records.
REAL = {
    20600: dict(name="Malfurion's Signet Ring", reqLevel=60, sourceType="quest_reward", zone="Moonglade",
                instructions="Reward from the quest 'Waking Legends'."),
    19852: dict(name="Ancient Hakkari Manslayer", reqLevel=60, sourceType="boss_drop", npc="Hakkar", zone="Zul'Gurub",
                instructions="Drops from Hakkar."),
    22384: dict(name="Persuader", reqLevel=58, sourceType="profession", profession="Blacksmithing",
                instructions="Crafted with Blacksmithing (requires skill 300). The Blacksmithing pattern drops from Hakkari Shadow Hunter and Vekniss Stinger."),
}
NOT_RAID = {
    10838: dict(name="Might of Hakkar", reqLevel=49, sourceType="boss_drop", npc="Avatar of Hakkar", zone="Sunken Temple",
                instructions="Drops from Avatar of Hakkar."),
    10845: dict(name="Warrior's Embrace", reqLevel=49, sourceType="boss_drop", npc="Avatar of Hakkar", zone="Sunken Temple",
                instructions="Drops from Avatar of Hakkar."),
    10846: dict(name="Bloodshot Greaves", reqLevel=49, sourceType="boss_drop", npc="Avatar of Hakkar", zone="Sunken Temple",
                instructions="Drops from Avatar of Hakkar."),
    10749: dict(name="Avenguard Helm", reqLevel=40, sourceType="quest_reward", zone="Sunken Temple",
                instructions="Reward from the quest 'The God Hakkar'. Pick it over the other reward choices. Starts with Yeh'kinya in Tanaris. Objective: Bring the Filled Egg of Hakkar to Yeh'kinya in Tanaris."),
    10750: dict(name="Lifeforce Dirk", reqLevel=40, sourceType="quest_reward", zone="Sunken Temple",
                instructions="Reward from the quest 'The God Hakkar'. Pick it over the other reward choices. Starts with Yeh'kinya in Tanaris. Objective: Bring the Filled Egg of Hakkar to Yeh'kinya in Tanaris."),
    10701: dict(name="Boots of Zua'tec", reqLevel=38, sourceType="quest_reward", zone="Dustwallow Marsh",
                instructions="Reward from the quest 'The Brood of Onyxia'. Pick it over the other reward choices. Starts with Draz'Zilb in Dustwallow Marsh. Objective: Speak with Overlord Mok'Morokk in Brackenwall Village."),
    250551: dict(name="Officer's Gloves", reqLevel=50, sourceType="profession", profession="Blacksmithing",
                 instructions="Crafted with Blacksmithing (requires skill 250). The Blacksmithing pattern drops from Archaedas in Uldaman, from Chief Ukorz Sandscalp, Witch Doctor Zum'rah, Gahz'rilla, and Ruuzlu in Zul'Farrak, from Shade of Eranikus in The Temple of Atal'Hakkar, and from Celebras the Cursed, Razorlash, and Tinkerer Gizlock in Maraudon."),
    252586: dict(name="Skirmisher's Mail Gauntlets", reqLevel=50, sourceType="profession", profession="Leatherworking",
                 instructions="Crafted with Leatherworking (requires skill 250). The Leatherworking pattern drops from Chief Ukorz Sandscalp, Gahz'rilla, and Shadowpriest Sezz'ziz in Zul'Farrak, from Dreamscythe in The Temple of Atal'Hakkar, and from Lord Roccor in Blackrock Depths."),
}
FACTS.update(REAL); FACTS.update(NOT_RAID)
RAID_REASONS = ('raid not open in Forever yet', 'world boss: not open in Forever yet')

print('== round 2: Waking Legends is a world-boss quest; the raid match is not wider than its sources')
L, G, FC, c = client(60, equipped_rows(60), FACTS, zone='Winterspring')
eq_ = eligibility(G, FC, c, 20600)
check(eq_ == 'world boss: not open in Forever yet', f"Malfurion's Signet Ring (Waking Legends) blocked as a world boss ({eq_})")
check(eligibility(G, FC, c, 19852) == 'raid not open in Forever yet', 'Ancient Hakkari Manslayer (Hakkar, Zul\'Gurub) still blocked')
check(eligibility(G, FC, c, 22384) == 'raid not open in Forever yet', 'Persuader (Hakkari/Vekniss pattern) still blocked')
for lvl in (51, 60):
    L, G, FC, c = client(lvl, equipped_rows(lvl), FACTS, zone="Un'Goro Crater")
    for iid, f in NOT_RAID.items():
        why = eligibility(G, FC, c, iid)
        check(why not in RAID_REASONS, f'level {lvl}: {f["name"]} is not raid loot ({why})')
check(FC.Route.Raid(FC.Route, 'Sunken Temple', FACTS[10838]) is None, 'Avatar of Hakkar is not Hakkar')
check(FC.Route.HasWord("in The Temple of Atal'Hakkar", 'Hakkar') is False, "Atal'Hakkar is one word")
check(FC.Route.HasWord('Drops from Hakkar.', 'Hakkar') is True, 'Hakkar alone is')
names = FC.Route.DropNames(NOT_RAID[250551]['instructions'])
for n in ('archaedas', 'chief ukorz sandscalp', "witch doctor zum'rah", "gahz'rilla", 'ruuzlu', 'shade of eranikus',
          'celebras the cursed', 'razorlash', 'tinkerer gizlock'):
    check(names[n] is True, f'drop list names {n}')
check(names['hakkar'] is None and names["the temple of atal'hakkar"] is None, 'places are not sources')

print("== round 2: Forever's own dungeons")
for z in ('Alcaz Prison', 'Blackmaw Hold', 'The Drowned City', 'City of Dalaran', 'Ruins of Lordaeron', 'Hall of Thanes',
          'Excavation Site', 'Excavation Site: Wetlands'):
    check(FC.Route.IsDungeon(z), f'{z} is a dungeon without the Dungeon Journal')
check(not FC.Route.IsDungeon('Dalaran') and not FC.Route.IsDungeon('Lordaeron'), 'the bare place names are not')
# the review's case at 51: Alcaz Prison Waist 2.06% and Back 1.04% are under the 3% dungeon bar
AW, AB = 900501, 900502
FACTS[AW] = dict(name="Alcaz Twin Waist", reqLevel=45, sourceType="boss_drop", npc="Warden", zone="Alcaz Prison", instructions="Drops from Warden.")
FACTS[AB] = dict(name="Alcaz Twin Back", reqLevel=45, sourceType="boss_drop", npc="Warden", zone="Alcaz Prison", instructions="Drops from Warden.")
T51 = total_of(51, "Un'Goro Crater")
rows = equipped_rows(51) + [(AW, 'Waist', 45, 60, SCORE[6] + 0.0206 * T51, 'Alliance', 'protection'),
                            (AB, 'Back', 45, 60, SCORE[15] + 0.0104 * T51, 'Alliance', 'protection')]
_, _, _, c = client(51, rows, FACTS, zone="Un'Goro Crater")
for inv, iid, what in ((6, AW, 'Waist 2.06%'), (15, AB, 'Back 1.04%')):
    b = c.gear.slots[inv].best
    check(not (b and b.id == iid), f'Alcaz Prison {what} hidden under the dungeon bar ({b and b.name})')

print('== level 1-9 picks: GearQuest ships <class>Early1to9Packed')
# Synthetic level-5 warrior: the 10+ table only holds the equipped sword; the better level-1-9 sword is in the
# early table, sold in the player's own zone. Both the shipped packed key and the old array key must be read.
LOW = {16: 900601, 5: 900602}
EARLY_SWORD, EARLY_OTHER = 900603, 900604
EARLY_FACTS = {EARLY_SWORD: dict(name="Synthetic Early Blade", reqLevel=3, sourceType="vendor", npc="Synthetic Smith",
                                 zone="Elwynn Forest", instructions="Bought from Synthetic Smith."),
               EARLY_OTHER: dict(name="Synthetic Other Blade", reqLevel=3, sourceType="vendor", npc="Synthetic Smith",
                                 zone="Elwynn Forest", instructions="Bought from Synthetic Smith.")}
LOW_FACTS = dict(FACTS)
for inv, iid in LOW.items():
    LOW_FACTS[iid] = dict(name="Low equipped %d" % inv, reqLevel=1, sourceType="world_drop", zone="Elwynn Forest",
                          instructions="Synthetic equipped item.")
low_rows = [(iid, GQ_SLOT[inv], 1, 60, 10.0, 'Alliance', 'protection') for inv, iid in LOW.items()]
early_rows = [(EARLY_SWORD, 'MainHand', 1, 9, 30.0, 'Alliance', 'protection'),
              (EARLY_SWORD, 'MainHand', 1, 9, 30.0, 'Horde', 'protection'),
              (EARLY_OTHER, 'MainHand', 1, 9, 90.0, 'Alliance', 'arms')]  # another spec: never this player's pick
for lay in ('packed', 'array'):
    _, _, _, c = client(5, low_rows, LOW_FACTS, zone='Elwynn Forest', equipped=LOW,
                        early=(lay, early_rows), early_facts=EARLY_FACTS)
    b = c.gear.slots[16].best
    check(c.gear.status == 'ok' and b and b.id == EARLY_SWORD,
          f'level 5: main-hand pick from the {lay} 1-9 table ({c.gear.status}, {b and b.name})')
    check(c.gear.rows == len(LOW) + 1, f'{lay} 1-9 rows counted for this spec and faction only ({c.gear.rows})')

# The packed 1-9 table's malformed lines add to the count, with a packed and with an array main table.
_, _, _, c = client(5, low_rows, LOW_FACTS, zone='Elwynn Forest', equipped=LOW, malformed=1,
                    early=('packed', early_rows), early_facts=EARLY_FACTS, early_malformed=2)
check(c.gear.layout == 'packed' and c.gear.malformed == 3,
      f'packed main + packed 1-9: 1 + 2 malformed lines counted ({c.gear.layout}, {c.gear.malformed})')
_, _, _, c = client(5, low_rows, LOW_FACTS, 'array', zone='Elwynn Forest', equipped=LOW,
                    early=('packed', early_rows), early_facts=EARLY_FACTS, early_malformed=3)
check(c.gear.layout == 'array' and c.gear.malformed == 3,
      f'array main + packed 1-9: 3 malformed 1-9 lines counted ({c.gear.layout}, {c.gear.malformed})')
# An array main table (older class file) beside the shipped packed 1-9 table still gets the 1-9 picks.
_, _, _, c = client(5, low_rows, LOW_FACTS, 'array', zone='Elwynn Forest', equipped=LOW,
                    early=('packed', early_rows), early_facts=EARLY_FACTS)
b = c.gear.slots[16].best
check(c.gear.layout == 'array' and b and b.id == EARLY_SWORD and c.gear.rows == len(LOW) + 1,
      f'array main + packed 1-9: main-hand pick from the packed 1-9 table ({c.gear.layout}, {b and b.name}, {c.gear.rows})')
# Both 1-9 names present with different picks: the packed table wins, the old array (a better sword) is ignored.
EARLY_OLD = 900605
both_facts = dict(EARLY_FACTS)
both_facts[EARLY_OLD] = dict(name="Synthetic Stale Blade", reqLevel=3, sourceType="vendor", npc="Synthetic Smith",
                             zone="Elwynn Forest", instructions="Bought from Synthetic Smith.")
_, _, _, c = client(5, low_rows, LOW_FACTS, zone='Elwynn Forest', equipped=LOW, early=('packed', early_rows),
                    early_facts=both_facts, early_old=[(EARLY_OLD, 'MainHand', 1, 9, 60.0, 'Alliance', 'protection')])
b = c.gear.slots[16].best
check(b and b.id == EARLY_SWORD and c.gear.rows == len(LOW) + 1,
      f'both 1-9 names present: the packed picks win over the old array ({b and b.name}, {c.gear.rows})')

# A reputation reward: blocked below the standing it asks for, a pick once the player has it.
print('== reputation rewards')
REP_GUN = 900700
rep_facts = dict(FACTS)
rep_facts[REP_GUN] = dict(name="Honored Rifle", reqLevel=45, sourceType="vendor", npc="Synthetic Quartermaster", zone="Un'Goro Crater",
                          instructions="Bought from Synthetic Quartermaster.", reqRep=Lua('{{"Thorium Brotherhood","Honored"}}'))
rows = equipped_rows(51) + [(REP_GUN, 'Ranged', 45, 60, 90.0, 'Alliance', 'protection')]
for standing, name, why in ((6, 'Honored', None), (7, 'Revered', None),
                            (5, 'Friendly', "needs Thorium Brotherhood Honored (you're Friendly)"),
                            (None, 'faction not met', 'needs Thorium Brotherhood Honored')):
    _, G, FC, c = client(51, rows, rep_facts, reps={'Thorium Brotherhood': standing} if standing else None)
    got = FC.Gear.Eligibility(FC.Gear, G.GearQuest.Data.warriorItemFacts[REP_GUN], c.snapshot)
    got = got[0] if isinstance(got, tuple) else got
    b = ranged(c).best
    check(got == why and bool(b and b.id == REP_GUN) == (why is None), f'{name}: {why or "the reward is a pick"} (got {got}, {b and b.name})')
# A closed reputation group: a standing that isn't in the list is unknown, not missing. One that is in the list still counts.
for standing, why in ((None, None), (5, "needs Thorium Brotherhood Honored (you're Friendly)"), (6, None)):
    _, G, FC, c = client(51, rows, rep_facts, reps={'Thorium Brotherhood': standing} if standing else None, folded=True)
    got = FC.Gear.Eligibility(FC.Gear, G.GearQuest.Data.warriorItemFacts[REP_GUN], c.snapshot)
    got, notes = got if isinstance(got, tuple) else (got, None)
    notes = list(notes.values()) if notes else []
    want = ['asks for Thorium Brotherhood Honored; check your standing'] if standing is None else []
    b = ranged(c).best
    check(got == why and notes == want and bool(b and b.id == REP_GUN) == (why is None) and G.EXPANDED == 0,
          f'a group is closed, standing {standing}: {why or want or "the reward is a pick"} (got {got}, {notes}, {b and b.name})')
# A reward whose standing can't be read comes after every item the player can get, however good it is. It stays in the
# list, so it is still the pick when nothing else is worth the trip, or for the second ring. Worn: the player has it.
KNOWN_GUN, WEAK_GUN = 900701, 900702
order_facts = dict(rep_facts)
for iid, name in ((KNOWN_GUN, 'Plain Rifle'), (WEAK_GUN, 'Weak Rifle')):
    order_facts[iid] = dict(name=name, reqLevel=45, sourceType='vendor', npc='Synthetic Smith', zone="Un'Goro Crater",
                            instructions='Bought from Synthetic Smith.')
known = rows + [(KNOWN_GUN, 'Ranged', 45, 60, 80.0, 'Alliance', 'protection')]
weak = rows + [(WEAK_GUN, 'Ranged', 45, 60, 14.0, 'Alliance', 'protection')]
FAR_GUN = 900705  # 270 points, but off the route it counts for 0.65 of that: less than the 200 of the reward worn
order_facts[FAR_GUN] = dict(order_facts[KNOWN_GUN], name='Far Rifle', zone='Elwynn Forest')
far = equipped_rows(51) + [(REP_GUN, 'Ranged', 45, 60, 200.0, 'Alliance', 'protection'),
                           (FAR_GUN, 'Ranged', 45, 60, 270.0, 'Alliance', 'protection')]
worn = dict(SNAPSHOT)
worn[18] = REP_GUN
for title, table, kw, want in (
        ('unread standing, a known item is worth it: the known item', known, dict(folded=True), KNOWN_GUN),
        ('standing read and high enough: the better reward', known, dict(folded=True, reps={'Thorium Brotherhood': 6}), REP_GUN),
        ('unread standing, the known item is not worth a trip: the reward', weak, dict(folded=True), REP_GUN),
        ('unread standing, but the player wears it: still not sent on a long trip', far, dict(folded=True, equipped=worn), REP_GUN)):
    b = ranged(client(51, table, order_facts, **kw)[3]).best
    check(bool(b) and b.id == want, f'{title} (got {b and b.name})')
REP_GUN2 = 900706
order_facts[REP_GUN2] = dict(rep_facts[REP_GUN], name='Second Honored Rifle')
bare = {k: v for k, v in SNAPSHOT.items() if k != 18}
only_unread = [r for r in rows if r[0] != SNAPSHOT[18]] + [(REP_GUN2, 'Ranged', 45, 60, 85.0, 'Alliance', 'protection')]
b = ranged(client(51, only_unread, order_facts, folded=True, equipped=bare)[3]).best
check(bool(b) and b.id == REP_GUN, f'empty slot, only unread rewards: the better one (got {b and b.name})')
RING, REP_RING = 900703, 900704
ring_facts = dict(order_facts)
ring_facts[RING] = dict(order_facts[KNOWN_GUN], name='Plain Band')
ring_facts[REP_RING] = dict(rep_facts[REP_GUN], name='Honored Band')
bands = equipped_rows(51) + [(RING, 'Finger', 45, 60, 150.0, 'Alliance', 'protection'), (REP_RING, 'Finger', 45, 60, 160.0, 'Alliance', 'protection')]
slots = client(51, bands, ring_facts, folded=True)[3].gear.slots
notes = list(slots[12].best.notes.values()) if slots[12].best and slots[12].best.notes else []
check(slots[11].best.id == RING and slots[12].best.id == REP_RING and notes == ['asks for Thorium Brotherhood Honored; check your standing'],
      f'two rings: the known one first, the unread one second with its note (got {slots[11].best.name}, {slots[12].best.name}, {notes})')
# The known item stays on top. A better reward whose standing can't be read is named in one line below it, once.
LINE = '%s scores higher: asks for Thorium Brotherhood Honored; check your standing'
RUNNER, SKILL_GUN, BAND2, FAR_REP = 900714, 900715, 900716, 900717
better_facts = dict(ring_facts)
better_facts[RUNNER] = dict(rep_facts[REP_GUN], name='Second Honored Rifle')
better_facts[SKILL_GUN] = dict(order_facts[KNOWN_GUN], name='Smith Rifle', reqSkills=Lua('{{"Blacksmithing",225}}'))
better_facts[BAND2] = dict(order_facts[KNOWN_GUN], name='Second Band')
better_facts[FAR_REP] = dict(rep_facts[REP_GUN], name='Far Honored Rifle', zone='Elwynn Forest')


def item(iid, score, slot='Ranged'):
    return (iid, slot, 45, 60, score, 'Alliance', 'protection')


SHUT, READ = dict(folded=True), dict(folded=True, reps={'Thorium Brotherhood': 6})
TOO_LOW, NO_SKILL = dict(folded=True, reps={'Thorium Brotherhood': 5}), dict(folded=True, skills={})
BOTH = [item(REP_GUN, 90.0), item(KNOWN_GUN, 80.0)]
for title, extra, kw, top, want in (
        ('reward 90, known gun 80', BOTH, SHUT, KNOWN_GUN, {18: LINE % 'Honored Rifle'}),
        ('reward 80, known gun 90', [item(REP_GUN, 80.0), item(KNOWN_GUN, 90.0)], SHUT, KNOWN_GUN, {}),
        ('the same score', [item(REP_GUN, 90.0), item(KNOWN_GUN, 90.0)], SHUT, KNOWN_GUN, {}),
        ('standing read and high enough: the reward is the pick', BOTH, READ, REP_GUN, {}),
        ('standing read and too low', BOTH, TOO_LOW, KNOWN_GUN, {}),
        ('whole list read, faction not met', BOTH, {}, KNOWN_GUN, {}),
        ('no known item: the reward is the pick, with its note', [item(REP_GUN, 90.0)], SHUT, REP_GUN, {}),
        ('two rewards: only the better one', [item(RUNNER, 85.0)] + BOTH, SHUT, KNOWN_GUN, {18: LINE % 'Honored Rifle'}),
        ('only a skill is unread', [item(SKILL_GUN, 90.0), item(KNOWN_GUN, 80.0)], NO_SKILL, KNOWN_GUN, {}),
        ('an unread skill first, then the reward', [item(SKILL_GUN, 95.0)] + BOTH, NO_SKILL, KNOWN_GUN, {18: LINE % 'Honored Rifle'}),
        ('a reward so far away that the known gun wins anyway', [item(FAR_REP, 90.0), item(KNOWN_GUN, 80.0)], SHUT, KNOWN_GUN, {}),
        ('a nearer reward with a lower score', [item(REP_GUN, 80.0), item(FAR_GUN, 90.0)], SHUT, FAR_GUN, {}),
        ('the reward is the pick for the second ring', [item(RING, 150.0, 'Finger'), item(REP_RING, 160.0, 'Finger')], SHUT, SNAPSHOT[18], {}),
        ('two known rings: the better reward is named once',
         [item(RING, 150.0, 'Finger'), item(BAND2, 140.0, 'Finger'), item(REP_RING, 160.0, 'Finger')], SHUT, SNAPSHOT[18], {11: LINE % 'Honored Band'})):
    c = client(51, equipped_rows(51) + extra, better_facts, **kw)[3]
    got = {inv: e.better.text for inv, e in c.gear.slots.items() if e.better}
    check(c.lastError is None and got == want and ranged(c).best.id == top, f'{title}: {want or "no line"} (got {got}, {ranged(c).best.name})')
# Two rewards and one known ring or trinket: the second slot picks the better reward, the first slot names the other one.
NEXT, THIRD = 900718, 900719
next_facts = dict(better_facts)
next_facts[NEXT] = dict(rep_facts[REP_GUN], name='Next Band')
next_facts[THIRD] = dict(rep_facts[REP_GUN], name='Third Band')


def named_next(slot, extra=(), bags=()):
    rows = [item(RING, 150.0, slot), item(NEXT, 170.0, slot), item(REP_RING, 190.0, slot)] + [item(i, s, slot) for i, s in extra]
    L, G, FC, c = client(51, equipped_rows(51) + rows, next_facts, **SHUT)
    if bags:
        for iid in bags: G.LOCS[iid] = 'INVTYPE_FINGER' if slot == 'Finger' else 'INVTYPE_TRINKET'
        G.STATE.bags = L.table_from(list(bags))
        FC.Refresh(FC, 'test')
    first = 11 if slot == 'Finger' else 13
    return c.lastError, [(e.best.id, e.better and e.better.text) for e in (c.gear.slots[first], c.gear.slots[first + 1])] if c.gear.slots else None


for slot in ('Finger', 'Trinket'):
    for title, args, want in (
            ('the first slot names the next reward', {}, [(RING, LINE % 'Next Band'), (REP_RING, None)]),
            ('of three rewards the second one', dict(extra=[(THIRD, 160.0)]), [(RING, LINE % 'Next Band'), (REP_RING, None)]),
            ('a next reward that scores lower than the pick', dict(extra=[(BAND2, 180.0)]), [(BAND2, LINE % 'Honored Band'), (RING, LINE % 'Next Band')]),
            ('the next one is in the bags: no line for the third', dict(extra=[(THIRD, 160.0)], bags=[NEXT]), [(RING, None), (REP_RING, None)])):
        got = named_next(slot, **args)
        check(got == (None, want), f'{slot}, {title} (got {got})')
# Two one-handers: the main hand picks the better reward. The other one is in the bags, but not listed there, because it is weaker
# than the worn main hand. The off-hand must not send the player to check his standing for it.
for bags, want in (([], LINE % 'Next Band'), ([NEXT], None)):
    hands = [r for r in equipped_rows(51) if r[0] not in (SNAPSHOT[16], SNAPSHOT[17])] + [
        item(SNAPSHOT[16], 180.0, 'MainHand'), item(SNAPSHOT[17], 60.0, 'SecondaryHand'), item(RING, 150.0, 'SecondaryHand')] + [
        item(i, s, hand) for i, s in ((REP_RING, 210.0), (NEXT, 170.0)) for hand in ('MainHand', 'SecondaryHand')]
    L, G, FC, c = client(51, hands, next_facts, **SHUT)
    for iid in (RING, REP_RING, NEXT): G.LOCS[iid] = 'INVTYPE_WEAPON'
    G.STATE.bags = L.table_from(bags)
    FC.Refresh(FC, 'test')
    mh, oh = c.gear.slots[16], c.gear.slots[17]
    got = (mh.best.id, oh.best.id, oh.better and oh.better.text, len(c.gear.owned))
    check(c.lastError is None and got == (REP_RING, RING, want, 0), f'off-hand, bags {bags}: {want or "no line"} (got {got})')
# A name that isn't text counts as none: the item number is shown, and the gear section goes on.
for bad in (Lua('{}'), Lua('true'), 7):
    broken = dict(better_facts)
    broken[REP_GUN] = dict(rep_facts[REP_GUN], name=bad)
    c = client(51, equipped_rows(51) + BOTH, broken, **SHUT)[3]
    e = c.gear and c.gear.slots and c.gear.slots[18]
    got = e and e.better and e.better.text
    check(c.lastError is None and got == LINE % f'item {REP_GUN}', f'a reward whose name is {bad}: its item number (got {c.lastError}, {got})')
# A worn ring without a score gives no tip and the app shows "Not scored" there: the line goes to the ring that has a tip.
RINGS = [item(RING, 150.0, 'Finger'), item(BAND2, 140.0, 'Finger'), item(REP_RING, 160.0, 'Finger')]
for unscored, inv, top in ((11, 12, 'Second Band'), (12, 11, 'Plain Band')):
    c = client(51, [r for r in equipped_rows(51) if r[0] != SNAPSHOT[unscored]] + RINGS, better_facts, **SHUT)[3]
    got = {i: e.better.text for i, e in c.gear.slots.items() if e.better}
    tips = [(top in f.text, f.better) for f in c.findings.values() if f.area == 'Gear' and 'Band' in f.text]
    check(c.gear.slots[unscored].scoreStatus == 'unknown' and got == {inv: LINE % 'Honored Band'} and tips == [(True, LINE % 'Honored Band')],
          f'ring {unscored - 10} has no score: the line is at ring {inv - 10} and in its tip (got {got}, {tips})')
L, G, FC, c = client(51, equipped_rows(51) + BOTH, better_facts, folded=True)
found = [f for f in c.findings.values() if f.area == 'Gear' and 'Ranged' in f.text]
check(len(found) == 1 and 'Plain Rifle' in found[0].text and found[0].better == LINE % 'Honored Rifle' and 'Honored' not in found[0].fix,
      f'one gear tip for the slot, the reward in its own line (got {[(f.text, f.fix, f.better) for f in found]})')
bare_c = client(51, [r for r in equipped_rows(51) if r[0] != SNAPSHOT[18]] + BOTH, better_facts, folded=True, equipped=bare)[3]
empty = [f.better for f in bare_c.findings.values() if f.text == 'Empty Ranged slot']
check(empty == [LINE % 'Honored Rifle'], f'an empty slot has the line too (got {empty})')
# A reward that is already in the bags or worn elsewhere needs no such line.
for title, change in (('in the bags', 'bags'), ('worn in another slot', 'equipped')):
    c2 = client(51, equipped_rows(51) + BOTH, better_facts, folded=True)
    snap = c2[3].snapshot
    if change == 'bags': snap.bags = c2[0].eval('{ { id = %d, loc = "INVTYPE_RANGEDRIGHT" } }' % REP_GUN)
    else: snap.equipped[17] = c2[0].eval('{ id = %d }' % REP_GUN)
    e = c2[2].Gear.Audit(c2[2].Gear, snap).slots[18]
    check(e.best.id == KNOWN_GUN and not e.better, f'a reward {title}: no line (got {e.best.name}, {e.better and e.better.text})')
FC.UI.Toggle(FC.UI)
window = FC.UI.frame.text.GetText(FC.UI.frame.text)
levelup = FC.LevelUp.Text(FC.LevelUp, FC.LevelUp.Build(FC.LevelUp, c))
# /coach top prints three tips: leave only this one
FC.Refresh = L.eval('function() end')
c.findings = L.table_from(found)
said = len(G.CHAT)
G.SlashCmdList.FOREVERCOACH('top')
chat = '\n'.join(str(G.CHAT[i]) for i in range(said + 1, len(G.CHAT) + 1))
for place, text in (('window', window), ('level-up list', levelup), ('/coach top', chat)):
    at = text.find('Plain Rifle')
    check(text.count(LINE % 'Honored Rifle') == 1 and 0 <= at < text.find(LINE % 'Honored Rifle'), f'{place}: the known gun, then the line (got {text!r})')

# A two-hander with an unread standing doesn't hide the off-hand the player can get; one worn, or surely available, does.
STAFF, SHIELD = 900707, 900708
hand_facts = dict(order_facts)
hand_facts[STAFF] = dict(rep_facts[REP_GUN], name='Honored Greatsword')
hand_facts[SHIELD] = dict(order_facts[KNOWN_GUN], name='Plain Shield')
hands = equipped_rows(51) + [(STAFF, 'MainHand', 45, 60, 160.0, 'Alliance', 'protection'), (SHIELD, 'SecondaryHand', 45, 60, 150.0, 'Alliance', 'protection')]
for title, kw, worn_2h, want in (('unread two-hander', dict(folded=True), False, SHIELD),
                                 ('unread two-hander, a two-hander worn', dict(folded=True), True, None),
                                 ('two-hander, standing read and high enough', dict(reps={'Thorium Brotherhood': 6}), False, None)):
    _, G, FC, c = client(51, hands, hand_facts, **kw)
    G.LOCS[STAFF] = 'INVTYPE_2HWEAPON'
    if worn_2h: G.LOCS[SNAPSHOT[16]] = 'INVTYPE_2HWEAPON'
    FC.Refresh(FC, 'test')
    mh, oh = c.gear.slots[16].best, c.gear.slots[17].best
    check(mh.id == STAFF and mh.loc == 'INVTYPE_2HWEAPON' and (oh and oh.id) == want,
          f'{title}: {"the off-hand is still advised" if want else "no off-hand"} (got {mh.name}, {oh and oh.name})')

# "You can craft it" needs the rank in GearQuest's CraftSkills table. A lower rank counts like no profession.
# reqSkills is another rank: the one to wear the item, whoever made it and wherever it comes from.
print('== crafted items and the profession rank')
HELM, PLAIN_HELM = 900710, 900711
helm_rows = equipped_rows(60) + [(HELM, 'Head', 55, 60, 100.0, 'Alliance', 'protection'),
                                 (PLAIN_HELM, 'Head', 55, 60, 90.0, 'Alliance', 'protection')]


def craft_table(profession, skill):
    return '{ [%d] = { profession = "%s", skill = %s, spellId = 1 } }' % (HELM, profession, skill)


def helm(skills, crafts, folded=False, locale=None, **fact):
    facts = dict(FACTS)
    facts[HELM] = dict(name='Crafted Helm', reqLevel=55, sourceType='profession', profession='Blacksmithing',
                       instructions='Crafted with Blacksmithing (requires skill 1).')
    facts[HELM].update(fact)
    facts[PLAIN_HELM] = dict(name='Plain Helm', reqLevel=55, sourceType='vendor', npc='Synthetic Smith', zone="Un'Goro Crater",
                             instructions='Bought from Synthetic Smith.')
    _, G, FC, c = client(60, helm_rows, facts, skills=skills, folded=folded, crafts=crafts, locale=locale)
    if not (c.gear and c.gear.slots and c.gear.slots[1]):
        return f'no gear advice: {c.lastError}'
    s = c.gear.slots[1]
    f = G.GearQuest.Data.warriorItemFacts[HELM]
    try:
        _, factor, label, _ = FC.Route.Place(FC.Route, f, c.snapshot, G.EMPTY_ROUTE, HELM)
        got = FC.Gear.Eligibility(FC.Gear, f, c.snapshot, HELM)
    except lupa.LuaError as e:
        return f'Lua error: {e}'
    why, notes = got if isinstance(got, tuple) else (got, None)
    return s.best.name, factor, label, why, list(notes.values()) if notes else []


CAN, ASK = (1, 'you can craft it if you know the recipe'), (0.8, 'crafted (buy it or ask a crafter)')
SMITH = craft_table('Blacksmithing', 300)
LOW = ['Blacksmithing 300 needed to craft it']
for title, skills, crafts, best, place, notes in (
        ('no profession', {'First Aid': 40}, SMITH, 'Plain Helm', ASK, []),
        ('rank 1 of 300', {'Blacksmithing': 1}, SMITH, 'Plain Helm', ASK, LOW),
        ('rank 150 of 300', {'Blacksmithing': 150}, SMITH, 'Plain Helm', ASK, LOW),
        ('rank 299 of 300', {'Blacksmithing': 299}, SMITH, 'Plain Helm', ASK, LOW),
        ('rank 300 of 300', {'Blacksmithing': 300}, SMITH, 'Crafted Helm', CAN, []),
        ('another profession at 300', {'Tailoring': 300}, SMITH, 'Plain Helm', ASK, []),
        ('the profession is the one in the table', {'Blacksmithing': 300}, craft_table('Tailoring', 300), 'Plain Helm', ASK, []),
        ('no entry for the item', {'Blacksmithing': 300}, '{}', 'Plain Helm', ASK, []),
        ('an entry without a rank', {'Blacksmithing': 300}, craft_table('Blacksmithing', 'nil'), 'Plain Helm', ASK, []),
        ('an entry that is no table', {'Blacksmithing': 300}, '{ [%d] = 300 }' % HELM, 'Plain Helm', ASK, []),
        ('a GearQuest without the table', {'Blacksmithing': 300}, None, 'Plain Helm', ASK, [])):
    got = helm(skills, crafts)
    check(got == (best, *place, None, notes), f'{title}: {best}, "{place[1]}" (got {got})')
got = helm({}, SMITH, folded=True)
check(got == ('Plain Helm', *ASK, None, []), f'profession in a closed group: nothing is claimed (got {got})')

# Two items of one profession: each has its own rank in the table (the two are real entries).
_, G, FC, c = client(60, helm_rows, FACTS, skills={'Blacksmithing': 150}, crafts='{ [2852] = { profession = "Blacksmithing", skill = 15 },'
                     ' [7928] = { profession = "Blacksmithing", skill = 225 } }')
got = [FC.Route.CanCraft(FC.Route, i, c.snapshot.skills) for i in (2852, 7928)]
check(got == [True, (False, 'Blacksmithing', 225)], f'Blacksmithing 150 crafts the item of rank 15, not the one of rank 225 (got {got})')

# An entry without a profession says nothing, also when GearQuest can't translate a name.
for entry in ('{ skill = 75 }', '{ skill = 75, profession = 7 }'):
    for log in ('nil', '{}', '{ EnglishProfession = function() end }', '{ EnglishProfession = function() return 7 end }'):
        L, G, FC, c = client(60, helm_rows, FACTS, skills={'First Aid': 300}, crafts='{ [%d] = %s }' % (HELM, entry))
        L.execute('GearQuest.Log = ' + log)
        got = FC.Route.CanCraft(FC.Route, HELM, c.snapshot.skills)
        check(got is False, f'entry {entry}, Log {log}: nothing is claimed (got {got})')

# GearQuest gives a specialisation the name of its profession. If the client lists both, the higher rank counts.
for names in (('Lederverarbeitung', 'Drachenlederverarbeitung'), ('Leatherworking', 'Drachenlederverarbeitung')):
    for ranks in ((300, 1), (1, 300)):
        skills = dict(zip(names, ranks))
        got = helm(skills, craft_table('Leatherworking', 300), locale='deDE', profession='Leatherworking')
        check(got == ('Crafted Helm', *CAN, None, []), f'two skills with one English name, {skills}: the higher rank counts (got {got})')

print('== the rank to wear an item')
STONE = dict(profession='Alchemy', instructions='Crafted with Alchemy (requires skill 1).', reqSkills=Lua('{{"Alchemy",275}}'))
XTREME = dict(profession='Engineering', instructions='Crafted with Engineering (requires skill 1).', reqSkills=Lua('{{"Engineering",215}}'))
BOOTS = dict(XTREME, reqSkills=Lua('{{"Engineering",225}}'))
QUEST = dict(sourceType='quest_reward', zone="Un'Goro Crater", instructions="Reward from quest 'A Near Test'.", profession=Lua('nil'),
             reqSkills=Lua('{{"Blacksmithing",225}}'))
HERE = (1, "here (Un'Goro Crater)")
TWO = Lua('{{"Engineering",100},{"Mining",175}}')
for title, skills, crafts, folded, fact, want in (
        # the two items whose wear rank is below their crafting rank
        ("Alchemist's Stone at 274", {'Alchemy': 274}, craft_table('Alchemy', 300), False, STONE,
         ('Plain Helm', *ASK, 'needs Alchemy 275 to wear it', [])),
        ("Alchemist's Stone at 275", {'Alchemy': 275}, craft_table('Alchemy', 300), False, STONE,
         ('Plain Helm', *ASK, None, ['Alchemy 300 needed to craft it'])),
        ("Alchemist's Stone at 300", {'Alchemy': 300}, craft_table('Alchemy', 300), False, STONE, ('Crafted Helm', *CAN, None, [])),
        ('Spellpower Goggles Xtreme at 220', {'Engineering': 220}, craft_table('Engineering', 225), False, XTREME,
         ('Plain Helm', *ASK, None, ['Engineering 225 needed to craft it'])),
        # the older fault: Goblin Rocket Boots offered to someone without Engineering
        ('skill missing', {'First Aid': 40}, '{}', False, BOOTS, ('Plain Helm', *ASK, 'needs Engineering 225 to wear it', [])),
        ('skills not read', {}, '{}', True, BOOTS, ('Plain Helm', *ASK, None, ['needs Engineering 225 to wear it; check your rank'])),
        ('a group closed, but the rank is known and too low', {'Engineering': 224}, '{}', True, BOOTS,
         ('Plain Helm', *ASK, 'needs Engineering 225 to wear it', [])),
        ('quest reward, skill missing', {'First Aid': 40}, None, False, QUEST, ('Plain Helm', *HERE, 'needs Blacksmithing 225 to wear it', [])),
        ('quest reward, one rank too low', {'Blacksmithing': 224}, None, False, QUEST,
         ('Plain Helm', *HERE, 'needs Blacksmithing 225 to wear it', [])),
        ('quest reward, rank high enough', {'Blacksmithing': 225}, None, False, QUEST, ('Crafted Helm', *HERE, None, [])),
        # like a reputation that can't be read: what the player can surely wear goes first
        ('quest reward, skills not read', {}, None, True, QUEST,
         ('Plain Helm', *HERE, None, ['needs Blacksmithing 225 to wear it; check your rank'])),
        ('entries that can\'t be read say nothing', {'First Aid': 40}, None, False, dict(QUEST, reqSkills=Lua('{7,{"Mining"},{nil,5}}')),
         ('Crafted Helm', *HERE, None, [])),
        ('two skills, the second missing', {'Engineering': 100}, None, False, dict(QUEST, reqSkills=TWO),
         ('Plain Helm', *HERE, 'needs Mining 175 to wear it', [])),
        ('two skills, both high enough', {'Engineering': 100, 'Mining': 175}, None, False, dict(QUEST, reqSkills=TWO),
         ('Crafted Helm', *HERE, None, []))):
    got = helm(skills, crafts, folded=folded, **fact)
    check(got == want, f'{title}: {want[0]}, {want[3] or want[4] or "no remark"} (got {got})')

# Coach reads the names the client shows; GearQuest's data has the English ones.
UNREAD = 'needs %s to wear it; check your rank'
MINER = dict(QUEST, reqSkills=Lua('{{"Mining",175}}'))
for title, skills, crafts, fact, want in (
        ('crafting rank reached', {'Schmiedekunst': 300}, SMITH, {}, ('Crafted Helm', *CAN, None, [])),
        ('crafting rank too low', {'Schmiedekunst': 299}, SMITH, {}, ('Plain Helm', *ASK, None, LOW)),
        ('rank to wear it reached', {'Ingenieurskunst': 225}, '{}', BOOTS, ('Plain Helm', *ASK, None, [])),
        ('rank to wear it too low', {'Ingenieurskunst': 224}, '{}', BOOTS, ('Plain Helm', *ASK, 'needs Engineering 225 to wear it', [])),
        ('a skill GearQuest has no translation for', {'Bergbau': 300}, None, MINER, ('Plain Helm', *HERE, None, [UNREAD % 'Mining 175'])),
        ('no such skill in the list', {'Erste Hilfe': 40}, '{}', BOOTS, ('Plain Helm', *ASK, None, [UNREAD % 'Engineering 225']))):
    got = helm(skills, crafts, locale='deDE', **fact)
    check(got == want, f'German client, {title}: {want[0]}, {want[3] or want[4] or "no remark"} (got {got})')
got = helm({'First Aid': 40}, '{}', locale='enGB', **BOOTS)
check(got == ('Plain Helm', *ASK, 'needs Engineering 225 to wear it', []), f'British client, skill missing: left out (got {got})')

# The same rank for an upgrade that is already in the bags.
bag_facts = dict(FACTS)
bag_facts[HELM] = dict(QUEST, name='Bag Helm', reqLevel=55)
del bag_facts[HELM]['profession']
bag_rows = equipped_rows(60) + [(HELM, 'Head', 55, 60, 100.0, 'Alliance', 'protection')]
for title, skills, folded, want in (('skill missing', {'First Aid': 40}, False, []), ('rank too low', {'Blacksmithing': 224}, False, []),
                                    ('rank high enough', {'Blacksmithing': 225}, False, [HELM]), ('skills not read', {}, True, [HELM])):
    L, G, FC, c = client(60, bag_rows, bag_facts, skills=skills, folded=folded)
    c.snapshot.bags = L.eval('{ { id = %d, loc = "INVTYPE_HEAD" } }' % HELM)
    got = [o.id for o in FC.Gear.Audit(FC.Gear, c.snapshot).owned.values()]
    check(got == want, f'helm in the bags, {title}: {"offered" if want else "not offered"} (got {got})')

# An unread skill: the bag item is listed with the note, behind what the player can surely wear, and hides no other advice.
NECK, CLOAK = 900712, 900713
two_rows = bag_rows + [(PLAIN_HELM, 'Head', 55, 60, 90.0, 'Alliance', 'protection'), (NECK, 'Neck', 55, 60, 90.0, 'Alliance', 'protection')]
four_rows = two_rows + [(CLOAK, 'Back', 55, 60, 90.0, 'Alliance', 'protection')]
two_facts = dict(bag_facts)
two_facts[PLAIN_HELM] = dict(name='Plain Helm', reqLevel=55, sourceType='vendor', npc='Synthetic Smith', zone="Un'Goro Crater",
                             instructions='Bought from Synthetic Smith.')
two_facts[NECK] = dict(two_facts[PLAIN_HELM], name='Plain Neck')
two_facts[CLOAK] = dict(two_facts[PLAIN_HELM], name='Plain Cloak')
NOTE = 'needs Blacksmithing 225 to wear it; check your rank'


def bag_lines(bags, rows=two_rows, **kw):
    """Coach's gear lines with these items in the bags, best first: (the line, what to do)."""
    L, _, FC, c = client(60, rows, two_facts, **kw)
    c.snapshot.bags = L.table_from([L.table_from(dict(id=i, loc=loc)) for i, loc in bags])
    c.gear = FC.Gear.Audit(FC.Gear, c.snapshot)
    return [(f.text, f.fix) for f in FC.Audit.Run(FC.Audit, c).values() if f.area == 'Gear']


BAG_HELM, BAG_PLAIN, BAG_NECK = (HELM, 'INVTYPE_HEAD'), (PLAIN_HELM, 'INVTYPE_HEAD'), (NECK, 'INVTYPE_NECK')
for title, kw in (('skills closed', dict(skills={}, folded=True)), ('German client', dict(skills={'Bergbau': 1}, locale='deDE'))):
    got = bag_lines([BAG_HELM], **kw)
    head = [(t, f) for t, f in got if 'Head' in t]
    check(len(head) == 2 and 'Plain Helm' in head[0][0] and 'Bag Helm' in head[1][0] and NOTE in head[1][1] and NOTE not in head[0][1],
          f'{title}: the vendor helm first, then the bag helm with the note (got {got})')
    got = [t for t, _ in bag_lines([BAG_HELM, BAG_PLAIN, BAG_NECK], **kw) if 'in your bags' in t]
    check(len(got) == 3 and 'Bag Helm' in got[2], f'{title}: what he can surely wear goes first in the bags (got {got})')
got = [t for t, _ in bag_lines([BAG_HELM, BAG_PLAIN, BAG_NECK, (CLOAK, 'INVTYPE_CLOAK')], four_rows, skills={}, folded=True) if 'in your bags' in t]
check(len(got) == 3 and not any('Bag Helm' in t for t in got), f'only three bag lines: the three he can surely wear (got {got})')
got = [(t, f) for t, f in bag_lines([BAG_HELM], bag_rows, skills={}, folded=True) if 'Bag Helm' in t + f]
check(len(got) == 1 and 'in your bags' in got[0][0] and NOTE in got[0][1], f'no trip for the item that is in the bags (got {got})')
got = [(t, f) for t, f in bag_lines([BAG_HELM], skills={'Blacksmithing': 225}) if 'Head' in t]
check(len(got) == 1 and 'Bag Helm' in got[0][0] and 'needs' not in got[0][1], f'rank read and high enough: one line, no note (got {got})')

# The desktop app reads gear.owned from the save. test/gear_owned_save.lua is what Gear.lua saves for two bag upgrades, one with
# the note; desktop/gear_view_test.go reads the same file. After a wanted change: python -I -B test/gear_test.py --write-save
SAVE = os.path.join(ROOT, 'test', 'gear_owned_save.lua')


def lua_text(v, ind=''):
    if lupa.lua_type(v) == 'table' or isinstance(v, dict):
        rows = [(f'[{k}]' if isinstance(k, int) else k, x) for k, x in sorted(v.items(), key=lambda kv: str(kv[0]))]
        return '{\n' + ''.join(f'{ind}  {k} = {lua_text(x, ind + "  ")},\n' for k, x in rows) + ind + '}'
    return lua_str(v) if isinstance(v, str) else {True: 'true', False: 'false'}[v] if isinstance(v, bool) else '%g' % v


L, G, FC, c = client(60, two_rows, two_facts, skills={}, folded=True)
G.STATE.bags = L.table_from([HELM, NECK])
FC.Refresh(FC, 'test')
(saved,) = G.ForeverCoachDB.chars.values()
got = 'ForeverCoachDB = ' + lua_text(dict(schema=G.ForeverCoachDB.schema, chars=dict(Probe=dict(
    snapshot=dict(name='Probe', level=saved.snapshot.level, equipped={i: dict(id=saved.snapshot.equipped[i].id) for i in (1, 2)},
                  equipmentState={i: saved.snapshot.equipmentState[i] for i in (1, 2)}),
    gear=dict(status=saved.gear.status, slots={i: dict(scoreStatus=saved.gear.slots[i].scoreStatus) for i in (1, 2)},
              owned=saved.gear.owned))))) + '\n'
if '--write-save' in sys.argv:
    open(SAVE, 'w', encoding='utf-8', newline='\n').write(got)
want = open(SAVE, encoding='utf-8').read() if os.path.exists(SAVE) else ''
check(got == want, f'the bag upgrades are saved as the desktop app reads them (test/gear_owned_save.lua){"" if got == want else ", got:" + chr(10) + got}')

# The same for test/gear_better_save.lua: a known gun with a better reward below it, and Coach's tip for that slot.
BETTER_SAVE = os.path.join(ROOT, 'test', 'gear_better_save.lua')
_, G, _, _ = client(51, equipped_rows(51) + BOTH, better_facts, folded=True)
(saved,) = G.ForeverCoachDB.chars.values()
got = 'ForeverCoachDB = ' + lua_text(dict(schema=G.ForeverCoachDB.schema, chars=dict(Probe=dict(
    snapshot=dict(name='Probe', level=saved.snapshot.level, equipped={18: dict(id=saved.snapshot.equipped[18].id)},
                  equipmentState={18: saved.snapshot.equipmentState[18]}),
    gear=dict(status=saved.gear.status, slots={18: saved.gear.slots[18]}),
    findings={1: next(f for f in saved.findings.values() if 'Plain Rifle' in f.text)})))) + '\n'
if '--write-save' in sys.argv:
    open(BETTER_SAVE, 'w', encoding='utf-8', newline='\n').write(got)
want = open(BETTER_SAVE, encoding='utf-8').read() if os.path.exists(BETTER_SAVE) else ''
check(got == want, f'the better reward is saved as the desktop app reads it (test/gear_better_save.lua){"" if got == want else ", got:" + chr(10) + got}')

# The same for test/gear_slot_note_save.lua: the best head item is in the bags, and its profession rank can't be read.
SLOT_NOTE_SAVE = os.path.join(ROOT, 'test', 'gear_slot_note_save.lua')
L, G, FC, c = client(60, bag_rows, bag_facts, skills={}, folded=True)
G.STATE.bags = L.table_from([HELM])
FC.Refresh(FC, 'test')
(saved,) = G.ForeverCoachDB.chars.values()
got = 'ForeverCoachDB = ' + lua_text(dict(schema=G.ForeverCoachDB.schema, chars=dict(Probe=dict(
    snapshot=dict(name='Probe', level=saved.snapshot.level, equipped={1: dict(id=saved.snapshot.equipped[1].id)},
                  equipmentState={1: saved.snapshot.equipmentState[1]}),
    gear=dict(status=saved.gear.status, slots={1: saved.gear.slots[1]}, owned=saved.gear.owned))))) + '\n'
if '--write-save' in sys.argv:
    open(SLOT_NOTE_SAVE, 'w', encoding='utf-8', newline='\n').write(got)
want = open(SLOT_NOTE_SAVE, encoding='utf-8').read() if os.path.exists(SLOT_NOTE_SAVE) else ''
check(got == want, f'the note of the best item is saved as the desktop app reads it (test/gear_slot_note_save.lua){"" if got == want else ", got:" + chr(10) + got}')

# One crafting rank in the line, never GearQuest's "(requires skill 1)" beside it.
line_rows = equipped_rows(60) + [(HELM, 'Head', 55, 60, 400.0, 'Alliance', 'protection')]
line_facts = dict(FACTS)
line_facts[HELM] = dict(name='Crafted Helm', reqLevel=55, sourceType='profession', profession='Blacksmithing',
                        instructions='Crafted with Blacksmithing (requires skill 1).')
_, _, _, c = client(60, line_rows, line_facts, skills={'Blacksmithing': 299}, crafts=SMITH)
line = [str(t.fix) for t in c.findings.values() if 'Crafted Helm' in str(t.fix)]
check(len(line) == 1 and line[0].endswith('Crafted with Blacksmithing. (Blacksmithing 300 needed to craft it)') and 'requires skill' not in line[0],
      f'the line for a crafted helm names one rank (got {line})')

# A one-hand weapon that is best for both hands: the copy in the bags goes in one, a second copy for the other is still advised.
SWORD = 900714
two_facts[SWORD] = dict(two_facts[PLAIN_HELM], name='Plain Sword')
sword_rows = equipped_rows(60) + [(iid, slot, 55, 60, score, 'Alliance', 'protection') for iid, slot, score in (
    (SWORD, 'MainHand', 200.0), (SWORD, 'SecondaryHand', 200.0), (PLAIN_HELM, 'Head', 400.0), (NECK, 'Neck', 400.0), (CLOAK, 'Back', 400.0))]
for title, bags in (('alone', []), ('beside three better upgrades', [BAG_PLAIN, BAG_NECK, (CLOAK, 'INVTYPE_CLOAK')])):
    got = [t for t, _ in bag_lines([(SWORD, 'INVTYPE_WEAPON')] + bags, sword_rows) if 'Plain Sword' in t]
    want = ([] if bags else ['Upgrade in your bags: Plain Sword for Main Hand']) + ['Off Hand: Plain Sword is >100% better']
    check(got == want, f'a sword in the bags {title}: the other hand keeps its advice (got {got})')
for inv, loc in ((11, 'INVTYPE_FINGER'), (13, 'INVTYPE_TRINKET')):  # never the same ring or trinket twice
    pair_rows = [r if r[0] != SNAPSHOT[inv + 1] else r[:4] + (30.0,) + r[5:] for r in equipped_rows(60)]
    got = [t for t, _ in bag_lines([(NECK, loc)], pair_rows + [(NECK, GQ_SLOT[inv], 55, 60, 200.0, 'Alliance', 'protection')]) if 'Plain Neck' in t]
    check(len(got) == 1 and 'in your bags' in got[0], f'a {GQ_SLOT[inv].lower()} in the bags: no trip for a second one (got {got})')

print()
print(f'{len(fails)} failed' if fails else 'ALL PASS')
sys.exit(1 if fails else 0)
