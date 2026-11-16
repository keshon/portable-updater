package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keshon/portable-updater/internal/platform"
)

func TestMissingDefaultConfigStartsSetup(t *testing.T) {
	for _, location := range []string{"portable-update.exe", "util/portable-update/portable-update.exe"} {
		t.Run(location, func(t *testing.T) {
			executable := filepath.Join(t.TempDir(), location)
			var out, stderr bytes.Buffer
			err := run(nil, &out, &stderr, executable, strings.NewReader(""))
			if err != nil || !strings.Contains(out.String(), "first-time setup") {
				t.Fatalf("expected setup, got %v; %s", err, out.String())
			}
		})
	}
}

func TestLockPrecedesJournalLoading(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	home := filepath.Join(root, "util", "portable-update")
	err := os.MkdirAll(filepath.Join(home, "state"), 0755)
	if err != nil {
		t.Fatal(err)
	}
	adapter := `{"schema":1,"id":"fixture","platform":"windows","architecture":"amd64","executable":"app.exe","version":{"kind":"artifact-sha256"},"source":{"provider":"github","repository":"owner/app","asset_pattern":"app.zip"},"preserve":[],"required_package":[],"required_state":[]}`
	for path, body := range map[string]string{
		"adapter.json":            adapter,
		"update.json":             `{"schema":2,"name":"fixture","adapter":"adapter.json","runtime":"runtime","channel":"stable","saves":[]}`,
		"state/update-state.json": "incomplete journal from a writer holding the lock",
	} {
		err = os.WriteFile(filepath.Join(home, path), []byte(body), 0644)
		if err != nil {
			t.Fatal(err)
		}
	}
	unlock, err := platform.LockUpdater(filepath.Join(home, "updater.lock"))
	if err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	err = run([]string{"--rollback"}, &out, &stderr, filepath.Join(home, "portable-update.exe"), strings.NewReader(""))
	// Finish the other writer's journal before releasing admission.
	writeErr := os.WriteFile(filepath.Join(home, "state/update-state.json"), []byte(`{"phase":"rolled_back"}`), 0644)
	unlock()
	if writeErr != nil {
		t.Fatal(writeErr)
	}
	if err == nil || !strings.Contains(err.Error(), "lock") {
		t.Fatalf("journal was read before lock admission: %v", err)
	}
	err = run([]string{"--rollback"}, &out, &stderr, filepath.Join(home, "portable-update.exe"), strings.NewReader(""))
	if err == nil || !strings.Contains(err.Error(), "no previous update") {
		t.Fatalf("did not read completed journal after admission: %v", err)
	}
}

func TestExplicitOperationsDoNotFallBackToSetup(t *testing.T) {
	for _, mode := range []string{"rollback", "explicit-manifest", "invalid-config"} {
		t.Run(mode, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "util/portable-update")
			if err := os.MkdirAll(home, 0755); err != nil {
				t.Fatal(err)
			}
			var args []string
			switch mode {
			case "rollback":
				args = []string{"--rollback"}
			case "explicit-manifest":
				args = []string{"--manifest", filepath.Join(home, "missing.json")}
			case "invalid-config":
				if err := os.WriteFile(filepath.Join(home, "update.json"), []byte("invalid"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			var out, stderr bytes.Buffer
			if err := run(args, &out, &stderr, filepath.Join(home, "portable-update.exe"), strings.NewReader("")); err == nil {
				t.Fatal("expected configuration error")
			}
			if strings.Contains(out.String(), "first-time setup") {
				t.Fatal("unexpected setup fallback")
			}
		})
	}
}

func TestSelfUpdateRejectsMixedOperationsAndStandaloneWithoutSetup(t *testing.T) {
	for _, args := range [][]string{{"--self-update", "--setup"}, {"--self-update", "--rollback"}, {"--self-update", "--version"}, {"--self-update"}} {
		var out, stderr bytes.Buffer
		err := run(args, &out, &stderr, filepath.Join(t.TempDir(), "portable-update.exe"), strings.NewReader(""))
		if err == nil || strings.Contains(out.String(), "first-time setup") {
			t.Fatalf("unexpected result for %v: %v; %s", args, err, out.String())
		}
	}
}
