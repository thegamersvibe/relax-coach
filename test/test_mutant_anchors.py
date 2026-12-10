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
import tempfile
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


def yaml_lines(text):
    """(indent, content) for each line that is not blank or a whole-line comment."""
    out = []
    for line in text.splitlines():
        content = line.strip()
        if content and not content.startswith("#"):
            lead = line[:len(line) - len(line.lstrip())]
            if "\t" in lead:
                raise ValueError("tab in indentation (YAML forbids it): %r" % line)
            out.append((len(lead), content))
    return out


def yaml_scalar(text):
    """A plain or quoted block-list scalar. A quoted value is taken up to its
    closing quote, so a ' #' inside it stays part of the value; only text after
    the closing quote (or after ' #' in a plain value) is a comment."""
    text = text.strip()
    if text[:1] in ("'", '"'):
        q = text[0]
        end = text.find(q, 1)
        if end < 0:
            raise ValueError("unterminated quoted item: %r" % text)
        if q == '"' and "\\" in text[1:end + 1]:
            # Double-quoted YAML decodes backslash escapes; this reader does
            # not, so it refuses them instead of reading another path.
            raise ValueError("backslash in a double-quoted item: %r" % text)
        rest = text[end + 1:].strip()
        if rest and not rest.startswith("#"):
            raise ValueError("text after a quoted item: %r" % text)
        return text[1:end]
    return re.sub(r"\s+#.*$", "", text).strip()


def yaml_block_key(lines, start, end, key):
    """Index of the one `key:` line among the direct children of lines[start:end],
    which must open a nested block (nothing after the colon)."""
    if start >= end:
        raise ValueError("no block to look for %r in" % key)
    indent = lines[start][0]
    found = [i for i in range(start, end) if lines[i][0] == indent and re.match(r"""^["']?%s["']?\s*:""" % re.escape(key), lines[i][1])]
    if len(found) != 1:
        raise ValueError("want one %r key at indent %d, found %d" % (key, indent, len(found)))
    i = found[0]
    if re.sub(r"\s+#.*$", "", lines[i][1].split(":", 1)[1]).strip():
        raise ValueError("%r is not a block (inline value): %r" % (key, lines[i][1]))
    return i


def yaml_block_end(lines, i):
    """End (exclusive) of the block opened by lines[i]: the next line indented no
    deeper than it that is not a `- ` item at the same indent."""
    indent, j = lines[i][0], i + 1
    while j < len(lines) and (lines[j][0] > indent or (lines[j][0] == indent and lines[j][1].startswith("- "))):
        j += 1
    return j


def workflow_paths(rel):
    """The on.pull_request.paths list of a workflow file, found by indentation
    under `on:` then `pull_request:`, so a `paths:` anywhere else (push,
    paths-ignore, a job) is never read. Stdlib only; refuses (ValueError) a
    missing or repeated key, or a paths value that is not a plain block list."""
    with open(os.path.join(ROOT, rel), encoding="utf-8") as f:
        lines = yaml_lines(f.read())
    on = yaml_block_key(lines, 0, len(lines), "on")
    pr = yaml_block_key(lines, on + 1, yaml_block_end(lines, on), "pull_request")
    key = yaml_block_key(lines, pr + 1, yaml_block_end(lines, pr), "paths")
    paths = []
    for indent, item in lines[key + 1:yaml_block_end(lines, key)]:
        if not item.startswith("- "):
            raise ValueError("paths holds a non-item line: %r" % item)
        paths.append(yaml_scalar(item[2:]))
    if not paths:
        raise ValueError("on.pull_request.paths is empty")
    return paths


def read_text(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def raid_result_kill_dependencies():
    """Files the raid_result mutants' killing tests depend on, from the repo root.

    Each MUTANTS row names a Go package (run from desktop/) and one test. In a
    package under desktop/internal every *_test.go counts, since a test's
    helpers can sit in any of them. The root package "." is the whole app, so
    only the file that defines each named test counts there. The rules are the
    canonical rules/raid/*.json, which the absorb-switch tests read directly,
    and the embedded copy in desktop/raidrules/raid_rules, which the app code
    under test scores with (raidrules' byte test keeps the two equal).
    """
    out = set()
    for row in load("tools/raid_result_mutants.py").MUTANTS:
        package, test = row[3], row[4]
        folder = "desktop" if package == "." else "desktop/" + package[2:]
        files = sorted(glob.glob(os.path.join(ROOT, folder, "*_test.go")))
        if package == ".":
            files = [p for p in files if re.search(r"^func %s\(" % re.escape(test), read_text(p), re.M)]
            assert len(files) == 1, (test, files)
        assert files, (package, test)
        out.update(os.path.relpath(p, ROOT).replace(os.sep, "/") for p in files)
    for folder in ("rules/raid", "desktop/raidrules/raid_rules"):
        files = glob.glob(os.path.join(ROOT, folder, "*.json"))
        assert files, folder
        out.update(os.path.relpath(p, ROOT).replace(os.sep, "/") for p in files)
    return sorted(out)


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
        self.maxDiff = None
        workflow = ".github/workflows/raid-result-mutants.yml"
        paths = workflow_paths(workflow)
        targets = sorted({file for _, file, _, _ in raid_result()})
        targets += ["tools/raid_result_mutants.py", workflow]
        targets += raid_result_kill_dependencies()
        missed = [t for t in targets if not any(path_filter_matches(p, t) for p in paths)]
        self.assertEqual(missed, [], "raid_result_mutants.py targets, kill tests or rules outside the workflow's paths filter")


class WorkflowPathsTests(unittest.TestCase):
    def read(self, text):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "workflow.yml")
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            return workflow_paths(path)

    def test_reads_pull_request_paths_not_an_earlier_paths_block(self):
        text = """name: decoy
on:
  push:
    branches: [main]
    paths:
      - 'push/only/**'
  pull_request:
    branches: [main]
    paths-ignore:
      - 'docs/**'
    # paths:
    paths:
      - 'pr/one/**'
      - "pr/two.go"  # trailing comment
    types: [opened]
  workflow_dispatch:
jobs:
  x:
    paths:
      - 'job/decoy'
"""
        self.assertEqual(self.read(text), ["pr/one/**", "pr/two.go"])

    def test_sequence_at_key_indent(self):
        text = "on:\n  pull_request:\n    paths:\n    - 'a/**'\n    - b.go\n    branches: [main]\n"
        self.assertEqual(self.read(text), ["a/**", "b.go"])

    def test_quoted_item_keeps_hash(self):
        # A quoted item is taken whole: a " #" inside the quotes is part of the
        # path, not a comment; a comment after the closing quote is dropped.
        text = (
            "on:\n  pull_request:\n    paths:\n"
            "      - 'a #b/**'\n"
            "      - \"c # d.go\"  # trailing comment\n"
            "      - 'e.go'  # 'quoted' comment\n"
            "      - f.go # plain comment\n"
        )
        self.assertEqual(self.read(text), ["a #b/**", "c # d.go", "e.go", "f.go"])

    def test_refuses_tab_indentation(self):
        # PyYAML refuses a tab in indentation; so does this reader.
        for text in (
            "on:\n  pull_request:\n    paths:\n    \t- 'a'\n",
            "on:\n  pull_request:\n\tpaths:\n      - 'a'\n",
            "on:\n\t pull_request:\n    paths:\n      - 'a'\n",
        ):
            with self.subTest(text=text):
                with self.assertRaises(ValueError):
                    self.read(text)

    def test_refuses_backslash_in_double_quoted_item(self):
        # YAML gives "\" escapes a meaning ("a\tb" is a tab, "a\\b" one
        # backslash), which this reader does not decode; refuse any backslash
        # inside a double-quoted item rather than read a different path.
        # An escaped quote followed by #b: the item must not end at the escaped
        # quote with "#b" read as a comment.
        for item in ('"a\\b/**"', '"a\\"b"', '"a\\"#b"', '"a\\tb"', '"a/\\\\b"'):
            with self.subTest(item=item):
                with self.assertRaises(ValueError):
                    self.read("on:\n  pull_request:\n    paths:\n      - %s\n" % item)
        # A single-quoted item has no escapes: a backslash there is literal.
        self.assertEqual(self.read("on:\n  pull_request:\n    paths:\n      - 'a\\b'\n"), ["a\\b"])

    def test_refuses_unterminated_quote(self):
        with self.assertRaises(ValueError):
            self.read("on:\n  pull_request:\n    paths:\n      - 'a/**\n")
        with self.assertRaises(ValueError):
            self.read("on:\n  pull_request:\n    paths:\n      - 'a/**' b\n")

    def test_refuses_missing_or_ambiguous_blocks(self):
        for text in (
            "on:\n  push:\n    paths:\n      - 'a'\n",
            "on:\n  pull_request:\n    branches: [main]\npaths:\n  - 'a'\n",
            "on:\n  pull_request:\n    paths: ['a']\n",
            "on:\n  pull_request:\n    paths:\n      - 'a'\n  pull_request:\n    paths:\n      - 'b'\n",
            "on:\n  pull_request:\n    paths:\n      - 'a'\n    paths:\n      - 'b'\n",
            "name: x\njobs:\n  pull_request:\n    paths:\n      - 'a'\n",
        ):
            with self.subTest(text=text):
                with self.assertRaises(ValueError):
                    self.read(text)


if __name__ == "__main__":
    unittest.main(verbosity=2)
