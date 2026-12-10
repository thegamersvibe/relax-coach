"""Exercise the exact CI gate process, including skipped and absent jobs."""
import json
import re
import os
from pathlib import Path
import subprocess
import sys
import unittest
from typing import Any

GATE = Path(__file__).resolve().parents[1] / "scripts" / "check_results.py"
JOBS = ("coach-lua", "desktop-go", "desktop-guards", "raid-cfg-mutants", "raid-fights-mutants", "raid-scoring-mutants", "bundle-contract")
WORKFLOW = Path(__file__).resolve().parents[1] / "workflows" / "ci.yml"


class RequiredCITests(unittest.TestCase):
    def run_gate(self, payload):
        env = dict(os.environ)
        env.pop("NEEDS_JSON", None)
        if payload is not None:
            env["NEEDS_JSON"] = payload
        return subprocess.run([sys.executable, str(GATE)], env=env,
                              text=True, capture_output=True, timeout=10)

    def good(self) -> dict[str, Any]:
        return {name: {"result": "success"} for name in JOBS}

    def test_all_required_jobs_must_succeed(self):
        result = self.run_gate(json.dumps(self.good()))
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("Required CI passed", result.stdout)

    def test_each_non_success_result_fails(self):
        for job in JOBS:
            for state in ("failure", "skipped", "cancelled", "neutral", "", None, True):
                with self.subTest(job=job, state=state):
                    data = self.good()
                    data[job]["result"] = state
                    result = self.run_gate(json.dumps(data))
                    self.assertEqual(result.returncode, 1, result.stderr)
                    self.assertIn("Required CI failed", result.stderr)

    def test_missing_or_extra_job_fails(self):
        missing = self.good()
        del missing["coach-lua"]
        extra = self.good()
        extra["unexpected"] = {"result": "success"}
        for data in (missing, extra):
            with self.subTest(data=data):
                self.assertEqual(self.run_gate(json.dumps(data)).returncode, 1)

    def test_missing_malformed_or_nonobject_input_fails(self):
        for payload in (None, "not-json", "[]", "null", "true", '"success"', "{}"):
            with self.subTest(payload=payload):
                self.assertEqual(self.run_gate(payload).returncode, 1)

    def test_missing_or_malformed_job_result_fails(self):
        for row in ({}, None, [], "success"):
            with self.subTest(row=row):
                data = self.good()
                data["desktop-go"] = row
                self.assertEqual(self.run_gate(json.dumps(data)).returncode, 1)

    def test_gate_and_workflow_agree_on_the_jobs(self):
        # The gate's expected set, the workflow's required-ci needs and the
        # workflow's job ids must name the same jobs, so moving a step into a
        # new job can never drop it from Required CI.
        job_ids, listed = workflow_jobs(WORKFLOW.read_text(encoding="utf-8"))
        gate = {}
        exec(compile(GATE.read_text(encoding="utf-8"), str(GATE), "exec"), gate)
        self.assertEqual(listed, set(JOBS))
        self.assertEqual(gate["EXPECTED"], set(JOBS))
        self.assertEqual(job_ids, set(JOBS) | {"required-ci"})


class WorkflowJobsReaderTests(unittest.TestCase):
    """The stdlib reader behind the agreement test (no PyYAML on the runner)."""

    def test_job_header_with_trailing_comment_is_a_job(self):
        text = ("jobs:\n  a:\n    runs-on: x\n  future-check: # added later\n    runs-on: x\n"
                "  required-ci:\n    needs: [a]  # gate\n")
        self.assertEqual(workflow_jobs(text), ({"a", "future-check", "required-ci"}, {"a"}))

    def test_block_form_needs(self):
        text = ("jobs:\n  a:\n    runs-on: x\n  b:\n    runs-on: x\n  required-ci:\n    needs:\n"
                "      - a  # first\n      # a comment line\n      - 'b'\n    runs-on: x\n")
        self.assertEqual(workflow_jobs(text), ({"a", "b", "required-ci"}, {"a", "b"}))

    def test_refuses_what_it_cannot_read(self):
        for text in (
            "jobs:\n  a: {runs-on: x}\n  required-ci:\n    needs: [a]\n",
            "jobs:\n  a:\n  required-ci:\n    runs-on: x\n",
            "jobs:\n  a:\n  required-ci:\n    needs: a\n",
            "jobs:\n  a:\n  required-ci:\n    needs: [a]\n    needs: [a]\n",
            "name: x\n",
        ):
            with self.subTest(text=text):
                with self.assertRaises(ValueError):
                    workflow_jobs(text)

    def test_refuses_what_it_would_otherwise_misread(self):
        # Each of these is valid YAML whose meaning the line reader would
        # get wrong; it must refuse rather than return a guess.
        cases = {
            # review repro 1: required-ci's keys at 3 spaces, needs inside a
            # block scalar (PyYAML: required-ci has no needs)
            "indent 3 with block scalar": "jobs:\n  a:\n    runs-on: x\n  required-ci:\n   name: |\n    needs: [a]\n",
            "indent 1": "jobs:\n a:\n  runs-on: x\n  required-ci:\n    needs: [a]\n",
            "indent 3": "jobs:\n  a:\n   runs-on: x\n  required-ci:\n    needs: [a]\n",
            "literal block scalar on a job key": "jobs:\n  a:\n    runs-on: x\n  required-ci:\n    name: |\n      x\n    needs: [a]\n",
            "folded block scalar on a job key": "jobs:\n  a:\n    runs-on: x\n  required-ci:\n    if: >-\n      x\n    needs: [a]\n",
            # review repro 2: the item's value on the next line (PyYAML: [a, b])
            "empty dash item": "jobs:\n  a:\n  b:\n  required-ci:\n    needs:\n      - a\n      -\n        b\n",
            "deeper continuation line": "jobs:\n  a:\n  b:\n  required-ci:\n    needs:\n      - a\n        b\n",
            "deeper item": "jobs:\n  a:\n  b:\n  required-ci:\n    needs:\n      - a\n       - b\n",
        }
        for name, text in cases.items():
            with self.subTest(name):
                with self.assertRaises(ValueError):
                    workflow_jobs(text)

    def test_line_breaks_are_newlines_only(self):
        # review #150 note: str.splitlines() also breaks at U+2028 and
        # similar characters, which a workflow can carry as content. In the
        # real workflow, a U+2028 in the Required CI step's name then hid a
        # job appended after it. The reader must see that job or refuse.
        name = "Reject failed, cancelled, skipped or absent upstream jobs"
        real = WORKFLOW.read_text(encoding="utf-8")
        self.assertIn(name, real)
        extra = "\n  report-check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo\n"
        self.assertIn("report-check", workflow_jobs(real.rstrip("\n") + extra)[0])
        for char in ("\u2028", "\u2029", "\x85", "\x0b", "\x0c", "\x1c", "\x1d", "\x1e", "\r"):
            with self.subTest(char=repr(char)):
                probe = real.replace(name, name.replace(" upstream", char + "upstream")).rstrip("\n") + extra
                try:
                    job_ids, _ = workflow_jobs(probe)
                except ValueError:
                    continue
                self.assertIn("report-check", job_ids)

    def test_crlf_reads_like_lf(self):
        text = "jobs:\n  a:\n    runs-on: x\n  required-ci:\n    needs:\n      - a\n"
        self.assertEqual(workflow_jobs(text.replace("\n", "\r\n")), workflow_jobs(text))


def _item(text):
    text = re.sub(r"\s+#.*$", "", text).strip()
    if text[:1] in ("'", '"') and text[-1:] == text[:1]:
        text = text[1:-1]
    if not re.fullmatch(r"[A-Za-z0-9_-]+", text):
        raise ValueError("unreadable job name: %r" % text)
    return text


def workflow_jobs(text):
    """(job ids, required-ci needs) from a workflow, stdlib only. A job header
    may carry a trailing comment; needs may be a flow list or a block list.
    Anything else at job-header level, an indent of 1 or 3, a block scalar on
    a job key, a needs item that is empty, continued or deeper, or a missing
    or repeated needs, is refused rather than guessed. Lines end only at
    "\n" (a trailing "\r" is dropped); any other character that a reader
    could take as a line break is refused."""
    lines = [l[:-1] if l.endswith("\r") else l for l in text.split("\n")]
    for l in lines:
        if re.search("[\r\x0b\x0c\x1c-\x1e\x85\u2028\u2029]", l):
            raise ValueError("line break other than a newline: %r" % l)
    lines = [l for l in lines if l.strip() and not l.strip().startswith("#")]
    if "jobs:" not in lines:
        raise ValueError("no top-level jobs")
    body = lines[lines.index("jobs:") + 1:]
    body = body[:next((i for i, l in enumerate(body) if not l.startswith(" ")), len(body))]
    jobs, current, needs = {}, None, {}
    for i, line in enumerate(body):
        indent = len(line) - len(line.lstrip(" "))
        if indent in (1, 3):
            # a job's direct keys must sit at exactly 4 spaces
            raise ValueError("odd indent in jobs: %r" % line)
        if indent == 4 and re.search(r":\s*[|>][-+0-9]*\s*(#.*)?$", line):
            # its content could read as job keys
            raise ValueError("block scalar on a job key: %r" % line)
        if indent == 2:
            m = re.fullmatch(r"  ([A-Za-z0-9_-]+):\s*(#.*)?", line)
            if not m:
                raise ValueError("unreadable job header: %r" % line)
            current = m.group(1)
            jobs[current] = i
        elif indent == 4 and current is not None and re.match(r"    needs:", line):
            if current in needs:
                raise ValueError("repeated needs in %s" % current)
            value = re.sub(r"\s+#.*$", "", line.split(":", 1)[1]).strip()
            if value.startswith("[") and value.endswith("]"):
                needs[current] = {_item(j) for j in value[1:-1].split(",")}
            elif value == "":
                items = []
                for nxt in body[i + 1:]:
                    if len(nxt) - len(nxt.lstrip(" ")) <= 4:
                        break
                    if not re.match(r"      - \S", nxt):
                        # an empty item, a continuation or a deeper item
                        raise ValueError("unreadable needs item: %r" % nxt)
                    items.append(_item(nxt.strip()[2:]))
                if not items:
                    raise ValueError("empty block needs in %s" % current)
                needs[current] = set(items)
            else:
                raise ValueError("needs is neither a flow nor a block list: %r" % line)
    if "required-ci" not in needs:
        raise ValueError("required-ci has no needs")
    return set(jobs), needs["required-ci"]

if __name__ == "__main__":
    unittest.main(verbosity=2)
