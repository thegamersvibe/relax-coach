// Package upload sends app-produced night bytes and read-only combat logs.
// It has no dependency on the scorer or the night-file writer.
package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"

	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const SiteURL = "https://relaxbro.app"

const QuotaNotice = "The guild site's upload limit is reached for today; Relax Coach will try again later."
const QuotaBackoff = 6 * time.Hour

var errFinishExhausted = errors.New("The guild site could not finish verifying this combat log within the retry limit.")

var errSourceBusy = errors.New("Combat log is still being written. Wait until it has been quiet for five minutes.")

var errSourceChanged = errors.New("Combat log changed. Score it again before uploading.")

var errSourceUnavailable = errors.New("Combat log is unavailable. This upload has stopped; local files are kept.")

// Refusal retains machine codes, never provider text, URLs or credentials.
type Refusal struct {
	Status   int
	Code     string
	Codes    []string
	Retry    bool
	Progress *FinishProgress
	// Local provenance only: captured atomically with the request token.
	linkGen   uint64
	linkBound bool
}

// FinishProgress contains bounded part counters and the optional worker phase.
type FinishProgress struct {
	VerifiedParts    int    `json:"verifiedParts"`
	TotalParts       int    `json:"totalParts"`
	VerifiedRawBytes int64  `json:"verifiedRawBytes"`
	WholeFile        string `json:"wholeFile,omitempty"`
}

func (p FinishProgress) valid() bool {
	return p.TotalParts > 0 && p.TotalParts <= MaxParts && p.VerifiedParts >= 0 && p.VerifiedParts <= p.TotalParts && p.VerifiedRawBytes >= 0 && p.VerifiedRawBytes <= RawMaxBytes
}
func decodeFinishProgress(data json.RawMessage) *FinishProgress {
	var wire struct {
		VerifiedParts    *int            `json:"verifiedParts"`
		TotalParts       *int            `json:"totalParts"`
		VerifiedRawBytes *int64          `json:"verifiedRawBytes"`
		WholeFile        json.RawMessage `json:"wholeFile"`
	}
	if json.Unmarshal(data, &wire) != nil || wire.VerifiedParts == nil || wire.TotalParts == nil || wire.VerifiedRawBytes == nil {
		return nil
	}
	p := FinishProgress{VerifiedParts: *wire.VerifiedParts, TotalParts: *wire.TotalParts, VerifiedRawBytes: *wire.VerifiedRawBytes}
	_ = json.Unmarshal(wire.WholeFile, &p.WholeFile)
	if p.WholeFile != "pending" {
		p.WholeFile = ""
	}
	if !p.valid() {
		return nil
	}
	return &p
}

func (p FinishProgress) text() string {
	text := fmt.Sprintf("Verifying combat log: %d of %d parts (%d bytes).", p.VerifiedParts, p.TotalParts, p.VerifiedRawBytes)
	if p.WholeFile == "pending" {
		text += " Waiting for whole-file verification."
	}
	return text
}

func (r *Refusal) Error() string {
	texts := []string{refusalText(r.Code)}
	for _, code := range r.Codes {
		text := refusalText(code)
		found := false
		for _, previous := range texts {
			found = found || previous == text
		}
		if !found {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, " ")
}
func AsRefusal(err error, target **Refusal) bool { return errors.As(err, target) }
func refusalText(code string) string {
	switch code {
	case "raw_hash_mismatch":
		return "This upload attempt was rejected: the whole-file hash did not match. The owner may re-upload; local files are kept."
	case "quota_exceeded":
		return QuotaNotice
	case "unauthorized", "revoked":
		return "Link this PC again in Settings"
	case "not_member":
		return "The site account is not a guild member."
	case "blocked":
		return "The site has blocked this account."
	case "forbidden":
		return "The site does not allow this account to upload night files."
	case "not_found", "expired", "consumed":
		return "The link code is no longer available. Start linking again."
	case "no_boss_fight":
		return "No completed boss fight: not uploaded. The combat log stays on this PC."
	case "server_scored":
		return "This night is scored by the site; this PC's night file is not needed."
	case "busy", "try_again", "unavailable", "network":
		return "The site could not finish this request. The local files are kept; try again later."
	default:
		if _, ok := knownCodes[code]; ok {
			return "Upload refused: " + strings.ReplaceAll(code, "_", " ") + "."
		}
		return "The site returned an unexpected response. The local files are kept."
	}
}

var knownCodes = map[string]bool{
	"unauthorized": true, "revoked": true, "not_member": true, "blocked": true, "forbidden": true,
	"not_found": true, "expired": true, "consumed": true, "busy": true, "try_again": true, "unavailable": true, "network": true,
	"no_boss_fight": true, "too_large": true, "bad_json": true, "invalid_body": true, "server_error": true,
	"invalid_origin": true, "unsupported_content_encoding": true, "unexpected_body": true, "cleanup_failed": true,
	"unsupported_media_type": true, "body_too_large": true, "invalid_json": true, "invalid_confirm": true, "unissued_path": true,
	"invalid_object_metadata": true, "file_too_large": true, "decompressed_too_large": true, "not_gzip": true, "invalid_gzip": true,
	"object_size_mismatch": true, "invalid_utf8": true, "invalid_schema": true, "noncanonical_json": true,
	"content_hash_mismatch": true, "night_id_mismatch": true, "invalid_manifest": true, "invalid_control": true,
	"part_hash_mismatch": true, "raw_size_mismatch": true, "raw_hash_mismatch": true, "parts_pending": true,
	"raw_part_size_mismatch": true, "raw_part_hash_mismatch": true,
	"upload_conflict": true, "invalid_part": true, "object_missing": true, "not_ready": true, "sources_changed": true,
	"revision_mismatch": true, "invalid_action": true, "quota_exceeded": true, "invalid_checkpoint": true,
	"invalid_pack": true, "pack_format_unavailable": true, "no_baseline": true, "no_rules": true,
	"server_scored": true,
}

// Persisted attempt-rejection statuses use the same allowlist/text as errors.
// Unknown future fields remain ignorable; unknown statuses are never success.
func rawStatusRefusal(status string) error {
	if status == "raw_hash_mismatch" {
		return &Refusal{Status: 409, Code: safeCode(status)}
	}
	return nil
}

func safeCode(s string) string {
	if knownCodes[s] {
		return s
	}
	return "unexpected_response"
}

type Client struct {
	base, dir         string
	api, storage      *http.Client
	mu                sync.RWMutex
	abandonMu         sync.Mutex
	nightMemoMu       sync.Mutex
	token             string
	tokenCodec        tokenCodec
	identity          Identity
	nightDenied       *Refusal
	linkNotice        string
	backoff           time.Duration
	appVersion        string
	siteSchemaVersion int
	linkGen           uint64 // bumped by saveToken: each device link is a new generation
}

func NewClient(base, dir string) (*Client, error) {
	return NewClientWithVersions(base, dir, "", NightSchemaVersion)
}

// NewClientWithVersions scopes refusal memory to this app and site contract.
func NewClientWithVersions(base, dir, appVersion string, siteSchemaVersion int) (*Client, error) {
	c, err := newClientWithTokenCodec(base, dir, platformTokenCodec())
	if err != nil {
		return nil, err
	}
	c.appVersion, c.siteSchemaVersion = appVersion, siteSchemaVersion
	return c, nil
}
func newClientWithTokenCodec(base, dir string, codec tokenCodec) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || !safeURL(u) || u.Path != "" || u.RawQuery != "" || dir == "" {
		return nil, errors.New("invalid site or data directory")
	}

	rejectRedirect := func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }
	c := &Client{base: base, dir: dir, backoff: time.Second, api: &http.Client{Timeout: 90 * time.Second, CheckRedirect: rejectRedirect}, storage: &http.Client{Timeout: 30 * time.Minute, CheckRedirect: rejectRedirect}}
	c.setStorageTimeouts(60*time.Second, 30*time.Minute)
	c.tokenCodec = codec
	c.siteSchemaVersion = NightSchemaVersion
	token, err := c.readTokenFile()
	if err != nil {
		return nil, err
	}
	c.token = token
	if err := cleanCrashStaging(dir); err != nil {
		return nil, err
	}
	c.loadNightDenial()
	return c, nil
}
func safeURL(u *url.URL) bool {
	if u == nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "http" && ip != nil && ip.IsLoopback()
}
func validToken(s string) bool {
	return len(s) > 0 && len(s) <= 128 && strings.IndexFunc(s, func(r rune) bool { return r <= 32 || r >= 127 }) < 0
}
func (c *Client) Linked() bool { c.mu.RLock(); defer c.mu.RUnlock(); return c.token != "" }

// linkSaveError is a failed save of the site link. Settings shows its text, so
// that stays one plain sentence: the cause can hold file paths, and with them
// the Windows user name. errors.Is and errors.As still reach the cause.
type linkSaveError struct{ cause error }

func (e *linkSaveError) Error() string { return "could not save private site link" }
func (e *linkSaveError) Unwrap() error { return e.cause }

// saveCause names the step that failed and the system's reason, without paths.
func saveCause(err error) string {
	step := ""
	for {
		var link *os.LinkError
		var path *fs.PathError
		switch {
		case errors.As(err, &link):
			step, err = link.Op+": ", link.Err
		case errors.As(err, &path):
			step, err = path.Op+": ", path.Err
		default:
			return step + err.Error()
		}
	}
}
func (c *Client) saveToken(token string) error {
	if !validToken(token) {
		return errors.New("invalid private site link")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.writeTokenFile(token); err != nil {
		log.Printf("Guild upload could not save private site link: %s", saveCause(err))
		return &linkSaveError{err}
	}
	c.token = token
	c.linkGen++
	c.linkNotice = ""
	c.nightDenied = nil
	_ = os.Remove(filepath.Join(c.dir, "night-permission.json"))
	return nil
}

// linkGeneration names the current device link: the manager ties each /me
// answer to it, and an upload-only send to the link whose answer allowed it.
func (c *Client) linkGeneration() uint64 { c.mu.RLock(); defer c.mu.RUnlock(); return c.linkGen }
func privateWrite(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if st, err := os.Lstat(filepath.Join(dir, name)); err == nil && !st.Mode().IsRegular() {
		return errors.New("nonregular app state")
	}
	f, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return renameReplacing(f.Name(), filepath.Join(dir, name))
}

// renameReplacing moves a closed temp file over its target. On Windows another
// process (for example a scanner reading a file it has just seen closed) can
// hold the temp file for a few milliseconds, so the move fails with a sharing
// violation.
// Such errors are retried for a short, fixed time; nothing else is retried, and
// the file and its permissions are never touched between attempts.
func renameReplacing(from, to string) error {
	err := os.Rename(from, to)
	for wait, spent := time.Millisecond, time.Duration(0); err != nil && transientRename(err) && spent < renameRetryBudget; wait *= 2 {
		if wait > 50*time.Millisecond {
			wait = 50 * time.Millisecond
		}
		time.Sleep(wait)
		spent += wait
		err = os.Rename(from, to)
	}
	return err
}
func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
func terminalRawFailure(err error) bool {
	if errors.Is(err, ErrRawAbandoned) || errors.Is(err, errSourceUnavailable) || errors.Is(err, errSourceChanged) || errors.Is(err, errRescore) || errors.Is(err, errFinishExhausted) || errors.Is(err, ErrPrepVanished) {
		return true
	}
	var r *Refusal
	return errors.As(err, &r) && !retryable(err)
}

func quotaExceeded(err error) bool {
	var r *Refusal
	return errors.As(err, &r) && r.Status == 429 && r.Code == "quota_exceeded"
}

func siteAuthRefusal(r *Refusal) bool {
	return r.Status == 401 && (r.Code == "unauthorized" || r.Code == "revoked")
}

func retryable(err error) bool {
	var r *Refusal
	return !quotaExceeded(err) && errors.As(err, &r) && (r.Status == 429 || r.Status >= 500 || r.Code == "network" || r.Status == 401 && !siteAuthRefusal(r))
}

// request retries only idempotent control requests when requested. Link poll
// returns a credential once, so ambiguous delivery requires a new link instead.
func (c *Client) request(ctx context.Context, method, path string, body any, out any, auth, retry bool) error {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return errors.New("invalid upload control")
		}
	}
	attempts := 1
	if retry {
		attempts = 3
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(data))
		if err != nil {
			return errors.New("invalid site request")
		}
		req.Header.Set("Origin", c.base)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		token := ""
		var gen uint64
		if auth {
			c.mu.RLock()
			token, gen = c.token, c.linkGen
			c.mu.RUnlock()
			if token == "" {
				return errors.New("Link this app before uploading.")
			}
			if expected, ok := ctx.Value(nightTokenKey{}).(string); ok && expected != token {
				return errors.New("The site link changed. Retry the night upload with the new link.")
			}
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, e := c.api.Do(req)
		if e != nil {
			err = &Refusal{Code: "network"}
		} else {
			media, _, mimeErr := mime.ParseMediaType(res.Header.Get("Content-Type"))
			if mimeErr != nil || media != "application/json" {
				_ = res.Body.Close()
				err = &Refusal{Status: res.StatusCode, Code: "unexpected_response"}
			} else {
				err = decodeResponse(res, out)
			}
		}
		if auth {
			var refusal *Refusal
			if errors.As(err, &refusal) {
				refusal.linkGen, refusal.linkBound = gen, true
				if siteAuthRefusal(refusal) {
					c.rejectToken(token)
				}
			}
		}
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// A refused pack format is an admission signal, not a transient outage.
		if _, packStart := out.(*packStartReply); packStart && packFormatUnavailable(err) {
			return err
		}
		if !retryable(err) || attempt+1 == attempts {
			return err
		}
		if err = pause(ctx, c.backoff*time.Duration(1<<attempt)); err != nil {
			return err
		}
	}
	return errors.New("request not completed")
}
func decodeResponse(res *http.Response, out any) error {
	defer res.Body.Close()
	budget := int64(limits.Response)
	if bounded, ok := out.(interface{ responseBudget() int64 }); ok {
		budget = bounded.responseBudget()
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, budget+1))
	if err != nil {
		return &Refusal{Code: "network"}
	}
	if int64(len(b)) > budget {
		return &Refusal{Status: res.StatusCode, Code: "unexpected_response"}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var v struct {
			Error    string          `json:"error"`
			Refusals []string        `json:"refusals"`
			Retry    bool            `json:"retry"`
			Progress json.RawMessage `json:"progress"`
		}
		if json.Unmarshal(b, &v) != nil {
			return &Refusal{Status: res.StatusCode, Code: "unexpected_response"}
		}
		codes := []string{}
		for _, s := range v.Refusals {
			codes = append(codes, safeCode(s))
		}
		r := &Refusal{Status: res.StatusCode, Code: safeCode(v.Error), Codes: codes, Retry: v.Retry}
		if r.Status == 503 && r.Code == "try_again" && r.Retry {
			r.Progress = decodeFinishProgress(v.Progress)
		}
		return r
	}
	if out != nil && json.Unmarshal(b, out) != nil {
		return &Refusal{Code: "unexpected_response"}
	}
	return nil
}

type Link struct {
	Code       string
	ApproveURL string
	ExpiresAt  time.Time
	pollToken  string
}

func (c *Client) StartLink(ctx context.Context) (Link, error) {
	var v struct {
		Code       string    `json:"code"`
		PollToken  string    `json:"pollToken"`
		ExpiresAt  time.Time `json:"expiresAt"`
		ApproveURL string    `json:"approveUrl"`
	}
	err := c.request(ctx, "POST", "/api/companion/link/start", map[string]string{"deviceName": "Relax Coach"}, &v, false, false)
	if err != nil {
		return Link{}, err
	}
	u, e := url.Parse(v.ApproveURL)
	if e != nil || u.Scheme+"://"+u.Host != c.base || u.Path != "/link" || u.RawQuery != "code="+v.Code || !safeURL(u) || !validToken(v.PollToken) || len(v.Code) != 8 || !v.ExpiresAt.After(time.Now()) {
		return Link{}, &Refusal{Code: "unexpected_response"}
	}
	return Link{v.Code, v.ApproveURL, v.ExpiresAt, v.PollToken}, nil
}
func (c *Client) PollLink(ctx context.Context, link Link) (bool, error) {
	if !time.Now().Before(link.ExpiresAt) {
		return false, &Refusal{Status: 410, Code: "expired"}
	}
	var v struct {
		Status      string `json:"status"`
		DeviceToken string `json:"deviceToken"`
		DeviceID    string `json:"deviceId"`
	}
	err := c.request(ctx, "POST", "/api/companion/link/poll", map[string]string{"pollToken": link.pollToken}, &v, false, false)
	if err != nil {
		return false, err
	}
	if v.Status == "pending" {
		return false, nil
	}
	if v.Status != "approved" || v.DeviceID == "" {
		return false, &Refusal{Code: "unexpected_response"}
	}
	if err = c.saveToken(v.DeviceToken); err != nil {
		return false, err
	}
	return true, nil
}

type Identity struct {
	Role      string `json:"role"`
	IsOfficer bool   `json:"isOfficer"`
	// ServerScoring and ServerScoringOff are the site's server_scoring_publish
	// switch as /me answered it, in three states: the JSON literal true is on
	// (ServerScoring), the literal false is off (ServerScoringOff), and
	// anything else (missing, null, another type: a site that cannot read its
	// switch, or one without the field) is unknown (both false). Neither is
	// ever saved with the identity.
	ServerScoring    bool `json:"-"`
	ServerScoringOff bool `json:"-"`
}

// UnmarshalJSON reads /me strictly for the switch and as before for the role.
func (v *Identity) UnmarshalJSON(b []byte) error {
	var w struct {
		Role      string `json:"role"`
		IsOfficer bool   `json:"isOfficer"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	// Only the exact key is the switch: a struct tag would also match
	// "ServerScoring" or "SERVERSCORING" (encoding/json folds case).
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return err
	}
	site := string(bytes.TrimSpace(keys["serverScoring"]))
	*v = Identity{Role: w.Role, IsOfficer: w.IsOfficer, ServerScoring: site == "true", ServerScoringOff: site == "false"}
	return nil
}

func (c *Client) Me(ctx context.Context) (Identity, error) {
	var v Identity
	err := c.request(ctx, "GET", "/api/companion/me", nil, &v, true, true)
	if err == nil {
		c.mu.Lock()
		// The site's switch is not part of the identity: flipping it keeps a
		// remembered night-file refusal.
		who := Identity{Role: v.Role, IsOfficer: v.IsOfficer}
		if c.identity != who {
			c.nightDenied = nil
			_ = os.Remove(filepath.Join(c.dir, "night-permission.json"))
		}
		c.identity = who
		c.mu.Unlock()
	}
	return v, err
}
