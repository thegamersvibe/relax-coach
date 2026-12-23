package wclog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// loginWait bounds how long the callback port stays open.
const loginWait = 10 * time.Minute

func secret() string {
	b := make([]byte, 48)
	rand.Read(b) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(b)
}

// authorize runs the OAuth code flow with PKCE, which needs no client secret:
// the browser asks the user, and Warcraft Logs answers on a port only this PC
// can reach. An answer without this attempt's state is refused.
func (c *Client) authorize(ctx context.Context, id string) (string, error) {
	listen := c.listen
	if listen == nil {
		listen = func() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:31337") }
	}
	port, err := listen()
	if err != nil {
		return "", errors.New("another program is using port 31337, which the Warcraft Logs login needs; close it and try again")
	}
	type answer struct{ code, refusal string }
	answers := make(chan answer, 1)
	verifier, state := secret(), secret()
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.Method != http.MethodGet || r.URL.Path != "/callback" || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, "This is not the login Relax Coach is waiting for.")
			return
		}
		io.WriteString(w, "Relax Coach has the answer. You can close this tab.")
		select {
		case answers <- answer{q.Get("code"), q.Get("error")}:
		default:
		}
	})}
	go server.Serve(port)
	defer func() {
		// Let the last page reach the browser, then free the port.
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if server.Shutdown(ctx) != nil {
			server.Close()
		}
	}()

	sum := sha256.Sum256([]byte(verifier))
	err = c.Open(c.site() + "/oauth/authorize?" + url.Values{
		"client_id": {id}, "redirect_uri": {Redirect}, "response_type": {"code"}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}.Encode())
	if err != nil {
		return "", fmt.Errorf("could not open the Warcraft Logs login: %w", err)
	}
	var got answer
	select {
	case got = <-answers:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(loginWait):
		return "", errors.New("the Warcraft Logs login was not approved in time; choose Import report to try again")
	}
	if got.code == "" {
		return "", errors.New("Warcraft Logs access was not approved")
	}
	status, data, err := c.do(ctx, "/oauth/token", "application/x-www-form-urlencoded", "", []byte(url.Values{
		"grant_type": {"authorization_code"}, "client_id": {id}, "redirect_uri": {Redirect}, "code": {got.code}, "code_verifier": {verifier},
	}.Encode()))
	if err != nil {
		return "", err
	}
	var token struct {
		Access string `json:"access_token"`
	}
	if status != http.StatusOK || json.Unmarshal(data, &token) != nil || token.Access == "" {
		return "", fmt.Errorf("Warcraft Logs refused the login (error %d); check that your client is a Public Client with the redirect URL %s", status, Redirect)
	}
	return token.Access, nil
}

// IsLoginURL reports whether raw is exactly a login page authorize builds.
func IsLoginURL(raw string) bool {
	query, ok := strings.CutPrefix(raw, site+"/oauth/authorize?")
	if !ok {
		return false
	}
	q, err := url.ParseQuery(query)
	return err == nil && len(q) == 6 && q.Encode() == query && clientID.MatchString(q.Get("client_id")) && q.Get("redirect_uri") == Redirect &&
		q.Get("response_type") == "code" && q.Get("code_challenge_method") == "S256" && q.Get("state") != "" && q.Get("code_challenge") != ""
}
