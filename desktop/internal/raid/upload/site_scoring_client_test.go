package upload

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The real client reads /me's serverScoring, and the switch is not part of the
// identity: flipping it keeps a remembered night-file refusal (a role change
// still clears it), and the night-permission file never stores the switch.
func TestClientSiteSwitchKeepsNightRefusal(t *testing.T) {
	site, role, calls := "true", "member", 0
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/companion/me" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write([]byte(`{"role":"` + role + `","isOfficer":false,"serverScoring":` + site + `}`))
			return
		}
		calls++
		reply(w, 403, map[string]string{"error": "forbidden"})
	})
	_ = c.saveToken(testToken)
	if v, err := c.Me(context.Background()); err != nil || !v.ServerScoring || v.Role != "member" {
		t.Fatalf("me %+v %v", v, err)
	}
	night := NightFile{Name: "night-example.json", Bytes: []byte(`{"kind":"raid"}`)}
	_, _ = c.UploadNight(context.Background(), night)
	if calls != 1 {
		t.Fatalf("control: night calls %d", calls)
	}
	if b, err := os.ReadFile(filepath.Join(c.dir, "night-permission.json")); err != nil || strings.Contains(string(b), "erverScoring") {
		t.Fatalf("night-permission file: %s %v", b, err)
	}
	for _, s := range []string{"false", `"true"`, "null", "true"} {
		site = s
		v, err := c.Me(context.Background())
		if err != nil || v.ServerScoring != (s == "true") {
			t.Fatalf("serverScoring %s read as %v (%v)", s, v.ServerScoring, err)
		}
		_, _ = c.UploadNight(context.Background(), night)
		if calls != 1 {
			t.Fatalf("serverScoring %s cleared the night refusal", s)
		}
	}
	role = "officer"
	_, _ = c.Me(context.Background())
	_, _ = c.UploadNight(context.Background(), night)
	if calls != 2 {
		t.Fatal("a role change no longer rechecks the night permission")
	}
}
