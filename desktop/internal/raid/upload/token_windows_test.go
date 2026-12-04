//go:build windows

package upload

import (
	"bytes"
	"testing"
)

func TestWindowsCurrentUserTokenRoundTrip(t *testing.T) {
	plain := []byte("synthetic-device-token")
	protected, err := protectDeviceToken(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(protected, plain) {
		t.Fatal("plaintext in protected blob")
	}
	decoded, err := unprotectDeviceToken(protected)
	if err != nil || !bytes.Equal(decoded, plain) {
		t.Fatalf("round trip: %v", err)
	}
	protected[len(protected)/2] ^= 0xff
	if _, err = unprotectDeviceToken(protected); err == nil {
		t.Fatal("corrupt protected token accepted")
	}
}
