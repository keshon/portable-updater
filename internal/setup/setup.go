package setup

import (
	"debug/pe"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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
		profiles = append(profiles, p)
	}
	return profiles, nil
}

func (p Profile) validateRuntime(active string) error {
	image, err := pe.Open(filepath.Join(active, p.Adapter.Executable))
	if err != nil {
		return fmt.Errorf("runtime entry point is not a Windows executable: %w", err)
	}
	machine := image.Machine
	image.Close()
	if machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return errors.New("runtime must be Windows x64")
	}
	for _, rel := range append(append([]string{}, p.Adapter.RequiredPackage...), p.Adapter.RequiredState...) {
		path, err := files.Join(active, rel)
		if err != nil {
			return err
		}
		if !files.Exists(path) {
			return fmt.Errorf("runtime is missing %s; check the runtime directory and portable configuration", rel)
		}
	}
	return nil
}
