package upload

import (
	"context"
	"errors"
	"time"
)

type finishProgressKey struct{}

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
func (c *Client) finishRaw(ctx context.Context, p *Prepared, remote rawRemote) (rawSummary, error) {
	work, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	delay := 5 * c.backoff
	stalled := 0
	var last FinishProgress
	for attempt := 0; attempt < MaxParts+3; attempt++ {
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
				}
				last = progress
				if report, ok := ctx.Value(finishProgressKey{}).(func(FinishProgress)); ok {
					report(progress)
				}
			}
		}
		if stalled >= 8 || attempt+1 == MaxParts+3 {
			break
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
	return rawSummary{}, errFinishExhausted
}
