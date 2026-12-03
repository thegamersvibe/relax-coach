#!/usr/bin/env python3
"""Local future-feed guard mutants; compile errors never count as kills."""
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
MUTANTS = [
    ("local-future-bound", "if t > now.Unix()+86400 {\n\t\treturn 0", "if false && t > now.Unix()+86400 {\n\t\treturn 0", "TestAHPLocalFutureReplaced"),
    ("local-boundary", "if t > now.Unix()+86400 {\n\t\treturn 0", "if t >= now.Unix()+86400 {\n\t\treturn 0", "TestAHPLocalFutureBoundary"),
    ("write-phase-bound", "ahpLocalTime(game, d.file, now)", "ahpLocalTime(game, d.file, time.Unix(99999999999, 0))", "TestAHPLocalFutureRecheckedUnderClaim"),
]


def main():
    out = Path(os.environ.get("AHP_FUTURE_MUTANTS_OUT", ROOT / "dist" / "ahp-future-mutants"))
    out.mkdir(parents=True, exist_ok=True)
    source = ROOT / "desktop" / "ahprofit_prices.go"
    original = source.read_text()
    rows = []
    with tempfile.TemporaryDirectory(prefix="ahp-future-", dir=os.environ.get("GOTMPDIR")) as tmp:
        tmp = Path(tmp)
        for name, old, new, test in MUTANTS:
            if original.count(old) != 1:
                raise RuntimeError(f"{name}: anchor is not unique")
            replacement = tmp / source.name
            replacement.write_text(original.replace(old, new, 1))
            overlay = tmp / "overlay.json"
            overlay.write_text(json.dumps({"Replace": {str(source): str(replacement)}}))
            p = subprocess.run(["go", "test", "-count=1", "-timeout", "3m", "-overlay", str(overlay), "-run", f"^{test}$", "-v", "."], cwd=ROOT / "desktop", text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=240)
            (out / (name + ".log")).write_text(p.stdout)
            (out / (name + ".rc")).write_text(str(p.returncode)+"\n")
            killed = p.returncode != 0 and re.search(rf"^--- FAIL: {test}\b", p.stdout, re.M)
            row = dict(name=name, test=test, rc=p.returncode, status="KILLED" if killed else "SURVIVED" if p.returncode == 0 else "ERROR")
            rows.append(row)
            (out / "summary.json").write_text(json.dumps(rows, indent=2)+"\n")
            print(json.dumps(row), flush=True)
    return int(any(row["status"] != "KILLED" for row in rows))


if __name__ == "__main__":
    raise SystemExit(main())
