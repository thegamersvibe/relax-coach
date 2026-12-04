package upload

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// This reversible fixture tests storage/migration plumbing, not cryptography.
func syntheticTokenCodec() tokenCodec {
	return tokenCodec{encrypted: true,
		seal: func(b []byte) ([]byte, error) {
			out := make([]byte, len(b))
			for i, v := range b {
				out[i] = v ^ 0x91
			}
			return out, nil
		},
		open: func(b []byte) ([]byte, error) {
			out := make([]byte, len(b))
			for i, v := range b {
				out[i] = v ^ 0x91
			}
			return out, nil
		},
	}
}
func TestTokenReplacementSerializesDiskAndLinkIdentity(t *testing.T) {
	c, err := NewClient("http://127.0.0.1:9", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.dir, "device-token")
	before, _ := os.ReadFile(path)
	c.mu.Lock()
	done := make(chan error, 1)
	go func() { done <- c.saveToken("new-synthetic-device") }()
	time.Sleep(30 * time.Millisecond)
	during, _ := os.ReadFile(path)
	c.mu.Unlock()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, during) {
		t.Fatal("disk credential replaced before link-state lock")
	}
}

func TestProtectedTokenMigratesAndReopens(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "device-token")
	if err := os.WriteFile(path, []byte(testToken), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := newClientWithTokenCodec("http://127.0.0.1:9", dir, syntheticTokenCodec())
	if err != nil {
		t.Fatal(err)
	}
	if !c.Linked() {
		t.Fatal("migration lost token")
	}
	encrypted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted, []byte(testToken)) || !bytes.HasPrefix(encrypted, tokenEnvelope) {
		t.Fatal("plain credential retained")
	}
	again, err := newClientWithTokenCodec(c.base, dir, syntheticTokenCodec())
	if err != nil || again.token != testToken {
		t.Fatalf("protected reload failed: %v", err)
	}
	if err = again.saveToken("replacement-synthetic"); err != nil {
		t.Fatal(err)
	}
	encrypted, _ = os.ReadFile(path)
	if bytes.Contains(encrypted, []byte("replacement-synthetic")) {
		t.Fatal("saved replacement in plaintext")
	}
}
func TestProtectedTokenFailsClosedWithoutPlainFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "device-token")
	original := []byte(testToken)
	_ = os.WriteFile(path, original, 0600)
	codec := syntheticTokenCodec()
	codec.seal = func([]byte) ([]byte, error) { return nil, errors.New("provider secret") }
	if _, err := newClientWithTokenCodec("http://127.0.0.1:9", dir, codec); err == nil {
		t.Fatal("failed migration admitted")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(after, original) {
		t.Fatal("failed migration destroyed legacy credential")
	}
	_ = os.WriteFile(path, append(append([]byte(nil), tokenEnvelope...), []byte("corrupted")...), 0600)
	codec = syntheticTokenCodec()
	codec.open = func([]byte) ([]byte, error) { return nil, errors.New("provider secret") }
	c, err := newClientWithTokenCodec("http://127.0.0.1:9", dir, codec)
	if err != nil || c.Linked() || bytes.Contains([]byte(c.LinkNotice()), []byte("provider secret")) {
		t.Fatal("decryption did not fail safely")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unreadable credential still blocks relinking")
	}
}
