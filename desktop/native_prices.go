package main

import (
	"context"
	"errors"
	"time"
)

// ahpRetryEvery: next try while startup restore or another addon operation
// owns the AddOns folder (at most 3 small requests per try).
var ahpRetryEvery = 2 * time.Minute

// startPriceSync runs the AH Profit price sync in the background: after the
// startup health/restore step, then every ahpSyncEvery, and again right after
// the game folder changes. It is off with -no-update. Close cancels and joins it.
func (b *nativeBridge) startPriceSync() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.pricesKick != nil {
		return
	}
	if b.disabled {
		b.prices = ahpSyncStatus{Off: "-no-update"}
		return
	}
	if b.services.syncPrices == nil {
		b.services.syncPrices = func(ctx context.Context, game string, claim ahpClaim) ahpSyncStatus {
			return syncAHProfitPrices(ctx, newAHPFetcher(), game, time.Now(), claim)
		}
	}
	b.pricesKick = make(chan struct{}, 1)
	b.pricesKick <- struct{}{}
	b.workers.Add(1)
	go b.priceLoop(b.services.syncPrices, b.pricesKick)
}

// kickPriceSyncLocked asks for a sync now (b.mu held; never blocks).
func (b *nativeBridge) kickPriceSyncLocked() {
	if b.pricesKick == nil {
		return
	}
	select {
	case b.pricesKick <- struct{}{}:
	default:
	}
}

// claimPriceWrite admits the price write phase under the same rule as every
// other addon operation, and only after the startup health/restore step.
func (b *nativeBridge) claimPriceWrite() (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, errors.New("application is closing")
	}
	if !b.healthSent || b.busy || b.appBusy || b.appRestarting || b.healthPending {
		return nil, errAHPBusy
	}
	b.busy = true
	return b.finishUpdate, nil
}

func (b *nativeBridge) priceLoop(sync func(context.Context, string, ahpClaim) ahpSyncStatus, kick chan struct{}) {
	defer b.workers.Done()
	tick := time.NewTicker(ahpSyncEvery)
	defer tick.Stop()
	retry := time.NewTimer(time.Hour)
	retry.Stop()
	defer retry.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-tick.C:
		case <-kick:
		case <-retry.C:
		}
		b.mu.Lock()
		started := b.healthSent
		b.mu.Unlock()
		if !started { // the startup restore may still move addon folders
			retry.Reset(ahpRetryEvery)
			continue
		}
		b.app.mu.Lock()
		game := b.app.game
		b.app.mu.Unlock()
		st := sync(b.ctx, game, b.claimPriceWrite)
		if b.ctx.Err() != nil {
			return
		}
		if st.Busy {
			retry.Reset(ahpRetryEvery)
			continue
		}
		b.mu.Lock()
		// Keep the last write time and last success for the same folder.
		if prev := b.prices; prev.Game == st.Game && !st.Missing {
			if st.Updated.IsZero() {
				st.Updated = prev.Updated
			}
			if st.LastGood.IsZero() {
				st.LastGood = prev.LastGood
			}
		}
		b.prices = st
		b.mu.Unlock()
	}
}

// priceSyncTextLocked is the status line for the current game folder.
func (b *nativeBridge) priceSyncTextLocked(game string) string {
	if (b.prices.Off == "" && b.prices.Game != game) || ahpTarget(game) == "" {
		return ""
	}
	return b.prices.Text()
}
