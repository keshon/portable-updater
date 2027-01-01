package tui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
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

func TestLinuxLlamaDetection(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "llama cpu")
	if err := files.CopyFile("/proc/self/exe", filepath.Join(dir, "llama-server")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"libggml.so.1", "libggml-cpu-x64.so", "libllama-server-impl.so", "libllama.so.1"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, lib := range []string{"libllama.so", "libggml.so"} {
		if err := os.Symlink(lib+".1", filepath.Join(dir, lib)); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "updater.json")
	_, draft, err := load(path)
	if err != nil || draft.Runtime != "llama cpu" || draft.Rules.ID != "llamacpp-cpu-linux-x64" {
		t.Fatalf("detection %v: %v", draft, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "libggml-cuda.so"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	_, draft, err = load(path)
	if err != nil || draft.Rules.ID != "custom" {
		t.Fatal("suggested CPU build for CUDA", err)
	}
}
