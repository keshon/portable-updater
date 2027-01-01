package updater

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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

func portableFixture(t *testing.T, keep bool) string {
	t.Helper()
	root := t.TempDir()
	body, err := os.ReadFile("../../examples/llamacpp.json")
	if err != nil {
		t.Fatal(err)
	}
	var draft config.Instance
	if err = json.Unmarshal(body, &draft); err != nil {
		t.Fatal(err)
	}
	draft.KeepPrevious = keep
	draft.Rules.RequiredPackage = []string{"llama-server.exe"}
	draft.Rules.Source.CompanionPatterns = nil
	put(t, filepath.Join(root, "updater.exe"), "updater")
	put(t, filepath.Join(root, "llama", "llama-server.exe"), "old")
	path := filepath.Join(root, "updater.json")
	if err = config.SaveSettings(path, draft, nil); err != nil {
		t.Fatal(err)
	}
	return path
}

func openFixture(t *testing.T, path string) (*Engine, func()) {
	t.Helper()
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p, unlock, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	p.SetOutput(io.Discard)
	return p, unlock
}

func replaceFixture(t *testing.T, p *Engine, value string) error {
	t.Helper()
	stage := p.runtimeCopy("next", files.Stamp())
	put(t, filepath.Join(p.root, stage, "llama-server.exe"), value)
	hashes, err := p.packageHashes(filepath.Join(p.root, stage))
	if err != nil {
		t.Fatal(err)
	}
	receipt := &Receipt{Tag: value, Files: hashes, ExecutableHash: hashes["llama-server.exe"], Adapter: p.Adapter.ID}
	return p.swap(stage, p.runtimeCopy("previous", files.Stamp()), receipt, false)
}

func assertLayout(t *testing.T, p *Engine, value string, keep bool) {
	t.Helper()
	if p.PendingRecovery() || p.CanRestore() != keep {
		t.Fatalf("pending or wrong retention: %+v", p.Instance)
	}
	if read(t, filepath.Join(p.runtime(), "llama-server.exe")) != value {
		t.Fatal("wrong runtime")
	}
	expected := map[string]bool{"llama": true, "updater.exe": true, "updater.json": true}
	if keep {
		expected[p.Instance.Previous.Path] = true
	}
	entries, err := os.ReadDir(p.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !expected[entry.Name()] {
			t.Fatalf("unexpected %s", entry.Name())
		}
		delete(expected, entry.Name())
	}
	if len(expected) != 0 {
		t.Fatal("missing", expected)
	}
	if value == "old" {
		if p.Instance.Installed != nil {
			t.Fatal("unexpected old receipt")
		}
	} else if p.Instance.Installed == nil || p.Instance.Installed.Tag != value {
		t.Fatal("runtime and JSON disagree")
	}
}

// The child exits without running deferred cleanup or releasing the mutex.
func TestSwapProcessExit(t *testing.T) {
	if path := os.Getenv("UPDATER_CRASH_FIXTURE"); path != "" {
		p, _ := openFixture(t, path)
		at := os.Getenv("UPDATER_CRASH_STEP")
		index := 0
		p.renamePath = func(from, to string) error {
			if at == "0" {
				os.Exit(70)
			}
			if err := os.Rename(from, to); err != nil {
				return err
			}
			index++
			if fmt.Sprint(index) == at {
				os.Exit(70)
			}
			return nil
		}
		if p.Instance.Previous != nil {
			t.Fatal(p.Restore(io.Discard))
		} else {
			t.Fatal(replaceFixture(t, p, "new"))
		}
	}
	for _, rollback := range []bool{false, true} {
		for step := 0; step <= 2; step++ {
			t.Run(fmt.Sprintf("rollback-%t/step-%d", rollback, step), func(t *testing.T) {
				path := portableFixture(t, rollback)
				if rollback {
					p, unlock := openFixture(t, path)
					err := replaceFixture(t, p, "new")
					unlock()
					if err != nil {
						t.Fatal(err)
					}
				}
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(exe, "-test.run=^TestSwapProcessExit$")
				cmd.Env = append(os.Environ(), "UPDATER_CRASH_FIXTURE="+path, fmt.Sprintf("UPDATER_CRASH_STEP=%d", step))
				output, err := cmd.CombinedOutput()
				if err == nil || cmd.ProcessState.ExitCode() != 70 {
					t.Fatalf("crash point missed: %s %v", output, err)
				}
				want := "old"
				if (step == 2) != rollback {
					want = "new"
				}
				for range 2 {
					p, unlock := openFixture(t, path)
					assertLayout(t, p, want, rollback && step != 2)
					unlock()
				}
			})
		}
	}
}

func TestRetentionAndSettings(t *testing.T) {
	path := portableFixture(t, true)
	p, unlock := openFixture(t, path)
	for _, value := range []string{"one", "two"} {
		if err := replaceFixture(t, p, value); err != nil {
			t.Fatal(err)
		}
		assertLayout(t, p, value, true)
	}
	unlock()
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	draft := c.Portable()
	draft.Name = "renamed"
	if err = config.SaveSettings(path, draft, c); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(t.TempDir(), "moved installation")
	if err = os.Rename(filepath.Dir(path), moved); err != nil {
		t.Fatal(err)
	}
	p, unlock = openFixture(t, filepath.Join(moved, "updater.json"))
	defer unlock()
	assertLayout(t, p, "two", true)
	if err = p.Restore(io.Discard); err != nil {
		t.Fatal(err)
	}
	assertLayout(t, p, "one", false)
}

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
