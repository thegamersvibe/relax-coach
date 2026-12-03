package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

type restoreResult struct {
	Restored, Deferred, Conflict, Mismatch int
	Blocked                                []string
	Seen                                   bool
}

func (r restoreResult) notice() string {
	if !r.Seen && len(r.Blocked) == 0 {
		return ""
	}
	text := fmt.Sprintf("Restore: %d restored, %d deferred, %d conflict, %d mismatch.", r.Restored, r.Deferred, r.Conflict, r.Mismatch)
	if r.Deferred > 0 {
		text += " Close WoW and start Relax Coach again to restore saved settings (running or unknown process state)."
	}
	if r.Conflict > 0 || r.Mismatch > 0 {
		text += " Existing files were not overwritten. Inspect the affected paths and RelaxCoachRetired."
	}
	if len(r.Blocked) > 0 {
		text += " A previous move could not be verified; the affected run needs manual inspection. " + strings.Join(r.Blocked, "; ")
	}
	return text
}
func (r *restoreResult) count(outcome string) {
	switch outcome {
	case "restored":
		r.Restored++
	case "conflict":
		r.Conflict++
	case "mismatch":
		r.Mismatch++
	case "deferred":
		r.Deferred++
	}
}
func restoreKey(g []restoreEntry) string {
	h := sha256.Sum256([]byte(g[0].Source))
	return hex.EncodeToString(h[:])
}
func restoreClosedNow(ctx context.Context, running func(context.Context) (bool, error)) bool {
	if ctx.Err() != nil || running == nil {
		return false
	}
	open, err := running(ctx)
	return err == nil && !open && ctx.Err() == nil
}
func restoreGame(ctx context.Context, game string, running func(context.Context) (bool, error)) restoreResult {
	var result restoreResult
	if game == "" {
		return result
	}
	abs, err := filepath.Abs(game)
	if err != nil || NormalizeGame(abs) != abs {
		result.Blocked = append(result.Blocked, "not a verified game folder")
		return result
	}
	game = abs
	if err = appPlainDirectory(game); err != nil {
		result.Blocked = append(result.Blocked, err.Error())
		return result
	}
	root, err := os.OpenRoot(game)
	if err != nil {
		result.Blocked = append(result.Blocked, err.Error())
		return result
	}
	defer root.Close()
	q := restoreRun{game: game, root: root}
	if err = q.plain(restoreStorage); err != nil {
		result.Blocked = append(result.Blocked, err.Error())
		return result
	}
	dirs, err := os.ReadDir(filepath.Join(game, restoreStorage))
	if os.IsNotExist(err) {
		return result
	}
	if err != nil {
		result.Blocked = append(result.Blocked, err.Error())
		return result
	}
	for _, d := range dirs {
		// Inspect every run directory, including historical timestamp collisions.
		q.run = filepath.Join(restoreStorage, d.Name())
		if err = ctx.Err(); err != nil {
			result.Blocked = append(result.Blocked, err.Error())
			break
		}
		if !d.IsDir() {
			if d.Type()&os.ModeSymlink != 0 {
				result.Blocked = append(result.Blocked, d.Name()+": linked run")
			}
			continue
		}
		if err = q.restore(ctx, running, &result); err != nil {
			result.Blocked = append(result.Blocked, d.Name()+": "+err.Error())
		}
	}
	return result
}
func (q *restoreRun) restore(ctx context.Context, running func(context.Context) (bool, error), result *restoreResult) error {
	marker := filepath.Join(q.run, "restored.json")
	if err := q.plain(marker); err != nil {
		return err
	}
	absent, err := q.absent(filepath.ToSlash(marker))
	if err != nil {
		return err
	}
	if !absent {
		return nil
	}
	result.Seen = true
	if err = q.resolvePending(); err != nil {
		return err
	}
	manifest, err := q.readManifest("manifest.json")
	if err != nil {
		return err
	}
	groups, err := q.groups(manifest)
	if err != nil {
		return err
	}
	if err = q.preflight(groups); err != nil {
		return err
	}
	// Parse ALL receipts/intents before changing anything in this run.
	receipts := map[string]restoreOutcome{}
	intents := map[string]bool{}
	for _, g := range groups {
		key := restoreKey(g)
		var receipt restoreOutcome
		err = q.readJSON("restore-result-"+key+".json", &receipt)
		if err == nil {
			if receipt.Schema != 1 || !restoreEqualJSON(receipt.Entries, g) || (receipt.Outcome != "restored" && receipt.Outcome != "conflict" && receipt.Outcome != "mismatch") {
				return fmt.Errorf("invalid restore receipt")
			}
			receipts[key] = receipt
		} else if !os.IsNotExist(err) {
			return err
		}
		intent, e := q.readManifest("restore-intent-" + key + ".json")
		if e == nil {
			if !restoreEqualJSON(intent.Entries, g) {
				return fmt.Errorf("restore intent differs from manifest")
			}
			intents[key] = true
		} else if !os.IsNotExist(e) {
			return e
		}
	}
	var outcomes []restoreOutcome
	deferred := false
	for _, g := range groups {
		if err = ctx.Err(); err != nil {
			return err
		}
		key := restoreKey(g)
		if receipt, ok := receipts[key]; ok {
			if err = q.clearIntent(key); err != nil {
				return err
			}
			outcomes = append(outcomes, receipt)
			continue
		}
		outcome, err := q.restoreGroup(ctx, g, key, intents[key], running)
		if err != nil {
			return err
		}
		result.count(outcome)
		if outcome == "deferred" {
			deferred = true
			continue
		}
		outcomes = append(outcomes, restoreOutcome{1, g, outcome})
	}
	if deferred {
		return nil
	}
	// Every inventory entry carries its outcome, not just a run-level success bit.
	return q.publish("restored.json", struct {
		Schema   int              `json:"schema"`
		Outcomes []restoreOutcome `json:"outcomes"`
	}{1, outcomes})
}
func (q *restoreRun) restoreGroup(ctx context.Context, g []restoreEntry, key string, intent bool, running func(context.Context) (bool, error)) (string, error) {
	top := g[0]
	srcAbsent, err := q.absent(top.Source)
	if err != nil {
		return "", err
	}
	dstAbsent, err := q.absent(top.Destination)
	if err != nil {
		return "", err
	}
	finish := func(outcome string) (string, error) { return outcome, q.record(key, g, outcome) }
	if intent && !srcAbsent && dstAbsent {
		if err = q.verify(g, true); err != nil {
			return "", fmt.Errorf("interrupted restore could not be verified: %w", err)
		}
		return finish("restored")
	}
	if !srcAbsent {
		return finish("conflict")
	}
	if intent && dstAbsent {
		return "", fmt.Errorf("interrupted restore has neither source nor destination")
	}
	if err = q.verify(g, false); err != nil {
		if intent {
			return "", fmt.Errorf("interrupted restore evidence changed: %w", err)
		}
		return finish("mismatch")
	}
	sv := strings.HasPrefix(top.Source, "WTF/")
	if sv && !restoreClosedNow(ctx, running) {
		return "deferred", nil
	}
	if !intent {
		if err = q.publish("restore-intent-"+key+".json", restoreManifest{Schema: 1, Entries: g}); err != nil {
			return "", err
		}
	}
	if err = q.parents(top.Source); err != nil {
		return "", err
	}
	// Reverify the full tree and process state after journaling, immediately before
	// the root-bound no-replace rename. Unknown process state is never closed.
	if err = q.verify(g, false); err != nil {
		return "", err
	}
	if sv && !restoreClosedNow(ctx, running) {
		return "deferred", nil
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = restoreRename(q.root, filepath.FromSlash(top.Destination), filepath.FromSlash(top.Source)); err != nil {
		absent, e := q.absent(top.Source)
		if e == nil && !absent {
			return finish("conflict")
		}
		return "", err
	}
	if err = q.verify(g, true); err != nil {
		return "", fmt.Errorf("post-move verification failed: %w", err)
	}
	return finish("restored")
}

// Native startup calls this only after its update health receipt is acknowledged.
// Ordinary addon installs share this mutex. Diagnostic/once paths never call it.
func (b *nativeBridge) restoreAtStartup() {
	addonInstallMutex.Lock()
	defer addonInstallMutex.Unlock()
	b.app.mu.Lock()
	game := b.app.game
	b.app.mu.Unlock()
	result := restoreGame(b.ctx, game, b.services.gameOpen)
	b.mu.Lock()
	b.restoreNotice = result.notice()
	b.mu.Unlock()
	if note := result.notice(); note != "" {
		log.Print(note)
	}
}
