package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
				if err := os.WriteFile(filepath.Join(home, "updater.json"), []byte("invalid"), 0644); err != nil {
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
