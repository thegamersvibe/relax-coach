package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

const NightMaxBytes = 8 << 20
const NightMaxRawBytes = 32 << 20

// NightFile is the writer seam: already-written filename and original bytes.
// Neither the filename nor a local path is transmitted to a control route.
type NightFile struct {
	Name  string
	Bytes []byte
}
type NightResult struct {
	OK             bool    `json:"ok"`
	Action         string  `json:"action"`
	ID             string  `json:"id"`
	DuplicateOf    *string `json:"duplicateOf"`
	CleanupPending bool    `json:"cleanupPending"`
}

func (c *Client) UploadNight(ctx context.Context, file NightFile) (NightResult, error) {
	var result NightResult
	if file.Name == "" || filepath.Base(file.Name) != file.Name || strings.ContainsAny(file.Name, `\/`) || len(file.Bytes) == 0 {
		return result, &Refusal{Code: "no_boss_fight"}
	}
	if len(file.Bytes) > NightMaxRawBytes {
		return result, &Refusal{Status: 413, Code: "decompressed_too_large"}
	}
	if !c.Linked() {
		return result, errors.New("Link this app before uploading.")
	}
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	if _, err := z.Write(file.Bytes); err != nil {
		return result, errors.New("could not compress night file")
	}
	if err := z.Close(); err != nil {
		return result, errors.New("could not compress night file")
	}
	if compressed.Len() > NightMaxBytes {
		return result, &Refusal{Status: 413, Code: "file_too_large"}
	}
	var issued struct {
		Path                 string `json:"path"`
		SignedURL            string `json:"signedUrl"`
		MaxBytes             int    `json:"maxBytes"`
		MaxDecompressedBytes int    `json:"maxDecompressedBytes"`
	}
	// PR #2 requires a session and a receipt cookie; W6 must add device admission.
	// Do not invent a token receipt field or silently claim the 401 is a success.
	if err := c.request(ctx, "POST", "/api/raid-nights/upload-url", nil, &issued, true, false); err != nil {
		return result, err
	}
	if !strings.HasPrefix(issued.Path, "night-files/") || strings.Contains(issued.Path, "..") || !strings.HasSuffix(issued.Path, ".json.gz") || issued.MaxBytes != NightMaxBytes || issued.MaxDecompressedBytes != NightMaxRawBytes {
		return result, &Refusal{Code: "unexpected_response"}
	}
	if err := c.put(ctx, issued.SignedURL, bytes.NewReader(compressed.Bytes()), int64(compressed.Len())); err != nil {
		return result, err
	}
	err := c.request(ctx, "POST", "/api/raid-nights/confirm", map[string]string{"path": issued.Path}, &result, true, false)
	if err == nil && (!result.OK || result.ID == "" || (result.Action != "insert" && result.Action != "replace" && result.Action != "unchanged")) {
		err = &Refusal{Code: "unexpected_response"}
	}
	return result, err
}

// Storage capabilities are bearer URLs; never add a device token or cookies,
// never follow a redirect, and never put a signed URL in an error or progress.
func (c *Client) put(ctx context.Context, rawURL string, body io.Reader, size int64) error {
	u, err := url.Parse(rawURL)
	if err != nil || !safeURL(u) {
		return &Refusal{Code: "unexpected_response"}
	}
	req, err := http.NewRequestWithContext(ctx, "PUT", rawURL, body)
	if err != nil {
		return errors.New("invalid Storage request")
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/gzip")
	req.Header.Set("x-upsert", "false")
	res, err := c.storage.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Refusal{Code: "network"}
	}
	return decodeResponse(res, nil)
}
