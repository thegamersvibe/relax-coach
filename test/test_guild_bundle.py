"""Contract for the combined guild download; never include player saves."""
from pathlib import Path
import hashlib,json,re,shutil,subprocess,sys,tempfile,unittest,zipfile
ROOT=Path(__file__).resolve().parents[1]

class GuildBuilderExeTests(unittest.TestCase):
    """Exercise the real CLI with bounded fixtures, not production executables."""
    def setUp(self):
        temporary=tempfile.TemporaryDirectory(prefix='guild-bundle-')
        self.addCleanup(temporary.cleanup)
        self.root=Path(temporary.name)
        fixtures={
            'addon/ForeverCoach/ForeverCoach.toc':'## Title: Relax Coach\n## Version: 1.4.0\n',
            'addon/Journey/Journey.toc':'## Title: Relax Journey\n',
            'content/Journey-Content/guide.html':'<html>Synthetic guide fixture</html>\n',
            'README.md':'Synthetic guild packaging fixture\n',
            'LICENSE':'Synthetic license fixture\n',
            'scripts/Install-RelaxCoach.ps1':'# Synthetic installer fixture\n',
            'scripts/Restore-RelaxCoach.ps1':'# Synthetic restore fixture\n',
        }
        for name,text in fixtures.items():
            path=self.root/name;path.parent.mkdir(parents=True,exist_ok=True);path.write_text(text)
        shutil.copy2(ROOT/'scripts/build_guild_bundle.py',self.root/'scripts/build_guild_bundle.py')
        (self.root/'desktop').mkdir()
        shutil.copy2(ROOT/'desktop/addon_update.go',self.root/'desktop/addon_update.go')
        self.payload=b'MZsynthetic packaging fixture; not a runnable Windows EXE\n'
        self.exe=self.root/'candidate/Coach.exe'
        self.exe.parent.mkdir();self.exe.write_bytes(self.payload)
        self.standalone=self.root/'dist/RelaxCoach.exe'
        self.standalone.parent.mkdir()

    def run_builder(self,exe,version='1.4.0'):
        return subprocess.run([sys.executable,str(self.root/'scripts/build_guild_bundle.py'),'--exe',str(exe),'--version',version],cwd=self.root,capture_output=True,text=True)

    def assert_matching_assets(self,exe):
        result=self.run_builder(exe)
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        self.assertEqual(self.standalone.read_bytes(),self.payload)
        archive=self.root/'dist/RelaxCoach-Guild-1.4.0.zip'
        with zipfile.ZipFile(archive) as z:
            self.assertEqual(z.read('RelaxCoach.exe'),self.payload)
            row=next(r for r in json.loads(z.read('manifest.json'))['files'] if r['path']=='RelaxCoach.exe')
            self.assertEqual(row,{'path':'RelaxCoach.exe','sha256':hashlib.sha256(self.payload).hexdigest(),'bytes':len(self.payload)})
        sums={name:sha for sha,name in (line.split('  ',1) for line in (self.root/'dist/SHA256SUMS.txt').read_text().splitlines())}
        self.assertEqual(sums,{
            'RelaxCoach.exe':hashlib.sha256(self.payload).hexdigest(),
            archive.name:hashlib.sha256(archive.read_bytes()).hexdigest(),
        })

    def test_optional_private_forever_baseline(self):
        with tempfile.TemporaryDirectory(prefix='private-baseline-') as directory:
            baseline=Path(directory)/'snapshot.json'
            data=(ROOT/'desktop/internal/raid/cfg/testdata/baseline-forever-synthetic.json').read_bytes()
            baseline.write_bytes(data)
            args=[sys.executable,str(self.root/'scripts/build_guild_bundle.py'),'--exe',str(self.exe),'--version','1.4.0','--forever-baseline',str(baseline)]
            completed=subprocess.run(args,cwd=self.root,capture_output=True,text=True)
            self.assertEqual(completed.returncode,0,completed.stdout+completed.stderr)
            name='rules/raid/baseline-forever.json'
            with zipfile.ZipFile(self.root/'dist/RelaxCoach-Guild-1.4.0.zip') as z:
                self.assertEqual(z.read(name),data)
                row=next(r for r in json.loads(z.read('manifest.json'))['files'] if r['path']==name)
                self.assertEqual(row,{'path':name,'sha256':hashlib.sha256(data).hexdigest(),'bytes':len(data)})
            self.assertFalse((self.root/name).exists())
            # An ordinary rebuild must not retain an earlier private payload.
            completed=self.run_builder(self.exe)
            self.assertEqual(completed.returncode,0,completed.stderr)
            with zipfile.ZipFile(self.root/'dist/RelaxCoach-Guild-1.4.0.zip') as z:
                self.assertNotIn(name,z.namelist())
            local=self.root/'local.json';local.write_bytes(data)
            for bad in (local,baseline.parent/'missing.json'):
                completed=subprocess.run(args[:-1]+[str(bad)],cwd=self.root,capture_output=True,text=True)
                self.assertNotEqual(completed.returncode,0)

    def test_current_release_excludes_leftover_coach_only_asset(self):
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.4.2\n')
        legacy=self.root/'dist/public/RelaxCoach-1.4.2.zip'
        legacy.parent.mkdir();legacy.write_bytes(b'leftover legacy asset')
        result=self.run_builder(self.exe,'1.4.2')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        sums={line.split('  ',1)[1] for line in (self.root/'dist/SHA256SUMS.txt').read_text().splitlines()}
        self.assertEqual(sums,{'RelaxCoach.exe','RelaxCoach-Guild-1.4.2.zip'})
        self.assertEqual(legacy.read_bytes(),b'leftover legacy asset')

    def test_fun_mode_media_is_packaged_with_complete_hash_inventory(self):
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.4.3\nReactions.lua\n')
        expected={'Reactions.lua':b'-- synthetic reaction module\n','Media/Reactions/level_up.tga':b'synthetic artwork fixture'}
        expected.update({'Media/Reactions/'+name+'.mp3':b'ID3synthetic audio '+name.encode() for name in ('level_up','bags_1','bags_2','death','campfire')})
        for name,data in expected.items():
            p=self.root/'addon/ForeverCoach'/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes(data)
        result=self.run_builder(self.exe,'1.4.3')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-Guild-1.4.3.zip') as z:
            manifest=json.loads(z.read('manifest.json'))
            self.assertEqual(manifest['version'],'1.4.3')
            rows={r['path']:r for r in manifest['files']}
            self.assertEqual(set(rows),set(z.namelist())-{'manifest.json'})
            for name,data in expected.items():
                path='Interface/AddOns/ForeverCoach/'+name
                self.assertEqual(z.read(path),data)
                self.assertEqual(rows[path],{'path':path,'sha256':hashlib.sha256(data).hexdigest(),'bytes':len(data)})

    def test_unlisted_audio_and_old_version_audio_are_rejected(self):
        for relative in ('ForeverCoach/Media/Reactions/other.mp3','ForeverCoach/Media/Reactions/LEVEL_UP.mp3','ForeverCoach/level_up.mp3','Journey/Media/Reactions/level_up.mp3'):
            with self.subTest(path=relative):
                (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.4.3\n')
                p=self.root/'addon'/relative;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes(b'ID3synthetic audio')
                result=self.run_builder(self.exe,'1.4.3')
                self.assertNotEqual(result.returncode,0)
                self.assertIn('Unexpected addon file:',result.stderr)
                self.assertFalse(self.standalone.exists())
                self.assertFalse((self.root/'dist/guild-package').exists())
                p.unlink()
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.4.2\n')
        p=self.root/'addon/ForeverCoach/Media/Reactions/level_up.mp3';p.write_bytes(b'ID3synthetic audio')
        result=self.run_builder(self.exe,'1.4.2')
        self.assertNotEqual(result.returncode,0)
        self.assertIn('Unexpected addon file:',result.stderr)
        self.assertFalse(self.standalone.exists())

    def test_campfire_songs_replace_the_single_song_from_1_5_6(self):
        self.add_planner()
        base={'Reactions.lua':b'-- synthetic reaction module\n','Media/Reactions/level_up.tga':b'synthetic artwork fixture'}
        base.update({'Media/Reactions/'+name+'.mp3':b'ID3synthetic audio '+name.encode() for name in ('level_up','bags_1','bags_2','death','campfire_1','campfire_2')})
        for name,data in base.items():
            p=self.root/'addon/ForeverCoach'/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes(data)
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.5.6\nReactions.lua\n')
        result=self.run_builder(self.exe,'1.5.6')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-Bundle-1.5.6.zip') as z:
            names=set(z.namelist())
            rows={r['path']:r for r in json.loads(z.read('manifest.json'))['files']}
        for song in ('campfire_1','campfire_2'):
            path='Interface/AddOns/ForeverCoach/Media/Reactions/'+song+'.mp3'
            self.assertIn(path,names); self.assertIn(path,rows)
        self.assertNotIn('Interface/AddOns/ForeverCoach/Media/Reactions/campfire.mp3',names)
        # the old single song is refused from 1.5.6, and the new songs before it
        old=self.root/'addon/ForeverCoach/Media/Reactions/campfire.mp3';old.write_bytes(b'ID3synthetic audio campfire')
        result=self.run_builder(self.exe,'1.5.6')
        self.assertNotEqual(result.returncode,0); self.assertIn('Unexpected addon file:',result.stderr)
        old.unlink()
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.5.5\nReactions.lua\n')
        result=self.run_builder(self.exe,'1.5.5')
        self.assertNotEqual(result.returncode,0); self.assertIn('Unexpected addon file:',result.stderr)

    def flight_fixture(self, version, flight=True):
        self.add_planner()
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: '+version+'\nReactions.lua\n')
        base={'Reactions.lua':b'-- synthetic reaction module\n','Media/Reactions/level_up.tga':b'synthetic artwork'}
        clips=['level_up','bags_1','bags_2','death','campfire_1','campfire_2']
        if flight: clips.append('flight')
        base.update({'Media/Reactions/'+name+'.mp3':b'ID3synthetic audio '+name.encode() for name in clips})
        for name,data in base.items():
            p=self.root/'addon/ForeverCoach'/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_bytes(data)
        return base

    def test_flight_audio_new_version_has_complete_hash_inventory(self):
        base=self.flight_fixture('1.7.0')
        result=self.run_builder(self.exe,'1.7.0')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-Bundle-1.7.0.zip') as z:
            rows={r['path']:r for r in json.loads(z.read('manifest.json'))['files']}
            self.assertEqual(set(rows),set(z.namelist())-{'manifest.json'})
            for name,data in base.items():
                path='Interface/AddOns/ForeverCoach/'+name
                self.assertEqual(z.read(path),data)
                self.assertEqual(rows[path],{'path':path,'sha256':hashlib.sha256(data).hexdigest(),'bytes':len(data)})

    def test_flight_audio_is_required_as_a_regular_file_from_170(self):
        self.flight_fixture('1.7.0',flight=False)
        flight=self.root/'addon/ForeverCoach/Media/Reactions/flight.mp3'
        for directory in (False,True):
            with self.subTest(directory=directory):
                if directory: flight.mkdir()
                result=self.run_builder(self.exe,'1.7.0')
                self.assertNotEqual(result.returncode,0)
                self.assertIn('Missing reaction audio:',result.stderr)
                self.assertFalse(self.standalone.exists())
                self.assertFalse((self.root/'dist/guild-package').exists())

    def test_flight_audio_is_refused_in_older_versions(self):
        self.flight_fixture('1.6.1')
        result=self.run_builder(self.exe,'1.6.1')
        self.assertNotEqual(result.returncode,0)
        self.assertIn('Unexpected addon file:',result.stderr)
        self.assertFalse(self.standalone.exists())
        (self.root/'addon/ForeverCoach/Media/Reactions/flight.mp3').unlink()
        result=self.run_builder(self.exe,'1.6.1')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)

    def test_flight_audio_does_not_authorize_other_media(self):
        self.flight_fixture('1.7.0')
        for name in ('FLIGHT.mp3','flight.ogg','other.mp3'):
            with self.subTest(name=name):
                p=self.root/'addon/ForeverCoach/Media/Reactions'/name;p.write_bytes(b'synthetic audio')
                result=self.run_builder(self.exe,'1.7.0')
                self.assertNotEqual(result.returncode,0)
                self.assertIn('Unexpected addon file:',result.stderr)
                self.assertFalse(self.standalone.exists())
                p.unlink()

    def add_planner(self,title='Relax Quest Planner',version='0.2.0'):
        files={'addon/RelaxQuestPlanner/RelaxQuestPlanner.toc':'## Title: '+title+'\r\n## Version: '+version+'\r\nInit.lua\r\n',
               'addon/RelaxQuestPlanner/Init.lua':'-- synthetic planner\n','addon/RelaxQuestPlanner/Media/relax-icon.tga':'tga'}
        for name,text in files.items():
            p=self.root/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_text(text,newline='')
        return files

    def test_quest_review_files_follow_toc_into_existing_bundle_manifest(self):
        self.flight_fixture('1.7.0')
        planner=ROOT/'addon/RelaxQuestPlanner'
        shutil.copytree(planner,self.root/'addon/RelaxQuestPlanner',dirs_exist_ok=True)
        result=self.run_builder(self.exe,'1.7.0')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        names=[line.strip().replace('\\\\','/') for line in (planner/'RelaxQuestPlanner.toc').read_text().splitlines() if line.endswith('.lua')]
        expected={'Core/CleanupData.lua','Core/CleanupSnapshot.lua','Core/CleanupUses.lua','Core/Cleanup.lua','UI/Cleanup.lua'}
        self.assertEqual(set(names)&expected,expected)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-Bundle-1.7.0.zip') as z:
            manifest=json.loads(z.read('manifest.json'))
            rows={r['path']:r for r in manifest['files']}
            for name in names:
                path='Interface/AddOns/RelaxQuestPlanner/'+name
                data=(planner/name).read_bytes()
                self.assertEqual(z.read(path),data)
                self.assertEqual(rows[path]['sha256'],hashlib.sha256(data).hexdigest())
            self.assertFalse(any('KeepOrToss' in name or 'cleanup_' in name for name in z.namelist()))

    def test_150_bundle_packs_planner_under_new_asset_name(self):
        files=self.add_planner()
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.5.0\n')
        result=self.run_builder(self.exe,'1.5.0')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        self.assertFalse((self.root/'dist/RelaxCoach-Guild-1.5.0.zip').exists())
        archive=self.root/'dist/RelaxCoach-Bundle-1.5.0.zip'
        with zipfile.ZipFile(archive) as z:
            manifest=json.loads(z.read('manifest.json'))
            self.assertEqual(manifest['plannerVersion'],'0.2.0')
            rows={r['path'] for r in manifest['files']}
            self.assertEqual(rows,set(z.namelist())-{'manifest.json'})
            for name,text in files.items():
                path='Interface/AddOns/'+name[len('addon/'):]
                self.assertEqual(z.read(path),text.encode())
        sums={line.split('  ',1)[1] for line in (self.root/'dist/SHA256SUMS.txt').read_text().splitlines()}
        self.assertEqual(sums,{'RelaxCoach.exe','RelaxCoach-Bundle-1.5.0.zip'})

    def raid_fixture(self,version='1.8.0'):
        self.flight_fixture(version)
        shutil.copytree(ROOT/'addon/RelaxRaid',self.root/'addon/RelaxRaid')
        return self.root/'addon/RelaxRaid/RelaxRaid.toc'

    def test_180_bundle_packs_real_raid_under_new_asset_name(self):
        toc=self.raid_fixture()
        match=re.search(r'^## Version: (\S+)',toc.read_text(),re.M)
        assert match is not None,'real RelaxRaid TOC Version missing'
        version=match.group(1)
        result=self.run_builder(self.exe,'1.8.0')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        archive=self.root/'dist/RelaxCoach-RaidBundle-1.8.0.zip'
        self.assertTrue(archive.is_file(),result.stdout)
        self.assertFalse((self.root/'dist/RelaxCoach-Bundle-1.8.0.zip').exists())
        with zipfile.ZipFile(archive) as z:
            manifest=json.loads(z.read('manifest.json'))
            self.assertEqual(manifest['raidVersion'],version)
            rows={r['path']:r for r in manifest['files']}
            self.assertEqual(set(rows),set(z.namelist())-{'manifest.json'})
            for source in (ROOT/'addon/RelaxRaid').rglob('*'):
                if not source.is_file():continue
                path='Interface/AddOns/RelaxRaid/'+source.relative_to(ROOT/'addon/RelaxRaid').as_posix()
                data=source.read_bytes()
                self.assertEqual(z.read(path),data)
                self.assertEqual(rows[path],{'path':path,'sha256':hashlib.sha256(data).hexdigest(),'bytes':len(data)})
        sums={name:sha for sha,name in (line.split('  ',1) for line in (self.root/'dist/SHA256SUMS.txt').read_text().splitlines())}
        self.assertEqual(sums,{archive.name:hashlib.sha256(archive.read_bytes()).hexdigest(),
                               'RelaxCoach.exe':hashlib.sha256(self.payload).hexdigest()})

    def test_below_raid_floor_keeps_old_name_and_excludes_raid(self):
        self.raid_fixture('1.7.10')
        result=self.run_builder(self.exe,'1.7.10')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-Bundle-1.7.10.zip') as z:
            self.assertFalse(any(n.startswith('Interface/AddOns/RelaxRaid/') for n in z.namelist()))
            self.assertNotIn('raidVersion',json.loads(z.read('manifest.json')))
        self.assertFalse((self.root/'dist/RelaxCoach-RaidBundle-1.7.10.zip').exists())

    def assert_builder_refuses_without_writes(self,message,version='1.8.0'):
        dist=self.root/'dist'
        before={p.relative_to(dist).as_posix():p.read_bytes() for p in dist.rglob('*') if p.is_file()}
        result=self.run_builder(self.exe,version)
        self.assertNotEqual(result.returncode,0,result.stdout)
        self.assertIn(message,result.stderr)
        self.assertEqual({p.relative_to(dist).as_posix():p.read_bytes() for p in dist.rglob('*') if p.is_file()},before)
        self.assertFalse((dist/'guild-package').exists())

    def test_raid_floor_is_read_from_the_app(self):
        self.raid_fixture('1.9.0')
        source=self.root/'desktop/addon_update.go'
        source.write_text(source.read_text().replace('const addonRaidMinimumVersion = "1.8.0"','const addonRaidMinimumVersion = "1.9.0"'))
        result=self.run_builder(self.exe,'1.9.0')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        self.assertTrue((self.root/'dist/RelaxCoach-RaidBundle-1.9.0.zip').is_file())
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.8.0\n')
        result=self.run_builder(self.exe,'1.8.0')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-Bundle-1.8.0.zip') as z:
            self.assertFalse(any(n.startswith('Interface/AddOns/RelaxRaid/') for n in z.namelist()))

    def test_unparseable_raid_floor_is_refused_before_any_output(self):
        source=self.root/'desktop/addon_update.go'
        for text in (None,'// const addonRaidMinimumVersion = "1.8.0"\n',
                     'const addonRaidMinimumVersion = "soon"\n',
                     'const addonRaidMinimumVersion = "1.8.0"\n'*2):
            with self.subTest(source=text):
                if text is None:source.unlink()
                else:source.write_text(text)
                self.assert_builder_refuses_without_writes('Cannot parse addonRaidMinimumVersion',version='1.4.0')

    def test_raid_bundle_refuses_stale_legacy_asset_before_any_output(self):
        self.raid_fixture()
        (self.root/'dist/RelaxCoach-Bundle-1.8.0.zip').write_bytes(b'stale old-name archive')
        self.assert_builder_refuses_without_writes('Refusing stale legacy bundle')

    def test_raid_title_is_exact_and_has_no_colour_codes(self):
        toc=self.raid_fixture()
        original=toc.read_text()
        for title in ('|cffffffffRelax Raid|r','Relax Raid Extra'):
            with self.subTest(title=title):
                toc.write_text(original.replace('Title: Relax Raid','Title: '+title))
                self.assert_builder_refuses_without_writes('Relax Raid TOC identity/version/SavedVariables')

    def test_raid_requires_both_saved_variables(self):
        toc=self.raid_fixture()
        original=toc.read_text()
        for key in ('SavedVariables','SavedVariablesPerCharacter'):
            with self.subTest(key=key):
                toc.write_text(re.sub(r'^## '+key+r':.*$', '## '+key+': OtherDB',original,flags=re.M))
                self.assert_builder_refuses_without_writes('Relax Raid TOC identity/version/SavedVariables')

    def test_raid_refuses_second_toc(self):
        self.raid_fixture()
        for name in ('RelaxRaid_Vanilla.toc','nested/other.TOC'):
            with self.subTest(name=name):
                p=self.root/'addon/RelaxRaid'/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_text('## Title: Other\n')
                self.assert_builder_refuses_without_writes('Extra addon TOC rejected')
                p.unlink()

    def test_raid_refuses_disallowed_file_types(self):
        self.raid_fixture()
        p=self.root/'addon/RelaxRaid/icon.tga';p.write_bytes(b'synthetic artwork')
        self.assert_builder_refuses_without_writes('Unexpected Relax Raid file')

    def test_raid_refuses_missing_load_file(self):
        self.raid_fixture()
        (self.root/'addon/RelaxRaid/Log.lua').unlink()
        self.assert_builder_refuses_without_writes('missing Relax Raid TOC load file: Log.lua')

    def test_raid_refuses_required_dependency_keys(self):
        toc=self.raid_fixture()
        original=toc.read_text()
        for key in ('Dependencies','RequiredDeps','RequiredDependencies','Deps','Required-Dependencies','Required-Deps'):
            with self.subTest(key=key):
                toc.write_text(original+'\n## '+key+': Journey\n')
                self.assert_builder_refuses_without_writes('Relax Raid TOC: it must not require other addons')

    def test_raid_refuses_duplicate_metadata_and_empty_runtime(self):
        toc=self.raid_fixture()
        original=toc.read_text()
        for text,message in ((original+'\n## title: Relax Raid\n','duplicate addon TOC metadata'),
                             ('\n'.join(l for l in original.splitlines() if l.startswith('#')),'incomplete Relax Raid runtime')):
            with self.subTest(message=message):
                toc.write_text(text)
                self.assert_builder_refuses_without_writes(message)

    def test_raid_toc_size_limit_matches_the_app(self):
        toc=self.raid_fixture()
        original=toc.read_bytes()
        # addonReadSmallFile permits exactly 64 KiB, never one byte more.
        boundary=original+b'\n#'+b'x'*((64<<10)-len(original)-2)
        toc.write_bytes(boundary+b'x')
        self.assert_builder_refuses_without_writes('Relax Raid TOC is not a small regular file')
        toc.write_bytes(boundary)
        result=self.run_builder(self.exe,'1.8.0')
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-RaidBundle-1.8.0.zip') as z:
            self.assertEqual(z.read('Interface/AddOns/RelaxRaid/RelaxRaid.toc'),boundary)

    def test_raid_refuses_unsafe_load_names_even_when_present(self):
        toc=self.raid_fixture()
        original=toc.read_text()
        for name in ('CON.lua','bad|name.lua','nonascii-\u00e9.lua','nested./Load.lua'):
            with self.subTest(name=name):
                p=self.root/'addon/RelaxRaid'/name;p.parent.mkdir(parents=True,exist_ok=True);p.write_text('-- synthetic load\n')
                toc.write_text(original+'\n'+name+'\n')
                self.assert_builder_refuses_without_writes('Unsafe Relax Raid path')
                p.unlink()

    def test_raid_refuses_case_colliding_files_and_ancestors(self):
        self.raid_fixture()
        for names in (('Core.lua','CORE.lua'),('Lib/A.lua','lib/B.lua')):
            with self.subTest(names=names):
                added=[]
                for name in names:
                    p=self.root/'addon/RelaxRaid'/name
                    if not p.exists():
                        p.parent.mkdir(parents=True,exist_ok=True);p.write_text('-- synthetic\n');added.append(p)
                self.assert_builder_refuses_without_writes('Case-colliding Relax Raid path')
                for p in added:p.unlink()

    def test_planner_identity_is_checked(self):
        self.add_planner(title='Something Else')
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.5.0\n')
        result=self.run_builder(self.exe,'1.5.0')
        self.assertNotEqual(result.returncode,0)
        self.assertIn('Unexpected addon identity',result.stderr)
        self.assertFalse(self.standalone.exists())

    def test_extra_planner_toc_is_rejected(self):
        self.add_planner()
        (self.root/'addon/RelaxQuestPlanner/RelaxQuestPlanner_Vanilla.toc').write_text('## Title: Relax Quest Planner\n')
        (self.root/'addon/ForeverCoach/ForeverCoach.toc').write_text('## Title: Relax Coach\n## Version: 1.5.0\n')
        result=self.run_builder(self.exe,'1.5.0')
        self.assertNotEqual(result.returncode,0)
        self.assertIn('Extra addon TOC rejected',result.stderr)

    def test_pre_150_guild_never_packs_planner(self):
        self.add_planner()
        result=self.run_builder(self.exe)
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-Guild-1.4.0.zip') as z:
            self.assertFalse(any('RelaxQuestPlanner' in n for n in z.namelist()))
            self.assertNotIn('plannerVersion',json.loads(z.read('manifest.json')))

    def test_manifest_declares_current_journey_and_guides(self):
        result=self.run_builder(self.exe)
        self.assertEqual(result.returncode,0,result.stdout+result.stderr)
        with zipfile.ZipFile(self.root/'dist/RelaxCoach-Guild-1.4.0.zip') as z:
            manifest=json.loads(z.read('manifest.json'))
            self.assertEqual(manifest['journeyVersion'],'4.00.04')
            self.assertEqual(manifest['contentVersion'],'4.00.12')

    def test_alternate_exe_replaces_missing_or_stale_standalone(self):
        for state in ('missing','stale'):
            with self.subTest(standalone=state):
                if state=='stale':self.standalone.write_bytes(b'MZstale synthetic fixture\n')
                self.assert_matching_assets(self.exe)
                self.assertEqual(self.exe.read_bytes(),self.payload)

    def test_previous_package_exe_survives_package_cleanup(self):
        previous=self.root/'dist/guild-package/RelaxCoach.exe'
        previous.parent.mkdir();previous.write_bytes(self.payload)
        self.standalone.write_bytes(b'MZstale synthetic fixture\n')
        self.assert_matching_assets(previous)
        self.assertEqual(previous.read_bytes(),self.payload)

    def test_canonical_exe_does_not_copy_onto_itself(self):
        self.standalone.write_bytes(self.payload)
        self.assert_matching_assets(self.standalone)

    def test_hardlinked_exe_does_not_copy_onto_itself(self):
        self.standalone.hardlink_to(self.exe)
        self.assert_matching_assets(self.exe)

    def test_symlink_exe_is_rejected_before_standalone_changes(self):
        self.standalone.write_bytes(b'MZstale synthetic fixture\n')
        link=self.root/'linked.exe';link.symlink_to(self.exe)
        parent=self.root/'linked-directory';parent.symlink_to(self.exe.parent,target_is_directory=True)
        for exe in (link,parent/self.exe.name):
            with self.subTest(exe=exe):
                result=self.run_builder(exe)
                self.assertNotEqual(result.returncode,0)
                self.assertIn('Symlink input rejected: RelaxCoach.exe',result.stderr)
                self.assertEqual(self.standalone.read_bytes(),b'MZstale synthetic fixture\n')
                self.assertFalse((self.root/'dist/guild-package').exists())

class GuildInstallerScriptTests(unittest.TestCase):
    """Static contract only: PowerShell/Windows execution is a separate gate."""
    def test_optional_baseline_installer_exact_slot(self):
        script=(ROOT/'scripts/Install-RelaxCoach.ps1').read_text()
        match=re.search(r"\$rel -notmatch '([^']+)'",script)
        assert match is not None
        pattern=re.compile(match.group(1),re.I)
        self.assertIsNotNone(pattern.search('rules/raid/baseline-forever.json'))
        for name in ('rules/raid/scoring.json','rules/raid/baseline-forever.json.exe','rules/other.json'):
            self.assertIsNone(pattern.search(name))
        self.assertIn("$seen.ContainsKey('rules/raid/baseline-forever.json')",script)
        self.assertIn("target=(Join-Path $AppRoot 'rules\\raid\\baseline-forever.json')",script)
        self.assertIn("elseif($rel -eq 'rules/raid/baseline-forever.json')",script)

    def test_installer_allowlist_accepts_only_the_raid_root(self):
        script=(ROOT/'scripts/Install-RelaxCoach.ps1').read_text()
        match=re.search(r"\$rel -notmatch '([^']+)'",script)
        assert match is not None,'installer allowlist missing'
        pattern=re.compile(match.group(1),re.I)  # PowerShell -notmatch ignores case.
        for path in ('Interface/AddOns/RelaxRaid/RelaxRaid.toc','Interface/AddOns/RelaxRaid/sub/Log.lua',
                     'interface/addons/relaxraid/Core.lua'):
            self.assertIsNotNone(pattern.search(path),path)
        for path in ('Interface/AddOns/RelaxRaidExtra/Core.lua','WTF/RelaxRaid.lua','RelaxRaid/Core.lua'):
            self.assertIsNone(pattern.search(path),path)

    def test_installer_raid_slot_and_required_toc_mirror_planner(self):
        script=(ROOT/'scripts/Install-RelaxCoach.ps1').read_text()
        for pattern in (r"\$planner=@.*\nif\(\$planner -and.*\n",r"if\(\$planner\) \{\n.*\n.*\n\}"):
            match=re.search(pattern,script)
            assert match is not None,'planner contract missing'
            raid=match.group(0).replace('planner','raid').replace('RelaxQuestPlanner','RelaxRaid')
            self.assertIn(raid,script)
        self.assertIn('foreach($s in $slots)',script)
        self.assertIn('if($s.existed) { Copy-Item -LiteralPath $s.target -Destination $s.backup -Recurse }',script)
        restore=(ROOT/'scripts/Restore-RelaxCoach.ps1').read_text()
        # Restore is already slot-driven: the newly recorded raid slot takes the
        # same remove/copy/hash-verification path as the planner, without a fork.
        self.assertIn('foreach($slot in $state.slots)',restore)
        self.assertIn('Remove-Item -LiteralPath $slot.target -Recurse -Force',restore)
        self.assertIn('Copy-Item -LiteralPath $slot.backup -Destination $slot.target -Recurse',restore)
        self.assertIn('New target survived rollback:',restore)
        self.assertIn('Rollback verification failed:',restore)

class GuildBundleTests(unittest.TestCase):
    def test_release_inputs_keep_independent_coach_identity_at_144(self):
        toc=(ROOT/'addon/ForeverCoach/ForeverCoach.toc').read_text()
        core=(ROOT/'addon/ForeverCoach/Core.lua').read_text()
        # Coach TOC, Core.lua and the release scripts' default version must agree.
        version=re.search(r'^## Version: (\d+\.\d+\.\d+)\n',toc,re.M).group(1)
        self.assertIn('FC.VERSION = "'+version+'"',core)
        self.assertIn("default='"+version+"'",(ROOT/'scripts/build_guild_bundle.py').read_text())
        self.assertIn('V=${1:-'+version+'}',(ROOT/'scripts/release.sh').read_text())
        self.assertIn('## SavedVariables: ForeverCoachDB\n',toc)
        self.assertNotRegex(toc,r'(?mi)^## (?:Dependencies|RequiredDeps):.*Journey')

    def test_journey_package_metadata_matches_release_without_relabeling_upstream(self):
        toc=(ROOT/'addon/Journey/Journey.toc').read_text()
        self.assertIn('## Version: 4.00.04\n',toc)
        self.assertIn('## X-Relax-Version: 1.4.2\n',toc)
        self.assertIn('## X-Guide-Version: 4.00.12\n',toc)
        self.assertIn('## SavedVariables: Journey_Account\n',toc)
        self.assertIn('## SavedVariablesPerCharacter: Journey_Character\n',toc)

    def test_original_journey_bytes_are_not_git_normalized(self):
        import subprocess
        paths=['addon/Journey/services/Catalog.lua','content/Journey-Content/'+next((ROOT/'content/Journey-Content').glob('*.html')).name]
        result=subprocess.check_output(['git','check-attr','text','--',*paths],cwd=ROOT,text=True)
        self.assertEqual(len(result.splitlines()),len(paths))
        for line in result.splitlines():self.assertTrue(line.endswith(': text: unset'),line)

    def test_combined_archive_preserves_runtime_and_excludes_saves(self):
        version=re.search(r'^## Version: (\S+)',(ROOT/'addon/ForeverCoach/ForeverCoach.toc').read_text(),re.M).group(1)
        bundle=tuple(map(int,version.split('.')))>=(1,5,0)
        match=re.search(r'^const addonRaidMinimumVersion = "([0-9.]+)"$',(ROOT/'desktop/addon_update.go').read_text(),re.M)
        assert match is not None,'app raid floor missing'
        floor=match.group(1)
        raid=tuple(map(int,version.split('.'))) >= tuple(map(int,floor.split('.')))
        folders=('ForeverCoach','Journey','RelaxQuestPlanner') if bundle else ('ForeverCoach','Journey')
        if raid:folders+=('RelaxRaid',)
        path=ROOT/'dist'/(('RelaxCoach-RaidBundle-' if raid else 'RelaxCoach-Bundle-' if bundle else 'RelaxCoach-Guild-')+version+'.zip')
        self.assertTrue(path.is_file(),'combined guild archive is missing')
        with zipfile.ZipFile(path) as z:
            names=z.namelist()
            self.assertEqual(len(names),len(set(names)))
            mandatory={'Interface/AddOns/ForeverCoach/ForeverCoach.toc','Interface/AddOns/Journey/Journey.toc','RelaxCoach.exe','Install-RelaxCoach.ps1','Restore-RelaxCoach.ps1','README.md','LICENSE-Coach','manifest.json'}
            self.assertTrue(mandatory.issubset(names))
            self.assertIn('Interface/Content/Journey-Content/guides.html',names)
            self.assertTrue(any(n.startswith('Interface/Content/Journey-Content/') for n in names))
            # Guide bytes belong only to the guild content root, never an addon
            # or a second archive location (including renamed duplicate files).
            guides={p.name:hashlib.sha256(p.read_bytes()).hexdigest() for p in (ROOT/'content/Journey-Content').glob('*.html')}
            self.assertEqual({n for n in names if hashlib.sha256(z.read(n)).hexdigest() in set(guides.values())},
                             {'Interface/Content/Journey-Content/'+name for name in guides})
            for name in names:
                parts=name.lower().split('/')
                self.assertFalse(set(parts)&{'wtf','private','evidence','backups','.git','__pycache__'},name)
                self.assertNotIn('..',parts)
                self.assertFalse(name.startswith('/') or '\\' in name or ':' in name,name)
            manifest=json.loads(z.read('manifest.json'))
            self.assertEqual(manifest['kind'],'guild-combined')
            self.assertEqual(manifest['version'],version)
            self.assertEqual('plannerVersion' in manifest,bundle)
            self.assertEqual('raidVersion' in manifest,raid)
            if raid:self.assertIn('Interface/AddOns/RelaxRaid/RelaxRaid.toc',names)
            else:self.assertFalse(any(n.startswith('Interface/AddOns/RelaxRaid/') for n in names))
            if bundle:self.assertIn('Interface/AddOns/RelaxQuestPlanner/RelaxQuestPlanner.toc',names)
            else:self.assertFalse(any(n.startswith('Interface/AddOns/RelaxQuestPlanner/') for n in names))
            self.assertEqual(manifest['journeyVersion'],'4.00.04')
            self.assertEqual(manifest['contentVersion'],'4.00.12')
            self.assertEqual({r['path'] for r in manifest['files']},set(names)-{'manifest.json'})
            for row in manifest['files']:
                raw=z.read(row['path'])
                self.assertEqual(hashlib.sha256(raw).hexdigest(),row['sha256'],row['path'])
                self.assertEqual(len(raw),row['bytes'])
            for folder in folders:
                for source in (ROOT/'addon'/folder).rglob('*'):
                    if source.is_file():self.assertEqual(z.read('Interface/AddOns/'+str(source.relative_to(ROOT/'addon')).replace('\\','/')),source.read_bytes())
            for source in (ROOT/'content').rglob('*'):
                if source.is_file():self.assertEqual(z.read('Interface/Content/'+source.relative_to(ROOT/'content').as_posix()),source.read_bytes())
            self.assertEqual(z.read('RelaxCoach.exe'),(ROOT/'dist/RelaxCoach.exe').read_bytes())
            self.assertIn(b'## SavedVariables: Journey_Account',z.read('Interface/AddOns/Journey/Journey.toc'))
            self.assertIn(b'## SavedVariablesPerCharacter: Journey_Character',z.read('Interface/AddOns/Journey/Journey.toc'))
            self.assertIn('guild',z.read('README.md').decode().lower())
            self.assertNotIn('Do not publish it to GitHub',z.read('README.md').decode())
if __name__=='__main__':unittest.main(verbosity=2)
