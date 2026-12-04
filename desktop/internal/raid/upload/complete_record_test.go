package upload

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

type lostStartRemote struct{ rawRemote }

func (lostStartRemote) start(context.Context, Manifest) (rawStart, error) {
	return rawStart{}, &Refusal{Code: "network"}
}

func TestLostStartReplyCannotDowngradeCompleteRecord(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	_, p := twoParts(t)
	if err := c.transfer(context.Background(), p, rawWire{c}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.dir, "raw-"+p.Manifest.RawHash+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.transfer(context.Background(), p, lostStartRemote{rawWire{c}}); err == nil {
		t.Fatal("lost start reply succeeded")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("complete record downgraded: %s", after)
	}
	if err = c.AbandonRaw(context.Background(), p.Manifest.RawHash); err != nil {
		t.Error(err)
	}
	if f.abandons != 0 {
		t.Error("abandoned completed upload")
	}
	if err = c.rawAllowed(p.Manifest.RawHash); err != nil {
		t.Error("complete upload paused:", err)
	}
	if err = c.transfer(context.Background(), p, rawWire{c}); err != nil {
		t.Fatal("complete start did not recover:", err)
	}
}
