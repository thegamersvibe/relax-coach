#!/usr/bin/env python3
"""Focused, compile-valid night-file regression mutants via Go overlays."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
RESULT = "internal/raid/result/"
MUTANTS = [
    ("blank-name", RESULT+"projection.go", [("if name == \"\" {", "if false && name == \"\" {")], "./internal/raid/result", "TestFightNameFallback"),
    ("missing-encounter-label", RESULT+"projection.go", [("name = fmt.Sprintf(\"Encounter %d\", f.EncounterID)", "name = fmt.Sprintf(\"Unnamed fight %d\", f.EncounterID)")], "./internal/raid/result", "TestFightNameFallback"),
    ("null-eventless-offset", RESULT+"projection.go", [("offset := int(runOffset)", "var offset any")], "./internal/raid/result", "TestNoEventsUsesRunOffset"),
    ("drop-fight-run-offset", RESULT+"result.go", [("fightObject(f, in.OffsetH)", "fightObject(f, 0)")], "./internal/raid/result", "TestNoEventsUsesRunOffset"),
    ("drop-night-run-offset", RESULT+"result.go", [("timePair(fights[0], in.OffsetH)", "timePair(fights[0], 0)")], "./internal/raid/result", "TestNoEventsUsesRunOffset"),
    ("missing-dungeon-instance", RESULT+"result.go", [("if !in.InstanceID.Present {", "if false && !in.InstanceID.Present {")], "./internal/raid/result", "TestDungeonRequiresInstanceID"),
    ("null-complete-boss", RESULT+"validate.go", [("if f.Boss && !f.Partial &&", "if false && f.Boss && !f.Partial &&")], "./internal/raid/result", "TestCompleteBossRequiresEndFields"),
    ("follow-cleanup-folder", "raid_result_paths.go", [("folder, err := os.Lstat(dir)", "folder, err := os.Stat(dir)"), ("if resolvedDir != absDir {", "if false && resolvedDir != absDir {")], ".", "TestRaidNoBossCleanupProtectsPaths"),
    ("follow-cleanup-file", "raid_result_paths.go", [("if !info.Mode().IsRegular() || appRejectReparse(path) != nil {", "if false && (!info.Mode().IsRegular() || appRejectReparse(path) != nil) {"), ("if filepath.Dir(resolved) != resolvedDir {", "if false && filepath.Dir(resolved) != resolvedDir {")], ".", "TestRaidNoBossCleanupProtectsPaths"),
    ("cleanup-selected-source", "raid_result_paths.go", [("if selected == absPath {", "if false && selected == absPath {"), ("if os.SameFile(info, selected) {", "if false && os.SameFile(info, selected) {")], ".", "TestRaidNoBossCleanupProtectsSelectedArtifact"),
    ("cleanup-foreign-file", "raid_result.go", [("if !raidOwnedNoBossFile(nightPath) {", "if false && !raidOwnedNoBossFile(nightPath) {")], ".", "TestRaidNoBossCleanupProtectsPaths"),
    ("cleanup-unchecked-hash", "raid_result_paths.go", [("return fmt.Sprintf(\"%x\", sha256.Sum256(zeroed)) == v.ContentHash", "return fmt.Sprintf(\"%x\", sha256.Sum256(zeroed)) != \"\"")], ".", "TestRaidNoBossCleanupProtectsPaths"),
    ("drop-listed-no-boss-page", "raid_page.go", [("listed && kind == model.RunRaid {", "false && listed && kind == model.RunRaid {")], ".", "TestRaidNoBossListedTrashSavesLocalPage"),
    ("save-unlisted-page", "raid_page.go", [("listed && kind == model.RunRaid {", "listed && kind == model.RunRaid || run.Kind == model.RunUnknown {")], ".", "TestRaidNoBossUnknownRunLocalPage"),
    ("promote-listed-trash", "internal/raid/fights/fights.go", [("r.Kind == model.RunRaid && !admittedBoss", "false && r.Kind == model.RunRaid && !admittedBoss")], ".", "TestRaidNoBossListedTrashSavesLocalPage"),
]


def main():
    out = Path(os.environ.get("RAID_RESULT_MUTANTS_OUT", ROOT / "dist/raid-result-mutants"))
    out.mkdir(parents=True, exist_ok=True)
    sources = {file: (ROOT / "desktop" / file).read_bytes() for _, file, *_ in MUTANTS}
    for name, file, edits, _, _ in MUTANTS:
        for old, _ in edits:
            assert sources[file].decode().count(old) == 1, (name, old)
    rows = []
    with tempfile.TemporaryDirectory(prefix="raid-result-", dir=os.environ.get("GOTMPDIR")) as temp:
        temp = Path(temp)
        for name, file, edits, package, test in MUTANTS:
            text = sources[file].decode()
            for old, new in edits:
                text = text.replace(old, new, 1)
            replacement = temp / (name + ".go.txt")
            replacement.write_text(text)
            overlay = temp / (name + ".json")
            overlay.write_text(json.dumps({"Replace": {str(ROOT / "desktop" / file): str(replacement)}}))
            args = ["go", "test", "-count=1", "-timeout", "3m", "-overlay", str(overlay), "-run", f"^{test}$", "-v", package]
            p = subprocess.run(args, cwd=ROOT / "desktop", text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=240)
            (out / (name + ".log")).write_text(p.stdout)
            killed = p.returncode == 1 and re.search(rf"^--- FAIL: {test}\b", p.stdout, re.M) is not None and "[build failed]" not in p.stdout
            row = dict(name=name, file=file, test=test, rc=p.returncode, status="KILLED" if killed else "ERROR")
            rows.append(row)
            (out / "summary.json").write_text(json.dumps(rows, indent=2)+"\n")
            print(json.dumps(row), flush=True)
    for file, original in sources.items():
        assert hashlib.sha256((ROOT / "desktop" / file).read_bytes()).digest() == hashlib.sha256(original).digest()
    return int(len(rows) != len(MUTANTS) or any(r["status"] != "KILLED" for r in rows))


if __name__ == "__main__":
    raise SystemExit(main())
