package upload

import (
	"errors"
	"strings"
	"testing"
)

// paddedNight is a night file of exactly n bytes with the given kind.
func paddedNight(t *testing.T, name, kind string, n int) NightFile {
	t.Helper()
	head, tail := `{"kind":"`+kind+`","pad":"`, `"}`
	if n < len(head)+len(tail) {
		t.Fatal("fixture: night too small")
	}
	return NightFile{Name: name, Bytes: []byte(head + strings.Repeat("x", n-len(head)-len(tail)) + tail)}
}

// An oversize raid night file is a raid night over the site's limit, not a
// dungeon file: queueing it reports its size against the limit instead of the
// raid-only message (the app shows Enqueue's error as "Guild upload not
// queued: ..."). Which files count as raid nights is unchanged.
func TestOversizeRaidNightReportsItsSize(t *testing.T) {
	if NightMaxRawBytes != 32<<20 {
		t.Fatalf("fixture: the texts below assume the 32 MiB night limit, got %d", NightMaxRawBytes)
	}
	m, err := NewManager(t.TempDir(), &testTransport{linked: true})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in := rawInput(t, []byte("synthetic\n"))
	for _, c := range []struct {
		bytes int
		want  string
	}{
		{NightMaxRawBytes + 1, "Night file is 32.1 MB, over the site's 32.0 MB limit."},
		{NightMaxRawBytes + 3<<20, "Night file is 35.0 MB, over the site's 32.0 MB limit."},
	} {
		for _, name := range []string{"raid-20260101-aaaaaaaa.json", "night-20260101-aaaaaaaa.json"} {
			in.Nights = []NightFile{paddedNight(t, name, "raid", c.bytes)}
			err := m.Enqueue(in)
			if err == nil || errors.Is(err, ErrNoRaidNight) || err.Error() != c.want {
				t.Fatalf("%s at %d bytes: want %q, got %v", name, c.bytes, c.want, err)
			}
		}
	}

	// Not raid nights by name or kind: still the raid-only skip, at any size.
	for _, f := range []NightFile{
		paddedNight(t, "night-20260101-aaaaaaaa.json", "dungeon", NightMaxRawBytes+1),
		paddedNight(t, "dungeon-20260101-aaaaaaaa.json", "raid", NightMaxRawBytes+1),
		paddedNight(t, "raid-20260101-aaaaaaaa.txt", "raid", NightMaxRawBytes+1),
		paddedNight(t, "night-20260101-aaaaaaaa.json", "dungeon", 64),
	} {
		in.Nights = []NightFile{f}
		if err := m.Enqueue(in); !errors.Is(err, ErrNoRaidNight) {
			t.Fatalf("%s (%d bytes): want the raid-only skip, got %v", f.Name, len(f.Bytes), err)
		}
	}

	// The limit itself is still a raid night; one byte over is not.
	if !isRaidNight(paddedNight(t, "raid-x.json", "raid", NightMaxRawBytes)) || isRaidNight(paddedNight(t, "raid-x.json", "raid", NightMaxRawBytes+1)) {
		t.Fatal("isRaidNight's size boundary moved")
	}
	// Next to a raid night in range, an oversize one is still left out.
	ok := paddedNight(t, "raid-a.json", "raid", 64)
	if got := raidNightFiles([]NightFile{ok, paddedNight(t, "raid-b.json", "raid", NightMaxRawBytes+1)}); len(got) != 1 || got[0].Name != ok.Name {
		t.Fatalf("raidNightFiles changed: %d files", len(got))
	}
}
