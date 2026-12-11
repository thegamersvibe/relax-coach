package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// A local site exercises the real token and identity lifecycle without uploads.
func raidIdentityApp(t *testing.T, save bool, observe ...func(*http.Request)) (*App, *nativeBridge, *upload.Client, *atomic.Int32, func()) {
	t.Helper()
	accountConfigEnv(t)
	var response, device atomic.Int32
	var base string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, f := range observe {
			f(r)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/companion/link/start":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "ABCD2345", "pollToken": "synthetic-poll", "expiresAt": time.Now().Add(time.Minute), "approveUrl": base + "/link?code=ABCD2345"})
		case "/api/companion/link/poll":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "approved", "deviceToken": fmt.Sprintf("synthetic-device-%d", device.Add(1)), "deviceId": "synthetic-device"})
		case "/api/companion/me":
			switch response.Load() {
			case 0:
				_ = json.NewEncoder(w).Encode(upload.Identity{Role: "officer", IsOfficer: true})
			case 1:
				_ = json.NewEncoder(w).Encode(upload.Identity{Role: "member"})
			case 2:
				_, _ = w.Write([]byte("not JSON"))
			case 3:
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "revoked"})
			}
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	base = site.URL
	t.Cleanup(site.Close)
	c, err := upload.NewClient(base, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := func() {
		t.Helper()
		pending, err := c.StartLink(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if done, err := c.PollLink(context.Background(), pending); err != nil || !done {
			t.Fatalf("link failed: %v", err)
		}
	}
	link()
	m, err := upload.NewManager(t.TempDir(), c)
	if err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(t.TempDir(), "_forever_")
	accountSave(t, game, "A#1", "Alpha")
	body := officerSave()
	if !save {
		body = strings.Replace(body, `"officer"`, `"member"`, 1)
	}
	raidRankSave(t, game, "A#1", body)
	a := &App{raidNow: raidTestClock}
	a.setGame(game)
	b := newNativeBridge(a, true, nativeServices{uploads: m})
	t.Cleanup(b.Close)
	return a, b, c, &response, link
}

func TestRaidSiteOfficerLifecycle(t *testing.T) {
	for _, save := range []bool{false, true} {
		t.Run(fmt.Sprint(save), func(t *testing.T) {
			a, b, client, response, link := raidIdentityApp(t, save)
			assertRaidAdmission(t, a, b, save, false) // no reply in this run
			for _, step := range []struct {
				name           string
				response       int32
				allowed, fails bool
			}{
				{"officer", 0, true, false},
				{"later member", 1, save, false},
				{"officer again", 0, true, false},
				{"failed identity", 2, save, true},
				{"officer before unlink", 0, true, false},
				{"unlink", 3, save, true},
			} {
				response.Store(step.response)
				_, err := client.Me(context.Background())
				if (err != nil) != step.fails {
					t.Fatalf("%s: unexpected identity result: %v", step.name, err)
				}
				// Direct route first: a refresh must not be needed for revocation.
				result, err := b.Call("raidPage", nil)
				if (err == nil && result != nil) != step.allowed {
					t.Fatalf("%s: route admission differs from save OR site", step.name)
				}
				assertRaidAdmission(t, a, b, step.allowed, false)
			}
			link()
			assertRaidAdmission(t, a, b, save, false) // a link is not an identity reply
			response.Store(1)
			if _, err := client.Me(context.Background()); err != nil {
				t.Fatal(err)
			}
			assertRaidAdmission(t, a, b, save, false)
		})
	}
}

func TestRaidSiteOfficerPreservesBoundedSelectedPrep(t *testing.T) {
	a, b, client, _, _ := raidIdentityApp(t, false)
	if _, err := client.Me(context.Background()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.game, "WTF", "Account", a.account, "SavedVariables", "RelaxRaid.lua")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	data, err := a.raidSaveLocked()
	a.mu.Unlock()
	if err != nil || !bytes.Equal(data, original) {
		t.Fatal("site unlock discarded the selected member's prep bytes")
	}
	for _, body := range []string{"malformed", strings.Repeat(" ", raidSaveMaxBytes+1)} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		assertRaidAdmission(t, a, b, true, false)
		a.mu.Lock()
		data, err := a.raidSaveLocked()
		a.mu.Unlock()
		if err != nil || (len(body) > raidSaveMaxBytes && data != nil) {
			t.Fatal("site admission retained oversized preparation bytes")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	assertRaidAdmission(t, a, b, true, false)
	log := filepath.Join(t.TempDir(), "synthetic.txt")
	raidOpeningLog(t, log, 99)
	if html := raidCallHTML(t, b, "raidOpen", log); !strings.Contains(html, "Unlisted instance 99") {
		t.Fatal("site officer without a rank save could not open a night")
	}
}

func TestRaidSiteOfficerPickerRechecksIdentity(t *testing.T) {
	for _, method := range []string{"raidChooseLog", "raidChooseOfficer"} {
		t.Run(method, func(t *testing.T) {
			a, b, client, response, _ := raidIdentityApp(t, false)
			if _, err := client.Me(context.Background()); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(t.TempDir(), "synthetic.txt")
			raidOpeningLog(t, log, 99)
			raidCallHTML(t, b, "raidOpen", log)
			b.services.chooseFile = func(context.Context, string) (string, error) {
				response.Store(1)
				if _, err := client.Me(context.Background()); err != nil {
					t.Fatal(err)
				}
				return "", nil
			}
			result, err := b.Call(method, nil)
			if result != nil || err == nil || !strings.HasPrefix(err.Error(), "Raids locked:") || a.raidSelection != nil {
				t.Fatal("picker retained an open night after site demotion")
			}
		})
	}
}
