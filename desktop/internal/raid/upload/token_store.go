package upload

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
)

type tokenCodec struct {
	encrypted  bool
	seal, open func([]byte) ([]byte, error)
}

var tokenEnvelope = []byte("RC-DPAPI-v1\n")

func (c *Client) readTokenFile() (string, error) {
	path := filepath.Join(c.dir, "device-token")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > int64(limits.Response) {
		return "", errors.New("cannot read private site link")
	}
	if err = os.Chmod(path, 0600); err != nil {
		return "", errors.New("cannot protect private site link")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("cannot read private site link")
	}
	encrypted := bytes.HasPrefix(data, tokenEnvelope)
	if encrypted {
		if !c.tokenCodec.encrypted {
			return c.discardUnreadableToken(path)
		}
		data, err = c.tokenCodec.open(data[len(tokenEnvelope):])
		if err != nil || !validToken(string(data)) {
			return c.discardUnreadableToken(path)
		}
	}
	if !validToken(string(data)) {
		return "", errors.New("cannot read private site link")
	}
	token := string(data)
	if c.tokenCodec.encrypted && !encrypted {
		if err = c.writeTokenFile(token); err != nil {
			return "", errors.New("cannot protect existing private site link")
		}
	}
	return token, nil
}

// An unreadable protected credential cannot be reused, but must not disable
// the manager/linker needed to replace it. Never fall back to plaintext bytes.
func (c *Client) discardUnreadableToken(path string) (string, error) {
	if err := os.Remove(path); err != nil {
		return "", errors.New("cannot remove unreadable private site link")
	}
	c.linkNotice = "This PC needs to be linked again"
	return "", nil
}

func (c *Client) LinkNotice() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.linkNotice
}

func (c *Client) writeTokenFile(token string) error {
	data := []byte(token)
	if c.tokenCodec.encrypted {
		sealed, err := c.tokenCodec.seal(data)
		if err != nil || len(sealed) == 0 {
			return errors.New("cannot protect private site link")
		}
		data = append(append([]byte(nil), tokenEnvelope...), sealed...)
	}
	return privateWrite(c.dir, "device-token", data)
}
