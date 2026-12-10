"""Exercise the exact CI gate process, including skipped and absent jobs."""
import json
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
        text = WORKFLOW.read_text(encoding="utf-8")
        lines = text.splitlines()
        start = lines.index("  required-ci:")
        needs = [l for l in lines[start:] if l.strip().startswith("needs:")][0]
        listed = {j.strip() for j in needs.split("[", 1)[1].rsplit("]", 1)[0].split(",")}
        job_ids = {l.strip()[:-1] for l in lines[lines.index("jobs:") + 1:]
                   if l.startswith("  ") and not l.startswith("   ") and l.strip().endswith(":")}
        gate = {}
        exec(compile(GATE.read_text(encoding="utf-8"), str(GATE), "exec"), gate)
        self.assertEqual(listed, set(JOBS))
        self.assertEqual(gate["EXPECTED"], set(JOBS))
        self.assertEqual(job_ids, set(JOBS) | {"required-ci"})


if __name__ == "__main__":
    unittest.main(verbosity=2)
