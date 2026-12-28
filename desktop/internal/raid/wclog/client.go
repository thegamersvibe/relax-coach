package wclog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	site = "https://www.warcraftlogs.com"
	// Redirect is the URL registered for the API client, shared or a user's own.
	Redirect = "http://localhost:31337/callback"
	// ClientsPage is where users create their own client.
	ClientsPage = site + "/api/clients/"

	loginFile       = "login"
	sharedLoginFile = "login-shared"
)

// Client reads reports for one user. Warcraft Logs forbids putting a client id
// in open source code, so this package has none: the caller passes the one its
// release was built with, or the user's own.
type Client struct {
	Dir       string                       // holds the login and the rebuilt logs
	Open      func(url string) error       // shows a page in the user's browser
	Seal      func([]byte) ([]byte, error) // protects the login at rest
	Unseal    func([]byte) ([]byte, error)
	UserAgent string
	Shared    bool // the caller's client ID is the release's; its login is kept apart from the user's own

	base   string // tests only
	listen func() (net.Listener, error)
}

type login struct {
	ClientID string `json:"clientId"`
	Token    string `json:"token,omitempty"`
}

var (
	reportCode = regexp.MustCompile(`^(a:)?[A-Za-z0-9]{16}$`)
	clientID   = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	errLogin   = errors.New("Warcraft Logs refused the saved login")
)

// ValidClientID reports whether id has the form of a Warcraft Logs client ID.
func ValidClientID(id string) bool { return clientID.MatchString(id) }

// ReportCode reads a report link or a bare report code.
func ReportCode(input string) (string, error) {
	code := strings.TrimSpace(input)
	if u, err := url.Parse(code); err == nil && u.Host != "" {
		host := strings.ToLower(u.Hostname())
		path := strings.Split(strings.Trim(u.Path, "/"), "/")
		if host != "warcraftlogs.com" && !strings.HasSuffix(host, ".warcraftlogs.com") || len(path) < 2 || path[0] != "reports" {
			return "", errors.New("that is not a Warcraft Logs report link")
		}
		code = path[1]
	}
	if !reportCode.MatchString(code) {
		return "", errors.New("paste a Warcraft Logs report link, like https://www.warcraftlogs.com/reports/ and 16 letters or digits")
	}
	return code, nil
}

func (c *Client) site() string {
	if c.base != "" {
		return c.base
	}
	return site
}

func (c *Client) loginPath() string {
	if c.Shared {
		return filepath.Join(c.Dir, sharedLoginFile)
	}
	return filepath.Join(c.Dir, loginFile)
}

func (c *Client) readLogin() login {
	var l login
	sealed, err := os.ReadFile(c.loginPath())
	if err != nil {
		return l
	}
	data, err := c.Unseal(sealed)
	if err != nil || json.Unmarshal(data, &l) != nil {
		return login{} // unreadable: ask again
	}
	return l
}

func (c *Client) writeLogin(l login) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if data, err = c.Seal(data); err != nil {
		return err
	}
	return replaceFile(c.loginPath(), func(w io.Writer) error { _, err := w.Write(data); return err })
}

// ClientID is the saved client id, or "".
func (c *Client) ClientID() string { return c.readLogin().ClientID }

// replaceFile writes path whole or not at all, readable by this user only.
func replaceFile(path string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".partial-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Clean removes the rebuilt logs except keep. The API's terms allow no lasting
// copies, so the caller cleans after every import, keeping the log on screen,
// and when the app ends. A file that is in use stays for the next Clean.
func (c *Client) Clean(keep string) {
	kept, keepErr := os.Stat(keep) // compared as a file: its path can be spelled another way
	for _, pattern := range []string{"WarcraftLogs-*.txt", ".partial-*"} {
		files, _ := filepath.Glob(filepath.Join(c.Dir, pattern))
		for _, file := range files {
			if info, err := os.Stat(file); file == keep || keepErr == nil && err == nil && os.SameFile(info, kept) {
				continue
			}
			os.Remove(file)
		}
	}
}

// Import rebuilds a report's log and returns its path. Other rebuilt logs stay:
// one may still be on screen (see Clean). id may be "" to use the
// saved client. It logs in through the browser when there is no usable login.
func (c *Client) Import(ctx context.Context, report, id string, zone *time.Location) (string, error) {
	code, err := ReportCode(report)
	if err != nil {
		return "", err
	}
	l := c.readLogin()
	if id = strings.TrimSpace(id); id != "" && id != l.ClientID {
		if !clientID.MatchString(id) {
			return "", errors.New("that is not a Warcraft Logs client ID; copy the ID, not the secret, from " + ClientsPage)
		}
		l = login{ClientID: id}
	}
	if l.ClientID == "" {
		return "", errors.New("enter your Warcraft Logs client ID first; create one at " + ClientsPage)
	}
	fresh := l.Token == ""
	for {
		if l.Token == "" {
			if l.Token, err = c.authorize(ctx, l.ClientID); err != nil {
				return "", err
			}
			if err = c.writeLogin(l); err != nil {
				return "", fmt.Errorf("could not save the Warcraft Logs login: %w", err)
			}
		}
		path, err := c.download(ctx, l.Token, code, zone)
		if !errors.Is(err, errLogin) || fresh {
			return path, err
		}
		l.Token, fresh = "", true // expired or withdrawn: log in once more
	}
}

const reportQuery = `query($code:String!){reportData{report(code:$code){code title startTime endTime region{slug}
masterData{actors{id gameID name type petOwner server} abilities{gameID name type}}
fights{id encounterID originalEncounterID startTime endTime gameZone{id name} friendlyPlayers enemyPlayers friendlyNPCs{id} enemyNPCs{id} enemyPets{id}}}}}`

const eventsQuery = `query($code:String!,$from:Float!,$to:Float!){reportData{report(code:$code){
events(startTime:$from,endTime:$to,limit:10000,includeResources:true,useActorIDs:true,useAbilityIDs:true){data nextPageTimestamp}}}}`

func (c *Client) download(ctx context.Context, token, code string, zone *time.Location) (string, error) {
	var head struct {
		ReportData struct{ Report *Report }
	}
	if err := c.query(ctx, token, reportQuery, map[string]any{"code": code}, &head); err != nil {
		return "", err
	}
	report := head.ReportData.Report
	if report == nil {
		return "", errors.New("Warcraft Logs has no such report, or your account may not see it")
	}
	report.Code = code
	path := filepath.Join(c.Dir, "WarcraftLogs-"+strings.ReplaceAll(code, ":", "-")+".txt")
	err := replaceFile(path, func(w io.Writer) error {
		out := NewWriter(w, *report, zone)
		from, to := float64(0), report.EndTime-report.StartTime
		for {
			var page struct {
				ReportData struct {
					Report *struct {
						Events struct {
							Data json.RawMessage
							Next *float64 `json:"nextPageTimestamp"`
						}
					}
				}
			}
			if err := c.query(ctx, token, eventsQuery, map[string]any{"code": code, "from": from, "to": to}, &page); err != nil {
				return err
			}
			if page.ReportData.Report == nil {
				return errors.New("Warcraft Logs stopped serving this report")
			}
			events := page.ReportData.Report.Events
			if err := out.WriteJSON(events.Data); err != nil {
				return err
			}
			if events.Next == nil {
				break
			}
			if *events.Next <= from {
				return errors.New("Warcraft Logs repeated a page of this report; try again later")
			}
			from = *events.Next
		}
		if !out.started {
			return errors.New("this report has no events; it may still be processing")
		}
		return out.Close()
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

// do sends one request. Redirects are refused: they could carry the token off.
func (c *Client) do(ctx context.Context, path, contentType, token string, body []byte) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.site()+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", c.UserAgent)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("could not reach Warcraft Logs: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, data.MaxResponseBytes+1))
	if err != nil {
		return 0, nil, fmt.Errorf("could not read the answer from Warcraft Logs: %w", err)
	}
	if int64(len(raw)) > data.MaxResponseBytes {
		return 0, nil, errors.New("Warcraft Logs sent more data than this app accepts")
	}
	return res.StatusCode, raw, nil
}

func (c *Client) query(ctx context.Context, token, query string, vars map[string]any, into any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	status, data, err := c.do(ctx, "/api/v2/user", "application/json", token, body)
	switch {
	case err != nil:
		return err
	case status == http.StatusUnauthorized:
		return errLogin
	case status == http.StatusTooManyRequests:
		return errors.New("the hourly Warcraft Logs limit is used up; try again in an hour")
	case status != http.StatusOK:
		return fmt.Errorf("Warcraft Logs answered with error %d; try again later", status)
	}
	var reply struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	if json.Unmarshal(data, &reply) != nil {
		return errors.New("Warcraft Logs sent an answer this app cannot read")
	}
	if len(reply.Errors) > 0 {
		return errors.New("Warcraft Logs: " + reply.Errors[0].Message)
	}
	if err := json.Unmarshal(reply.Data, into); err != nil {
		return fmt.Errorf("Warcraft Logs sent an answer this app cannot read: %w", err)
	}
	return nil
}
