"""tools/raid_result_mutants.py tells a mutant result from a setup failure.

  python -I -B test/test_raid_result_mutant_setup.py

The root package is the first to need golang.org/x/sys, so a module download
that fails on the runner used to fail the first root mutant's `go test` with
no test run, reported as a bare ERROR row with nothing in the job log to say
why. The tool now builds every package's tests unmutated first (downloading
what they need, retrying a failed attempt, never `go mod download`: that
needs the whole module graph), and an ERROR row prints the end of its `go
test` output. This runs the tool with `go` stubbed: no Go needed.
"""
import contextlib
import importlib.util
import io
import os
import subprocess
import tempfile
import unittest
from unittest import mock

ROOT = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))


def load():
    spec = importlib.util.spec_from_file_location("raid_result_mutants_tool", os.path.join(ROOT, "tools/raid_result_mutants.py"))
    assert spec and spec.loader
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class FakeGo:
    """Stands in for subprocess.run: `fail` maps a call kind to the outputs of
    its first attempts (each a failure); later attempts succeed."""

    def __init__(self, fail=None, mutant_output=None):
        self.calls, self.fail, self.mutant_output = [], {k: list(v) for k, v in (fail or {}).items()}, mutant_output

    def __call__(self, args, **kw):
        kind = "download" if args[:3] == ["go", "mod", "download"] else "mutant" if "-overlay" in args else "build" if "^$" in args else "other"
        self.calls.append((kind, list(args)))
        if self.fail.get(kind):
            return subprocess.CompletedProcess(args, 1, self.fail[kind].pop(0), None)
        if kind == "mutant":
            test = args[args.index("-run") + 1].strip("^$")
            out = self.mutant_output(test) if self.mutant_output else f"=== RUN   {test}\n--- FAIL: {test} (0.01s)\nFAIL\n"
            return subprocess.CompletedProcess(args, 1, out, None)
        return subprocess.CompletedProcess(args, 0, "ok\n", None)


def run(fake):
    tool = load()
    out = io.StringIO()
    with tempfile.TemporaryDirectory() as d, mock.patch.dict(os.environ, {"RAID_RESULT_MUTANTS_OUT": d}), \
            mock.patch.object(tool.subprocess, "run", fake), contextlib.redirect_stdout(out):
        rc = tool.main()
    return tool, rc, out.getvalue()


class RaidResultMutantsSetup(unittest.TestCase):
    def test_builds_come_before_any_mutant(self):
        fake = FakeGo()
        tool, rc, _ = run(fake)
        self.assertEqual(rc, 0)
        kinds = [k for k, _ in fake.calls]
        first = kinds.index("mutant")
        self.assertNotIn("download", kinds)
        built = {x for k, a in fake.calls[:first] if k == "build" for x in a[a.index("^$") + 1:]}
        self.assertEqual(built, {m[3] for m in tool.MUTANTS})
        self.assertEqual(kinds.count("mutant"), len(tool.MUTANTS))

    def test_a_failed_setup_attempt_is_retried(self):
        fake = FakeGo(fail={"build": ["go: golang.org/x/sys: dial tcp: i/o timeout\n", "go: downloading golang.org/x/sys\nTLS handshake timeout\n"]})
        _, rc, _ = run(fake)
        self.assertEqual(rc, 0)
        self.assertEqual([k for k, _ in fake.calls].count("mutant"), len(load().MUTANTS))

    def test_setup_that_keeps_failing_runs_no_mutant(self):
        fake = FakeGo(fail={"build": ["go: golang.org/x/sys: dial tcp: i/o timeout\n"] * 5})
        _, rc, out = run(fake)
        self.assertNotEqual(rc, 0)
        self.assertNotIn("mutant", [k for k, _ in fake.calls])
        self.assertIn("dial tcp: i/o timeout", out)

    def test_error_row_prints_its_output(self):
        def output(test):
            if test == "TestRaidNoBossCleanupProtectsPaths":
                return "# github.com/x\n./raid_result_paths.go:1:1: undefined: y\nFAIL\tgithub.com/x [build failed]\n"
            return f"--- FAIL: {test} (0.01s)\n"
        _, rc, out = run(FakeGo(mutant_output=output))
        self.assertNotEqual(rc, 0)
        self.assertIn('"status": "ERROR"', out)
        self.assertIn("undefined: y", out)


if __name__ == "__main__":
    unittest.main()
