package updater

import (
	"bytes"
	"crypto/sha256"

	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"

	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
	"github.com/keshon/portable-updater/internal/release"
	"golang.org/x/sys/windows"
)

func TestTwoFileLifecycle(t *testing.T) {
	for _, mode := range []string{"system", "portable", "custom"} {
		t.Run(mode, func(t *testing.T) {
			path := portableFixture(t, false)
			temp := shortTestPath(t, t.TempDir())
			put(t, filepath.Join(temp, "foreign"), "untouched")
			t.Setenv("TEMP", temp)
			t.Setenv("TMP", temp)
			c, err := config.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			draft := c.Portable()
			draft.Rules.Version.Kind = "windows-file-version"
			switch mode {
			case "portable":
				draft.Scratch = "portable"
			case "custom":
				draft.Scratch = t.TempDir()
				temp = draft.Scratch
				put(t, filepath.Join(temp, "foreign"), "untouched")
			}
			if err = config.SaveSettings(path, draft, c); err != nil {
				t.Fatal(err)
			}
			data := archiveBytes(t, map[string][]byte{"llama-server.exe": []byte("new")})
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				http.ServeContent(w, r, "app.zip", time.Time{}, bytes.NewReader(data))
			}))
			defer server.Close()
			provider := &fixedProvider{selection: release.Selection{Tag: "v2.0.0", Asset: release.Asset{Name: "app.zip", URL: server.URL + "/app.zip", Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}}}
			lease := &ReviewDownloads{}
			defer lease.Close()
			run := func(req Request) Plan {
				p, unlock := openFixture(t, path)
				defer unlock()
				p.provider = provider
				p.executableVersion = func(name string) (string, error) {
					if read(t, name) == "old" {
						return "1.0.0", nil
					}
					return "2.0.0", nil
				}
				plan, err := p.Run(t.Context(), io.Discard, req)
				if err != nil {
					t.Fatal(err)
				}
				return plan
			}
			if run(Request{Mode: Estimate}).Status != "selected" || calls.Load() != 0 {
				t.Fatal("estimate downloaded payload")
			}
			preview := run(Request{Mode: Preview, Downloads: lease})
			if preview.Token == "" || lease.dir == nil {
				t.Fatal("no review")
			}
			expected := temp
			if mode == "portable" {
				expected = filepath.Dir(path)
			}
			want, err := directoryIdentity(expected)
			if err != nil {
				t.Fatal(err)
			}
			got, err := directoryIdentity(filepath.Dir(lease.dir.path))
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(got, want) {
				t.Fatal("wrong download folder", lease.dir.path, expected)
			}
			before := calls.Load()
			if run(Request{Mode: Install, Approval: preview.Token, Downloads: lease}).Status != "installed" {
				t.Fatal("update failed")
			}
			if run(Request{Mode: Install}).Status != "current" || calls.Load() != before {
				t.Fatal("repeated download")
			}
			if err = lease.Close(); err != nil {
				t.Fatal(err)
			}
			p, unlock := openFixture(t, path)
			defer unlock()
			entries, err := os.ReadDir(p.root)
			if err != nil || len(entries) != 3 || p.CanRestore() || p.PendingRecovery() {
				t.Fatalf("residue %v %v", entries, err)
			}
			if read(t, filepath.Join(p.runtime(), "llama-server.exe")) != "new" || p.Instance.Installed.Tag != "v2.0.0" {
				t.Fatal("wrong installation")
			}
			if read(t, filepath.Join(temp, "foreign")) != "untouched" {
				t.Fatal("foreign file lost")
			}
			assertNoScratch(t, temp)
		})
	}
}

func TestOrphanRecovery(t *testing.T) {
	path := portableFixture(t, false)
	root := filepath.Dir(path)
	owner, err := platform.DirectoryID(root)
	if err != nil {
		t.Fatal(err)
	}
	scratch, err := newScratch(root, owner)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(scratch.path, "app")
	put(t, filepath.Join(src, "file"), "payload")
	if err = scratch.promote(src, filepath.Join(root, "updater.next-"+files.Stamp())); err != nil {
		t.Fatal(err)
	}
	p, unlock := openFixture(t, path)
	defer unlock()
	assertLayout(t, p, "old", false)
}

func TestInterruptedCommitAndCleanup(t *testing.T) {
	for _, blocked := range []string{"json", "displaced"} {
		t.Run(blocked, func(t *testing.T) {
			path := portableFixture(t, false)
			p, unlock := openFixture(t, path)
			var handle windows.Handle
			var previous string
			p.renamePath = func(from, to string) error {
				if err := os.Rename(from, to); err != nil {
					return err
				}
				if to != p.runtime() {
					previous = to
					return nil
				}
				target := path
				if blocked == "displaced" {
					target = filepath.Join(previous, "llama-server.exe")
				}
				name, err := windows.UTF16PtrFromString(target)
				if err != nil {
					t.Fatal(err)
				}
				handle, err = windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				return nil
			}
			err := replaceFixture(t, p, "new")
			unlock()
			windows.CloseHandle(handle)
			if err == nil {
				t.Fatal("blocked operation reported success")
			}
			c, err := config.Load(path)
			if err != nil || c.Instance.Pending == nil || c.Instance.Pending.Committed != (blocked == "displaced") {
				t.Fatalf("missing recovery evidence: %v %v", c, err)
			}
			if read(t, filepath.Join(previous, "llama-server.exe")) != "old" {
				t.Fatal("lost previous copy")
			}
			for range 2 {
				reopened, release := openFixture(t, path)
				assertLayout(t, reopened, "new", false)
				release()
			}
		})
	}
}

func TestExplicitCleanupResumes(t *testing.T) {
	path := portableFixture(t, true)
	p, unlock := openFixture(t, path)
	if err := replaceFixture(t, p, "new"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(p.root, p.Instance.Previous.Path, "llama-server.exe")
	name, err := windows.UTF16PtrFromString(file)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = p.ForgetPrevious()
	windows.CloseHandle(h)
	unlock()
	if err == nil || !p.PendingRecovery() || p.CanRestore() {
		t.Fatal("interrupted removal still offers rollback")
	}
	p, unlock = openFixture(t, path)
	defer unlock()
	assertLayout(t, p, "new", false)
}
