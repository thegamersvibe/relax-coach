package upload

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// approvedLinkClient is a client whose next link poll is answered with
// testToken, so the poll goes on to save it.
func approvedLinkClient(t *testing.T) (*Client, Link) {
	t.Helper()
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{"status": "approved", "deviceToken": testToken, "deviceId": "synthetic-device"})
	})
	return c, Link{Code: "ABCD2345", ExpiresAt: time.Now().Add(time.Minute), pollToken: "synthetic-poll"}
}

// checkFailedSave: Settings shows the text of PollLink's error, so it stays the
// plain sentence. The log names the step and the cause. Neither has the token
// or a path (a path holds the Windows user name).
func checkFailedSave(t *testing.T, c *Client, err error, logged, step string) {
	t.Helper()
	if err == nil || err.Error() != "could not save private site link" {
		t.Fatalf("shown text: %v", err)
	}
	if c.Linked() {
		t.Fatal("linked without a saved token")
	}
	if !strings.Contains(logged, "could not save private site link: "+step+": ") {
		t.Fatalf("log does not name the step %q: %q", step, logged)
	}
	for _, private := range []string{testToken, c.dir, filepath.Base(c.dir), ".upload-", "device-token"} {
		if strings.Contains(err.Error(), private) || strings.Contains(logged, private) {
			t.Fatalf("%q reached the shown text or the log: %q %q", private, err, logged)
		}
	}
}

func TestFailedLinkSaveKeepsItsCause(t *testing.T) {
	c, link := approvedLinkClient(t)
	// A file where the app's folder should be: no step of the save can work.
	c.dir = filepath.Join(c.dir, "taken")
	if err := os.WriteFile(c.dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	logs := captureLog(t)
	done, err := c.PollLink(context.Background(), link)
	var cause *fs.PathError
	if done || !errors.As(err, &cause) || cause.Op != "mkdir" {
		t.Fatalf("cause lost: done=%v %#v", done, err)
	}
	checkFailedSave(t, c, err, logs.String(), "mkdir")
}

func TestSaveCauseDropsPaths(t *testing.T) {
	reason := errors.New("in use")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&os.LinkError{Op: "rename", Old: "/private/a", New: "/private/b", Err: reason}, "rename: in use"},
		{&fs.PathError{Op: "sync", Path: "/private/a", Err: reason}, "sync: in use"},
		{errors.New("nonregular app state"), "nonregular app state"},
		{&os.LinkError{Op: "rename", Old: "/private/a", New: "/private/b", Err: &fs.PathError{Op: "open", Path: "/private/a", Err: reason}}, "open: in use"},
		{&fs.PathError{Op: "sync", Path: "/private/a", Err: fmt.Errorf("again: %w", &fs.PathError{Op: "open", Path: "/private/b", Err: reason})}, "open: in use"},
	} {
		if got := saveCause(tc.err); got != tc.want {
			t.Errorf("%q; want %q", got, tc.want)
		}
	}
}
