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
			return "", errors.New("protected site link is unavailable on this platform; link again")
		}
		data, err = c.tokenCodec.open(data[len(tokenEnvelope):])
		if err != nil {
			return "", errors.New("cannot decrypt private site link; link again")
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
