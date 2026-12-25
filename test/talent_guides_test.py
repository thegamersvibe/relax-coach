#!/usr/bin/env python3
"""Every talent guide in rules.talentBuilds can be followed in the WoW Forever client, point by point.

  python -I -B test/talent_guides_test.py

forever_talents.json has each class's trees (name, row, ranks); forever_talent_rules.json has the client's
prerequisites, with their origin and client version. For every step of every guide: the talent is in
the class's trees, it has a rank left, the character has the point at that level, enough points are spent in the
earlier rows of that tree (5 per row), and the talent it depends on is at full ranks.

A step whose talent doesn't exist or has no rank left spends no point in any tree, so later rows can fail because of
it. Any other failing step is counted as taken, so that one early point isn't reported again at every later step.
"""
import collections
import json
import pathlib
import unittest

ROOT = pathlib.Path(__file__).resolve().parent.parent


def load(rel):
    return json.loads((ROOT / rel).read_text(encoding='utf-8'))


GUIDES = load('rules/rules.json')['talentBuilds']
TREES = load('test/forever_talents.json')
CLIENT = load('test/forever_talent_rules.json')
FIRST_LEVEL, LAST_LEVEL = 10, 60  # one point a level
POINTS_PER_ROW = 5
SPECS = {
    'DRUID': ('balance', 'bear', 'feral', 'restoration'),
    'HUNTER': ('beast_mastery', 'marksmanship', 'survival'),
    'MAGE': ('arcane', 'fire', 'frost'),
    'PALADIN': ('holy', 'protection', 'retribution'),
    'PRIEST': ('discipline', 'holy', 'shadow'),
    'ROGUE': ('assassination', 'combat', 'subtlety'),
    'SHAMAN': ('elemental', 'enhancement', 'restoration'),
    'WARLOCK': ('affliction', 'demonology', 'destruction'),
    'WARRIOR': ('arms', 'fury', 'protection'),
}
EXPECTED = sorted(f'{cls}:{spec}' for cls, specs in SPECS.items() for spec in specs)

Talent = collections.namedtuple('Talent', 'tree row ranks')


def talents_of(cls):
    return {t[0]: Talent(tree['name'], t[1], t[4]) for tree in TREES[cls]['trees'] for t in tree['talents']}


def problems(key, order):
    """One line per step of the guide that a player can't take: class, spec, level, talent and why."""
    cls, spec = key.split(':')
    talents, needs = talents_of(cls), CLIENT['prerequisites'][cls]
    ranks, out = collections.Counter(), []
    for spent, (level, name) in enumerate(order, 1):
        why = []
        available = max(0, min(level, LAST_LEVEL) - FIRST_LEVEL + 1)
        if spent > available:
            why.append(f'it is point {spent}, a level {level} character has {available}')
        t = talents.get(name)
        if t is None:
            why.append(f"not in the {cls} trees of client {CLIENT['clientBuild']}")
        elif ranks[name] >= t.ranks:
            why.append(f'rank {ranks[name] + 1} of a talent with {t.ranks}')
        else:
            points = sum(n for other, n in ranks.items() if talents[other].tree == t.tree and talents[other].row < t.row)
            if points < t.row * POINTS_PER_ROW:
                why.append(f'row {t.row + 1} needs {t.row * POINTS_PER_ROW} points in {t.tree}, the guide has {points}')
            need = needs.get(name)
            if need and ranks[need] < talents[need].ranks:
                why.append(f'needs {need} {talents[need].ranks}/{talents[need].ranks}, the guide has {ranks[need]}')
            ranks[name] += 1
        if why:
            out.append(f"{cls} {spec}, level {level}, {name}: {'; '.join(why)}")
    return out


class Guides(unittest.TestCase):
    def test_every_step_of_every_guide_can_be_taken(self):
        checked = []
        for key in sorted(GUIDES):
            with self.subTest(guide=key):
                order = GUIDES[key]['order']
                checked.append(key)
                self.assertEqual([level for level, _ in order], list(range(FIRST_LEVEL, LAST_LEVEL + 1)),
                                 f'{key}: one step for each level from {FIRST_LEVEL} to {LAST_LEVEL}')
                bad = problems(key, order)
                if bad:
                    self.fail(f'{len(bad)} of {len(order)} steps cannot be taken\n' + '\n'.join(bad))
        self.assertEqual(checked, EXPECTED, 'the guides checked are not the 28 expected ones')
        self.assertEqual(len(checked), 28)


class ClientData(unittest.TestCase):
    def test_the_rules_and_the_trees_name_the_same_talents(self):
        self.assertEqual(CLIENT['clientBuild'], '1.60.1.71427')
        self.assertEqual(sorted(CLIENT['prerequisites']), sorted(SPECS))
        self.assertEqual(sorted(TREES), sorted(SPECS))
        self.assertEqual(sum(len(p) for p in CLIENT['prerequisites'].values()), 72)
        for cls in SPECS:
            talents = talents_of(cls)
            self.assertEqual(len(talents), sum(len(tree['talents']) for tree in TREES[cls]['trees']),
                             f'{cls}: two talents share a name')
            for name, other in CLIENT['prerequisites'][cls].items():
                self.assertIn(name, talents, cls)
                self.assertIn(other, talents, cls)
                self.assertEqual(talents[name].tree, talents[other].tree, f'{cls} {name}')


class Checker(unittest.TestCase):
    """A legal guide with one thing broken is reported for that reason."""
    KEY = 'WARRIOR:fury'

    def setUp(self):
        self.order = [list(step) for step in GUIDES[self.KEY]['order']]
        self.talents = talents_of('WARRIOR')
        self.assertEqual(problems(self.KEY, self.order), [])

    def first(self, order):
        found = problems(self.KEY, order)
        self.assertTrue(found, 'nothing reported')
        return found[0]

    def test_a_talent_the_class_does_not_have(self):
        for name in ('Improved Wrath', '*'):
            self.order[3][1] = name
            self.assertEqual(self.first(self.order),
                             f'WARRIOR fury, level 13, {name}: not in the WARRIOR trees of client 1.60.1.71427')

    def test_more_points_than_ranks(self):
        name = self.order[0][1]
        n = self.talents[name].ranks
        order = [[10 + i, name] for i in range(n + 1)]
        self.assertEqual(problems(self.KEY, order),
                         [f'WARRIOR fury, level {10 + n}, {name}: rank {n + 1} of a talent with {n}'])

    def test_a_point_the_character_does_not_have_yet(self):
        self.order[1][0] = 10
        self.assertIn('it is point 2, a level 10 character has 1', self.first(self.order))
        self.order[0][0] = 9
        self.assertIn('it is point 1, a level 9 character has 0', self.first(self.order))

    def test_a_row_that_is_still_locked(self):
        name = next(n for n, t in self.talents.items()
                    if t.row == 1 and n not in CLIENT['prerequisites']['WARRIOR'])
        tree = self.talents[name].tree
        self.assertEqual(problems(self.KEY, [[10, name]]),
                         [f'WARRIOR fury, level 10, {name}: row 2 needs 5 points in {tree}, the guide has 0'])

    def test_points_in_another_tree_do_not_open_a_row(self):
        name = next(n for n, t in self.talents.items()
                    if t.row == 1 and t.tree == 'Arms' and n not in CLIENT['prerequisites']['WARRIOR'])
        fury = next(n for n, t in self.talents.items() if t.row == 0 and t.tree == 'Fury' and t.ranks == 5)
        order = [[10 + i, fury] for i in range(5)] + [[15, name]]
        self.assertIn('needs 5 points in Arms, the guide has 0', self.first(order))

    def test_a_talent_before_the_one_it_depends_on(self):
        self.assertEqual(CLIENT['prerequisites']['WARRIOR']['Bloodthirst'], 'Death Wish')
        names = [name for _, name in self.order]
        i, j = names.index('Death Wish'), names.index('Bloodthirst')
        self.assertLess(i, j)
        self.order[i][1], self.order[j][1] = names[j], names[i]
        self.assertIn('needs Death Wish 1/1, the guide has 0', self.first(self.order))

    def test_the_talent_it_depends_on_needs_all_its_ranks(self):
        name, need = 'Deep Wounds', CLIENT['prerequisites']['WARRIOR']['Deep Wounds']
        t, n = self.talents[name], self.talents[need].ranks
        self.assertGreater(n, 1)
        for short in (1, 0):
            names = [need] * (n - short)
            for other, o in self.talents.items():  # enough points in the earlier rows without the needed talent
                if o.tree == t.tree and o.row < t.row and other != need and other not in CLIENT['prerequisites']['WARRIOR']:
                    names += [other] * o.ranks
            names.sort(key=lambda x: self.talents[x].row)
            found = problems(self.KEY, [[10 + i, x] for i, x in enumerate(names + [name])])
            want = f'WARRIOR fury, level {10 + len(names)}, {name}: needs {need} {n}/{n}, the guide has {n - 1}'
            self.assertEqual(found, [want] if short else [])


if __name__ == '__main__':
    unittest.main()
