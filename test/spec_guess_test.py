"""Which spec Coach reads when the player has not set one. Every guide, levels 10-60, in the mock client."""
import collections, importlib.util, os, re, sys, unittest
HERE = os.environ.get('COACH_TEST_DIR') or os.path.dirname(os.path.abspath(__file__))
_s = importlib.util.spec_from_file_location('sim_export_test', os.path.join(HERE, 'sim_export_test.py'))
m = importlib.util.module_from_spec(_s); _s.loader.exec_module(m)
ORDER = {k: [s[1] for s in b['order']] for k, b in m.RULES['talentBuilds'].items()}
CLASS = collections.defaultdict(list)
for _k in ORDER:
    if _k != 'DRUID:bear': CLASS[_k.split(':')[0]].append(_k.split(':')[1])   # bear = feral, see test_bear
ASK = "Coach can't tell your spec yet. Type /coach spec followed by one of: "
# levels where Coach must ask; anywhere else asking is a failure
ASKS = {'DRUID:balance': [10, 15, 34], 'DRUID:restoration': [10, 15, 34], 'HUNTER:marksmanship': [10, 15],
        'HUNTER:survival': [10, 15], 'MAGE:arcane': [10, 27], 'MAGE:fire': [10, 27], 'PALADIN:holy': [10, 22],
        'PALADIN:protection': [10, 22], 'PRIEST:discipline': [17, 20], 'PRIEST:holy': [17, 20], 'PRIEST:shadow': [17]}
OPT = {'PALADIN': 'retribution holy protection shockadin', 'DRUID': 'feral bear balance restoration'}

def points(cls, talents, unspent=1): return m.spend(cls, talents) + f'; UNSPENT = {unspent}'
def gearquest(cls, shown, pick=None):
    ids = OPT[cls].split()
    return ('; GearQuest = { Data = {}, Spec = { GetDisplaySpec = function() return "%s" end, GetDefaultSpec = function() return "%s" end,'
            ' GetOptions = function() return { %s } end } }; GearQuestForeverCharDB = { %s }') % (
            shown, ids[0], ','.join('{id="%s"}' % i for i in ids), f'specPick = {{ {cls} = "{pick}" }}' if pick else '')
def fits(c): return list(c.gear.fits.values()) if c.gear.fits else None
def bare(label): return re.sub(r' \d/\d$', '', label)

class SpecGuessTests(unittest.TestCase):
    def test_every_guide_every_level(self):
        for key, order in ORDER.items():
            cls, spec = key.split(':'); want = 'feral' if spec == 'bear' else spec
            asked = []
            for level in range(10, 61):
                n = level - 10
                with self.subTest(guide=key, level=level):
                    _, _, ns, c = m.coach(cls, level, points(cls, order[:n])); text = m.window(ns)
                    self.assertIsNone(c.lastError)
                    same = [s for s in CLASS[cls] if collections.Counter(ORDER[f'{cls}:{s}'][:n]) == collections.Counter(order[:n])]
                    self.assertEqual(sorted(fits(c) or [c.gear.spec]), sorted(same))
                    self.assertIn(want, same)
                    self.assertEqual(c.gear.specSource, 'default' if n == 0 else 'unclear' if len(same) > 1 else 'talents')
                    nxt = re.search(r'Next per guide: (.+?) \(Icy', text)
                    if nxt: self.assertEqual(bare(nxt[1]), order[n])
                    else: self.assertIn(ASK, text); asked.append(level)
                    line = re.search(r'Talents next\|r  (\d+: [^\n]+)', text)
                    for step in line[1].split(', ') if line else []:
                        at, name = step.split(': ', 1); self.assertEqual(bare(name), order[int(at) - 10])
                    self.assertNotIn("outside the guide's plan", text); self.assertNotIn('Talents differ', text)
            with self.subTest(guide=key): self.assertEqual(asked, ASKS.get(key, [10]))

    def test_points_kept_unspent_do_not_change_the_reading(self):
        for key in ASKS:   # the guides that share a start with another one
            cls, order = key.split(':')[0], ORDER[key]
            for n in range(0, 48):
                with self.subTest(guide=key, spent=n):
                    _, _, ns, c = m.coach(cls, n + 13, points(cls, order[:n], 4)); text = m.window(ns)
                    self.assertIsNone(c.lastError)
                    nxt = re.search(r'Next per guide: (.+?) \(Icy', text)
                    if nxt: self.assertEqual(bare(nxt[1]), order[n])
                    else: self.assertIn(ASK, text)

    def test_wording(self):
        o = ORDER['PALADIN:holy']
        t = lambda lv, n: m.window(m.coach('PALADIN', lv, points('PALADIN', o[:n]))[2])
        self.assertIn(ASK + 'holy, protection, retribution|r', t(10, 0))
        self.assertIn('Next per guide: Conviction 1/3 (Icy Veins: Holy Paladin leveling; the Protection guide says the same)', t(15, 5))
        self.assertIn('Next per guide: Pursuit of Justice 2/2 (', t(21, 11))
        self.assertIn('Talents next|r  ' + ASK + 'holy, protection', t(21, 11))
        self.assertIn('After that it depends on your spec. Type /coach spec followed by one of: holy, protection', t(20, 10))
        priest = m.window(m.coach('PRIEST', 10, points('PRIEST', []))[2])
        self.assertIn('Discipline Priest leveling; the Holy and Shadow guides say the same)', priest)

    def test_off_guide_gets_one_spec(self):
        for cls, spec in (('WARRIOR', 'protection'), ('PALADIN', 'retribution'), ('HUNTER', 'survival'), ('ROGUE', 'subtlety'),
                          ('PRIEST', 'shadow'), ('SHAMAN', 'enhancement'), ('MAGE', 'fire'), ('WARLOCK', 'demonology'), ('DRUID', 'feral')):
            with self.subTest(cls):
                c = m.coach(cls, 60, m.class_trees(cls))[3]
                self.assertEqual((c.gear.spec, c.gear.specSource, fits(c)), (spec, 'talents', None))

    def test_a_few_stray_points_keep_the_guide(self):
        o = ORDER['MAGE:fire'][:28] + ['Frost Warding'] * 2
        c = m.coach('MAGE', 40, points('MAGE', o))[3]
        self.assertEqual((c.gear.spec, c.gear.specSource), ('fire', 'talents'))

    def test_gearquest_and_manual_win(self):
        holy = points('PALADIN', ORDER['PALADIN:holy'][:18])
        for title, extra, want in (
                ('no pick, its default shown', gearquest('PALADIN', 'retribution'), ('holy', 'talents')),
                ('picked its default', gearquest('PALADIN', 'retribution', 'retribution'), ('retribution', 'gearquest')),
                ('picked another', gearquest('PALADIN', 'protection', 'protection'), ('protection', 'gearquest'))):
            with self.subTest(title):
                _, _, ns, c = m.coach('PALADIN', 28, holy + extra)
                self.assertEqual((c.gear.spec, c.gear.specSource), want)
                c.specOverride = 'holy'; ns.Refresh(ns, 'test')
                self.assertEqual((c.gear.spec, c.gear.specSource), ('holy', 'manual'))
        c = m.coach('PALADIN', 15, points('PALADIN', ORDER['PALADIN:holy'][:5]) + gearquest('PALADIN', 'retribution', 'retribution'))[3]
        self.assertEqual((c.gear.spec, fits(c)), ('retribution', None))

    def test_gear_and_milestones_while_unclear(self):
        def run(cls, level, talents):
            ids = OPT[cls].split() if cls in OPT else ['arms', 'fury', 'protection']; low = cls.lower()
            rows = ','.join('{%d,"Head",1,60,1,"%s","Alliance",%d}' % (9000 + i, s, 50 + i) for i, s in enumerate(ids))
            facts = ','.join('[%d]={name="Hat of %s",sourceType="vendor",instructions="Sold in Stormwind",zone="Stormwind City",npc="X",reqLevel=1}'
                             % (9000 + i, s) for i, s in enumerate(ids))
            c = m.coach(cls, level, points(cls, talents) + '; GearQuest = { Data = { %sPicks = { %s }, %sItemFacts = { %s } }, Spec = {'
                        ' GetDisplaySpec = function() return "%s" end, GetDefaultSpec = function() return "%s" end,'
                        ' GetOptions = function() return { %s } end } }' % (low, rows, low, facts, ids[0], ids[0], ','.join('{id="%s"}' % s for s in ids)))[3]
            self.assertIsNone(c.lastError)
            return c, {f.text: f.fix for f in c.findings.values()}
        c, tips = run('PALADIN', 15, ORDER['PALADIN:holy'][:5])
        self.assertEqual((c.gear.status, c.gear.spec, c.gear.slots[1].best.name), ('ok', 'holy', 'Hat of holy'))
        self.assertEqual(tips['Gear is scored for Holy until Coach can tell your spec'], 'Type /coach spec followed by one of: holy, protection')
        c, tips = run('PALADIN', 10, [])
        self.assertEqual(tips["Gear is scored for the default spec 'holy'"], 'Type /coach spec followed by one of: retribution, holy, protection, shockadin')
        c, tips = run('PALADIN', 23, ORDER['PALADIN:protection'][:13])
        self.assertEqual(c.gear.slots[1].best.name, 'Hat of protection')
        self.assertFalse([t for t in tips if 'scored for' in t])
        c, tips = run('DRUID', 30, ORDER['DRUID:feral'][:20])
        self.assertEqual(tips['Gear is scored for a Feral cat'], 'Bear and cat use the same talents. If you tank as a bear, type /coach spec bear')
        missing = lambda c: ' '.join(f.text for f in c.findings.values() if 'class skills not learned' in f.text)
        self.assertNotIn('Slam', missing(run('WARRIOR', 20, [])[0]))   # only some warrior specs need it

    def test_spec_command_says_it_cannot_tell(self):
        _, g, ns, c = m.coach('PALADIN', 15, points('PALADIN', ORDER['PALADIN:holy'][:5]))
        g.SlashCmdList.FOREVERCOACH('spec auto')
        self.assertIn("Coach can't tell your spec yet; gear is scored for Holy. Type /coach spec followed by one of: holy, protection", m.last_chat(g))

    def test_unapplied_change_keeps_the_last_reading(self):
        lua, _, ns, c = m.coach('PALADIN', 28, points('PALADIN', ORDER['PALADIN:holy'][:18]))
        lua.execute('STAGED = true')
        for _ in range(3): ns.Refresh(ns, 'test')
        self.assertEqual((c.gear.spec, c.gear.specSource, c.talentPlan), ('holy', 'talents', None))

    def test_bear(self):
        druid = points('DRUID', ORDER['DRUID:bear'][:20])
        c = m.coach('DRUID', 30, druid + gearquest('DRUID', 'feral'))[3]
        self.assertEqual((c.gear.spec, c.gear.specSource), ('feral', 'talents'))
        c = m.coach('DRUID', 30, druid + gearquest('DRUID', 'bear', 'bear'))[3]
        self.assertEqual((c.gear.spec, c.gear.specSource), ('bear', 'gearquest'))
        text = m.window(m.coach('DRUID', 10, points('DRUID', []) + gearquest('DRUID', 'feral'))[2])
        self.assertIn(ASK + 'balance, feral, bear, restoration', text)

if __name__ == '__main__': unittest.main()
