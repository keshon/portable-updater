package setup

import (
	"encoding/json"
	"github.com/keshon/portable-updater/internal/platform"
	"runtime"

	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	bundle "github.com/keshon/portable-updater"
	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
)

type Profile struct {
	ID       string
	Instance config.Instance
	Adapter  config.Adapter
}

func Profiles() ([]Profile, error) {
	names, err := fs.Glob(bundle.Files, "examples/*.json")
	if err != nil {
		return nil, err
	}
	var profiles []Profile
	for _, name := range names {
		var p Profile
		p.ID = strings.TrimSuffix(filepath.Base(name), ".json")
		data, err := bundle.Files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &p.Instance); err != nil {
			return nil, err
		}
		if p.Instance.Rules == nil {
			return nil, fmt.Errorf("missing rules in %s", name)
		}
		p.Adapter = *p.Instance.Rules
		if p.Adapter.Platform == runtime.GOOS && p.Adapter.Architecture == runtime.GOARCH {
			profiles = append(profiles, p)
		}
	}
	return profiles, nil
}

func (p Profile) validateRuntime(active string) error {
	exe, err := files.Join(active, p.Adapter.Executable)
	if err != nil {
		return err
	}
	if err := platform.ValidateBinary(exe); err != nil {
		return err
	}
	if p.ID == "llamacpp-linux" {
		entries, err := os.ReadDir(active)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, "libggml-") && !strings.HasPrefix(name, "libggml-cpu") && !strings.HasPrefix(name, "libggml-base.") && !strings.HasPrefix(name, "libggml-rpc.") {
				return fmt.Errorf("unknown llama.cpp backend %s, select the matching release manually", name)
			}
		}
	}
	for _, rel := range append(append([]string{}, p.Adapter.RequiredPackage...), p.Adapter.RequiredState...) {
		path, err := files.RuntimePath(active, rel)
		if err != nil {
			return err
		}
		if !files.Exists(path) {
			return fmt.Errorf("runtime is missing %s; check the runtime directory and portable configuration", rel)
		}
	}
	return nil
}
