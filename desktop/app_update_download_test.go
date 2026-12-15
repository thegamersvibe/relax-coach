package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// appTestPEMark is a zero byte in the test executable's header padding, after
// the section table and before the first section's data. Tests set it to tell
// an installed build from a candidate without touching any header field.
const appTestPEMark = 1024

var appTestPEBuild = sync.OnceValues(buildAppTestPE)

// appTestPE returns a real Windows amd64 GUI executable (an empty main) built
// by the Go toolchain once per test binary. Tests never launch it. A hand-made
// PE stub was quarantined by antivirus on Windows the moment a test reopened
// it, so the updater tests never ran there.
func appTestPE() []byte {
	b, err := appTestPEBuild()
	if err != nil {
		panic("app test executable: " + err.Error())
	}
	return bytes.Clone(b)
}

func buildAppTestPE() ([]byte, error) {
	dir, err := os.MkdirTemp("", "relax-test-exe-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module relaxcoachtestexe\n\ngo 1.21\n"), 0600); err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0600); err != nil {
		return nil, err
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		goTool = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	out := filepath.Join(dir, "RelaxCoach.exe")
	cmd := exec.Command(goTool, "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -H=windowsgui -buildid=", "-o", out, ".")
	cmd.Dir = dir
	// The fixture never inherits the test's build flags (race, tags, workspaces).
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local", "GO111MODULE=on")
	if log, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("go build: %v\n%s", err, log)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	if err = validateAppPE(b); err != nil {
		return nil, err
	}
	pe := int(binary.LittleEndian.Uint32(b[0x3c:]))
	sections := int(binary.LittleEndian.Uint16(b[pe+6:]))
	table := pe + 24 + int(binary.LittleEndian.Uint16(b[pe+20:])) + 40*sections
	first := len(b)
	for i := 0; i < sections; i++ {
		if raw := int(binary.LittleEndian.Uint32(b[table-40*sections+40*i+20:])); raw != 0 && raw < first {
			first = raw
		}
	}
	if table > appTestPEMark || first <= appTestPEMark || b[appTestPEMark] != 0 {
		return nil, fmt.Errorf("mark %d is not header padding (section table ends %d, first section %d)", appTestPEMark, table, first)
	}
	return b, nil
}

// A small genuine PE32+ executable layout for in-memory validation only. Never
// write it to disk: antivirus on Windows quarantines this hand-made stub.
func appTestSyntheticPE() []byte {
	b := make([]byte, 1024)
	copy(b, "MZ")
	binary.LittleEndian.PutUint32(b[0x3c:], 128)
	copy(b[128:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(b[132:], 0x8664)
	binary.LittleEndian.PutUint16(b[134:], 1)
	binary.LittleEndian.PutUint16(b[148:], 240)
	binary.LittleEndian.PutUint16(b[150:], 0x22)
	o := b[152:]
	binary.LittleEndian.PutUint16(o, 0x20b)
	binary.LittleEndian.PutUint32(o[16:], 0x1000)
	binary.LittleEndian.PutUint32(o[32:], 0x1000)
	binary.LittleEndian.PutUint32(o[36:], 512)
	binary.LittleEndian.PutUint32(o[56:], 0x2000)
	binary.LittleEndian.PutUint32(o[60:], 512)
	binary.LittleEndian.PutUint16(o[68:], 2)
	binary.LittleEndian.PutUint32(o[108:], 16)
	s := b[392:]
	copy(s, ".text")
	binary.LittleEndian.PutUint32(s[8:], 512)
	binary.LittleEndian.PutUint32(s[12:], 0x1000)
	binary.LittleEndian.PutUint32(s[16:], 512)
	binary.LittleEndian.PutUint32(s[20:], 512)
	binary.LittleEndian.PutUint32(s[36:], 0x60000020)
	b[512] = 0xc3
	return b
}

func TestAppDownloadVerifiesChannelChecksumAndPE(t *testing.T) {
	for _, name := range []string{"valid", "hash mismatch", "duplicate checksum", "wrong filename", "not PE", "x86", "dll", "truncated section", "oversize", "stale", "cancel", "timeout"} {
		t.Run(name, func(t *testing.T) {
			// In memory only, and small: the request below has a 100 ms deadline.
			data := appTestSyntheticPE()
			release := appTestRelease("v1.5.0")
			switch name {
			case "not PE":
				data = []byte("script")
			case "x86":
				binary.LittleEndian.PutUint16(data[132:], 0x14c)
			case "dll":
				binary.LittleEndian.PutUint16(data[150:], 0x2022)
			case "truncated section":
				data = data[:600]
			case "stale":
				release = appTestRelease("v1.6.0")
			}
			sum := fmt.Sprintf("%x  RelaxCoach.exe\n", sha256.Sum256(data))
			switch name {
			case "hash mismatch":
				sum = strings.Repeat("0", 64) + "  RelaxCoach.exe\n"
			case "duplicate checksum":
				sum += sum
			case "wrong filename":
				sum = strings.ReplaceAll(sum, "RelaxCoach.exe", "Other.exe")
			}
			u := appTestUpdater(t, func(w http.ResponseWriter, r *http.Request) {
				if name == "timeout" {
					<-r.Context().Done()
					return
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/latest"):
					json.NewEncoder(w).Encode(release)
				case strings.HasSuffix(r.URL.Path, "SHA256SUMS.txt"):
					fmt.Fprint(w, sum)
				default:
					if name == "oversize" {
						w.Header().Set("Content-Length", "999999999")
					}
					w.Write(data)
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if name == "cancel" {
				cancel()
			}
			offered := AppReleaseInfo{Version: "1.5.0", Available: true, AssetName: "RelaxCoach.exe", AssetURL: testAddonDownload + "RelaxCoach.exe", ChecksumURL: testAddonDownload + "SHA256SUMS.txt"}
			got, err := u.download(ctx, offered, "1.4.1")
			if name == "valid" {
				if err != nil || sha256.Sum256(got) != sha256.Sum256(data) {
					t.Fatalf("valid executable: %v", err)
				}
			} else if err == nil {
				t.Fatal("unsafe download accepted")
			}
		})
	}
}
