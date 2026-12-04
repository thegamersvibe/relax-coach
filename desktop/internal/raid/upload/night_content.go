package upload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Only night-content refusals are stable for the same original bytes. Never
// remember permissions, receipt/transport failures, or recoverable raw attempts.
func fixedNightContent(status int, code string) bool {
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

func nightContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type nightContentDenial struct {
	Status int    `json:"status"`
	Code   string `json:"code"`
}

func (c *Client) nightContentRefusal(hash string) error {
	path := filepath.Join(c.dir, "night-refused-"+hash+".json")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > int64(limits.Response) {
		return errors.New("Could not read rejected night status. Local files are kept.")
	}
	data, err := os.ReadFile(path)
	var denied nightContentDenial
	if err != nil || json.Unmarshal(data, &denied) != nil || !fixedNightContent(denied.Status, denied.Code) {
		return errors.New("Could not read rejected night status. Local files are kept.")
	}
	return &Refusal{Status: denied.Status, Code: denied.Code}
}

func (c *Client) rememberNightContentRefusal(hash string, err error) error {
	var refusal *Refusal
	if !errors.As(err, &refusal) || !fixedNightContent(refusal.Status, refusal.Code) {
		return err
	}
	// One small record per refused content hash; no filename, original bytes,
	// credential, ticket or signed URL. New bytes naturally have a different key.
	data, _ := json.Marshal(nightContentDenial{refusal.Status, refusal.Code})
	if e := privateWrite(c.dir, "night-refused-"+hash+".json", data); e != nil {
		return errors.New("Could not save rejected night status. Local files are kept.")
	}
	return err
}
