package upload

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// closeHook runs after a response body is closed.
type closeHook struct {
	io.ReadCloser
	after func()
}

func (b closeHook) Close() error { e := b.ReadCloser.Close(); b.after(); return e }

// Uploads Off then On between a prep-less start's /upload/start answer and the
// save of its choice: the retire clears StartPrep and queues the abandon, so
// the canceled pass must not write its "no prep" choice onto the resumed job.
// The row restarted after the abandon carries the still-available excerpt.
func TestCanceledStartDoesNotSaveItsPrepChoice(t *testing.T) {
	c, f := newRawContract(t)
	c.backoff = time.Microsecond
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	seedSiteRow(t, c, f, in, nil, false)
	f.quietConflict = true
	m, e := NewManager(c.dir, c)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	in.PrepExcerpt = []byte(prepFixture)
	if e = m.Enqueue(in); e != nil {
		t.Fatal(e)
	}
	var sent []bool
	f.onStart = func(mm Manifest) { sent = append(sent, mm.Prep != nil) }
	tr := c.api.Transport
	if tr == nil {
		tr = http.DefaultTransport
	}
	var once sync.Once
	c.api.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		resp, err := tr.RoundTrip(r)
		if err == nil && resp.StatusCode == 200 && strings.HasSuffix(r.URL.Path, "/upload/start") {
			resp.Body = closeHook{resp.Body, func() {
				once.Do(func() {
					if e := m.SetEnabled(false); e != nil {
						t.Error(e)
					}
					if e := m.SetEnabled(true); e != nil {
						t.Error(e)
					}
				})
			}}
		}
		if strings.HasSuffix(r.URL.Path, "/upload/abandon") {
			_, raw := readUploadState(t, c.dir)
			if bytes.Contains(raw, []byte(`"startPrep":{}`)) {
				t.Error("the canceled start saved its prep-less choice onto the resumed job")
			}
		}
		return resp, err
	})
	m.Start()
	st := waitStatus(t, m, func(s Status) bool { return !s.Busy && (s.Pending == 0 || strings.Contains(s.Message, "stopped")) })
	f.mu.Lock()
	defer f.mu.Unlock()
	t.Logf("startPrepPresent=%v abandons=%d puts=%v status=%s", sent, f.abandons, f.puts, st.Message)
	if f.abandons != 1 || !f.complete || f.manifest.Prep == nil {
		t.Errorf("after retirement the new row lost the available prep: abandons=%d complete=%v prep=%v", f.abandons, f.complete, f.manifest.Prep != nil)
	}
	if len(sent) < 3 || !sent[len(sent)-1] {
		t.Errorf("starts with prep = %v, want the last start to carry prep", sent)
	}
}
