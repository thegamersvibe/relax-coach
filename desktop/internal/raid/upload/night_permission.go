package upload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type nightTokenKey struct{}

type nightPermission struct {
	TokenHash string   `json:"tokenHash"`
	Identity  Identity `json:"identity"`
	Code      string   `json:"code"`
}

func permissionCode(code string) bool {
	return code == "forbidden" || code == "blocked" || code == "not_member"
}
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
func (c *Client) loadNightDenial() {
	path := filepath.Join(c.dir, "night-permission.json")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > int64(limits.Response) {
		return
	}
	data, err := os.ReadFile(path)
	var state nightPermission
	if err != nil || json.Unmarshal(data, &state) != nil || state.TokenHash != tokenHash(c.token) || !permissionCode(state.Code) {
		return
	}
	c.identity = state.Identity
	c.nightDenied = &Refusal{Status: 403, Code: state.Code}
}
func (c *Client) rememberNightDenial(token string, err error) {
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Status != 403 || !permissionCode(refusal.Code) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != token {
		return
	}
	c.nightDenied = &Refusal{Status: 403, Code: refusal.Code}
	data, _ := json.Marshal(nightPermission{tokenHash(token), c.identity, refusal.Code})
	_ = privateWrite(c.dir, "night-permission.json", data)
}
func (c *Client) rejectToken(token string, generation uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Bind rejection to the link used at send time, even when a new link
	// reuses the same credential. Both checks and deletion share this lock.
	if c.token != token || c.linkGeneration != generation {
		return
	}
	c.token = ""
	c.linkGeneration++
	c.sessionIdentity = Identity{}
	c.linkNotice = "Link this PC again in Settings"
	c.nightDenied = nil
	_ = os.Remove(filepath.Join(c.dir, "device-token"))
	_ = os.Remove(filepath.Join(c.dir, "night-permission.json"))
}
