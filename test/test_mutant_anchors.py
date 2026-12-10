"""Every mutant's anchor text occurs exactly once in its file at this tree.

  python -I -B test/test_mutant_anchors.py

The mutant tools stop (or refuse a mutant) when an anchor matches zero or
several times, and not every tool runs in CI, so a refactor can silently leave
a whole mutant pack unable to run. This reads each tool's own mutant list and
checks the anchors only; it runs no mutant and needs no Go or Lua.
"""
import glob
import importlib.util
import json
import os
import re
import unittest

ROOT = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))


def load(rel):
    spec = importlib.util.spec_from_file_location("mutant_tool_" + os.path.basename(rel)[:-3], os.path.join(ROOT, rel))
    assert spec and spec.loader, rel
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


# Each tool's list as that tool reads it: (mutant, file from the repo root,
# anchor, 1 for "exactly once", else the tool's replace count, which only
# needs the anchor present).
def raid_result():
    for name, file, edits, *_ in load("tools/raid_result_mutants.py").MUTANTS:
        for old, _ in edits:
            yield name, "desktop/" + file, old, 1


def raid_admission():
    for name, file, old, *_ in load("tools/raid_admission_mutants.py").MUTANTS:
        yield name, "desktop/" + file, old, 1


def ahp_local_future():
    # The tool mutates this one file (fixed in its main()).
    for name, old, *_ in load("tools/ahp_local_future_mutants.py").MUTANTS:
        yield name, "desktop/ahprofit_prices.go", old, 1


def restore():
    tool = load("tools/restore_mutants.py")
    for name, file, old, _, _, *count in tool.MUTANTS:
        yield name, "desktop/" + file, old, count[0] if count else 1
    # The tool also needs each UI anchor once in the Go-rendered page; that
    # page embeds native_shell.js, so the source file is the part checked here.
    for name, old, *_ in tool.UI_MUTANTS:
        yield name, "desktop/native_shell.js", old, 1


def gear():
    for name, path, old, _ in load("test/gear_mutants.py").MUTANTS:
        yield name, path, old, 1


def raidtest():
    for path in sorted(glob.glob(os.path.join(ROOT, "test", "raid", "*", "mutants.json"))):
        module = os.path.basename(os.path.dirname(path))
        with open(path, encoding="utf-8") as f:
            mutants = json.load(f)
        for i, m in enumerate(mutants, 1):
            yield "%s #%d (%s)" % (module, i, m.get("killed_by")), m["file"], m["old"], 1


TOOLS = {
    "tools/raid_result_mutants.py": raid_result,
    "tools/raid_admission_mutants.py": raid_admission,
    "tools/ahp_local_future_mutants.py": ahp_local_future,
    "tools/restore_mutants.py": restore,
    "test/gear_mutants.py": gear,
    "tools/raidtest.py": raidtest,
}


def stale(rows):
    """The rows whose anchor count is not what the tool requires, with the count."""
    texts, out = {}, []
    for name, file, old, want in rows:
        if file not in texts:
            with open(os.path.join(ROOT, file), encoding="utf-8") as f:
                texts[file] = f.read()
        got = texts[file].count(old)
        if not old or (got != 1 if want == 1 else got == 0):
            out.append("%s: %s matches %d times (want %s): %r" % (name, file, got, "1" if want == 1 else "1 or more", old[:100]))
    return out


def workflow_paths(rel):
    """The on.pull_request.paths list of a workflow file (plain block list)."""
    paths, inside = [], False
    with open(os.path.join(ROOT, rel), encoding="utf-8") as f:
        for line in f:
            if line.strip() == "paths:":
                inside = True
                continue
            if inside:
                item = line.strip()
                if not item.startswith("- "):
                    break
                paths.append(item[2:].strip().strip("'\""))
    return paths


def path_filter_matches(pattern, path):
    """GitHub path-filter glob: ** crosses directories, * does not."""
    rx = "".join(".*" if part == "**" else "[^/]*" if part == "*" else re.escape(part)
                 for part in re.split(r"(\*\*|\*)", pattern))
    return re.fullmatch(rx, path) is not None


class MutantAnchorTests(unittest.TestCase):
    def test_every_mutant_tool_is_covered(self):
        found = {os.path.relpath(p, ROOT).replace(os.sep, "/") for pattern in ("tools/*_mutants.py", "test/*_mutants.py")
                 for p in glob.glob(os.path.join(ROOT, pattern))}
        self.assertEqual(found - set(TOOLS), set(), "a mutant tool this test does not read")

    def test_anchors_match_as_each_tool_requires(self):
        for tool, rows in TOOLS.items():
            with self.subTest(tool=tool):
                rows = list(rows())
                self.assertTrue(rows, "no mutants read")
                bad = stale(rows)
                self.assertEqual(bad, [], "\n" + "\n".join(bad))


    def test_raid_result_workflow_covers_every_target(self):
        paths = workflow_paths(".github/workflows/raid-result-mutants.yml")
        self.assertIn("tools/raid_result_mutants.py", paths)
        targets = sorted({file for _, file, _, _ in raid_result()})
        missed = [t for t in targets if not any(path_filter_matches(p, t) for p in paths)]
        self.assertEqual(missed, [], "raid_result_mutants.py targets outside the workflow's paths filter")

if __name__ == "__main__":
    unittest.main(verbosity=2)
