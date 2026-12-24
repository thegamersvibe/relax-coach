package wclog

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

const (
	testID   = "01234567-89ab-cdef-0123-456789abcdef"
	otherID  = "fedcba98-7654-3210-fedc-ba9876543210"
	testCode = "AbCdEfGh12345678"
	testHead = `{"data":{"reportData":{"report":{"title":"t","startTime":1796490000000,"endTime":1796490060000,"region":{"slug":"eu"},
"masterData":{"actors":[{"id":1,"gameID":10,"name":"Ada Test","type":"Player","server":"PvP"},{"id":2,"gameID":77,"name":"Boss, \"Big\"\nx","type":"NPC"}],
"abilities":[{"gameID":1,"name":"Melee","type":"1"},{"gameID":133,"name":"Fireball (Rank 3)","type":"4"}]},
"fights":[{"id":1,"startTime":0,"endTime":60000,"gameZone":{"id":2981,"name":"Hyjal"},"friendlyPlayers":[1]}]}}}}`
	page1 = `[{"timestamp":0,"type":"encounterstart","fight":1,"encounterID":5,"name":"Boss","difficulty":3,"size":10},
{"timestamp":10,"type":"damage","fight":1,"sourceID":1,"targetID":2,"abilityGameID":133,"hitType":2,"amount":90,"overkill":10,"unmitigatedAmount":120},
{"timestamp":20,"type":"damage","fight":1,"sourceID":2,"targetID":1,"abilityGameID":1,"hitType":7,"amount":0}]`
	page2 = `[{"timestamp":30,"type":"heal","fight":1,"sourceID":1,"targetID":1,"abilityGameID":133,"hitType":1,"amount":40,"overheal":60},
{"timestamp":40,"type":"death","fight":1,"targetID":2},
{"timestamp":50,"type":"encounterend","fight":1,"encounterID":5,"name":"Boss","difficulty":3,"size":10,"kill":true}]`
)

type fakeSite struct {
	*httptest.Server
	client     *Client
	challenge  string
	asked      string // the client ID on the login page
	logins     int
	rejectOnce bool
	forgeState bool
	repeatPage bool
}

func newFakeSite(t *testing.T) *fakeSite {
	f := &fakeSite{}
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if r.FormValue("code") != "good" || r.FormValue("client_id") != f.asked || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.logins++
		io.WriteString(w, `{"access_token":"tok"}`)
	})
	mux.HandleFunc("/api/v2/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || f.rejectOnce {
			f.rejectOnce = false
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var q struct {
			Query     string
			Variables map[string]any
		}
		json.NewDecoder(r.Body).Decode(&q)
		if !strings.Contains(q.Query, "events(") {
			io.WriteString(w, testHead)
			return
		}
		data, next := page1, "30"
		if q.Variables["from"].(float64) == 30 && !f.repeatPage {
			data, next = page2, "null"
		}
		io.WriteString(w, `{"data":{"reportData":{"report":{"events":{"data":`+data+`,"nextPageTimestamp":`+next+`}}}}}`)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	var addr string
	same := func(b []byte) ([]byte, error) { return b, nil }
	f.client = &Client{Dir: t.TempDir(), Seal: same, Unseal: same, base: f.URL,
		listen: func() (net.Listener, error) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err == nil {
				addr = l.Addr().String()
			}
			return l, err
		},
		Open: func(page string) error {
			u, _ := url.Parse(page)
			f.challenge, f.asked = u.Query().Get("code_challenge"), u.Query().Get("client_id")
			state := u.Query().Get("state")
			if f.forgeState {
				state = "forged"
			}
			res, err := http.Get("http://" + addr + "/callback?code=good&state=" + url.QueryEscape(state))
			if err != nil {
				return err
			}
			res.Body.Close()
			if (res.StatusCode == http.StatusOK) == f.forgeState {
				t.Errorf("callback answered %d, forged state %v", res.StatusCode, f.forgeState)
			}
			return nil
		}}
	return f
}

func TestImportRebuildsAReport(t *testing.T) {
	f := newFakeSite(t)
	ctx := context.Background()
	path, err := f.client.Import(ctx, "https://www.warcraftlogs.com/reports/"+testCode+"?fight=1", testID, time.FixedZone("", 3*3600))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	text := string(raw)
	pasted := strings.Repeat(strings.Repeat("x", 9000)+"\n", 3) + text
	if deep, err := IsRebuilt(strings.NewReader(pasted)); !deep || err != nil {
		t.Fatalf("a mark behind other lines: %v %v", deep, err)
	}
	if marked, _ := IsRebuilt(strings.NewReader(text)); !marked || !strings.Contains(text, Marker+","+testCode) {
		t.Fatal("the rebuilt log is not marked")
	}
	for _, want := range []string{
		`ZONE_CHANGE,2981,"Hyjal",1`, `ENCOUNTER_START,5,"Boss",3,10,2981`, `"Ada-Test-PvP-EU",0x514`, `"Boss, \"Big\" x",0xa48`,
		`133,"Fireball",0x4,100,120,10,4,`, // the amount includes the overkill
		`,DODGE,nil`, `133,"Fireball",0x4,100,100,60,0,nil`, `UNIT_DIED,`, `ENCOUNTER_END,5,"Boss",3,10,1,50`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %s in\n%s", want, text)
		}
	}
	var report logfmt.ParseReport
	for range logfmt.Decode(strings.NewReader(text), &report) {
	}
	if report.Parsed < 7 {
		t.Errorf("the scorer's decoder read %d events: %s", report.Parsed, report.String())
	}
	// An import leaves the other logs, as one may be on screen. Clean removes
	// all but the one it is told to keep; the login stays.
	old := filepath.Join(f.client.Dir, "WarcraftLogs-older.txt")
	if err = os.WriteFile(old, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// The login is reused, and renewed once when the site refuses it.
	if _, err = f.client.Import(ctx, testCode, "", time.UTC); err != nil || f.logins != 1 {
		t.Fatalf("second import: %v, %d logins", err, f.logins)
	}
	if _, err = os.Stat(old); err != nil {
		t.Fatalf("an import removed another rebuilt log: %v", err)
	}
	// The kept log's path may be spelled another way than Clean finds it.
	f.client.Clean(f.client.Dir + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(path))
	if _, err = os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("Clean kept an older rebuilt log: %v", err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatalf("Clean removed the log to keep: %v", err)
	}
	f.rejectOnce = true
	if _, err = f.client.Import(ctx, testCode, "", time.UTC); err != nil || f.logins != 2 {
		t.Fatalf("after an expired login: %v, %d logins", err, f.logins)
	}
	// Another client ID needs its own login; the old client's token is not reused.
	if _, err = f.client.Import(ctx, testCode, otherID, time.UTC); err != nil || f.logins != 3 || f.asked != otherID || f.client.ClientID() != otherID {
		t.Fatalf("after a new client ID: %v, %d logins, asked for %q, saved %q", err, f.logins, f.asked, f.client.ClientID())
	}
	f.client.Clean("")
	if files, _ := os.ReadDir(f.client.Dir); len(files) != 1 || files[0].Name() != loginFile {
		t.Fatalf("after Clean: %v", files)
	}
}

// A release's shared client has its own login, so a later build without one
// offers the user's own client again and never the shared one.
func TestSharedLoginIsKeptApart(t *testing.T) {
	f, ctx := newFakeSite(t), context.Background()
	use := func(shared bool, id, want string, logins int) {
		t.Helper()
		f.client.Shared = shared
		if _, err := f.client.Import(ctx, testCode, id, time.UTC); err != nil || f.logins != logins || f.client.ClientID() != want {
			t.Fatalf("shared %v, id %q: %v, %d logins, saved %q", shared, id, err, f.logins, f.client.ClientID())
		}
	}
	use(true, otherID, otherID, 1)
	f.client.Shared = false
	if id := f.client.ClientID(); id != "" {
		t.Fatalf("the shared ID %q is offered as the user's own", id)
	}
	if _, err := f.client.Import(ctx, testCode, "", time.UTC); err == nil {
		t.Fatal("the shared login was used without a shared client")
	}
	use(false, testID, testID, 2)
	f.client.Clean("")
	use(true, otherID, otherID, 2) // both logins are still there
	use(false, "", testID, 2)
}

func TestImportRefusals(t *testing.T) {
	f := newFakeSite(t)
	f.forgeState = true
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := f.client.Import(ctx, testCode, testID, time.UTC); err == nil || f.logins != 0 {
		t.Fatalf("a forged login answer was accepted: %v", err)
	}
	f = newFakeSite(t)
	f.repeatPage = true
	if _, err := f.client.Import(context.Background(), testCode, testID, time.UTC); err == nil || !strings.Contains(err.Error(), "repeated a page") {
		t.Fatalf("a repeating page: %v", err)
	}
	files, _ := os.ReadDir(f.client.Dir)
	for _, file := range files {
		if file.Name() != loginFile {
			t.Errorf("a failed import left %s", file.Name())
		}
	}
	for _, id := range []string{"", "secret"} {
		if _, err := newFakeSite(t).client.Import(context.Background(), testCode, id, time.UTC); err == nil {
			t.Errorf("client ID %q accepted", id)
		}
	}
}

// A redirect could carry the login off, so it is refused, not followed.
func TestImportRefusesRedirects(t *testing.T) {
	f, ctx := newFakeSite(t), context.Background()
	if _, err := f.client.Import(ctx, testCode, testID, time.UTC); err != nil {
		t.Fatal(err)
	}
	reached := 0
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		io.WriteString(w, testHead)
	}))
	defer elsewhere.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	f.client.base = redirect.URL
	if _, err := f.client.Import(ctx, testCode, "", time.UTC); err == nil || !strings.Contains(err.Error(), "error 307") || reached != 0 {
		t.Fatalf("redirect: %v, followed %d times", err, reached)
	}
}

func TestReportCode(t *testing.T) {
	for _, in := range []string{testCode, " https://www.warcraftlogs.com/reports/" + testCode + "#fight=3 ", "https://forever.warcraftlogs.com/reports/" + testCode} {
		if got, err := ReportCode(in); err != nil || got != testCode {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "short", "https://evil.example/reports/" + testCode, "https://evilwarcraftlogs.com/reports/" + testCode, "https://www.warcraftlogs.com/guild/" + testCode, "../../" + testCode} {
		if got, err := ReportCode(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

func TestLoginURL(t *testing.T) {
	good := site + "/oauth/authorize?" + url.Values{"client_id": {testID}, "redirect_uri": {Redirect}, "response_type": {"code"},
		"state": {strings.Repeat("s", 64)}, "code_challenge": {strings.Repeat("c", 43)}, "code_challenge_method": {"S256"}}.Encode()
	if !IsLoginURL(good) {
		t.Fatal("the app's own login page is refused")
	}
	for _, bad := range []string{good + "&x=1", good + "&state=" + strings.Repeat("s", 64), strings.Replace(good, "sss", "s", 1), strings.Replace(good, "localhost", "evil.example", 1), strings.Replace(good, "www.", "evil.", 1), site + "/oauth/authorize"} {
		if IsLoginURL(bad) {
			t.Errorf("accepted %s", bad)
		}
	}
}

// Onyxia's Lair has no game zone in a report, and a pull's first event need not
// be its start. Auto Shot misses have their own line.
func TestZonelessEncounterAndRangedMiss(t *testing.T) {
	for _, fight := range []Fight{{ID: 1, Encounter: 251084}, {ID: 1, Original: 1084}} {
		testZoneless(t, fight)
	}
}

func testZoneless(t *testing.T, fight Fight) {
	var out strings.Builder
	w := NewWriter(&out, Report{Fights: []Fight{fight}}, time.UTC)
	err := w.Write([]Event{{Type: "combatantinfo", Fight: 1}, {Type: "encounterstart", Fight: 1, EncounterID: 1084, Name: "Onyxia"},
		{Type: "damage", Fight: 1, Ability: autoShot}, {Type: "damage", Fight: 1, Ability: autoShot, HitType: 4, Blocked: 5}, {Type: "damage", Fight: 1, Ability: autoShot, Absorbed: 5}})
	if err != nil || w.Close() != nil {
		t.Fatal(err)
	}
	if zone := strings.Index(out.String(), `ZONE_CHANGE,249,"Onyxia's Lair",1`); zone < 0 || zone > strings.Index(out.String(), "COMBATANT_INFO") || !strings.Contains(out.String(), `"Onyxia",0,0,249`) {
		t.Errorf("zone missing or late:\n%s", out.String())
	}
	var report logfmt.ParseReport
	misses := 0
	for e := range logfmt.Decode(strings.NewReader(out.String()), &report) {
		if e.Kind == model.Missed {
			misses++
		}
	}
	if misses != 3 || strings.Count(out.String(), "RANGE_MISSED,") != 3 {
		t.Errorf("the decoder read %d of 3 ranged misses:\n%s\n%s", misses, out.String(), report.String())
	}
}

// TestLive imports a real report. WCL_LIVE is a directory with a login file.
func TestLive(t *testing.T) {
	dir := os.Getenv("WCL_LIVE")
	if dir == "" {
		t.Skip("needs WCL_LIVE and WCL_REPORT")
	}
	same := func(b []byte) ([]byte, error) { return b, nil }
	c := &Client{Dir: dir, Seal: same, Unseal: same, UserAgent: "RelaxCoach/dev", Open: func(string) error {
		t.Fatal("asked to log in")
		return nil
	}}
	start := time.Now()
	path, err := c.Import(context.Background(), os.Getenv("WCL_REPORT"), "", time.Local)
	t.Log(path, err, time.Since(start))
	if err != nil {
		t.Fatal(err)
	}
}
