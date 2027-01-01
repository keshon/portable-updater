package tui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
	"github.com/keshon/portable-updater/internal/setup"
)

func load(path string) (*config.Config, config.Instance, error) {
	c, err := config.Load(path)
	if err == nil {
		// Keep the edit buffer independent, including slices and nested rules.
		b, err := json.Marshal(c.Portable())
		if err != nil {
			return nil, config.Instance{}, err
		}
		var draft config.Instance
		err = json.Unmarshal(b, &draft)
		return c, draft, err
	}
	if !os.IsNotExist(err) || files.Exists(path) {
		return nil, config.Instance{}, err
	}
	root := filepath.Dir(path)
	profiles, err := setup.Profiles()
	if err != nil {
		return nil, config.Instance{}, err
	}
	candidates, err := setup.Discover(root, profiles)
	if err != nil {
		return nil, config.Instance{}, err
	}
	var found []setup.Candidate
	for _, candidate := range candidates {
		if strings.EqualFold(candidate.Root, root) && candidate.Runtime != ".updater" {
			found = append(found, candidate)
		}
	}
	if len(found) == 1 {
		match := found[0]
		profile := match.Profile
		preset := config.Config{Instance: profile.Instance, Adapter: profile.Adapter}
		draft := preset.Portable()
		draft.JSONSchema = ""
		draft.Runtime = match.Runtime
		draft.Name = profile.Name()
		draft.Saves = []string{}
		draft.StrictLatest = profile.Adapter.Source.Provider == "github"
		return nil, draft, nil
	}
	adapter := config.Adapter{Schema: 1, ID: "custom", Platform: runtime.GOOS, Architecture: runtime.GOARCH, Source: release.Source{Provider: "github", Checksum: "required"}, Preserve: []string{}, RequiredState: []string{}, RequiredPackage: []string{}}
	adapter.Version.Kind = "artifact-sha256"
	return nil, config.Instance{Schema: config.ReaderVersion, MinReader: config.ReaderVersion, Name: filepath.Base(root), Channel: "stable", Rules: &adapter, StrictLatest: true, Saves: []string{}}, nil
}

func (m *model) save() error {
	if !m.changed() {
		return nil
	}
	draft := m.draft
	if m.original == nil || filepath.Base(m.path) == "updater.json" {
		draft.JSONSchema = ""
	}
	a := draft.Rules
	if a.Source.Provider == "github" {
		repo, err := release.Repository(a.Source.Repository)
		if err != nil {
			return err
		}
		a.Source.Repository = repo
		if a.Source.AssetPattern == "" {
			return errors.New("choose release files first")
		}
	}
	if draft.Runtime == "" || a.Executable == "" {
		return errors.New("set the destination and executable first")
	}
	if m.original == nil || draft.Runtime != m.original.Instance.Runtime || a.Executable != m.original.Adapter.Executable {
		dir, err := files.Join(filepath.Dir(m.path), draft.Runtime)
		if err != nil {
			return err
		}
		exe, err := files.Join(dir, a.Executable)
		if err != nil {
			return err
		}
		if info, err := os.Stat(exe); err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("missing application executable: %s", exe)
		}
	}
	if err := config.SaveSettings(m.path, draft, m.original); err != nil {
		return err
	}
	original, instance, err := load(m.path)
	if err != nil {
		return err
	}
	m.original = original
	m.draft = instance
	return nil
}

func (m *model) changed() bool {
	if m.original == nil {
		return true
	}
	before := m.original.Portable()
	before.JSONSchema = m.draft.JSONSchema
	a, err := json.Marshal(before)
	b, err2 := json.Marshal(m.draft)
	return err != nil || err2 != nil || !bytes.Equal(a, b)
}

func (m *model) signature() string { b, _ := json.Marshal(m.draft); return string(b) }
func (m *model) missing() int {
	a := m.draft.Rules
	switch {
	case a.Source.Provider == "github" && a.Source.Repository == "":
		return 1
	case a.Source.Provider == "github" && a.Source.AssetPattern == "":
		return 3
	case m.draft.Runtime == "":
		return 4
	case a.Executable == "":
		return 5
	}
	return 0
}

func (m *model) leaveSettings() tea.Cmd {
	if m.original == nil {
		return tea.Quit
	}
	c, d, err := load(m.path)
	if err != nil || c == nil {
		m.show(settings)
		m.note = "Cannot reload settings. Reopen the updater."
		return nil
	}
	m.original, m.draft = c, d
	m.baseline = m.signature()
	m.show(menu)
	return nil
}
