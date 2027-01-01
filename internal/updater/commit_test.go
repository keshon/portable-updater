package updater

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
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
	draft.Rules.Platform = runtime.GOOS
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

// The child exits without running deferred cleanup or releasing the directory lock.
func TestSwapProcessExit(t *testing.T) {
	if path := os.Getenv("UPDATER_CRASH_FIXTURE"); path != "" {
		p, _ := openFixture(t, path)
		at := os.Getenv("UPDATER_CRASH_STEP")
		index := 0
		p.renamePath = func(from, to string) error {
			if at == "0" {
				os.Exit(70)
			}
			if err := platform.Move(from, to, false); err != nil {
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
