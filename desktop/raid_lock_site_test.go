package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

type raidSiteTransport struct {
	nativeUploadFake
	identity upload.Identity
}

func (f raidSiteTransport) Me(context.Context) (upload.Identity, error) {
	return f.identity, nil
}

func TestRaidSiteOfficerSaveUnion(t *testing.T) {
	for _, save := range []bool{false, true} {
		for _, identity := range []upload.Identity{
			{Role: "member"},
			{Role: "officer", IsOfficer: true},
			{Role: "admin", IsOfficer: true},
			{Role: "officer"},
			{Role: "admin"},
			{Role: "member", IsOfficer: true},
			{Role: "unknown", IsOfficer: true},
		} {
			t.Run(fmt.Sprintf("save=%t/%s/flag=%t", save, identity.Role, identity.IsOfficer), func(t *testing.T) {
				accountConfigEnv(t)
				game := filepath.Join(t.TempDir(), "_forever_")
				accountSave(t, game, "A#1", "Alpha")
				body := officerSave()
				if !save {
					body = strings.Replace(body, `"officer"`, `"member"`, 1)
				}
				raidRankSave(t, game, "A#1", body)
				m, err := upload.NewManager(t.TempDir(), raidSiteTransport{identity: identity})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(m.Close)
				m.Start()
				deadline := time.Now().Add(3 * time.Second)
				for m.Status().Role == "" && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
				if m.Status().Role != identity.Role {
					t.Fatal("identity did not settle")
				}
				a := &App{raidNow: raidTestClock}
				a.setGame(game)
				b := newNativeBridge(a, true, nativeServices{uploads: m})
				t.Cleanup(b.Close)
				allowed := save || identity.IsOfficer && (identity.Role == "officer" || identity.Role == "admin")
				assertRaidAdmission(t, a, b, allowed, false)
				if allowed {
					log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
					raidOpeningLog(t, log, 99)
					if html := raidCallHTML(t, b, "raidOpen", log); !strings.Contains(html, "Unlisted instance 99") {
						t.Fatal("admitted page could not open a night")
					}
				}
			})
		}
	}
}
