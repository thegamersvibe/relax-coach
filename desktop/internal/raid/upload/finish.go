package upload

import (
	"context"
	"errors"
	"time"
)

type finishProgressKey struct{}

// Managed uploads yield between whole-file polls; direct callers retain their
// cancellable wait. The boolean also carries the durable verified-prefix state.
type verificationKey struct{}
type verificationWait struct {
	progress FinishProgress
	unit     time.Duration
}

func (w *verificationWait) Error() string { return w.progress.text() }

func validCheckpoint(progress FinishProgress, manifest Manifest) bool {
	if !progress.valid() || progress.TotalParts != manifest.PartCount || len(manifest.Parts) != manifest.PartCount {
		return false
	}
	var bytes int64
	for _, part := range manifest.Parts[:progress.VerifiedParts] {
		bytes += part.RawBytes
	}
	return progress.VerifiedRawBytes == bytes
}

// A retry of finish never reissues start or uploads a confirmed part. The site
// owns its durable checkpoint; the client retains its queue until completion.
func (c *Client) finishRaw(ctx context.Context, p *Prepared, remote rawRemote, verifying bool) (rawSummary, error) {
	work, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	report := func(progress FinishProgress) {
		if show, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
			show(progress)
		}
	}
	if verifying {
		cancel()
		work = ctx
		report(FinishProgress{VerifiedParts: p.Manifest.PartCount, TotalParts: p.Manifest.PartCount, VerifiedRawBytes: p.Manifest.RawBytes, WholeFile: "pending"})
	}
	delay := 5 * c.backoff
	stalled, attempts, waits := 0, 0, 0
	var last FinishProgress
	for {
		if err := p.Unchanged(time.Now()); err != nil {
			return rawSummary{}, err
		}
		done, err := remote.finish(work, p.Manifest.RawHash)
		if err == nil {
			return done, nil
		}
		if ctx.Err() != nil {
			return rawSummary{}, ctx.Err()
		}
		if work.Err() != nil {
			return rawSummary{}, errFinishExhausted
		}
		if !retryable(err) {
			return rawSummary{}, err
		}
		stalled++
		var refusal *Refusal
		if errors.As(err, &refusal) && refusal.Progress != nil {
			progress := *refusal.Progress
			if validCheckpoint(progress, p.Manifest) && progress.VerifiedParts >= last.VerifiedParts && progress.VerifiedRawBytes >= last.VerifiedRawBytes {
				if progress.VerifiedParts > last.VerifiedParts && progress.VerifiedRawBytes > last.VerifiedRawBytes {
					stalled = 0
					if e := rawStepSucceeded(ctx); e != nil {
						return rawSummary{}, e
					}
				}
				last = progress
				report(progress)
				if progress.WholeFile == "pending" && progress.VerifiedParts == progress.TotalParts {
					verifying = true
					cancel()
					work = ctx
				}
			}
		}
		if verifying {
			if _, managed := ctx.Value(verificationKey{}).(bool); managed {
				return rawSummary{}, &verificationWait{
					progress: FinishProgress{VerifiedParts: p.Manifest.PartCount, TotalParts: p.Manifest.PartCount, VerifiedRawBytes: p.Manifest.RawBytes, WholeFile: "pending"},
					unit:     c.backoff,
				}
			}
			// The worker has its own lifetime. Neither unchanged counters nor
			// progress-free backend replies exhaust the ordinary finish batch.
			// Keep request timeouts and caller cancellation, with a 30-minute cap.
			waits++
			if err := pause(ctx, recoveryDelay(waits)/time.Second*c.backoff); err != nil {
				return rawSummary{}, err
			}
			continue
		}
		attempts++
		if stalled >= 8 || attempts == MaxParts+3 {
			return rawSummary{}, errFinishExhausted
		}
		if err := pause(work, delay); err != nil {
			if ctx.Err() != nil {
				return rawSummary{}, ctx.Err()
			}
			return rawSummary{}, errFinishExhausted
		}
		delay *= 2
		if delay > 30*time.Second {
			delay = 30 * time.Second
		}
	}
}
