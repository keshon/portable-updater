package tui

import (
	"path/filepath"
	"testing"

	"github.com/keshon/portable-updater/internal/config"
)

func TestLinuxCustomSetup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "updater.json")
	_, draft, err := load(path)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Rules.Platform != "linux" || draft.Rules.Version.Kind != "artifact-sha256" {
		t.Fatal("wrong platform defaults")
	}

	draft.Runtime = "app"
	draft.Rules.Executable = "bin/tool"
	draft.Rules.Source.Repository = "example/tool"
	draft.Rules.Source.AssetPattern = "^tool[.]zip$"
	if err := config.SaveSettings(path, draft, nil); err != nil {
		t.Fatal(err)
	}
	original, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	draft.Name = "changed"
	if err := config.SaveSettings(path, draft, original); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveSettings(path, draft, original); err == nil {
		t.Fatal("stale edit accepted")
	}
}
