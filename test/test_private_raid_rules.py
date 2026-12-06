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

if __name__=='__main__':unittest.main()
