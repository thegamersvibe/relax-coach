package wclog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// A report can list one boss as friend and enemy in the same pull. It stays an
// enemy; players, their pets and NPCs only on the friendly list keep their
// side, a player on both lists (mind control) too.
func TestUnitOnBothSidesStaysAnEnemy(t *testing.T) {
	const units = `"actors":[{"id":1,"gameID":10,"name":"Ada","type":"Player"},{"id":2,"gameID":77,"name":"Both","type":"NPC"},
{"id":3,"gameID":78,"name":"Helper","type":"NPC"},{"id":4,"gameID":79,"name":"Wolf","type":"Pet","petOwner":1},{"id":5,"gameID":80,"name":"Foe","type":"NPC"}]`
	const sides = `"friendlyPlayers":[1],"enemyPlayers":[1],"friendlyNPCs":[{"id":2},{"id":3}],"enemyPets":[{"id":4}]`
	const both = `,"enemyNPCs":[{"id":2},{"id":5}]`
	queries := []string{}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			io.WriteString(w, `{"access_token":"tok"}`)
			return
		}
		var q struct{ Query string }
		json.NewDecoder(r.Body).Decode(&q)
		queries = append(queries, q.Query)
		if strings.Contains(q.Query, "events(") {
			events := []string{}
			for _, id := range []string{"1", "2", "3", "4", "5"} {
				events = append(events, `{"timestamp":10,"type":"damage","fight":1,"sourceID":`+id+`,"targetID":5,"abilityGameID":1,"hitType":1,"amount":1}`)
			}
			io.WriteString(w, `{"data":{"reportData":{"report":{"events":{"data":[`+strings.Join(events, ",")+`],"nextPageTimestamp":null}}}}}`)
			return
		}
		fight := sides
		if strings.Contains(q.Query, "enemyNPCs{id}") { // only what was asked for is answered
			fight += both
		}
		io.WriteString(w, `{"data":{"reportData":{"report":{"title":"t","startTime":1796490000000,"endTime":1796490060000,"region":{"slug":"eu"},
"masterData":{`+units+`,"abilities":[{"gameID":1,"name":"Melee","type":"1"}]},
"fights":[{"id":1,"startTime":0,"endTime":60000,"gameZone":{"id":2981,"name":"Hyjal"},`+fight+`}]}}}}`)
	}))
	defer site.Close()
	f := newFakeSite(t)
	if _, err := f.client.Import(context.Background(), testCode, testID, time.UTC); err != nil { // logs in
		t.Fatal(err)
	}
	f.client.base = site.URL
	path, err := f.client.Import(context.Background(), testCode, "", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Ada",0x514`, `"Both",0xa48`, `"Helper",0xa18`, `"Wolf",0x1114`, `"Foe",0xa48`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %s in\n%s", want, raw)
		}
	}
	events := 0
	for _, q := range queries {
		if strings.Contains(q, "events(") {
			events++
		}
	}
	if events != 1 || len(queries)-events > 2 { // the login check and the report, as before
		t.Errorf("%d requests, %d for events", len(queries), events)
	}
}
