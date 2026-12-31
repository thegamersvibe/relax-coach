package upload

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// downPackSite is revisionSite with a pack route that first gives these answers.
type downPackSite struct {
	*revisionSite
	answers []error
}

var packDown = &Refusal{Status: 503, Code: "unavailable"}

func (f *downPackSite) UploadPack(ctx context.Context, p PackInput) error {
	f.mu.Lock()
	if len(f.answers) == 0 {
		f.mu.Unlock()
		return f.revisionSite.UploadPack(ctx, p)
	}
	defer f.mu.Unlock()
	var m packManifest
	if err := json.Unmarshal(p.Manifest, &m); err != nil {
		return err
	}
	err := f.answers[0]
	f.answers = f.answers[1:]
	f.calls = append(f.calls, "pack "+m.Revision[:1]+" down")
	return err
}

// packFiles counts the saved packs.
func packFiles(t *testing.T, dir string) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "pack-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}

// The site has the night of the shorter log but not its pack when the log grows
// and is scored again: the pack of that night still goes out, unless the user's
// own score replaces the night.
func TestGrownLogStillSendsTheOwedPack(t *testing.T) {
	refused := &Refusal{Status: 400, Code: "part_hash_mismatch"}
	if !packContentRefusal(refused) {
		t.Fatal("not a content refusal")
	}
	const grown = "night d,raw,pack d down,pack d down,abandon,raw,"
	for _, c := range []struct {
		name          string
		answers       []error
		restart, open bool
		want, notice  string
	}{
		{name: "fails before and in the new score's pass", answers: []error{packDown, packDown}, want: grown + "pack d", notice: "uploaded and confirmed"},
		{name: "fails after the raw upload too", answers: []error{packDown, packDown, packDown}, want: grown + "pack d down,pack d", notice: "uploaded and confirmed"},
		{name: "restart", answers: []error{packDown, packDown, packDown}, restart: true, want: grown + "pack d down,pack d", notice: "uploaded and confirmed"},
		{name: "the user scores the log", answers: []error{packDown, packDown, packDown}, open: true, want: grown + "pack d down,night e,pack e", notice: "uploaded and confirmed"},
		{name: "the user scores the log after a restart", answers: []error{packDown, packDown, packDown}, restart: true, open: true, want: grown + "pack d down,night e,pack e", notice: "uploaded and confirmed"},
		{name: "refused content is not rebuilt", answers: []error{packDown, packDown, refused}, want: grown + "pack d down", notice: "stopped: part_hash_mismatch. The combat log grew since."},
		{name: "gone for good before the log grew", answers: []error{&Refusal{Status: 403, Code: "forbidden"}}, want: "night d,raw,pack d down,abandon,raw", notice: "another uploader"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &downPackSite{newRevisionSite(true), c.answers}
			close(f.release)
			dir := t.TempDir()
			m := growManager(t, dir, f)
			short := []byte("Invented log\n")
			long := append(append([]byte(nil), short...), "Invented rest\n"...)
			path := rawInput(t, short).Path
			build := func(context.Context, RawInput, NightFile) ([]PackInput, error) {
				t.Error("rebuilt a pack from the longer log")
				return nil, errPackInvalid
			}
			m.SetPackBuilder(build)
			m.SetRescorer(func(_ context.Context, old RawInput) (RawInput, []string, error) {
				return packedScore(t, old.Path, long, "e"), nil, nil
			})
			at := time.Now()
			// pass moves the clock past every retry delay and waits for the calls.
			pass := func(calls string) {
				t.Helper()
				at = at.Add(time.Hour)
				now := at
				m.mu.Lock()
				m.now = func() time.Time { return now }
				m.mu.Unlock()
				m.Wake()
				waitStatus(t, m, func(s Status) bool { return !s.Busy && f.seen() == calls })
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role != "" })
			if err := m.Enqueue(packedScore(t, path, short, "d")); err != nil {
				t.Fatal(err)
			}
			waitStatus(t, m, func(s Status) bool { return !s.Busy && f.seen() == "night d,raw,pack d down" })
			writeLog(t, path, long, 2*QuietPeriod)
			first := c.want
			if len(c.answers) == 3 {
				first = grown + "pack d down"
			}
			pass(first)
			if c.restart {
				m.Close()
				m = growManager(t, dir, f)
				m.status.Role, m.status.IsOfficer = "officer", true
				m.SetPackBuilder(build)
				m.Start()
			}
			if c.open {
				if err := m.Enqueue(packedScore(t, path, long, "e")); err != nil {
					t.Fatal(err)
				}
			}
			pass(c.want)
			pass(c.want) // nothing is sent twice
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			if !strings.Contains(s.PackMessage, c.notice) {
				t.Fatalf("notice %q", s.PackMessage)
			}
			m.Close()
			if n := packFiles(t, dir); n != 0 {
				t.Fatalf("%d pack files left", n)
			}
		})
	}
}

// The log grows twice: the owed pack stays owed, once, and its file stays.
func TestOwedPackSurvivesASecondGrowth(t *testing.T) {
	dir := t.TempDir()
	m := growManager(t, dir, &testTransport{linked: true})
	m.status.Role, m.status.IsOfficer = "officer", true
	logs := [][]byte{[]byte("Invented log\n"), []byte("Invented log\nInvented rest\n"), []byte("Invented log\nInvented rest\nInvented end\n")}
	path := rawInput(t, logs[0]).Path
	if err := m.Enqueue(packedScore(t, path, logs[0], "d")); err != nil {
		t.Fatal(err)
	}
	// A night the site does not have is sent again, with a pack of its own.
	owes := func() []NightFile {
		var next queued
		owePacks(&next, m.state.Jobs[0])
		return next.PacksOwed
	}
	if owed := owes(); len(owed) != 0 {
		t.Fatalf("owed before the night was accepted: %+v", owed)
	}
	acceptNight(&m.state.Jobs[0], m.state.Jobs[0].Input.Nights[0])
	ref := m.state.Jobs[0].Input.Nights[0].PackRefs
	// It was tried in the older format, after a probe: that is not chosen anew.
	setPackFormat(&m.state.Jobs[0], nightKey(m.state.Jobs[0].Input.Nights[0]), 1)
	m.state.Jobs[0].PackLegacyProbe = []string{nightKey(m.state.Jobs[0].Input.Nights[0])}
	for i, revision := range []string{"e", "f"} {
		old := &m.state.Jobs[0]
		m.activeID = old.ID
		if err := m.enqueue(packedScore(t, path, logs[i+1], revision), old, nil); err != nil {
			t.Fatal(err)
		}
		owed := m.state.Jobs[0].PacksOwed
		if len(owed) != 1 || nightIdentity(owed[0]) != strings.Repeat("a", 64) || !reflect.DeepEqual(owed[0].PackRefs, ref) || packFiles(t, dir) != 1 {
			t.Fatalf("growth %d: owed %+v, %d pack files", i+1, owed, packFiles(t, dir))
		}
		if key := nightKey(owed[0]); m.state.Jobs[0].PackFormats[key] != 1 || !reflect.DeepEqual(m.state.Jobs[0].PackLegacyProbe, []string{key}) {
			t.Fatalf("growth %d: formats %v, probes %v", i+1, m.state.Jobs[0].PackFormats, m.state.Jobs[0].PackLegacyProbe)
		}
	}
	// Once it arrived it is no longer owed.
	m.state.Jobs[0].PacksDone = []string{ref[0].ID}
	if owed := owes(); len(owed) != 0 {
		t.Fatalf("still owed: %+v", owed)
	}
}

// The user's score replaces one night: its owed pack goes, also when a new score
// had left that night out, and the other night's pack keeps its state.
func TestOpenedNightDropsOnlyItsOwedPack(t *testing.T) {
	dir := t.TempDir()
	m := growManager(t, dir, &testTransport{linked: true})
	short, long := []byte("Invented log\n"), []byte("Invented log\nInvented rest\n")
	path := rawInput(t, short).Path
	if err := m.Enqueue(scoredAt(path, short, "a", "c")); err != nil {
		t.Fatal(err)
	}
	old := &m.state.Jobs[0]
	for i := range old.Input.Nights {
		acceptNight(old, old.Input.Nights[i])
		old.Input.Nights[i].PackRefs = []PackRef{{ID: strings.Repeat(string("12"[i]), 64), Format: 1}}
	}
	m.activeID = old.ID
	if err := m.enqueue(scoredAt(path, long, "c"), old, []string{"Invented notice"}); err != nil {
		t.Fatal(err)
	}
	job := &m.state.Jobs[0]
	if len(job.PacksOwed) != 2 {
		t.Fatalf("owed %+v", job.PacksOwed)
	}
	other := job.PacksOwed[1]
	job.PacksDone = []string{other.PackRefs[0].ID}
	if err := m.Enqueue(scoredAt(path, long, "a")); err != nil {
		t.Fatal(err)
	}
	job = &m.state.Jobs[0]
	if !reflect.DeepEqual(job.PacksOwed, []NightFile{other}) || !reflect.DeepEqual(job.PacksDone, []string{other.PackRefs[0].ID}) {
		t.Fatalf("owed %+v, done %v", job.PacksOwed, job.PacksDone)
	}
	b, err := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	if err != nil || !strings.Contains(string(b), `"packsOwed"`) {
		t.Fatalf("not saved: %v", err)
	}
}

// A job saved by an older version has one pack format for all its nights.
func TestOwedPackKeepsTheJobWideFormat(t *testing.T) {
	n := scoredAt("log", []byte("Invented log\n"), "a").Nights[0]
	n.PackRefs = []PackRef{{ID: strings.Repeat("2", 64), Format: 2}, {ID: strings.Repeat("1", 64), Format: 1}}
	grown := queued{Input: RawInput{Nights: []NightFile{n}}, PackFormat: 1}
	acceptNight(&grown, n)
	m := growManager(t, t.TempDir(), &testTransport{linked: true})
	var next queued
	owePacks(&next, grown)
	if len(next.PacksOwed) != 1 || m.packFormat(&next, next.PacksOwed[0]) != 1 {
		t.Fatalf("owed %+v, formats %v", next.PacksOwed, next.PackFormats)
	}
}

// The user's score of the same bytes, without packs, replaces a night whose
// owed pack waits for a retry: it does not wait for that pack.
func TestOpenedNightDoesNotWaitForTheOwedPack(t *testing.T) {
	m := growManager(t, t.TempDir(), &testTransport{linked: true})
	short, long := []byte("Invented log\n"), []byte("Invented log\nInvented rest\n")
	path := rawInput(t, short).Path
	if err := m.Enqueue(scoredAt(path, short, "a")); err != nil {
		t.Fatal(err)
	}
	old := &m.state.Jobs[0]
	acceptNight(old, old.Input.Nights[0])
	old.Input.Nights[0].PackRefs = []PackRef{{ID: strings.Repeat("1", 64), Format: 1}}
	m.activeID = old.ID
	if err := m.enqueue(scoredAt(path, long, "a"), old, nil); err != nil {
		t.Fatal(err)
	}
	job := &m.state.Jobs[0]
	job.PackFailures, job.PackRetryStarted, job.RetryAfter = 1, m.now(), m.now().Add(time.Hour)
	if err := m.Enqueue(scoredAt(path, long, "a")); err != nil {
		t.Fatal(err)
	}
	now := m.state.Jobs[0]
	if len(now.PacksOwed) != 0 || nightAccepted(now, now.Input.Nights[0]) || now.PackFailures != 0 || !now.RetryAfter.IsZero() || !now.PackRetryStarted.IsZero() {
		t.Fatalf("the user's night waits: %+v", now)
	}
}

// openingSite is downPackSite whose user scores the log while a pack is sent.
type openingSite struct {
	*downPackSite
	open func() // during the first pack
	each func() // during every pack
}

func (f *openingSite) UploadPack(ctx context.Context, p PackInput) error {
	if f.each != nil {
		f.each()
	}
	if open := f.open; open != nil {
		f.open = nil
		open()
	}
	return f.downPackSite.UploadPack(ctx, p)
}

// The owed pack fails, and the user replaces its night while the next pack of
// the same pass is sent: the replacing night does not wait. If that next pack
// has to be tried again itself, the delay stays.
func TestUserScoreWhileTheNextPackIsSent(t *testing.T) {
	for _, c := range []struct {
		name    string
		answers []error
		waits   bool
	}{
		{name: "next pack arrives", answers: []error{packDown}},
		{name: "next pack fails too", answers: []error{packDown, packDown}, waits: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &openingSite{downPackSite: &downPackSite{newRevisionSite(true), c.answers}}
			m := growManager(t, t.TempDir(), f)
			m.status.Role, m.status.IsOfficer = "officer", true
			path := rawInput(t, []byte("Invented log\n")).Path
			in := packedScore(t, path, []byte("Invented log\n"), "e")
			if err := m.Enqueue(in); err != nil {
				t.Fatal(err)
			}
			// The night's own pack goes out; another night's pack is owed.
			f.stored = strings.Repeat("e", 64)
			state := &m.state.Jobs[0]
			acceptNight(state, state.Input.Nights[0])
			owed := packedScore(t, path, []byte("Invented log\n"), "d")
			staged := RawInput{Nights: []NightFile{owed.Nights[0]}}
			staged.Nights[0].PackRefs = nil
			m.stagePacks(owed, &staged)
			from := queued{Input: staged}
			acceptNight(&from, staged.Nights[0])
			owePacks(state, from)
			job := *state
			m.activeID = job.ID
			sent := 0
			f.each = func() {
				if sent++; sent == 2 {
					m.mu.Lock()
					s := m.state
					s.Jobs = append([]queued(nil), s.Jobs...)
					sendCarried(&s.Jobs[0], owed.Nights)
					err := m.saveLocked(s)
					m.mu.Unlock()
					if err != nil {
						t.Error(err)
					}
				}
			}
			err := m.uploadPacks(context.Background(), &job, Identity{Role: "officer", IsOfficer: true})
			now := m.state.Jobs[0]
			if sent != 2 || (err != nil) != c.waits || now.RetryAfter.IsZero() == c.waits || (now.PackFailures != 0) != c.waits || len(now.PacksOwed) != 0 {
				t.Fatalf("sent %d (%s), %v, %+v", sent, f.seen(), err, now)
			}
		})
	}
}

// Packs are owed and the user replaces their nights while the first is sent: the
// next is not sent, and no notice speaks of any, also not of the last one, which
// has no pack in the format the site takes.
func TestReplacedOwedPackIsNotSent(t *testing.T) {
	f := &openingSite{downPackSite: &downPackSite{revisionSite: newRevisionSite(true)}}
	dir := t.TempDir()
	m := growManager(t, dir, f)
	log := []byte("Invented log\n")
	path := rawInput(t, log).Path
	if err := m.Enqueue(scoredAt(path, log, "a")); err != nil {
		t.Fatal(err)
	}
	state := &m.state.Jobs[0]
	acceptNight(state, state.Input.Nights[0])
	state.NightsCarried = []string{nightIdentity(state.Input.Nights[0])}
	for _, revision := range []string{"d", "e", "f"} {
		in := packedScore(t, path, log, revision)
		staged := RawInput{Nights: append([]NightFile(nil), in.Nights...)}
		m.stagePacks(in, &staged)
		from := queued{Input: staged}
		acceptNight(&from, staged.Nights[0])
		owePacks(state, from)
	}
	setPackFormat(state, nightKey(state.PacksOwed[2]), 2)
	// Another log's job has the same packs, so their files stay.
	other := queued{ID: "other", PacksOwed: state.PacksOwed}
	job := *state
	m.state.Jobs = append(m.state.Jobs, other)
	m.activeID, f.stored = job.ID, strings.Repeat("d", 64)
	f.open = func() {
		if err := m.Enqueue(scoredAt(path, log, "a")); err != nil {
			t.Error(err)
		}
	}
	if len(job.PacksOwed) != 3 || packFiles(t, dir) != 3 {
		t.Fatalf("owed %+v", job.PacksOwed)
	}
	err := m.uploadPacks(context.Background(), &job, Identity{Role: "officer", IsOfficer: true})
	if err != nil || f.seen() != "pack d" || m.Status().PackMessage != "" || len(m.state.Jobs[0].PacksOwed) != 0 || packFiles(t, dir) != 3 {
		t.Fatalf("%v, sent %q, notice %q, %d pack files", err, f.seen(), m.Status().PackMessage, packFiles(t, dir))
	}
}

// The user scores the log without packs while a pack is being sent. A late
// answer about the owed pack of a replaced night delays nothing; the answer
// about another night's own pack still counts.
func TestUserScoreWhileAPackIsSent(t *testing.T) {
	for _, c := range []struct {
		name string
		own  bool // the pack being sent is the other night's own, not the owed one
		err  error
		want string
	}{
		{name: "owed pack fails", err: packDown, want: "raw,pack d down,night e"},
		{name: "owed pack arrives", want: "raw,pack d,night e"},
		{name: "own pack arrives", own: true, want: "night e,raw,pack e,night b"},
		{name: "own pack is refused for good", own: true, err: &Refusal{Status: 403, Code: "forbidden"}, want: "night e,raw,pack e down,night b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &openingSite{downPackSite: &downPackSite{revisionSite: newRevisionSite(true)}}
			f.raws, f.stored = 2, strings.Repeat("d", 64) // the raw upload succeeds
			close(f.release)
			if c.err != nil {
				f.answers = []error{c.err}
			}
			m := growManager(t, t.TempDir(), f)
			m.status.Role, m.status.IsOfficer = "officer", true
			short := []byte("Invented log\n")
			long := append(append([]byte(nil), short...), "Invented rest\n"...)
			path := rawInput(t, short).Path
			first, next := packedScore(t, path, short, "d"), packedScore(t, path, long, "e")
			scored := packedScore(t, path, long, "e")
			scored.Nights[0].Packs = nil
			if c.own {
				// Night c is carried over with a pack that cannot be read back.
				other := func(b []byte) NightFile {
					n := scoredAt(path, b, "c").Nights[0]
					n.Bytes = []byte(strings.Replace(string(n.Bytes), "{", `{"contentHash":"`+strings.Repeat("b", 64)+`",`, 1))
					return n
				}
				first.Nights = []NightFile{other(short)}
				next.Nights = append(next.Nights, other(long))
				scored.Nights = []NightFile{other(long)}
			} else {
				next.Nights[0].Packs = nil
			}
			if err := m.Enqueue(first); err != nil {
				t.Fatal(err)
			}
			old := &m.state.Jobs[0]
			acceptNight(old, old.Input.Nights[0])
			if c.own {
				old.Input.Nights[0].PackRefs = []PackRef{{ID: strings.Repeat("1", 64), Format: 1}}
			}
			m.activeID = old.ID
			if err := m.enqueue(next, old, nil); err != nil {
				t.Fatal(err)
			}
			m.activeID = ""
			if len(m.state.Jobs[0].PacksOwed) != 1 {
				t.Fatalf("owed %+v", m.state.Jobs[0].PacksOwed)
			}
			writeLog(t, path, long, 2*QuietPeriod)
			f.open = func() {
				if err := m.Enqueue(scored); err != nil {
					t.Error(err)
				}
			}
			m.Start()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			if got := f.seen(); got != c.want {
				t.Fatalf("sent %q, want %q", got, c.want)
			}
		})
	}
}
