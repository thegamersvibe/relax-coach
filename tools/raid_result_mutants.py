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
    ("follow-cleanup-folder", "raid_result_paths.go", [("folder, err := os.Lstat(dir)", "folder, err := os.Stat(dir)"), ("appRejectReparse(dir) != nil", "false")], ".", "TestRaidNoBossCleanupProtectsPaths"),
    ("follow-cleanup-file", "raid_result_paths.go", [("info, err := os.Lstat(path)", "info, err := os.Stat(path)"), ("appRejectReparse(path) != nil", "false")], ".", "TestRaidNoBossCleanupProtectsPaths"),
    ("cleanup-selected-source", "raid_result_paths.go", [("if os.SameFile(info, selected) {", "if false && os.SameFile(info, selected) {")], ".", "TestRaidNoBossCleanupProtectsSelectedArtifact"),
    ("cleanup-foreign-file", "raid_result.go", [("if !raidOwnedNoBossFile(nightPath) {", "if false && !raidOwnedNoBossFile(nightPath) {")], ".", "TestRaidNoBossCleanupProtectsPaths"),
    ("cleanup-unchecked-hash", "raid_result_paths.go", [("return fmt.Sprintf(\"%x\", sha256.Sum256(zeroed)) == v.ContentHash", "return fmt.Sprintf(\"%x\", sha256.Sum256(zeroed)) != \"\"")], ".", "TestRaidNoBossCleanupProtectsPaths"),
    ("linked-ancestor-string-compare", "raid_result_paths.go", [("parent, err := os.Stat(filepath.Dir(path))", "abs, err := filepath.Abs(dir)\n\tif err != nil { return nil, err }\n\tresolved, err := filepath.EvalSymlinks(abs)\n\tif err != nil { return nil, err }\n\tif resolved != abs { return nil, errors.New(\"refusing linked raids directory\") }\n\tparent, err := os.Stat(filepath.Dir(path))")], ".", "TestRaidLinkedAncestorSavesAndOpens"),
    ("parent-spelling-not-identity", "raid_result_paths.go", [("if !os.SameFile(folder, parent) {", "if !os.SameFile(folder, parent) || filepath.Clean(dir) != filepath.Dir(path) {")], ".", "TestRaidArtifactParentIdentity"),
    ("drop-page-on-publication-refusal", "internal/raid/pipeline/page.go", [("p.LocalPageName = NoBossNightName(run)\n\t\t\tp.NightFileError = \"Night file not saved: \" + err.Error()", "return Page{}, err")], ".", "TestRaidPublicationRefusalKeepsPage"),
    ("drop-page-on-save-refusal", "raid_opening.go", [("saveErr = saveRaidPages(pages, file)", "saveErr = saveRaidPages(pages, file)\n\tif saveErr != nil { return renderRaidScreen(raidScreen{Error: saveErr.Error()}) }")], ".", "TestRaidArtifactRefusalKeepsPage"),
    ("skip-page-on-night-refusal", "raid_result.go", [("if err := saveRaidNight(*p, dir, name, source); err != nil {\n\t\t\tnote(err)", "if err := saveRaidNight(*p, dir, name, source); err != nil {\n\t\t\tnote(err)\n\t\t\tcontinue")], ".", "TestRaidArtifactRefusalKeepsPage"),
    ("stop-after-first-night-refusal", "raid_result.go", [("if err := saveRaidNight(*p, dir, name, source); err != nil {\n\t\t\tnote(err)", "if err := saveRaidNight(*p, dir, name, source); err != nil {\n\t\t\tnote(err)\n\t\t\treturn err")], ".", "TestRaidRefusalDoesNotBlockOtherNights"),
    ("follow-officer-fallback", "raid_result.go", [("if _, err := raidArtifactTarget(dir, path, source); err != nil {", "if _, err := raidArtifactTarget(dir, path, source); false && err != nil {")], ".", "TestRaidFallbackPageProtectsPaths"),
    ("drop-listed-no-boss-page", "internal/raid/pipeline/page.go", [("listed && kind == model.RunRaid {", "false && listed && kind == model.RunRaid {")], ".", "TestRaidNoBossListedTrashSavesLocalPage"),
    ("save-unlisted-page", "internal/raid/pipeline/page.go", [("listed && kind == model.RunRaid {", "listed && kind == model.RunRaid || run.Kind == model.RunUnknown {")], ".", "TestRaidNoBossUnknownRunLocalPage"),
    ("unknown-unranked-reason", RESULT+"validate.go", [("!model.KnownUnrankedReason(n.UnrankedReason) {", "false {")], "./internal/raid/result", "TestUnrankedReasonClosedListAtWriter"),
    ("reason-judged-flag-off", RESULT+"validate.go", [("if in.IncludeCoverageDetail && in.Kind == model.RunRaid && n.UnrankedReason", "if in.Kind == model.RunRaid && n.UnrankedReason")], "./internal/raid/result", "TestUnrankedReasonClosedListAtWriter"),
    ("reason-judged-dungeon", RESULT+"validate.go", [("if in.IncludeCoverageDetail && in.Kind == model.RunRaid && n.UnrankedReason", "if in.IncludeCoverageDetail && n.UnrankedReason")], "./internal/raid/result", "TestUnrankedReasonClosedListAtWriter"),
    ("reason-on-ranked-row", RESULT+"validate.go", [("if n.Rank.Present {\n\t\t\t\treturn fmt.Errorf(\"result: unranked reason on a ranked row\")", "if false {\n\t\t\t\treturn fmt.Errorf(\"result: unranked reason on a ranked row\")")], "./internal/raid/result", "TestUnrankedReasonRefusedOnRankedRowAtWriter"),
    ("browse-unknown-reason", "internal/raid/browse/coverage.go", [("if !model.KnownUnrankedReason(s.UnrankedReason) {", "if false {")], "./internal/raid/browse", "TestCoverageDetailReasonClosedListAndUnranked"),
    ("browse-reason-on-ranked-row", "internal/raid/browse/coverage.go", [("if s.Rank.Present {", "if false {")], "./internal/raid/browse", "TestCoverageDetailReasonClosedListAndUnranked"),
    ("promote-listed-trash", "internal/raid/fights/fights.go", [("r.Kind == model.RunRaid && !model.RaidAdmitted(fights, p.InstanceKind)", "false && r.Kind == model.RunRaid && !model.RaidAdmitted(fights, p.InstanceKind)")], ".", "TestRaidNoBossListedTrashSavesLocalPage"),
    # Night-file producers must pass the absorb release switch, never a fixed
    # value. Negating it (rather than hard-wiring true) stays a live mutant
    # after score.AbsorbsReaderReady is flipped for release.
    ("page-absorb-evidence-not-switch", "internal/raid/pipeline/page.go", [("b.night.IncludeAbsorbEvidence(score.AbsorbsReaderReady)", "b.night.IncludeAbsorbEvidence(!score.AbsorbsReaderReady)")], ".", "TestRaidPageAbsorbEvidenceFollowsReleaseSwitch"),
    ("worker-absorb-evidence-not-switch", "internal/raidworker/engine.go", [("v.night.IncludeAbsorbEvidence(score.AbsorbsReaderReady)", "v.night.IncludeAbsorbEvidence(!score.AbsorbsReaderReady)")], "./internal/raidworker", "TestEngineAbsorbEvidenceFollowsReleaseSwitch"),
    # Same for the warcraftlogs attribution switch (negated: true today, and
    # still a live mutant after score.WarcraftLogsReaderReady is flipped).
    ("page-warcraftlogs-baseline-not-switch", "internal/raid/pipeline/page.go", [("b.night.IncludeWarcraftLogsBaseline(score.WarcraftLogsReaderReady)", "b.night.IncludeWarcraftLogsBaseline(!score.WarcraftLogsReaderReady)")], ".", "TestRaidPageWarcraftLogsBaselineFollowsReleaseSwitch"),
    ("worker-warcraftlogs-baseline-not-switch", "internal/raidworker/engine.go", [("v.night.IncludeWarcraftLogsBaseline(score.WarcraftLogsReaderReady)", "v.night.IncludeWarcraftLogsBaseline(!score.WarcraftLogsReaderReady)")], "./internal/raidworker", "TestEngineWarcraftLogsBaselineFollowsReleaseSwitch"),
    # Dynamic extras room: each extra is charged against format2Bytes minus the
    # pack's gzip bytes so far; an extra that does not fit is dropped alone.
    # commitExtras commits each lane to a copy of the pack, which is discarded
    # on a refusal (commitExtra checks the room per object, lean or full form).
    ("extras-room-ignores-earlier-bytes", "internal/raid/browse/extras.go", [("out.Manifest.TotalBytes+len(part.Gzip) > bounds.Format2Bytes", "len(part.Gzip) > bounds.Format2Bytes")], "./internal/raid/browse", "TestExtraRoomExactFitKeptOneByteMoreDroppedAlone"),
    ("extras-room-exact-fit-dropped", "internal/raid/browse/extras.go", [("out.Manifest.TotalBytes+len(part.Gzip) > bounds.Format2Bytes", "out.Manifest.TotalBytes+len(part.Gzip) >= bounds.Format2Bytes")], "./internal/raid/browse", "TestExtraRoomExactFitKeptOneByteMoreDroppedAlone"),
    ("extras-room-drop-keeps-charge", "internal/raid/browse/extras.go", [("commitExtra(&candidate, order, run, full[i], bounds) != nil {\n\t\t\tcontinue\n", "commitExtra(&candidate, order, run, full[i], bounds) != nil {\n\t\t\tout.Manifest.TotalBytes = candidate.Manifest.TotalBytes\n\t\t\tcontinue\n")], "./internal/raid/browse", "TestExtraRoomPrefixDroppedAtCommitFreesItsRoom"),
    ("extras-room-drop-keeps-prefix", "internal/raid/browse/extras.go", [("commitExtra(&candidate, order, run, full[i], bounds) != nil {\n\t\t\tcontinue\n", "commitExtra(&candidate, order, run, full[i], bounds) != nil {\n\t\t\tout.Parts = candidate.Parts\n\t\t\tcontinue\n")], "./internal/raid/browse", "TestExtraRoomPrefixDroppedAtCommitFreesItsRoom"),
    ("extras-room-refusal-stops-later-lanes", "internal/raid/browse/extras.go", [("commitExtra(&candidate, order, run, full[i], bounds) != nil {\n\t\t\tcontinue\n", "commitExtra(&candidate, order, run, full[i], bounds) != nil {\n\t\t\treturn out, kept\n")], "./internal/raid/browse", "TestExtraRoomFreedByDroppedExtraGoesToLaterOnes"),
    ("extras-room-charges-base", "internal/raid/browse/encode.go", [("\tif jsonTotal+len(part.JSON) > bounds.PackBytes || gzipTotal+len(part.Gzip) > bounds.PackBytes {", "\tif jsonTotal+len(part.JSON) > bounds.PackBytes || gzipTotal+len(part.Gzip) > bounds.PackBytes || gzipTotal+len(part.Gzip) > bounds.Format2Bytes {")], "./internal/raid/browse", "TestExtraRoomLeavesBaseBehaviourUnchanged"),
    # A receipt that reads but does not parse (torn mid-write, garbage) is
    # unreadable to the prep sweep, as to record and AbandonRaw: it keeps
    # every frozen copy. Reclassifying it as foreign (no receipt) deletes them.
    ("prep-sweep-unparseable-deletes", "internal/raid/upload/raw.go", [("if json.Unmarshal(data, &r) != nil {\n\t\treturn nil, errReceiptUnreadable\n", "if json.Unmarshal(data, &r) != nil {\n\t\treturn nil, errReceiptForeign\n")], "./internal/raid/upload", "TestPrepSweepKeepsCopiesOnUnparseableReceipt"),
    # #215 Low-3: a receipt Lstat error other than "not there" is unreadable
    # too (the sweep keeps every copy); as "no receipt" the sweep deletes. A
    # state folder that cannot be listed skips the sweep. (Linux permissions;
    # the tests skip as root.)
    ("prep-sweep-delete-on-lstat-error", "internal/raid/upload/raw.go", [("\tif err != nil {\n\t\treturn nil, errReceiptUnreadable\n\t}\n\tif !st.Mode().IsRegular()", "\tif err != nil {\n\t\treturn nil, errReceiptForeign\n\t}\n\tif !st.Mode().IsRegular()")], "./internal/raid/upload", "TestReadReceiptLstatErrorIsUnreadable"),
    ("prep-sweep-unlisted-state-folder-sweeps", "internal/raid/upload/prep.go", [("\treceipts, err := os.ReadDir(m.dir)\n\tif err != nil {\n\t\treturn\n\t}", "\treceipts, err := os.ReadDir(m.dir)\n\tif err != nil {\n\t\terr = nil\n\t}")], "./internal/raid/upload", "TestPrepSweepKeepsCopiesWhenTheStateFolderCannotBeListed"),
    ("upload-total-excludes-extras", "internal/raid/upload/pack.go", [("\t\tcompressed += desc.Bytes\n", "\t\tif i <= len(m.Fights) {\n\t\t\tcompressed += desc.Bytes\n\t\t}\n")], "./internal/raid/upload", "TestBrowsePackTotalIsTheWholePackMeasure"),
    # The one avoidable fix is the cause that cost the night most; equal costs
    # fall to more damage, then more hits, then the lowest spell id. One mutant
    # per step. The id step is reversed, not removed: without it a full tie
    # keeps the map's random order, so the test would catch it only sometimes.
    ("explain-avoid-pick-cost-ignored", "internal/raid/pipeline/explain.go", [("cmp.Compare(b.cost, a.cost), ", "")], "./internal/raid/pipeline", "TestAdvicePicksByCostThenDamageHitsAndSpellID"),
    ("explain-avoid-pick-damage-ignored", "internal/raid/pipeline/explain.go", [("cmp.Compare(b.damage, a.damage), ", "")], "./internal/raid/pipeline", "TestAdvicePicksByCostThenDamageHitsAndSpellID"),
    ("explain-avoid-pick-hits-ignored", "internal/raid/pipeline/explain.go", [("cmp.Compare(b.hit, a.hit), ", "")], "./internal/raid/pipeline", "TestAdvicePicksByCostThenDamageHitsAndSpellID"),
    ("explain-avoid-pick-highest-id", "internal/raid/pipeline/explain.go", [("cmp.Compare(a.id, b.id)", "cmp.Compare(b.id, a.id)")], "./internal/raid/pipeline", "TestAdvicePicksByCostThenDamageHitsAndSpellID"),
    ("explain-app-omitted", "internal/raid/pipeline/page.go", [("result.Input{Explain: b.explain, ", "result.Input{Explain: nil, ")], "./internal/raidworker", "TestNightExplainStoredNextUnrankedAndDroppedPull"),
    ("explain-next-dropped", RESULT+"projection.go", [("\"next\": stringsArray(next)", "\"next\": stringsArray(nil)")], "./internal/raidworker", "TestNightExplainStoredNextUnrankedAndDroppedPull"),
    ("explain-not-projected", RESULT+"projection.go", [("if len(why)+len(next) > 0 {", "if false {")], "./internal/raid/result", "TestNightExplainAdditiveAndEmpty"),
    ("explain-empty-written", RESULT+"projection.go", [("if len(why)+len(next) > 0 {", "if len(in.Explain) > 0 {")], "./internal/raid/result", "TestNightExplainAdditiveAndEmpty"),
    ("breakdown-never-written", RESULT+"projection.go", [("in.Kind == model.RunRaid && in.IncludeBreakdown", "false")], "./internal/raid/result", "TestBreakdownPlayerOnlyAndOff"),
    ("breakdown-open-vocabulary", RESULT+"breakdown.go", [("!slices.Contains(BreakdownStates(), p.State)", "false")], "./internal/raid/result", "TestBreakdownPublicationGuard"),
    # Stored EXPLAIN (optional players[name].explain): both producers write the
    # live lines for every row, ranked or not, with Next kept, and an empty
    # explanation leaves the legacy bytes.
    ("explain-ranked-only", "internal/raid/pipeline/night_explain.go", [("if len(why)+len(next) > 0 {", "if len(why)+len(next) > 0 && s.Rank.Present {")], "./internal/raidworker", "TestNightExplainStoredNextUnrankedAndDroppedPull"),
    ("explain-worker-omitted", "internal/raidworker/engine.go", [("result.Input{Explain: explain, ", "result.Input{Explain: func() map[string]result.Explanation { _ = explain; return nil }(), ")], "./internal/raidworker", "TestNightExplainStoredNextUnrankedAndDroppedPull"),
    # Review nit 2: a shield id outside the reader's spellId range joins the
    # Unknown absorb row; 2^53-1 keeps its own row.
    ("absorb-negative-shield-id-own-row", "internal/raid/browse/metrics.go", [("e.ExtraSpellID.V > 0 && e.ExtraSpellID.V <= maxSafe", "e.ExtraSpellID.V != 0 && e.ExtraSpellID.V <= maxSafe")], "./internal/raid/browse", "TestAbsorbsOutOfRangeShieldIDJoinsUnknownRow"),
    ("absorb-huge-shield-id-own-row", "internal/raid/browse/metrics.go", [("e.ExtraSpellID.V > 0 && e.ExtraSpellID.V <= maxSafe", "e.ExtraSpellID.V > 0")], "./internal/raid/browse", "TestAbsorbsOutOfRangeShieldIDJoinsUnknownRow"),
    ("absorb-max-shield-id-unknown", "internal/raid/browse/metrics.go", [("e.ExtraSpellID.V > 0 && e.ExtraSpellID.V <= maxSafe", "e.ExtraSpellID.V > 0 && e.ExtraSpellID.V < maxSafe")], "./internal/raid/browse", "TestAbsorbsOutOfRangeShieldIDJoinsUnknownRow"),
    # A job's later passes (verification included) declare the prep choice its
    # successful start saved; rebuilding it from the stored input expects one
    # object more after a prep-less start and abandons a complete raw.
    ("upload-saved-start-prep-ignored", "internal/raid/upload/raw_contract.go", [("\t\tin.Prep = saved.Prep\n", "\t\t_ = saved\n")], "./internal/raid/upload", "TestNoPrepFallbackVerifiesAndCompletes"),
    # A saved excerpt whose frozen copy is gone stops a pass that may send
    # objects before any start; only verification (no object sent) declares it.
    ("upload-saved-prep-vanished-guard-removed", "internal/raid/upload/raw_contract.go", [("\t\tif verifying, _ := ctx.Value(verificationKey{}).(bool); !verifying {\n\t\t\treturn false, ErrPrepVanished\n\t\t}\n", "")], "./internal/raid/upload", "TestSavedPrepVanishedStopsBeforeAnyStart"),
    # A retire abandons the row the saved choice describes: the choice goes too.
    ("upload-retire-keeps-start-prep", "internal/raid/upload/manager_lifecycle.go", [("\t\t\ts.Jobs[i].StartPrep = nil\n", "")], "./internal/raid/upload", "TestRetiredJobWithSweptPrepResumesPrepLess"),
    # #177: the fake's score/publish refuses a missing or different
    # sourceSnapshot (409 sources_changed), so a worker that drops the issued
    # snapshot no longer publishes through the fake.
    ("worker-publish-drops-snapshot", "internal/raidworker/score_mode.go", [("\"jobId\": j.JobID, \"attempt\": j.Attempt, \"sourceSnapshot\": src.SourceSnapshot,", "\"jobId\": j.JobID, \"attempt\": j.Attempt, \"sourceSnapshot\": \"\",")], "./internal/raidworker", "TestScorePublishPublishesThroughFinish"),
    # A canceled pass (uploads Off, then On) must not save its start choice onto the resumed job.
    ("upload-start-prep-save-ignores-cancel", "internal/raid/upload/pack_queue.go", [(" || (ctx != nil && ctx.Err() != nil)", "")], "./internal/raid/upload", "TestCanceledStartDoesNotSaveItsPrepChoice"),
    # Uploads Off: Officer (the only /me outside the worker) sends nothing.
    ("upload-officer-off-check-removed", "internal/raid/upload/server_scoring.go", [("\tif !m.enabledLocked() {\n\t\tm.mu.Unlock()\n\t\treturn false, errUploadsOff\n\t}\n", "")], "./internal/raid/upload", "TestOfficerOffSendsNoMeAndNeverGrants"),
    ('reader-header-renamed', 'internal/raid/upload/raidrules.go', [('RaidRulesReaderHeader = "X-Raid-Rules-Reader"', 'RaidRulesReaderHeader = "X-Raid-Rules-Readers"')], './internal/raid/upload', 'TestRaidRulesReaderMatchesSiteFixture'),
    # 1.9.12 part reasons (SPEC-1.9.12-part-reasons.md, P7): the reader gate,
    # the production switch and its two producers, the entry condition, the
    # copied form times, the noRankCause condition and each D4 refusal.
    ("part-reasons-switch-flipped", RESULT+"part_reasons.go", [("const PartReasonsReady = false", "const PartReasonsReady = true")], "./internal/raid/browse", "TestProductionReadinessGatesAreRecorded"),
    ("part-reasons-gate-ignored", RESULT+"projection.go", [("\tif in.IncludePartReasons {\n", "\tif true {\n")], "./internal/raid/score", "TestPartReasons_GateOff"),
    ("part-reasons-gate-never", RESULT+"projection.go", [("\tif in.IncludePartReasons {\n", "\tif false {\n")], "./internal/raid/score", "TestPartReasons_FormUnclearEntry"),
    ("part-reasons-judged-gate-off", RESULT+"validate.go", [("\t\tif in.IncludePartReasons {\n", "\t\tif true {\n")], "./internal/raid/result", "TestPartReasons_EncodeRefusesBeforePublication"),
    ("part-reasons-never-judged", RESULT+"validate.go", [("\t\tif in.IncludePartReasons {\n", "\t\tif false {\n")], "./internal/raid/result", "TestPartReasons_EncodeRefusesBeforePublication"),
    ("part-reasons-page-hardwired", "internal/raid/pipeline/page.go", [("IncludePartReasons: result.PartReasonsReady", "IncludePartReasons: true")], ".", "TestRaidPagePartReasonsFollowReleaseSwitch"),
    ("part-reasons-engine-hardwired", "internal/raidworker/engine.go", [("IncludePartReasons: result.PartReasonsReady", "IncludePartReasons: true")], "./internal/raidworker", "TestEnginePartReasonsFollowReleaseSwitch"),
    ("part-reasons-entry-any-null-output", RESULT+"part_reasons.go", [("if part.OutputNotApplicable() {", "if !part.Tenths.Present {")], "./internal/raid/score", "TestPartReasons_AbsentWhenNotN3"),
    ("part-reasons-entry-never", RESULT+"part_reasons.go", [("if part.OutputNotApplicable() {", "if false {")], "./internal/raid/score", "TestPartReasons_FormUnclearEntry"),
    ("part-reasons-bear-cat-swapped", RESULT+"part_reasons.go", [("bearMs: c[\"druid_form_bear_ms\"], catMs: c[\"druid_form_cat_ms\"]", "bearMs: c[\"druid_form_cat_ms\"], catMs: c[\"druid_form_bear_ms\"]")], "./internal/raid/score", "TestPartReasons_FormUnclearEntry"),
    ("part-reasons-unknown-dropped", RESULT+"part_reasons.go", [("unknownMs: c[\"druid_form_unknown_ms\"]})", "unknownMs: 0})")], "./internal/raid/score", "TestPartReasons_FormUnclearEntry"),
    ("part-reasons-reason-renamed", RESULT+"part_reasons.go", [("PartReasonFormUnclear  = \"form_unclear\"", "PartReasonFormUnclear  = \"form-unclear\"")], "./internal/raid/score", "TestPartReasons_FormUnclearEntry"),
    ("no-rank-cause-any-unranked", RESULT+"part_reasons.go", [("s.UnrankedReason != \"\" && s.OutputFormUnclearOnEveryPull()", "s.UnrankedReason != \"\"")], "./internal/raid/score", "TestNoRankCause_FormUnclear"),
    ("no-rank-cause-never", RESULT+"part_reasons.go", [("s.UnrankedReason != \"\" && s.OutputFormUnclearOnEveryPull()", "false")], "./internal/raid/score", "TestNoRankCause_FormUnclear"),
    ("no-rank-cause-dungeon", RESULT+"part_reasons.go", [("if in.Kind == model.RunRaid && in.IncludeCoverageDetail &&", "if in.IncludeCoverageDetail &&")], "./internal/raid/score", "TestNoRankCause_FormUnclear"),
    ("no-rank-cause-detail-off", RESULT+"part_reasons.go", [("if in.Kind == model.RunRaid && in.IncludeCoverageDetail &&", "if in.Kind == model.RunRaid &&")], "./internal/raid/score", "TestNoRankCause_FormUnclear"),
    ("part-reasons-refuse-part", RESULT+"part_reasons.go", [("!slices.Contains(PartReasonParts(), e.part) || ", "")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("part-reasons-refuse-reason", RESULT+"part_reasons.go", [(" || !slices.Contains(PartReasonReasons(), e.reason)", "")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("part-reasons-refuse-negative-bear", RESULT+"part_reasons.go", [("e.bearMs < 0 || ", "")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("part-reasons-refuse-negative-cat", RESULT+"part_reasons.go", [("e.catMs < 0 || ", "")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("part-reasons-refuse-negative-unknown", RESULT+"part_reasons.go", [(" || e.unknownMs < 0", "")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("part-reasons-refuse-duplicate", RESULT+"part_reasons.go", [("if seen[key] {", "if false {")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("part-reasons-refuse-no-row", RESULT+"part_reasons.go", [("; !ok || nonNull {", "; ok && nonNull {")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("part-reasons-refuse-non-null-output", RESULT+"part_reasons.go", [("; !ok || nonNull {", "; !ok || nonNull && false {")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("no-rank-cause-refuse-unknown", RESULT+"part_reasons.go", [("if !slices.Contains(NoRankCauses(), r.noRankCause) {", "if false {")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("no-rank-cause-refuse-other-reason", RESULT+"part_reasons.go", [("if r.unrankedReason != model.CorePartReason(\"output\") {", "if false {")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
    ("no-rank-cause-refuse-scored-output", RESULT+"part_reasons.go", [("if !reasons[id] && nonNull {", "if false && !reasons[id] && nonNull {")], "./internal/raid/result", "TestPartReasons_ValidatorRefuses"),
]


def setup(attempts=3):
    """Build every package's tests unmutated (downloading exactly the modules
    they need), so a runner's network or build failure stops the run as such
    instead of turning the first mutant of a package into an ERROR row. A
    failed attempt is retried; the last failure's output is printed. Not `go
    mod download`: that fetches the whole module graph, Windows-only
    dependencies included."""
    args = ["go", "test", "-count=1", "-run", "^$"] + sorted({package for *_, package, _ in MUTANTS})
    for attempt in range(attempts):
        p = subprocess.run(args, cwd=ROOT / "desktop", text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=600)
        if p.returncode == 0:
            return True
    print(f"setup failed after {attempts} attempts: {' '.join(args)}\n{p.stdout[-4000:]}", flush=True)
    return False


def main():
    out = Path(os.environ.get("RAID_RESULT_MUTANTS_OUT", ROOT / "dist/raid-result-mutants"))
    out.mkdir(parents=True, exist_ok=True)
    sources = {file: (ROOT / "desktop" / file).read_bytes() for _, file, *_ in MUTANTS}
    for name, file, edits, _, _ in MUTANTS:
        for old, _ in edits:
            assert sources[file].decode().count(old) == 1, (name, old)
    if not setup():
        return 1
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
            if not killed:  # the job log is all a CI run keeps
                print(p.stdout[-4000:], flush=True)
    for file, original in sources.items():
        assert hashlib.sha256((ROOT / "desktop" / file).read_bytes()).digest() == hashlib.sha256(original).digest()
    return int(len(rows) != len(MUTANTS) or any(r["status"] != "KILLED" for r in rows))


if __name__ == "__main__":
    raise SystemExit(main())
