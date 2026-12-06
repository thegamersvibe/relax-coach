package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
)

// Transport fixtures exercise envelope budgets; semantic slices are checked by
// the browse writer and its independently pinned site-schema tests.
func sizedPack(t *testing.T, version int, baseSizes, extraSizes []int) PackInput {
	t.Helper()
	p := syntheticPack(t, version)
	p.Parts = nil
	m := packManifest{FormatVersion: version, Revision: fmt.Sprintf("%064x", 2), Fights: []packFight{}}
	if version == 2 {
		m.Extras = []packExtra{}
	}
	add := func(path string, n int) Digest {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		if _, err := z.Write(bytes.Repeat([]byte("x"), n)); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		p.Parts = append(p.Parts, PackPart{Path: "nights/" + p.NightID + "/" + m.Revision + "/" + path, Gzip: b.Bytes()})
		m.TotalBytes += int64(b.Len())
		return Digest{SHA256: fmt.Sprintf("%x", sha256.Sum256(b.Bytes())), Bytes: int64(b.Len())}
	}
	for i, n := range baseSizes {
		if i == 0 {
			m.Browse = add("browse.json.gz", n)
		} else {
			id := fmt.Sprintf("%064x", i)
			m.Fights = append(m.Fights, packFight{ID: id, Digest: add("fight-"+id+".json.gz", n)})
		}
	}
	for i, n := range extraSizes {
		m.Extras = append(m.Extras, packExtra{Kind: "events", Seq: i, Digest: add(fmt.Sprintf("x/events/night/%03d.json.gz", i), n)})
	}
	data, _ := json.Marshal(m)
	if version == 1 {
		var v map[string]any
		_ = json.Unmarshal(data, &v)
		delete(v, "extras")
		data, _ = json.Marshal(v)
	}
	p.Manifest = data
	return p
}

func TestPackObjectLimitsMatchSite(t *testing.T) {
	var limits map[string]int
	if err := json.Unmarshal(packLimitsJSON, &limits); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]int{"extras": 3000, "parts": 3400} {
		if got := limits[key]; got != want {
			t.Errorf("%s limit = %d, want %d", key, got, want)
		}
	}
}

func TestPackSizeBudgets(t *testing.T) {
	for _, tc := range []struct {
		name         string
		version      int
		base, extras []int
		over         bool
	}{
		{"slice exact", 1, []int{1 << 20}, nil, false},
		{"slice overflow", 1, []int{(1 << 20) + 1}, nil, true},
		{"extra exact", 2, []int{1}, []int{4 << 20}, false},
		{"extra overflow", 2, []int{1}, []int{(4 << 20) + 1}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validatePack(sizedPack(t, tc.version, tc.base, tc.extras))
			if tc.over != errors.Is(err, ErrPackLimit) || !tc.over && err != nil {
				t.Fatal(err)
			}
		})
	}
	sizes := make([]int, 20)
	for i := range sizes {
		sizes[i] = 1 << 20
	}
	if _, err := validatePack(sizedPack(t, 1, sizes, nil)); err != nil {
		t.Fatal("base exact", err)
	}
	if _, err := validatePack(sizedPack(t, 1, append(sizes, 1), nil)); !errors.Is(err, ErrPackLimit) {
		t.Fatal("base overflow", err)
	}
	extras := make([]int, 17)
	for i := range extras {
		extras[i] = 4 << 20
	}
	if _, err := validatePack(sizedPack(t, 2, []int{1}, extras)); err != nil {
		t.Fatal("site limits extras independently, not by an invented total raw cap", err)
	}
}

func TestPackOversizeRefusedBeforeNetwork(t *testing.T) {
	calls := 0
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { calls++; reply(w, 500, map[string]any{}) })
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	p := sizedPack(t, 1, []int{(1 << 20) + 1}, nil)
	if err := c.UploadPack(context.Background(), p); !errors.Is(err, ErrPackLimit) {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("oversized pack reached site")
	}
}
