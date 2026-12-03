package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func localFutureFeeds(stamp int) map[string]string {
	return map[string]string{
		"Data.lua":     seedFixture(stamp),
		"FarmData.lua": withFeedTime(farmFeedFixture, 1794385517, stamp),
		"History.lua":  withFeedTime(historyFixture, 1794385517, stamp),
	}
}

func TestAHPLocalFutureReplaced(t *testing.T) {
	const now = 1796311086
	for _, stamp := range []int{now + 86401, 99999999999} {
		t.Run(fmt.Sprint(stamp), func(t *testing.T) {
			local := localFutureFeeds(stamp)
			local["AHProfit.toc"], local["Core.lua"] = ahpTestTOC, "-- keep code"
			game, dir := ahpGame(t, local)
			valid := localFutureFeeds(now)
			fs, fetch := newFeedServer(t, valid)
			st := syncAHProfitPrices(context.Background(), fetch, game, time.Unix(now, 0), nil)
			if st.Err != "" || len(st.Written) != 3 || st.Feed.Unix() != now || st.Updated.IsZero() {
				t.Errorf("future local file froze update or poisoned status: %+v", st)
			}
			for name, want := range valid {
				if fs.inm[name] != "" {
					t.Errorf("%s: invalid local time sent as ETag: %q", name, fs.inm[name])
				}
				if got := readText(t, filepath.Join(dir, name)); got != want {
					t.Errorf("%s: valid download did not replace future local file", name)
				}
			}
			if readText(t, filepath.Join(dir, "Core.lua")) != "-- keep code" {
				t.Fatal("addon code changed")
			}
		})
	}
}

func TestAHPLocalFutureStatusAndRetention(t *testing.T) {
	const now = 1796311086
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusNotModified, http.StatusOK} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			local := localFutureFeeds(99999999999)
			local["AHProfit.toc"] = ahpTestTOC
			game, dir := ahpGame(t, local)
			fs, fetch := newFeedServer(t, map[string]string{"Data.lua": "bad data", "FarmData.lua": "bad data", "History.lua": "bad data"})
			fs.status = status
			st := syncAHProfitPrices(context.Background(), fetch, game, time.Unix(now, 0), nil)
			if !st.Feed.IsZero() || strings.Contains(st.Text(), "Prices on disk are from") || len(st.Written) != 0 || !st.Updated.IsZero() {
				t.Errorf("invalid local time advertised as fresh: %+v / %s", st, st.Text())
			}
			for name, want := range local {
				if readText(t, filepath.Join(dir, name)) != want {
					t.Errorf("%s removed or edited without a valid replacement", name)
				}
			}
		})
	}
}

func TestAHPLocalFutureBoundary(t *testing.T) {
	const now = 1796311086
	for _, stamp := range []int{now, now + 86400} {
		t.Run(fmt.Sprint(stamp), func(t *testing.T) {
			local := localFutureFeeds(stamp)
			local["AHProfit.toc"] = ahpTestTOC
			game, dir := ahpGame(t, local)
			fs, fetch := newFeedServer(t, localFutureFeeds(now-1))
			st := syncAHProfitPrices(context.Background(), fetch, game, time.Unix(now, 0), nil)
			if st.Err != "" || len(st.Written) != 0 || st.Feed.Unix() != int64(stamp) {
				t.Fatalf("valid boundary not preserved: %+v", st)
			}
			for name, want := range localFutureFeeds(stamp) {
				if fs.inm[name] != fmt.Sprintf("\"%d\"", stamp) || readText(t, filepath.Join(dir, name)) != want {
					t.Errorf("%s valid local version lost", name)
				}
			}
		})
	}
}

func TestAHPLocalFutureRecheckedUnderClaim(t *testing.T) {
	const now = 1796311086
	local := localFutureFeeds(now - 1)
	local["AHProfit.toc"] = ahpTestTOC
	game, dir := ahpGame(t, local)
	valid := localFutureFeeds(now)
	_, fetch := newFeedServer(t, valid)
	claims, released := 0, 0
	claim := func() (func(), error) {
		claims++
		// Another writer poisons the local timestamps after downloads finish.
		for name, body := range localFutureFeeds(99999999999) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
				t.Fatal(err)
			}
		}
		return func() { released++ }, nil
	}
	st := syncAHProfitPrices(context.Background(), fetch, game, time.Unix(now, 0), claim)
	if st.Err != "" || len(st.Written) != 3 || st.Feed.Unix() != now || claims != 1 || released != 1 {
		t.Fatalf("write-phase timestamp recheck froze replacement: %+v", st)
	}
	for name, want := range valid {
		if readText(t, filepath.Join(dir, name)) != want {
			t.Errorf("%s not replaced", name)
		}
	}
}
