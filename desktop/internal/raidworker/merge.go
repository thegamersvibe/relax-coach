package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

type originals struct {
	Sources []Source `json:"originals"`
	Receipt string   `json:"receipt"`
}

// appInputRole is the role the site gives an uploader's own log (an app
// upload, stored as a single original); the worker's merged output is listed
// as "baseline". Only an input original can be the app's version of a night.
const appInputRole = "input"

func (c *client) sources(ctx context.Context, id string) (originals, error) {
	var o originals
	e := c.call(ctx, "originals", map[string]any{"nightId": id}, &o)
	if e != nil {
		return o, e
	}
	if len(o.Sources) < 2 || len(o.Sources) > maxSources || o.Receipt == "" {
		return o, ErrProtocol
	}
	seen := map[string]bool{}
	baselines := 0
	for _, s := range o.Sources {
		if s.Role != "input" && s.Role != "baseline" {
			return o, ErrProtocol
		}
		if s.Role == "baseline" {
			baselines++
			if baselines > 1 || len(s.Coverage) == 0 {
				return o, ErrProtocol
			}
		} else if len(s.Coverage) != 1 || s.Coverage[0] != s.Manifest.RawHash {
			return o, ErrProtocol
		}
		roots := map[string]bool{}
		for _, h := range s.Coverage {
			if !validHash(h) || h == digest(nil) || roots[h] {
				return o, ErrProtocol
			}
			roots[h] = true
		}
		if s.Manifest.validateStored() != nil || seen[s.Manifest.RawHash] {
			return o, ErrProtocol
		}
		seen[s.Manifest.RawHash] = true
	}
	sort.Slice(o.Sources, func(i, j int) bool {
		if o.Sources[i].Role != o.Sources[j].Role {
			return o.Sources[i].Role == "baseline"
		}
		return o.Sources[i].Manifest.RawHash < o.Sources[j].Manifest.RawHash
	})
	return o, nil
}
func sameSnapshot(a, b originals) bool {
	if len(a.Sources) != len(b.Sources) {
		return false
	}
	for i, s := range a.Sources {
		other := b.Sources[i]
		if s.Role != other.Role || !reflect.DeepEqual(s.Coverage, other.Coverage) || !reflect.DeepEqual(s.Manifest, other.Manifest) || len(s.Parts) != len(other.Parts) {
			return false
		}
		for j, p := range s.Parts {
			if p.Path != other.Parts[j].Path || p.Object != other.Parts[j].Object {
				return false
			}
		}
	}
	return true
}

// mergeReference selects an initial reference, or preserves the issued baseline
// and replaces only strictly more complete matched boss segments on growth.
func (c *client) mergeReference(ctx context.Context, conf Config, st *state, id string, s *Summary) error {
	return c.mergePublication(ctx, conf, st, id, s, "", false)
}

// removeWork deletes a merge attempt's work dir once the attempt returns (a
// test seam, like buildNights).
var removeWork = os.RemoveAll

// reserved: the resume's finish answered parts_pending, the site's evidence
// that it holds an incomplete row of ours for resumeHash. Only then may the
// resume ask restart (D1 below).
func (c *client) mergePublication(ctx context.Context, conf Config, st *state, id string, s *Summary, resumeHash string, reserved bool) error {
	if !validHash(id) {
		return ErrProtocol
	}
	issued, e := c.sources(ctx, id)
	if e != nil {
		return e
	}
	// The run's one config: the officers' saved rules and the hosted baseline
	// from score_config, over the built-in files (score_config.go). Read once
	// the night has sources, so a night that cannot be merged spends no call.
	rules, e := c.scoreRules(ctx, conf, st, s)
	if e != nil {
		return e
	}
	work, e := os.MkdirTemp(st.dir, "work-")
	if e != nil {
		return ErrLocal
	}
	defer removeWork(work)
	b, e := c.buildNight(ctx, conf, *rules, work, id, issued, func() (originals, error) { return c.sources(ctx, id) }, 2, s, func(h string) {
		s.Dropped++
		s.DroppedSources = append(s.DroppedSources, DroppedSource{id, h})
	})
	if e != nil {
		return e
	}
	reports, best, chosen, output := b.reports, b.best, b.chosen, b.output
	if b.mismatch {
		// start validates its envelope before processing source_mismatch. These
		// report-only descriptors describe actual synthetic bytes, and are NEVER
		// uploaded: any response except the required persisted 409 is refused.
		m := issued.Sources[0].Manifest
		m.NightIDs = []string{id}
		blob := gzipBytes([]byte("{}"))
		p := PackManifest{FormatVersion: 1, Revision: digest([]byte("report-only")), Browse: Object{SHA256: digest(blob), Bytes: int64(len(blob))}, Fights: []FightObject{}, TotalBytes: int64(len(blob))}
		e = c.call(ctx, "upload", map[string]any{"action": "start", "receipt": issued.Receipt, "manifest": m, "pack": p, "sourceResults": reports}, nil)
		if e == ErrMismatch {
			s.Mismatched++
			return nil
		}
		if e == nil {
			return ErrProtocol
		}
		return e
	}
	// The pack for exactly these night bytes: the operator's RAID_WORKER_PACK_DIR
	// override when set, else the app pipeline's format-2 pack (no extras) for the trimmed
	// log, whose night must equal best.Night. Any failure stops here, before start.
	pack, e := publicationPack(ctx, conf, b.rules, work, output, best)
	s.notePack(id, pack, e)
	if e != nil {
		return e
	}
	fresh, e := c.sources(ctx, id)
	if e != nil {
		return e
	}
	if !sameSnapshot(issued, fresh) {
		return ErrChanged
	}
	// Preserve the original receipt: it fences scored revision/coverage changes
	// that a byte-identical refreshed source descriptor cannot expose.
	fresh.Receipt = issued.Receipt
	issued = fresh
	manifest, rawFiles, rawObjects, e := encodeRawFile(ctx, work, output, id, chosen.Manifest.Logger)
	if e != nil {
		return e
	}
	if manifest.RawHash != best.RawHash {
		return ErrIntegrity
	}
	draftPath := filepath.Join(work, "night.json.gz")
	if os.WriteFile(draftPath, gzipBytes(best.Night.Bytes), 0600) != nil {
		return ErrLocal
	}
	if st.scored[manifest.RawHash] {
		// This run already retired the same output as server_scored (a
		// hash-only legacy entry, which names no night to hold). Hold the
		// night now; send neither start nor finish again.
		if e = st.holdServerScored(id); e != nil {
			return e
		}
		return errServerScored
	}
	// Journal before the first allocating call. A lost reply is resumed from the
	// site's exact immutable descriptors, not by replaying saved signed URLs.
	if resumeHash != "" && manifest.RawHash != resumeHash {
		return ErrChanged
	}
	config, e := c.configIdentity(ctx, conf, st, s)
	if e != nil {
		return e
	}
	restarted := false
	if old, ok := st.pending[resumeHash]; ok && reserved && !sameBuild(old, config) {
		// D1: this resume rebuilt the night with this build and this run's
		// score config. If either differs from the entry's (another worker
		// build; officers saved new rules or a new baseline; an entry
		// without the fields predates them), the bytes may differ while the
		// site's pending merged row keeps the old pack, and every start
		// would answer upload_conflict until retention (0028:458-459).
		// Release that row (S-C.2 restart) and start afresh; a site without
		// restart retires the entry and the night returns through waiting.
		// Without that evidence (an unacked entry whose finish answered
		// complete, a legacy conflict entry whose finish answered
		// not_found) there is no row of ours to release: start below
		// re-establishes the identity, and its reply or 409 is classified
		// as on a first try. Restart there would answer 400 invalid_action
		// on a site without it (the rescore dropped as publication_stale)
		// and 403 forbidden for a row that is not ours (a token refusal).
		switch e = c.restart(ctx, resumeHash); e {
		case nil, errNotFound:
			s.Restarted++
			restarted = true
		case errInvalidAction:
			return errPublicationStale
		case errUploadConflict:
			// The site has no pending row of ours to release (restart
			// refuses a complete row, 0040:45), e.g. the row completed
			// after finish answered parts_pending. Nothing was restarted:
			// start below re-establishes the identity (an accepted reply,
			// or a 409 classified as usual).
		default:
			return e
		}
	}
	entry, had := st.pending[manifest.RawHash]
	entry.NightID = id
	// An entry another build or config journaled keeps that identity until
	// a start succeeds or restart released its row: a rebuild from waiting
	// whose start then conflicts must leave the next resume able to see the
	// difference and restart (D1).
	keepIdentity := had && !restarted && !sameBuild(entry, config)
	if !keepIdentity {
		entry.Engine, entry.Config = Version, config
	}
	// Until the site acknowledges this start, a complete for the hash proves
	// nothing about this publication (state.go, StartUnacked).
	entry.StartUnacked = true
	st.pending[manifest.RawHash] = entry
	if e = st.save(); e != nil {
		return e
	}
	var reply json.RawMessage
	e = c.call(ctx, "upload", map[string]any{"action": "start", "receipt": issued.Receipt, "manifest": manifest, "pack": pack.Manifest, "sourceResults": reports}, &reply)
	if e == errUploadConflict {
		// originals exposes only complete, whole-verified rows. Read it again
		// after the collision; do not treat an arbitrary conflict as completion.
		existing, err := c.sources(ctx, id)
		if err != nil {
			return err
		}
		if !sameSnapshot(issued, existing) {
			return ErrChanged
		}
		for _, source := range existing.Sources {
			if source.Manifest.RawHash == manifest.RawHash && source.Manifest.RawBytes == manifest.RawBytes {
				for _, report := range reports {
					if report.RawHash == manifest.RawHash && report.Status == "verified" {
						// A complete original with these bytes proves the log
						// exists, not that this night was published: its pack
						// may come from other rules. finish answers for the
						// raw hash, and complete only for this token's own
						// row (the site forbids any other token's).
						//
						// A baseline (a worker's merged output) is never this
						// intent's row: start would not 409 on our own row
						// with the same manifest. Nor does the 409 imply
						// another worker binary or format: the same worker
						// and raw manifest give a different pack revision
						// under other rules. Record the collision before
						// asking, so a
						// complete met later (reconciliation) is never taken
						// as this publication. Then: complete is this token's
						// earlier version of the same bytes. It stays: retire
						// the entry now as worker_version_kept, terminal and
						// never merged, and hold the night like
						// app_version_kept. Rescoring it is the score-job
						// path's work. forbidden is another token's row
						// (before a rotation), not_found or parts_pending no
						// finished row of ours: the entry stays pending as
						// upload_conflict under backoff, and reconciliation
						// settles it later (publication_forbidden retires).
						// server_scored retires the entry and holds the
						// night on either branch, as after the upload.
						// Any other answer is the night's failure, as below.
						// The 409 is classified here: the entry's start is
						// acknowledged (StartUnacked cleared in the same save).
						entry.StartUnacked = false
						if source.Role != appInputRole {
							entry.ConflictReason = collisionBaselineMatch
							st.pending[manifest.RawHash] = entry
							if err := st.save(); err != nil {
								return err
							}
							fe := c.finish(ctx, manifest.RawHash)
							if fe == nil {
								return st.retireKept(s, manifest.RawHash, id, errWorkerVersionKept)
							}
							if fe == errServerScored {
								return st.retireServerScored(s, manifest.RawHash, id)
							}
							if fe == errNotFound || fe == errPartsPending || fe == errFinishForbidden {
								return errUploadConflict
							}
							return fe
						}
						// An input original. Count it merged only when finish
						// says our row for this hash is complete. Our row still
						// unfinished (parts_pending) stays pending, reported as
						// the conflict. No row of ours at all (not_found): the
						// original is an uploader's own log (the app's) and the
						// site keeps it, so the app's version of the night
						// stays. Retire the entry now as app_version_kept,
						// terminal and never merged, and mark the night so
						// later runs skip it while waiting still offers it.
						// Rescoring the night under the current rules is the
						// score-job path's, not this journal's.
						st.pending[manifest.RawHash] = entry
						if err := st.save(); err != nil {
							return err
						}
						fe := c.finish(ctx, manifest.RawHash)
						if fe == errNotFound {
							return st.retireKept(s, manifest.RawHash, id, errAppVersionKept)
						}
						if fe == errServerScored {
							return st.retireServerScored(s, manifest.RawHash, id)
						}
						if fe == errPartsPending || fe == errFinishForbidden {
							return errUploadConflict
						} else if fe != nil {
							return fe
						}
						delete(st.pending, manifest.RawHash)
						if err := st.save(); err != nil {
							return err
						}
						s.Merged++ // proved published; no PUT/confirm or manifest rewrite
						return nil
					}
				}
			}
		}
		if restarted {
			// The site answered restart, yet still refuses the fresh start:
			// it kept the released row (abandoned, deleted_at set) under the
			// same key until retention. Retrying cannot succeed before then,
			// so retire the entry as stale (no backoff); the night comes back
			// through waiting, never another restart for it.
			delete(st.pending, manifest.RawHash)
			if err := st.save(); err != nil {
				return err
			}
			return errPublicationStale
		}
	}
	if e != nil {
		if e == ErrSourceLimit || e == ErrChanged {
			// The site refused before allocation. Do not leave a terminal
			// capacity refusal in the durable publication retry journal.
			delete(st.pending, manifest.RawHash)
			if err := st.save(); err != nil {
				return err
			}
		}
		return e
	}
	packObjects := []Object{pack.Manifest.Browse}
	for _, o := range pack.Manifest.Fights {
		packObjects = append(packObjects, o.Object)
	}
	// Any other reply (no status, an unknown one, pending without valid
	// upload descriptors, or one decodeStarted refuses: an error key, a
	// duplicate or case-folded key) is outside the contract: the start stays
	// unacknowledged on disk, so a later complete for the hash is not taken
	// as this publication.
	started, e := decodeStarted(reply)
	if e != nil || started.RawHash != manifest.RawHash || !startAccepted(started, rawObjects, packObjects) {
		return ErrProtocol
	}
	if keepIdentity {
		// The site admitted this build's pack: the entry is ours now.
		entry.Engine, entry.Config = Version, config
		st.pending[manifest.RawHash] = entry
		if e = st.save(); e != nil {
			return e
		}
	}
	if started.Status != "complete" {
		// The site accepted this start (pending, with valid upload
		// descriptors): journal the acknowledgement before uploading, so a
		// later complete for the hash settles it. A complete reply settles
		// it below.
		entry.StartUnacked = false
		st.pending[manifest.RawHash] = entry
		if e = st.save(); e != nil {
			return e
		}
		if e = c.uploadParts(ctx, manifest.RawHash, "raw", started.Uploads, rawFiles, rawObjects); e != nil {
			return e
		}
		if e = c.uploadParts(ctx, manifest.RawHash, "pack", started.PackUploads, pack.Files, packObjects); e != nil {
			return e
		}
		if started.NightUpload == nil {
			return ErrRetry
		}
		d := started.NightUpload
		switch d.State {
		case "missing":
			if e = c.put(ctx, d.SignedURL, draftPath); e != nil {
				return e
			}
		case "uploaded":
			if d.SignedURL != "" {
				return ErrProtocol
			}
		default:
			return ErrProtocol
		}
		if e = c.finish(ctx, manifest.RawHash); e == errServerScored {
			// Settled: the site keeps its server-scored night. Retire the
			// entry (never merged) and hold the night (holdServerScored).
			return st.retireServerScored(s, manifest.RawHash, id)
		} else if e != nil {
			return e
		}
	}
	delete(st.pending, manifest.RawHash)
	if e = st.save(); e != nil {
		return e
	}
	s.Merged++
	return nil
}
func gzipBytes(b []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}

// builtNight is one night built from its issued sources: the trimmed night
// log (output), its analysis, the chosen reference source and the per-source
// reports. mismatch means a source's bytes did not match its manifest; only
// reports are set then.
type builtNight struct {
	reports  []SourceResult
	best     Analysis
	chosen   Source
	output   string
	dropped  []string
	mismatch bool
	// rules are the job's rules held to the night's one dated snapshot
	// (cfg.Config.Pin); the pack must be built with them.
	rules cfg.Config
}

// buildNight composes the issued sources as a merge does (a baseline keeps its
// fights and takes only strictly more complete ones; otherwise the most
// complete input is the reference), trims the result to the night and checks
// the trimmed night is the same night. refresh re-reads the sources for fresh
// capabilities; any change of the snapshot is sources_changed. At least
// minVerified sources must contain the night (insufficient_matching_sources).
func (c *client) buildNight(ctx context.Context, conf Config, rules cfg.Config, work, id string, issued originals, refresh func() (originals, error), minVerified int, s *Summary, onDrop func(rawHash string)) (builtNight, error) {
	var dropped []string
	reports := []SourceResult{}
	var best Analysis
	var chosen Source
	var reference string
	var assembler *fightAssembler
	verified := 0
	mismatch := false
	var firstPull, lastPull int64 // the verified sources' first boss pulls, UTC
	for i, source := range issued.Sources {
		// Refresh expiring capabilities before each source, but never cross attempts.
		fresh, e := refresh()
		if e != nil {
			return builtNight{}, e
		}
		if !sameSnapshot(issued, fresh) {
			return builtNight{}, ErrChanged
		}
		source = fresh.Sources[i]
		path := filepath.Join(work, "input.log")
		if source.Role == "baseline" {
			path = filepath.Join(work, "baseline.log")
		}
		f, e := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0600)
		if e != nil {
			return builtNight{}, ErrLocal
		}
		observed, e := c.observeRefreshing(ctx, source, f, func() (Source, error) {
			fresh, e := refresh()
			if e != nil {
				return Source{}, e
			}
			if !sameSnapshot(issued, fresh) {
				return Source{}, ErrChanged
			}
			return fresh.Sources[i], nil
		})
		if e != nil {
			f.Close()
			return builtNight{}, e
		}
		if observed.Hash != source.Manifest.RawHash || observed.Bytes != source.Manifest.RawBytes {
			reports = append(reports, SourceResult{source.Manifest.RawHash, "raw_hash_mismatch"})
			mismatch = true
			f.Close()
			continue
		}
		if _, e = f.Seek(0, 0); e != nil {
			f.Close()
			return builtNight{}, ErrLocal
		}
		runs, e := analyze(ctx, f, rules, conf.MemoryBytes)
		f.Close()
		if e != nil {
			return builtNight{}, e
		}
		var candidate *Analysis
		for _, a := range runs {
			if a.matches(id) {
				if a.Ambiguous {
					// The app refuses this run, so this source's part of
					// the night is unknown: fail the job; never report
					// the source dropped and publish from the others.
					return builtNight{}, ErrAmbiguousClock
				}
				if candidate != nil {
					return builtNight{}, ErrProtocol
				}
				copy := a
				candidate = &copy
			}
		}
		status := "dropped"
		if candidate != nil {
			status = "verified"
			if verified == 0 {
				firstPull, lastPull = candidate.pullMs, candidate.pullMs
			}
			firstPull, lastPull = min(firstPull, candidate.pullMs), max(lastPull, candidate.pullMs)
			verified++
			if source.Role == "baseline" {
				assembler, e = newFightAssembler(work, path, *candidate)
				if e != nil {
					return builtNight{}, e
				}
				best = *candidate
				chosen = source
				reference = path
			} else if assembler != nil {
				if e = assembler.consider(ctx, path, *candidate); e != nil {
					return builtNight{}, e
				}
			} else if chosen.Manifest.RawHash == "" || candidate.better(best) {
				best = *candidate
				chosen = source
				if reference != "" && os.Remove(reference) != nil {
					return builtNight{}, ErrLocal
				}
				reference = filepath.Join(work, "reference.log")
				if os.Rename(path, reference) != nil {
					return builtNight{}, ErrLocal
				}
			}
		} else {
			if source.Role == "baseline" {
				return builtNight{}, ErrMembership
			}
			dropped = append(dropped, source.Manifest.RawHash)
			if onDrop != nil {
				onDrop(source.Manifest.RawHash)
			}
		}
		reports = append(reports, SourceResult{source.Manifest.RawHash, status})
	}
	if mismatch {
		return builtNight{reports: reports, mismatch: true}, nil
	}
	if verified < minVerified {
		return builtNight{}, ErrMembership
	}
	// One night, one dated snapshot. Sources whose clocks fall on two sides of
	// a change are read again with the earliest first pull's row for all, so
	// neither the order nor the reference decides. Held rules have one row, so
	// this happens once; the drops are already reported.
	split := !rules.SameEra(firstPull, lastPull)
	rules = rules.Pin(firstPull)
	if split {
		return c.buildNight(ctx, conf, rules, work, id, issued, refresh, minVerified, s, nil)
	}
	if assembler != nil {
		path, changed, ce := assembler.compose(ctx)
		if ce != nil {
			return builtNight{}, ce
		}
		if changed {
			f, ce := os.Open(path)
			if ce != nil {
				return builtNight{}, ErrLocal
			}
			runs, ce := analyze(ctx, f, rules, conf.MemoryBytes)
			f.Close()
			if ce != nil {
				return builtNight{}, ce
			}
			derived := firstMatch(runs, id)
			if derived == nil || !assembler.accepts(*derived) {
				if s != nil {
					s.Fallbacks++
				}
			} else {
				best = *derived
				reference = path
			}
		}
	}
	// Output identity and scores belong to these exact night bytes, not the
	// input file. Even a byte-identical composition takes this trimming path.
	output, e := trimNight(ctx, work, reference, best)
	if e != nil {
		return builtNight{}, e
	}
	f, e := os.Open(output)
	if e != nil {
		return builtNight{}, ErrLocal
	}
	runs, e := analyze(ctx, f, rules, conf.MemoryBytes)
	f.Close()
	if e != nil {
		return builtNight{}, e
	}
	if e = trimmedNightEquivalent(best, runs); e != nil {
		return builtNight{}, e
	}
	best = unambiguous(runs)[0] // the run the check accepted, never an ambiguous one
	return builtNight{reports: reports, best: best, chosen: chosen, output: output, dropped: dropped, rules: rules}, nil
}

// firstMatch is the first run for night id whose clock is not ambiguous
// (the composed re-analysis never takes an ambiguous run).
func firstMatch(runs []Analysis, id string) *Analysis {
	for _, a := range runs {
		if a.matches(id) && !a.Ambiguous {
			copy := a
			return &copy
		}
	}
	return nil
}
