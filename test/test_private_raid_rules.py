"""Private baselines must never enter generated embedded rule copies."""
import importlib.util
from pathlib import Path
import tempfile
import unittest
ROOT=Path(__file__).resolve().parents[1]

class PrivateRuleTests(unittest.TestCase):
    def test_generator_excludes_optional_private_snapshot(self):
        spec=importlib.util.spec_from_file_location('gen_rules',ROOT/'scripts/gen_raid_rules.py')
        assert spec is not None and spec.loader is not None
        module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory);source=root/'rules/raid';source.mkdir(parents=True)
            (source/'scoring.json').write_text('{"synthetic":true}')
            (source/'baseline-forever.json').write_text('{"private-sentinel":true}')
            module.generate(root)
            generated=root/'desktop/raidrules/raid_rules'
            self.assertEqual([p.name for p in generated.iterdir()],['scoring.json'])

    def test_generator_excludes_private_era_folder(self):
        spec=importlib.util.spec_from_file_location('gen_rules',ROOT/'scripts/gen_raid_rules.py')
        assert spec is not None and spec.loader is not None
        module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory);source=root/'rules/raid';(source/'eras').mkdir(parents=True)
            (source/'scoring.json').write_text('{"synthetic":true}')
            (source/'eras/index.json').write_text('{"private-sentinel":true}')
            module.generate(root)
            self.assertEqual([p.name for p in (root/'desktop/raidrules/raid_rules').rglob('*')],['scoring.json'])

    def test_private_era_folder_is_ignored_and_absent(self):
        # The folder is only ever filled in the worker's own rules directory.
        self.assertIn('rules/raid/eras/',(ROOT/'.gitignore').read_text().splitlines())
        self.assertFalse((ROOT/'rules/raid/eras').exists())
        self.assertFalse((ROOT/'desktop/raidrules/raid_rules/eras').exists())

if __name__=='__main__':unittest.main()
