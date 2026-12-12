package upload

import (
	"os"
	"testing"
	"time"
)

// jobKinds summarizes the persisted queue: scored jobs with their night count,
// upload-only jobs, stopped jobs.
func jobKinds(st uploadState) (scored, nights, found, stopped int) {
	for _, j := range st.Jobs {
		if j.Stopped {
			stopped++
		}
		if j.Input.Found != nil {
			found++
		} else {
			scored++
			nights += len(j.Input.Nights)
		}
	}
	return
}

// #163 (b): an upload-only request never displaces pending scored work for
// the same unchanged log. The scored job (night files and raw) stays queued
// as it was, and the upload-only request is refused with a line that says why.
func TestUploadOnlyNeverDisplacesScoredJob(t *testing.T) {
	f := &testTransport{linked: true, site: true}
	dir := t.TempDir()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	siteAnswered(t, m)
	scored, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(scored); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(dir + "/upload-state.json")
	err = m.Enqueue(found)
	if err == nil || err.Error() != UploadOnlyScoredQueued {
		t.Fatalf("upload-only request over a queued scored job: %v", err)
	}
	st := queuedJobs(t, dir)
	if s, n, fo, stop := jobKinds(st); s != 1 || n != 1 || fo != 0 || stop != 0 {
		t.Fatalf("queue after the upload-only request: scored=%d nights=%d found=%d stopped=%d", s, n, fo, stop)
	}
	if after, _ := os.ReadFile(dir + "/upload-state.json"); string(after) != string(before) {
		t.Fatal("the refused upload-only request changed the saved queue")
	}
	if m.Status().Pending != 1 {
		t.Fatalf("pending %d", m.Status().Pending)
	}
}

// The other way round: a scored job for a log already queued upload-only
// replaces it (the scored job sends the same raw log and its night files), so
// the scored night is queued and nothing that was queued is lost.
func TestScoredJobReplacesQueuedUploadOnlyJob(t *testing.T) {
	f := &testTransport{linked: true, site: true}
	dir := t.TempDir()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	siteAnswered(t, m)
	scored, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(scored); err != nil {
		t.Fatal(err)
	}
	st := queuedJobs(t, dir)
	if s, n, fo, stop := jobKinds(st); s != 1 || n != 1 || fo != 0 || stop != 0 || len(st.Abandon) != 0 {
		t.Fatalf("queue after the scored request: scored=%d nights=%d found=%d stopped=%d abandon=%d", s, n, fo, stop, len(st.Abandon))
	}
}

// A stopped scored job (retired after failures) is not pending work: an
// upload-only request for the same log may replace it.
func TestUploadOnlyMayReplaceStoppedScoredJob(t *testing.T) {
	f := &testTransport{linked: true, site: true}
	dir := t.TempDir()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	siteAnswered(t, m)
	scored, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(scored); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	s.Jobs[0].Stopped, s.Jobs[0].RetryAfter = true, time.Now().Add(time.Hour)
	if err := m.saveLocked(s); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	m.mu.Unlock()
	if err = m.Enqueue(found); err != nil {
		t.Fatalf("upload-only refused over a stopped scored job: %v", err)
	}
	if sc, _, fo, _ := jobKinds(queuedJobs(t, dir)); sc != 0 || fo != 1 {
		t.Fatalf("queue: scored=%d found=%d", sc, fo)
	}
}
