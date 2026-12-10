package upload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const NightRefusalTTL = 7 * 24 * time.Hour

// The pinned site's night-file schema version (docs/raid/NIGHT-FILE.md).
const NightSchemaVersion = 1

// Only night-content refusals are stable for the same original bytes. Never
// remember permissions, receipt/transport failures, or recoverable raw attempts.
// A 409 server_scored is remembered too: while the site scores that night
// itself it refuses every app version of it, so the same bytes would only be
// refused again. The usual expiry, version check and Settings retry apply.
func fixedNightContent(status int, code string) bool {
	if status == 409 {
		return serverScored(status, code)
	}
	if status != 400 && status != 413 {
		return false
	}
	switch code {
	case "invalid_utf8", "invalid_json", "invalid_schema", "noncanonical_json",
		"content_hash_mismatch", "night_id_mismatch", "no_boss_fight",
		"file_too_large", "decompressed_too_large":
		return true
	}
	return false
}

// serverScored is the site's answer to a night confirm for a night it scores
// itself (its server-scoring switch is on). Terminal for that night: not
// retried, and the app's browse pack for it is not wanted.
func serverScored(status int, code string) bool {
	return status == 409 && code == "server_scored"
}

func nightContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type nightContentDenial struct {
	Status            int       `json:"status"`
	Code              string    `json:"code"`
	RefusedAt         time.Time `json:"refusedAt"`
	AppVersion        string    `json:"appVersion"`
	SiteSchemaVersion int       `json:"siteSchemaVersion"`
}

func (c *Client) nightContentRefusal(hash string) error {
	c.nightMemoMu.Lock()
	defer c.nightMemoMu.Unlock()
	path := filepath.Join(c.dir, "night-refused-"+hash+".json")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > int64(limits.Response) {
		log.Print("Guild upload ignored unreadable or damaged night refusal memory.")
		_ = os.Remove(path) // owned entry only; never follow a link or recurse
		return nil
	}
	data, err := os.ReadFile(path)
	var denied nightContentDenial
	if err != nil || json.Unmarshal(data, &denied) != nil || !fixedNightContent(denied.Status, denied.Code) || denied.RefusedAt.After(time.Now()) {
		log.Print("Guild upload ignored unreadable or damaged night refusal memory.")
		_ = os.Remove(path) // owned entry only; never follow a link or recurse
		return nil
	}
	if !time.Now().Before(denied.RefusedAt.Add(NightRefusalTTL)) || denied.AppVersion != c.appVersion || denied.SiteSchemaVersion != c.siteSchemaVersion {
		_ = os.Remove(path)
		return nil
	}
	return &Refusal{Status: denied.Status, Code: denied.Code}
}

// ClearNightRefusals is the Settings retry action, not a permissions/quota reset.
func (c *Client) ClearNightRefusals() error {
	c.nightMemoMu.Lock()
	defer c.nightMemoMu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("Could not clear rejected night status. Try again later.")
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "night-refused-") || !strings.HasSuffix(name, ".json") || !validHash(strings.TrimSuffix(strings.TrimPrefix(name, "night-refused-"), ".json")) {
			continue
		}
		if err := os.Remove(filepath.Join(c.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("Could not clear rejected night status. Try again later.")
		}
	}
	return nil
}

func (c *Client) rememberNightContentRefusal(hash string, err error) error {
	var refusal *Refusal
	if !errors.As(err, &refusal) || !fixedNightContent(refusal.Status, refusal.Code) {
		return err
	}
	c.nightMemoMu.Lock()
	defer c.nightMemoMu.Unlock()
	// One small record per refused content hash; no filename, original bytes,
	// credential, ticket or signed URL. New bytes naturally have a different key.
	data, _ := json.Marshal(nightContentDenial{Status: refusal.Status, Code: refusal.Code, RefusedAt: time.Now(), AppVersion: c.appVersion, SiteSchemaVersion: c.siteSchemaVersion})
	if e := privateWrite(c.dir, "night-refused-"+hash+".json", data); e != nil {
		return errors.New("Could not save rejected night status. Local files are kept.")
	}
	return err
}
