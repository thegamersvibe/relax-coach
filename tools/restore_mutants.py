#!/usr/bin/env python3
"""Named restore guard mutants, in a disposable copy (never the working tree).
A compile/fixture error is ERROR, not a kill. Each kill needs its named failure.
"""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
MUTANTS = [
 ("saved-variable-names", "restore_inventory.go", 'case "ForeverCoachDB", "RelaxRaidDB", "RelaxRaidCharDB", "RelaxQuestPlannerDB", "Journey_Account", "Journey_Character":\n\t\tdefault:\n\t\t\treturn false', 'case "ForeverCoachDB", "RelaxRaidDB", "RelaxRaidCharDB", "RelaxQuestPlannerDB", "Journey_Account", "Journey_Character":\n\t\tdefault:\n\t\t\t// Mutant admits unrelated SavedVariables names.', "TestSO3RestoreForeignSaveName"),
 ("hardlinks", "restore_inventory.go", "if linkErr != nil {", "if false && linkErr != nil {", "TestRestoreHardlinkRunUntouched"),
 ("run-bound", "restore_inventory.go", "if e.Destination != filepath.ToSlash(filepath.Join(q.run, filepath.FromSlash(mirror))) {", "if false && e.Destination != filepath.ToSlash(filepath.Join(q.run, filepath.FromSlash(mirror))) {", "TestRestoreUnsafeRunNoChanges"),
 ("links-preflight", "restore_inventory.go", "func (q *restoreRun) tree(rel string) error {", "func (q *restoreRun) tree(rel string) error { return nil;", "TestRestoreUnsafeRunNoChanges"),
 ("game-root", "restore.go", "NormalizeGame(abs) != abs", "false", "TestRestoreUnsafeRunNoChanges"),
 ("completed-skip", "restore.go", "if !absent {\n\t\treturn nil\n\t}", "if false && !absent {\n\t\treturn nil\n\t}", "TestRestoreCompletedRunNotOpened"),
 ("source-conflict", "restore.go", 'if !srcAbsent {\n\t\treturn finish("conflict")', 'if !srcAbsent {\n\t\treturn finish("restored")', "TestRestoreConflictsAndMismatches"),
 ("hash-check", "restore_inventory.go", "if !restoreSameEntry(got[e.Source], e) {", "if false && !restoreSameEntry(got[e.Source], e) {", "TestRestoreSaveFileHashMismatch"),
 ("full-inventory", "restore_inventory.go", "if len(got) != len(g) {", "if false && len(got) != len(g) {", "TestRestoreConflictsAndMismatches"),
 ("wow-running", "restore.go", "err == nil && !open && ctx.Err() == nil", "err == nil && (open || !open) && ctx.Err() == nil", "TestRestoreSavedVariablesDeferred"),
 ("wow-unknown", "restore.go", "err == nil && !open && ctx.Err() == nil", "(err == nil || err != nil) && !open && ctx.Err() == nil", "TestRestoreSavedVariablesDeferred"),
 ("wow-recheck", "restore.go", 'if sv && !restoreClosedNow(ctx, running) {\n\t\treturn "deferred", nil\n\t}\n\tif err = ctx.Err()', 'if false && sv && !restoreClosedNow(ctx, running) {\n\t\treturn "deferred", nil\n\t}\n\tif err = ctx.Err()', "TestRestoreProcessRecheckAndExactSaveNames"),
 ("deferred-terminal", "restore.go", "if deferred {\n\t\treturn nil", "if false && deferred {\n\t\treturn nil", "TestRestoreSavedVariablesDeferred"),
 ("durable-intent", "restore.go", "if !intent {\n\t\tif err = q.publish", "if false && !intent {\n\t\tif err = q.publish", "TestRestoreIntentDurableBeforeRename"),
 ("crash-recovery", "restore.go", "if intent && !srcAbsent && dstAbsent {", "if false && intent && !srcAbsent && dstAbsent {", "TestRestoreCrashBeforeAfterRename"),
 ("post-verify", "restore.go", 'if err = q.verify(g, true); err != nil {\n\t\treturn "", fmt.Errorf("post-move', 'if err = q.verify(g, true); false && err != nil {\n\t\treturn "", fmt.Errorf("post-move', "TestRestorePostMoveVerification"),
 ("pending-ambiguity", "restore_journal.go", "if srcAbsent == dstAbsent {", "if false && srcAbsent == dstAbsent {", "TestRestorePendingResolution"),
 ("pending-evidence", "restore_journal.go", "if err = q.verify(g, !srcAbsent); err != nil {", "if err = q.verify(g, !srcAbsent); false && err != nil {", "TestRestorePendingResolution"),
 ("pending-merge", "restore_journal.go", "completed, err = restoreMergeManifest(previous, intent)", "completed = previous", "TestRestorePendingResolution"),
 ("opaque-preservation", "restore_json.go", "fields[key] = value", "_ = value", "TestRestorePendingOpaqueAndCrashPublication"),
 ("opaque-conflict", "restore_json.go", "!bytes.Equal(left.Bytes(), right.Bytes())", "false && !bytes.Equal(left.Bytes(), right.Bytes())", "TestRestorePendingOpaqueAndCrashPublication"),
 ("schema", "restore_inventory.go", "if m.Schema != 1 {", "if false && m.Schema != 1 {", "TestRestoreUnsafeRunNoChanges"),
 ("entry-scope", "restore_inventory.go", "if !q.validEntry(e) || fold[key] {", "if fold[key] {", "TestRestoreUnsafeRunNoChanges"),
 ("duplicate", "restore_inventory.go", "if !q.validEntry(e) || fold[key] {", "if !q.validEntry(e) {", "TestRestoreAllManifestValidation"),
 ("inventory-root", "restore_inventory.go", 'if group[0].Source != name || (strings.HasPrefix(name, "Interface/") && group[0].Type != "dir") {', 'if false && (group[0].Source != name || (strings.HasPrefix(name, "Interface/") && group[0].Type != "dir")) {', "TestRestoreAllManifestValidation"),
 ("inventory-parent", "restore_inventory.go", 'if seen[parent].Type != "dir" {', 'if false && seen[parent].Type != "dir" {', "TestRestoreAllManifestValidation"),
 ("whole-run-preflight", "restore.go", "if err = q.preflight(groups); err != nil {", "if err = q.preflight(nil); err != nil {", "TestRestoreLinkedAncestorAndWholeRunPreflight"),
 ("receipt-schema", "restore.go", "receipt.Schema != 1 || ", "", "TestRestoreUnsafeIntentAndReceipt"),
 ("receipt-inventory", "restore.go", "!restoreEqualJSON(receipt.Entries, g) || ", "", "TestRestoreUnsafeIntentAndReceipt"),
 ("receipt-outcome", "restore.go", '(receipt.Outcome != "restored" && receipt.Outcome != "conflict" && receipt.Outcome != "mismatch")', "false", "TestRestoreUnsafeIntentAndReceipt"),
 ("intent-inventory", "restore.go", "if !restoreEqualJSON(intent.Entries, g) {", "if false && !restoreEqualJSON(intent.Entries, g) {", "TestRestoreUnsafeIntentAndReceipt"),
 ("no-replace", "restore_move.go", "return restoreMoveNoReplace(oldAbs, newAbs)", "return os.Rename(oldAbs, newAbs)", "TestRestoreLateSourceNoReplace"),
 ("root-revalidation", "restore_move.go", "err != nil || !os.SameFile(bound, current)", "err != nil || false && !os.SameFile(bound, current)", "TestRestoreBoundRootRevalidation", 0),
 ("linux-flags", "restore_move_linux.go", "const renameNoReplace = 1", "const renameNoReplace = 0", "TestRestoreStaticNoDeleteOrReplacingRename"),
 ("windows-flags", "restore_move_windows.go", "uintptr(unsafe.Pointer(to)), 0)", "uintptr(unsafe.Pointer(to)), 1)", "TestRestoreStaticNoDeleteOrReplacingRename"),
 ("delete-api", "restore_move.go", "return restoreMoveNoReplace(oldAbs, newAbs)", "_ = os.Remove(newAbs); return restoreMoveNoReplace(oldAbs, newAbs)", "TestRestoreStaticNoDeleteOrReplacingRename"),
 ("followup-order", "native_update_all.go", 'if state == "committed" && !restoring {', 'if state == "committed" && (restoring || !restoring) {', "TestRestoreAfterAppUpdateWaits"),
 ("health-order", "native_app_update.go", "err := b.services.ready(b.ctx)", "b.restoreAtStartup(); err := b.services.ready(b.ctx)", "TestRestoreHealthBeforeMoveAndOnce"),
 ("startup-admission", "native_bridge.go", " || b.healthPending", "", "TestRestoreStartupAdmission", 0),
]
UI_MUTANTS = [
 ("ui-post-restore-report", "const restoredReport = await rc.refresh();", "const restoredReport = lastReport;", "SO2 automatic follow-up just-restored", "restore_followup_ui_test.cjs"),
 ("ui-inert-notice", "$('restore-notice').textContent = text;", "$('restore-notice').innerHTML = text;", "startup restore notice is immediate, inert, and survives refresh"),
 ("ui-stale-notice", "if (!text && healthSent) return;", "if (false) return;", "startup restore notice is immediate, inert, and survives refresh"),
 ("ui-ready-notice", "healthSent = true; restoreNotice(note);", "healthSent = true;", "startup restore notice is immediate, inert, and survives refresh"),
]

def main():
    out = Path(os.environ.get("RESTORE_MUTANTS_OUT", ROOT / "dist" / "restore-mutants"))
    out.mkdir(parents=True, exist_ok=True)
    rows = []
    with tempfile.TemporaryDirectory(prefix="restore-mutants-", dir=os.environ.get("GOTMPDIR")) as tmp:
        copy = Path(tmp) / "repo"
        shutil.copytree(ROOT, copy, ignore=shutil.ignore_patterns(".git", "node_modules", "dist", "__pycache__"))
        for spec in MUTANTS:
            name, file, before, after, test, *count = spec
            path = copy / "desktop" / file
            original = path.read_text()
            n = count[0] if count else 1
            hits = original.count(before)
            if not hits or n == 1 and hits != 1:
                rows.append(dict(name=name, test=test, status="ERROR", reason=f"anchor count {hits}"))
            else:
                mutated = original.replace(before, after, n if n else -1)
                path.write_text(mutated)
                try:
                    p = subprocess.run(["go", "test", "-count=1", "-timeout", "2m", "-run", f"^{test}$", "-v", "."], cwd=copy / "desktop", stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=180)
                    (out / f"{name}.log").write_text(p.stdout)
                    (out / f"{name}.rc").write_text(str(p.returncode)+"\n")
                    status = "KILLED" if p.returncode != 0 and re.search(rf"^--- FAIL: {test}\b", p.stdout, re.M) else "SURVIVED" if p.returncode == 0 else "ERROR"
                    rows.append(dict(name=name, file=file, test=test, status=status, rc=p.returncode))
                finally:
                    path.write_text(original)
            (out / "summary.json").write_text(json.dumps(rows, indent=2)+"\n")
            print(json.dumps(rows[-1]), flush=True)
        fixture = Path(tmp) / "native.html"
        env = dict(os.environ, NATIVE_HTML_OUT=str(fixture), NODE_PATH=str(ROOT / ".github/node_modules"))
        rendered = subprocess.run(["go", "test", "-count=1", "-run", "^TestNativeShellIsSelfContainedAndLockedDown$", "."], cwd=copy / "desktop", env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=180)
        (out / "ui-fixture.log").write_text(rendered.stdout)
        (out / "ui-fixture.rc").write_text(str(rendered.returncode)+"\n")
        if rendered.returncode:
            raise RuntimeError("Go-rendered UI fixture failed; not a mutant kill")
        original_html = fixture.read_text()
        original_js = (ROOT / "desktop/native_shell.js").read_text()
        for name, before, after, test, *test_file in UI_MUTANTS:
            if original_js.count(before) != 1 or original_html.count(before) != 1:
                rows.append(dict(name=name, test=test, status="ERROR", reason="UI anchor is not unique"))
            else:
                fixture.write_text(original_html.replace(before, after, 1))
                p = subprocess.run(["node", "--test", "--test-reporter=tap", "--test-name-pattern", "^"+re.escape(test)+"$", test_file[0] if test_file else "restore_ui_test.cjs"], cwd=copy / "desktop", env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=60)
                (out / f"{name}.log").write_text(p.stdout)
                (out / f"{name}.rc").write_text(str(p.returncode)+"\n")
                killed = re.search(rf"^not ok \d+ - {re.escape(test)}$", p.stdout, re.M)
                status = "KILLED" if p.returncode != 0 and killed else "SURVIVED" if p.returncode == 0 else "ERROR"
                rows.append(dict(name=name, file="native_shell.js", test=test, status=status, rc=p.returncode))
            (out / "summary.json").write_text(json.dumps(rows, indent=2)+"\n")
            print(json.dumps(rows[-1]), flush=True)
    return int(any(row["status"] != "KILLED" for row in rows))

if __name__ == "__main__":
    raise SystemExit(main())
