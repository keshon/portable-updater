package selfupdate

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRestartMenu(t *testing.T) {
	if exe := os.Getenv("TEST_UPDATER_MENU_CHILD"); exe != "" {
		t.Fatal(restartMenu(exe, filepath.Join(filepath.Dir(exe), "updater.json"))())
	}
	dir := filepath.Join(t.TempDir(), "with spaces")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, Binary)
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestartMenu$")
	cmd.Env = append(os.Environ(), "TEST_UPDATER_MENU_CHILD="+exe)
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "--menu\n--manifest\n"+filepath.Join(dir, "updater.json")+"\n" {
		t.Fatalf("restart: %q, %v", out, err)
	}
}
