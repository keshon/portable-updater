package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/keshon/portable-updater/internal/config"
)

func TestUnknownProjectProposal(t *testing.T) {
	for _, s := range []repositorySetup{
		{channel: "stable", runtime: "tool", entry: "tool.exe", subtree: "dist", assets: []string{"tool-{version}.zip"}},
		{channel: "nightly", runtime: "llama", entry: "llama-server.exe", assets: []string{"llama-b{build}-bin-win-cuda-13.5-x64.zip", "cudart-llama-bin-win-cuda-13.5-x64.zip"}},
	} {
		home := filepath.Join(t.TempDir(), "util", "portable-update")
		if err := os.MkdirAll(home, 0755); err != nil {
			t.Fatal(err)
		}
		proposal, err := s.configuration("owner/project")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(home, "updater.json")
		err = config.SaveSettings(path, proposal, nil)
		if err != nil {
			t.Fatal(err)
		}
		c, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if !c.Instance.StrictLatest || len(c.Adapter.Source.CompanionPatterns) != len(s.assets)-1 {
			t.Fatal("wrong asset rules")
		}
	}
}
