package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/release"
)

type repositorySetup struct {
	url, channel, runtime, entry, subtree string
	assets                                []string
}

func (s repositorySetup) configure(ctx context.Context, home string, out io.Writer) error {
	repo, err := release.Repository(s.url)
	if err != nil {
		return err
	}
	provider := release.GitHubProvider{}
	history, err := provider.History(ctx, repo, s.channel)
	if err != nil {
		return err
	}
	if len(s.assets) == 0 {
		for i, r := range history {
			fmt.Fprintln(out, r.Tag, r.Published)
			for _, asset := range r.Assets {
				if _, err := release.AssetRule(asset.Name); err != nil {
					continue
				}
				fmt.Fprintf(out, "  %s (%d bytes)", asset.Name, asset.Size)
				if suggestion := release.Suggest(asset.Name, history[i:]); suggestion != asset.Name {
					fmt.Fprintf(out, "  suggested: %s", suggestion)
				}
				fmt.Fprintln(out)
			}
		}
		return nil
	}
	draft, err := s.configuration(repo)
	if err != nil {
		return err
	}
	source := draft.Rules.Source
	for _, row := range release.CheckRules(history, source) {
		fmt.Fprintln(out, row)
	}
	source.StrictLatest = true
	selected, err := provider.Latest(ctx, source, s.channel)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Selected", selected.Tag, selected.Asset.Name)
	for _, asset := range selected.Companions {
		fmt.Fprintln(out, asset.Name)
	}
	path := filepath.Join(home, "updater.json")
	err = config.SaveSettings(path, draft, nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Saved", path)
	return nil
}

func (s repositorySetup) configuration(repo string) (config.Instance, error) {
	if s.runtime == "" || s.entry == "" || runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(s.entry), ".exe") || len(s.assets) < 1 || len(s.assets) > 5 {
		return config.Instance{}, errors.New("specify --runtime, --entry and one to five --asset rules")
	}
	rules := config.Adapter{
		Schema:          1,
		ID:              "github-" + strings.ReplaceAll(repo, "/", "-"),
		Platform:        runtime.GOOS,
		Architecture:    runtime.GOARCH,
		Executable:      s.entry,
		RequiredPackage: []string{s.entry},
		Preserve:        []string{},
		RequiredState:   []string{},
	}
	rules.Version.Kind = "artifact-sha256"
	rules.Source = release.Source{Provider: "github", Repository: repo, Checksum: "required"}
	for i, name := range s.assets {
		pattern, err := release.AssetRule(name)
		if err != nil {
			return config.Instance{}, err
		}
		if i == 0 {
			rules.Source.AssetPattern = pattern
		} else {
			rules.Source.CompanionPatterns = append(rules.Source.CompanionPatterns, pattern)
		}
	}
	return config.Instance{
		Schema:       config.ReaderVersion,
		MinReader:    config.ReaderVersion,
		Name:         repo,
		Runtime:      s.runtime,
		Channel:      s.channel,
		Subtree:      s.subtree,
		StrictLatest: true,
		Saves:        []string{},
		Rules:        &rules,
	}, nil
}
