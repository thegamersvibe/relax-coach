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
    ("page-kind-header", "raid.html", '{{if .NonRaidLabel}}{{.NonRaidLabel}}</h3><p>{{template "raid-name" .Title}}, {{.Date}}</p>{{else}}Raids &gt; {{template "raid-name" .Title}}, {{.Date}}</h3>{{end}}', 'Raids &gt; {{template "raid-name" .Title}}, {{.Date}}</h3>', ".", "TestRaidPageUsesRunKind"),
    ("page-first-raid", "raid.html", '{{if not .NonRaidLabel}}<p>Scoring', '{{if true}}<p>Scoring', ".", "TestRaidPageUsesRunKind"),
    ("page-screen-kind", "raid.html", '{{if and .Page .Page.NonRaidLabel}}{{.Page.NonRaidLabel}}{{else}}Raids{{end}}', 'Raids', ".", "TestRaidPageUsesRunKind"),
    ("page-run-label", "internal/raid/pipeline/page.go", "byID[s.PlayerID] = s", "if run.Kind != model.RunUnknown { byID[s.PlayerID] = s }", ".", "TestRaidLabelRequiresAdmittedBoss"),
    ("page-listing-size", "internal/raid/pipeline/page.go", "return c.InstanceKind(run.InstanceID, size)", "return c.InstanceKind(run.InstanceID, 0)", ".", "TestRaidPageListedSmallGroupReadsUnlisted"),
    ("page-title-listed-name", "internal/raid/pipeline/page.go", "\t\tif i.ID == run.InstanceID {\n\t\t\tp.Title = i.Name", "\t\tif i.ID == run.InstanceID {\n\t\t\t_ = i.Name", ".", "TestRaidPageListedSmallGroupReadsUnlisted"),
    ("page-title-listed-pull", "internal/raid/pipeline/page.go", "\t\tif i.ID == run.InstanceID {\n\t\t\tp.Title = i.Name", "\t\tif i.ID == run.InstanceID && run.Kind != model.RunUnknown {\n\t\t\tp.Title = i.Name", "./internal/raidworker", "TestListedRaidSmallGroupReadsAsUnlisted"),
    ("page-notice-listing", "internal/raid/pipeline/page.go", "} else if kind, listed := runListing(c, run); listed && kind == model.RunRaid {", "} else if kind, listed := c.InstanceKind(run.InstanceID, 0); listed && kind == model.RunRaid {", ".", "TestRaidPageListedSmallGroupReadsUnlisted"),
    ("page-title-log-name", "internal/raid/pipeline/page.go", "if run.InstanceName != \"\" {\n\t\tp.Title = run.InstanceName", "if false {\n\t\tp.Title = run.InstanceName", ".", "TestRaidPageListedSmallGroupReadsUnlisted"),
    ('affiliation', 'internal/raid/fights/admission.go', 'player(a.ID) && a.Flags&0x7 != 0', 'player(a.ID)', './internal/raid/fights', 'TestObservedAdmissionExcludesOutsidersAndPets'),
    ('combatant-union', 'internal/raid/fights/admission.go', 'if player(c.PlayerID) {', 'if false && player(c.PlayerID) {', './internal/raid/fights', 'TestObservedAdmissionCombatants'),
    ('player-guid', 'internal/raid/fights/admission.go', 'player(a.ID) && a.Flags&0x7 != 0', 'a.Flags&0x7 != 0', './internal/raid/fights', 'TestObservedAdmissionExcludesOutsidersAndPets'),
    ('run-roster', 'internal/raid/fights/fights.go', 'f.RunInstanceID = instance', 'f.RunInstanceID = instance\n\t\t\troster := map[string]bool{}\n\t\t\tfor _, neighbour := range r.Fights { for _, a := range neighbour.Players { roster[a.ID] = true } }\n\t\t\tf.ObservedGroupSize = len(roster)', './internal/raid/fights', 'TestObservedAdmissionPerFight'),
    ('segmentation-raw-size', 'internal/raid/fights/fights.go', 'if f.AdmissionGroupSize() > size {\n\t\t\t\tsize = f.AdmissionGroupSize()', 'if int64(f.GroupSize) > size {\n\t\t\t\tsize = int64(f.GroupSize)', '.', 'TestRaidLabelRequiresAdmittedBoss'),
    ('scoring-raw-size', 'internal/raid/score/score.go', 'fightKind, _ := f.AdmissionKind(c.InstanceKind)', 'fightKind, _ := c.InstanceKind(f.AdmissionInstanceID(), int64(f.GroupSize))', '.', 'TestRaidObservedTenPlayersDespiteFiveMetadata'),
    ('scoring-run-label', 'internal/raid/score/score.go', 'fightKind, _ := f.AdmissionKind(c.InstanceKind)', 'fightKind := n.kind', '.', 'TestRaidMixedRunAdmissionPerFight'),
    ('segmentation-run-label', 'internal/raid/fights/actors.go', 'kind, _ := f.AdmissionKind(p.InstanceKind)', 'kind := r.Kind', '.', 'TestRaidMixedRunAdmissionPerFight'),
    ('reported-floor', 'internal/raid/model/admission.go', 'max(f.GroupSize, f.ObservedGroupSize)', 'f.ObservedGroupSize', './internal/raid/fights', 'TestObservedAdmissionPreservesReportedSize'),
    ('absorb-caster', 'internal/raid/fights/admission.go', '[]model.Actor{e.Src, e.Dst, e.Caster}', '[]model.Actor{e.Src, e.Dst}', '.', 'TestRaidDecodedAbsorbCasterAdmission'),
    ('any-source-kind', 'internal/raid/fights/admission.go', 'for _, e := range f.Events {', 'for _, e := range f.Events {\n\t\tif e.Kind != model.Damage && e.Kind != model.Absorb { continue }', '.', 'TestRaidObservedActingKinds'),
    ('destination-preserved', 'internal/raid/fights/admission.go', '[]model.Actor{e.Src, e.Dst, e.Caster}', '[]model.Actor{e.Src, e.Caster}', './internal/raid/fights', 'TestObservedAdmissionActors'),
    ('caster-dedup', 'internal/raid/fights/admission.go', 'members[a.ID] = true', 'members[a.ID+string(rune(len(members)))] = true', '.', 'TestRaidObservedActingKinds'),
    ('charmed-player', 'internal/raid/fights/admission.go', 'player(a.ID) && a.Flags&0x7 != 0', 'player(a.ID) && a.Flags&0x7 != 0 && a.Flags&0x3000 == 0', './internal/raid/fights', 'TestObservedAdmissionMindControlledPlayer'),
    ('segmentation-instance-fallback', 'internal/raid/fights/actors.go', 'kind, _ := f.AdmissionKind(p.InstanceKind)', 'kind, _ := p.InstanceKind(f.InstanceID, f.AdmissionGroupSize())', '.', 'TestRaidListedInstanceFallback'),
    ('scoring-instance-fallback', 'internal/raid/score/score.go', 'fightKind, _ := f.AdmissionKind(c.InstanceKind)', 'fightKind, _ := c.InstanceKind(f.InstanceID, f.AdmissionGroupSize())', '.', 'TestRaidListedInstanceFallback'),
    ('run-instance-context', 'internal/raid/fights/actors.go', 'f.RunInstanceID = runInstance(r)', 'f.RunInstanceID = 0', '.', 'TestRaidListedInstanceFallback'),
    ('real-instance-priority', 'internal/raid/model/admission.go', 'if f.InstanceID != 0 {', 'if false && f.InstanceID != 0 {', '.', 'TestRaidListedInstanceFallback'),
    ('boss-required', 'internal/raid/fights/fights.go', 'r.Kind == model.RunRaid && !admittedBoss', 'false && r.Kind == model.RunRaid && !admittedBoss', '.', 'TestRaidLabelRequiresAdmittedBoss'),
    ('boss-must-be-admitted', 'internal/raid/fights/fights.go', 'admittedBoss = admittedBoss || kind == model.RunRaid', 'admittedBoss = admittedBoss || true || kind == model.RunRaid', '.', 'TestRaidLabelRequiresAdmittedBoss'),
    ('boss-admitted-as-raid', 'internal/raid/fights/fights.go', 'admittedBoss = admittedBoss || kind == model.RunRaid', 'admittedBoss = admittedBoss || kind != model.RunUnknown', './internal/raidworker', 'TestListedDungeonBossesAdmitNoInferredRaid'),
    ('entry-gate-listed-at-size-0', 'internal/raid/fights/fights.go', '_, listed := p.InstanceKind(e.Enc.InstanceID.V, 0)', '_, listed := p.InstanceKind(e.Enc.InstanceID.V, e.Enc.GroupSize)', './internal/raidworker', 'TestListedRaidPullReportingFiveOpensRun'),
    ('rank-boss-required', 'internal/raid/score/score.go', 'kind == model.RunRaid && !admittedBoss', 'false && kind == model.RunRaid && !admittedBoss', './internal/raid/score', 'TestRaidRankingRequiresAdmittedBoss'),
    ('listed-raid-run', 'internal/raid/model/admission.go', 'if listed && kind == RunRaid {', 'if false && listed && kind == RunRaid {', '.', 'TestRaidListedRunAdmitsEveryFight'),
    ('listed-dungeon-not-raid', 'internal/raid/model/admission.go', 'if listed && kind == RunRaid {', 'if listed {', '.', 'TestRaidListedRunAdmitsEveryFight'),
    ('run-context-own-lookup', 'internal/raid/model/admission.go', 'if f.RunContext && f.RunInstanceID == 0 && size <= 0 && listed && kind == RunRaid {', 'if false && f.RunContext && f.RunInstanceID == 0 && size <= 0 && listed && kind == RunRaid {', './internal/raid/fights', 'TestListedRaidSmallGroupTrashNotAdmitted'),
    ('run-context-required', 'internal/raid/model/admission.go', 'if f.RunContext && f.RunInstanceID == 0 && size <= 0 && listed && kind == RunRaid {', 'if f.RunInstanceID == 0 && size <= 0 && listed && kind == RunRaid {', './internal/raid/model', 'TestAdmissionKindSizeZeroListedOnlyWithoutRunContext'),
    ('run-context-size-zero-only', 'internal/raid/model/admission.go', 'if f.RunContext && f.RunInstanceID == 0 && size <= 0 && listed && kind == RunRaid {', 'if f.RunContext && f.RunInstanceID == 0 && listed && kind == RunRaid {', './internal/raid/model', 'TestAdmissionKindSizeZeroListedOnlyWithoutRunContext'),
    ('score-empty-raid-boss', 'internal/raid/score/score.go', 'if k == model.RunRaid && f.Boss && f.AdmissionGroupSize() <= 0 {', 'if false && k == model.RunRaid && f.Boss && f.AdmissionGroupSize() <= 0 {', '.', 'TestR162ZeroBossInDungeonNeverRanksTheComparison'),
    ('score-empty-raid-boss-size', 'internal/raid/score/score.go', 'if k == model.RunRaid && f.Boss && f.AdmissionGroupSize() <= 0 {', 'if k == model.RunRaid && f.Boss && f.AdmissionGroupSize() < 0 {', '.', 'TestR162ZeroBossInDungeonNeverRanksTheComparison'),
    ('run-context-read', 'internal/raid/fights/actors.go', 'f.RunInstanceID = runInstance(r)\n\t\tf.RunContext = true', 'f.RunInstanceID = runInstance(r)', './internal/raid/fights', 'TestListedRaidSmallGroupTrashNotAdmitted'),
    ('run-context-stream', 'internal/raid/fights/stream.go', 'f.RunContext = true\n\tf.RunInstanceID = runInstance(run)', 'f.RunInstanceID = runInstance(run)', './internal/raid/fights', 'TestListedRaidSmallGroupTrashNotAdmittedStream'),
    ('pull-run-split', 'internal/raid/fights/fights.go', '} else if enabled && pullEntry && e.Kind == model.EncounterStart', '} else if false && enabled && pullEntry && e.Kind == model.EncounterStart', './internal/raidworker', 'TestR162A_SmallListedRaidThenDungeonPullDoNotMerge'),
    ('pull-run-split-reverse', 'internal/raid/fights/fights.go', '} else if enabled && pullEntry && e.Kind == model.EncounterStart', '} else if false && enabled && pullEntry && e.Kind == model.EncounterStart', './internal/raidworker', 'TestR162A_DungeonPullThenListedRaidKeepsTheRaid'),
    ('pull-run-split-zone-named', 'internal/raid/fights/fights.go', 'pullEntry = false // a zone line names this run', '_ = pullEntry // a zone line names this run', './internal/raidworker', 'TestR162A_ZoneNamedRunIsNotSplit'),
    ('pull-run-split-gate-only', 'internal/raid/fights/fights.go', '\t\t\t\tpullEntry = true\n', '\t\t\t\tpullEntry = false\n', './internal/raidworker', 'TestR162A_DungeonPullThenListedRaidKeepsTheRaid'),
    ('pull-run-split-header-entry', 'internal/raid/fights/fights.go', '_, pullEntry = p.InstanceKind(instance, 0)', '_, _ = p.InstanceKind(instance, 0)', './internal/raidworker', 'TestR162A_HeaderEntryPullSplitsAtAnotherListedMap'),
    ('pull-run-split-trimmed-end', 'internal/raid/fights/fights.go', 'flush(runEnd, true)', 'flush(runEnd, false)', './internal/raidworker', 'TestR162A_TrailingTrashBeforeSplitIsPublished'),
    ('pull-run-split-trimmed-end-at', 'internal/raid/fights/fights.go', 'runEnd := lastMs', 'runEnd := e.TimeMs', './internal/raidworker', 'TestR162A_TrailingTrashBeforeSplitIsPublished'),
    ('pull-run-split-same-zone', 'internal/raid/fights/fights.go', "pullEntry = false // this zone line names the run's map", "_ = pullEntry // this zone line names the run's map", './internal/raidworker', 'TestR162A_ConfirmedRunIsNotSplit'),
    ('pull-run-split-return-zone', 'internal/raid/fights/fights.go', "pullEntry = false // the return's zone line names the run's map", "_ = pullEntry // the return's zone line names the run's map", './internal/raidworker', 'TestR162A_ConfirmedRunIsNotSplit'),
    ('boss-size-evidence', 'internal/raid/fights/fights.go', 'if f.Boss && f.AdmissionGroupSize() > 0 {', 'if f.Boss {', './internal/raidworker', 'TestR162B_BossWithoutSizeEvidenceAdmitsNoRaid'),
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
