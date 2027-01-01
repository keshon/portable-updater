package updater

import (
	"archive/zip"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
)

func TestFailedSwapRestoresCurrentRuntime(t *testing.T) {
	u, source := fixture(t)
	if e := u.stage(source); e != nil {
		t.Fatal(e)
	}
	stage := filepath.Join(u.root, u.state.Stage)
	original := os.Rename
	u.renamePath = func(from, to string) error {
		if from == stage && to == u.runtime() {
			return errors.New("injected candidate rename failure")
		}
		return original(from, to)
	}
	if e := u.apply(false); e == nil {
		t.Fatal("injected swap failure accepted")
	}
	if read(t, filepath.Join(u.runtime(), "emu.exe")) != "old" {
		t.Fatal("old runtime was not automatically restored")
	}
	if u.state.Phase != "" {
		t.Fatal("failed swap journal is not retryable")
	}
	if read(t, filepath.Join(u.root, "data/saves/progress")) != "save" {
		t.Fatal("failed swap changed saves")
	}
}

func TestPreservationCannotRemoveRequiredCandidateFiles(t *testing.T) {
	for _, kind := range []string{"portable-state", "package-file"} {
		t.Run(kind, func(t *testing.T) {
			u, source := fixture(t)
			u.policy.Preserve = []string{"config"}
			if kind == "portable-state" {
				u.policy.RequiredState = []string{"portable.ini"}
			} else {
				put(t, filepath.Join(source, "config/mandatory.json"), "new mandatory file")
				u.policy.RequiredPackage = []string{"config/mandatory.json"}
			}
			if err := u.stage(source); err != nil {
				t.Fatal(err)
			}
			if err := u.apply(false); err == nil || !strings.Contains(err.Error(), "required file after settings preservation") {
				t.Fatal("missing post-preservation state accepted:", err)
			}
			if read(t, filepath.Join(u.runtime(), "emu.exe")) != "old" {
				t.Fatal("invalid candidate replaced active runtime")
			}
		})
	}
}

func put(t *testing.T, p, s string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(s), 0644); e != nil {
		t.Fatal(e)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

func fixture(t *testing.T) (*transaction, string) {
	t.Helper()
	root := t.TempDir()
	u := &transaction{root: root, work: root, policy: installPolicy{Name: "Fixture", Runtime: "emulator", Executable: "emu.exe", Preserve: []string{"config", "portable.ini"}, Saves: []string{"data/saves"}}}
	put(t, filepath.Join(root, "emulator/emu.exe"), "old")
	put(t, filepath.Join(root, "emulator/stale.dll"), "old DLL")
	put(t, filepath.Join(root, "emulator/config/settings.ini"), "initial config")
	put(t, filepath.Join(root, "emulator/portable.ini"), "")
	put(t, filepath.Join(root, "data/saves/progress"), "save")
	src := t.TempDir()
	put(t, filepath.Join(src, "emu.exe"), "new")
	put(t, filepath.Join(src, "new.dll"), "new DLL")
	put(t, filepath.Join(src, "config/settings.ini"), "upstream default")
	return u, src
}

func TestStageApplyRollback(t *testing.T) {
	u, src := fixture(t)
	if e := u.stage(src); e != nil {
		t.Fatal(e)
	}
	if read(t, filepath.Join(u.runtime(), "emu.exe")) != "old" {
		t.Fatal("stage modified runtime")
	}
	put(t, filepath.Join(u.runtime(), "config/settings.ini"), "played after staging")
	if e := u.apply(false); e != nil {
		t.Fatal(e)
	}
	if read(t, filepath.Join(u.runtime(), "emu.exe")) != "new" {
		t.Fatal("candidate not applied")
	}
	if files.Exists(filepath.Join(u.runtime(), "stale.dll")) {
		t.Fatal("stale DLL survived clean replacement")
	}
	if read(t, filepath.Join(u.runtime(), "config/settings.ini")) != "played after staging" {
		t.Fatal("live config lost")
	}
	if read(t, filepath.Join(u.root, u.state.Snapshot, "data/saves/progress")) != "save" {
		t.Fatal("snapshot missing")
	}
	put(t, filepath.Join(u.root, "data/saves/progress"), "new progress")
	if e := u.rollback(); e != nil {
		t.Fatal(e)
	}
	if read(t, filepath.Join(u.runtime(), "emu.exe")) != "old" {
		t.Fatal("rollback did not restore executable")
	}
	if read(t, filepath.Join(u.root, "data/saves/progress")) != "new progress" {
		t.Fatal("rollback reverted gameplay")
	}
}

func TestWrappedZipAndSourceOverlap(t *testing.T) {
	u, _ := fixture(t)
	if e := u.stage(u.root); e == nil {
		t.Fatal("overlapping source accepted")
	}
	p := filepath.Join(t.TempDir(), "release.zip")
	f, _ := os.Create(p)
	z := zip.NewWriter(f)
	w, _ := z.Create("release/emu.exe")
	w.Write([]byte("wrapped executable"))
	z.Close()
	f.Close()
	if e := u.stage(p); e != nil {
		t.Fatal(e)
	}
	if read(t, filepath.Join(u.root, u.state.Stage, "emu.exe")) != "wrapped executable" {
		t.Fatal("wrapper not normalized")
	}
}

func TestArchiveKeepsDeclaredNestedEntryPoint(t *testing.T) {
	u, _ := fixture(t)
	u.policy.Executable = "bin/emu.exe"
	put(t, filepath.Join(u.runtime(), "bin/emu.exe"), "old nested executable")
	p := filepath.Join(t.TempDir(), "release.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, content := range map[string]string{"wrapper/bin/emu.exe": "nested executable", "wrapper/resources/data": "resource", "unrelated/emu.exe": "wrong location"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err = u.stage(p); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(u.root, u.state.Stage, "bin/emu.exe")) != "nested executable" {
		t.Fatal("nested entry point flattened")
	}
	if read(t, filepath.Join(u.root, u.state.Stage, "resources/data")) != "resource" {
		t.Fatal("runtime root incorrectly selected")
	}
}

func TestChildHold(t *testing.T) {
	if os.Getenv("PORTABLE_UPDATE_TEST_CHILD") == "1" {
		time.Sleep(20 * time.Second)
	}
}

func TestRunningRuntimeRefused(t *testing.T) {
	u, src := fixture(t)
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	child := filepath.Join(u.runtime(), "runtime-probe.exe")
	if e = files.CopyFile(binary, child); e != nil {
		t.Fatal(e)
	}
	command := exec.Command(child, "-test.run=^TestChildHold$")
	command.Env = append(os.Environ(), "PORTABLE_UPDATE_TEST_CHILD=1")
	if e = command.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { command.Process.Kill(); command.Wait() }()
	time.Sleep(200 * time.Millisecond)
	if e = u.stage(src); e == nil || !strings.Contains(e.Error(), "close application") {
		t.Fatalf("running runtime accepted or incorrect failure: %v", e)
	}
}

func TestWorkspaceKeepsContainerRootAndSharedUtilitiesClean(t *testing.T) {
	u, source := fixture(t)
	helper := filepath.Join(u.root, "util", "other-helper.exe")
	put(t, helper, "unrelated utility")
	if err := u.stage(source); err != nil {
		t.Fatal(err)
	}
	if err := u.apply(false); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(u.root)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"emulator": true, "data": true, "updater.backups": true, u.state.Previous: true, "util": true}
	for _, entry := range entries {
		if !allowed[entry.Name()] {
			t.Fatalf("generated root clutter: %s", entry.Name())
		}
	}
	if read(t, helper) != "unrelated utility" {
		t.Fatal("shared utility changed")
	}
	if err := u.rollback(); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(u.runtime(), "emu.exe")) != "old" {
		t.Fatal("rollback did not restore the saved copy")
	}
}

func TestExplicitArchiveSubtree(t *testing.T) {
	u, _ := fixture(t)
	u.policy.Subtree = "dist"
	archive := filepath.Join(t.TempDir(), "unknown.zip")
	contents := archiveBytes(t, map[string][]byte{"dist/emu.exe": []byte("selected"), "tools/emu.exe": []byte("other")})
	if err := os.WriteFile(archive, contents, 0644); err != nil {
		t.Fatal(err)
	}
	if err := u.stage(archive); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(u.root, u.state.Stage, "emu.exe")) != "selected" {
		t.Fatal("wrong archive subtree")
	}
}

func (u *transaction) apply(_ bool) error {
	p := Engine{transaction: u, Instance: config.Instance{Runtime: u.policy.Runtime, KeepPrevious: true}}
	return p.applyChecked(nil, nil)
}
func (u *transaction) rollback() error {
	b := &config.Backup{Path: u.state.Previous}
	var err error
	b.Identity, err = platform.DirectoryID(filepath.Join(u.root, b.Path))
	if err != nil {
		return err
	}
	p := Engine{transaction: u, Instance: config.Instance{Runtime: u.policy.Runtime, Previous: b}}
	return p.restorePrevious(nil)
}
