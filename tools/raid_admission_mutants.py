#!/usr/bin/env python3
"""Compile-valid raid admission mutants; never edit production files in place."""
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
FIGHTS = "internal/raid/fights/"
MUTANTS = [
    ("affiliation", FIGHTS + "admission.go", "player(a.ID) && a.Flags&0x7 != 0", "player(a.ID)", "./internal/raid/fights", "TestObservedAdmissionExcludesOutsidersAndPets"),
    ("combatant-union", FIGHTS + "admission.go", "if player(c.PlayerID) {", "if false && player(c.PlayerID) {", "./internal/raid/fights", "TestObservedAdmissionCombatants"),
    ("player-guid", FIGHTS + "admission.go", "player(a.ID) && a.Flags&0x7 != 0", "a.Flags&0x7 != 0", "./internal/raid/fights", "TestObservedAdmissionExcludesOutsidersAndPets"),
    ("run-roster", FIGHTS + "fights.go", "r.Kind, r.Listed = p.InstanceKind(instance, size)", "roster := map[string]bool{}\n\t\tfor _, fight := range r.Fights { for _, a := range fight.Players { roster[a.ID] = true } }\n\t\tr.Kind, r.Listed = p.InstanceKind(instance, max(size, int64(len(roster))))", "./internal/raid/fights", "TestObservedAdmissionPerFight"),
    ("segmentation-raw-size", FIGHTS + "fights.go", "if f.AdmissionGroupSize() > size {\n\t\t\t\tsize = f.AdmissionGroupSize()", "if int64(f.GroupSize) > size {\n\t\t\t\tsize = int64(f.GroupSize)", ".", "TestRaidObservedTenPlayersDespiteFiveMetadata"),
    ("scoring-raw-size", "internal/raid/score/score.go", "fightKind, _ := c.InstanceKind(f.AdmissionInstanceID(), f.AdmissionGroupSize())", "fightKind, _ := c.InstanceKind(f.AdmissionInstanceID(), int64(f.GroupSize))", ".", "TestRaidObservedTenPlayersDespiteFiveMetadata"),
    ("scoring-run-label", "internal/raid/score/score.go", "fightKind, _ := c.InstanceKind(f.AdmissionInstanceID(), f.AdmissionGroupSize())", "fightKind := kind", ".", "TestRaidMixedRunAdmissionPerFight"),
    ("segmentation-run-label", FIGHTS + "actors.go", "kind, _ := p.InstanceKind(f.AdmissionInstanceID(), f.AdmissionGroupSize())", "kind := r.Kind", ".", "TestRaidMixedRunAdmissionPerFight"),
    ("reported-floor", "internal/raid/model/admission.go", "max(f.GroupSize, f.ObservedGroupSize)", "f.ObservedGroupSize", "./internal/raid/fights", "TestObservedAdmissionPreservesReportedSize"),
]


def main():
    out = Path(os.environ.get("RAID_ADMISSION_MUTANTS_OUT", ROOT / "dist" / "raid-admission-mutants"))
    out.mkdir(parents=True, exist_ok=True)
    rows = []
    with tempfile.TemporaryDirectory(prefix="raid-admission-", dir=os.environ.get("GOTMPDIR")) as temp:
        temp = Path(temp)
        for name, file, old, new, package, test in MUTANTS:
            path = ROOT / "desktop" / file
            text = path.read_text()
            if text.count(old) != 1:
                raise RuntimeError(f"{name}: anchor count {text.count(old)}")
            replacement = temp / path.name
            replacement.write_text(text.replace(old, new, 1))
            overlay = temp / "overlay.json"
            overlay.write_text(json.dumps({"Replace": {str(path): str(replacement)}}))
            args = ["go", "test", "-count=1", "-timeout", "3m", "-overlay", str(overlay), "-run", f"^{test}$", "-v", package]
            p = subprocess.run(args, cwd=ROOT / "desktop", text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=240)
            (out / (name + ".log")).write_text(p.stdout)
            (out / (name + ".rc")).write_text(str(p.returncode) + "\n")
            killed = p.returncode != 0 and re.search(rf"^--- FAIL: {test}\b", p.stdout, re.M)
            row = dict(name=name, file=file, test=test, rc=p.returncode, status="KILLED" if killed else "SURVIVED" if p.returncode == 0 else "ERROR")
            rows.append(row)
            (out / "summary.json").write_text(json.dumps(rows, indent=2) + "\n")
            print(json.dumps(row), flush=True)
    return int(any(row["status"] != "KILLED" for row in rows))


if __name__ == "__main__":
    raise SystemExit(main())
