package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
)

type Instance struct {
	JSONSchema   string   `json:"$schema,omitempty"`
	Schema       int      `json:"schema"`
	Name         string   `json:"name"`
	KeepPrevious bool     `json:"keep_previous,omitempty"`
	Scratch      string   `json:"scratch,omitempty"`
	Rules        *Adapter `json:"rules,omitempty"`
	MinReader    int      `json:"min_reader,omitempty"`
	Subtree      string   `json:"subtree,omitempty"`
	StrictLatest bool     `json:"strict_latest,omitempty"`
	Runtime      string   `json:"runtime"`
	Channel      string   `json:"channel"`
	Saves        []string `json:"saves"`

	// Generated evidence follows the editable settings.
	Installed *Receipt `json:"installed,omitempty"`
	Previous  *Backup  `json:"previous,omitempty"`
	Pending   *Change  `json:"pending,omitempty"`
}
type Adapter struct {
	JSONSchema   string  `json:"$schema,omitempty"`
	Schema       int     `json:"schema"`
	ID           string  `json:"id"`
	DisplayName  string  `json:"display_name,omitempty"`
	Platform     string  `json:"platform"`
	Architecture string  `json:"architecture"`
	Executable   string  `json:"executable"`
	Package      string  `json:"package,omitempty"`
	Unpack       *Unpack `json:"unpack,omitempty"`
	Version      struct {
		Kind string `json:"kind"`
	} `json:"version"`
	Source          release.Source `json:"source"`
	Preserve        []string       `json:"preserve"`
	RequiredPackage []string       `json:"required_package"`
	RequiredState   []string       `json:"required_state"`
}

type Unpack struct {
	Arguments []string `json:"arguments"`
}

type Config struct {
	Root, Manifest string
	Instance       Instance
	Adapter        Adapter
}

func decodeFile(path string, target any) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e = d.Decode(target); e != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), e)
	}
	var trailing any
	if e = d.Decode(&trailing); e != io.EOF {
		return errors.New("extra or invalid trailing JSON data")
	}
	return nil
}
func Load(path string) (*Config, error) {
	var instance Instance
	if err := decodeFile(path, &instance); err != nil {
		if instance.Schema != 0 && instance.Schema != ReaderVersion {
			return nil, errors.New("old settings format. Move the old JSON aside and run the updater with --settings")
		}
		return nil, err
	}
	return resolve(path, instance)
}

func resolve(path string, instance Instance) (*Config, error) {
	absolute, e := filepath.Abs(path)
	if e != nil {
		return nil, e
	}
	root := filepath.Dir(absolute)
	if !strings.EqualFold(filepath.Base(absolute), "updater.json") || instance.Schema != ReaderVersion {
		return nil, errors.New("this version needs updater.json schema 4. Move old settings aside and run the updater with --settings")
	}
	if _, e = files.Join(root, "updater.json"); e != nil {
		return nil, e
	}
	if e = checkOldSwap(root); e != nil {
		return nil, e
	}
	if instance.Scratch != "" && instance.Scratch != "portable" && !filepath.IsAbs(instance.Scratch) {
		return nil, errors.New("use portable or an absolute temporary folder path")
	}
	if instance.Channel != "nightly" && instance.Channel != "stable" && instance.Channel != "latest" {
		return nil, errors.New("channel must be stable, nightly or latest")
	}
	if instance.MinReader != ReaderVersion || instance.Rules == nil || instance.Name == "" {
		return nil, errors.New("schema 4 requires name, min_reader 4 and inline rules only")
	}
	adapter := *instance.Rules
	if instance.Subtree != "" {
		if _, e = files.Relative(instance.Subtree); e != nil {
			return nil, e
		}
		if adapter.Package == "executable-unpack" {
			return nil, errors.New("subtree requires an archive")
		}
	}
	if instance.StrictLatest && adapter.Source.Provider != "github" {
		return nil, errors.New("strict_latest requires GitHub")
	}
	if adapter.Schema != 1 {
		return nil, errors.New("unsupported adapter schema")
	}
	if adapter.Platform != runtime.GOOS || adapter.Architecture != runtime.GOARCH {
		return nil, errors.New("adapter platform does not match this executable")
	}
	if runtime.GOOS == "linux" && (adapter.Version.Kind != "artifact-sha256" || adapter.Package == "executable-unpack" || adapter.Source.Provider != "github") {
		return nil, errors.New("Linux requires a GitHub archive with artifact-sha256 rules")
	}
	if adapter.Version.Kind != "windows-file-version" && adapter.Version.Kind != "artifact-sha256" {
		return nil, errors.New("unsupported version detector")
	}
	if adapter.Package != "" && adapter.Package != "archive" && adapter.Package != "executable-unpack" {
		return nil, errors.New("unsupported package format")
	}
	if adapter.Package == "executable-unpack" {
		if adapter.Source.Checksum == "when-published" {
			return nil, errors.New("executable unpack requires a publisher checksum")
		}
		if adapter.Unpack == nil || len(adapter.Unpack.Arguments) == 0 || len(adapter.Unpack.Arguments) > 32 {
			return nil, errors.New("executable unpack requires an argument list")
		}
		destinations := 0
		for _, arg := range adapter.Unpack.Arguments {
			destinations += strings.Count(arg, "{destination}")
			if len(arg) > 2048 || strings.ContainsAny(strings.ReplaceAll(arg, "{destination}", ""), "\x00{}") {
				return nil, errors.New("invalid executable unpack argument")
			}
		}
		if destinations != 1 {
			return nil, errors.New("unpack arguments must contain exactly one {destination} placeholder")
		}
	} else if adapter.Unpack != nil {
		return nil, errors.New("unpack arguments require the executable-unpack package format")
	}
	if e = release.ValidateSource(adapter.Source); e != nil {
		return nil, e
	}
	if adapter.Source.Feed != nil && adapter.Source.Feed.Channels[instance.Channel] == "" {
		return nil, errors.New("adapter does not define the configured channel")
	}
	if len(adapter.Source.CompanionPatterns) > 0 {
		if len(adapter.Source.CompanionPatterns) > 4 || (adapter.Source.Provider != "github" && adapter.Source.Provider != "forgejo") {
			return nil, errors.New("companion archives require a repository provider and at most four patterns")
		}
		if adapter.Package == "executable-unpack" || adapter.Version.Kind != "artifact-sha256" {
			return nil, errors.New("companion archives require an archive package and artifact identity")
		}
		for _, pattern := range adapter.Source.CompanionPatterns {
			if pattern == "" {
				return nil, errors.New("empty companion pattern")
			}
			if _, e = regexp.Compile(pattern); e != nil {
				return nil, e
			}
		}
	}
	if !release.Supports(adapter.Source.Provider) {
		return nil, errors.New("unsupported release provider")
	}
	if adapter.Source.Repository != "" && !regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`).MatchString(adapter.Source.Repository) {
		return nil, errors.New("invalid source repository")
	}
	if adapter.Source.Checksum != "" && adapter.Source.Checksum != "required" && adapter.Source.Checksum != "when-published" {
		return nil, errors.New("unsupported checksum policy")
	}
	if adapter.Source.Provider == "forgejo" && adapter.Source.Host != "https://codeberg.org" {
		return nil, errors.New("unsupported Forgejo host")
	}
	if _, e = regexp.Compile(adapter.Source.AssetPattern); e != nil {
		return nil, e
	}
	first := strings.ToLower(strings.Split(filepath.ToSlash(instance.Runtime), "/")[0])
	if (runtime.GOOS == "linux" && first == "updater") || strings.HasPrefix(first, "updater.") || first == ".updater" {
		return nil, errors.New("runtime overlaps updater storage")
	}
	if strings.EqualFold(instance.Runtime, "util") || strings.HasPrefix(strings.ToLower(filepath.ToSlash(instance.Runtime)), "util/") || strings.EqualFold(instance.Runtime, "tmp") || strings.HasPrefix(strings.ToLower(filepath.ToSlash(instance.Runtime)), "tmp/") {
		return nil, errors.New("runtime overlaps updater")
	}
	if _, e = files.Join(root, instance.Runtime); e != nil {
		return nil, e
	}
	for _, p := range append(append(append([]string{adapter.Executable}, adapter.Preserve...), adapter.RequiredPackage...), adapter.RequiredState...) {
		if _, e = files.Relative(p); e != nil {
			return nil, e
		}
	}
	if e = ValidateSnapshotPaths(root, instance.Saves); e != nil {
		return nil, e
	}

	// Overlapping preservation roots make replacement ambiguous; reject them.
	for i, a := range adapter.Preserve {
		if files.Within(files.PathKey(filepath.Clean(filepath.FromSlash(a))), files.PathKey(filepath.Clean(filepath.FromSlash(adapter.Executable)))) {
			return nil, errors.New("preservation path contains the runtime entry point")
		}
		for j, b := range adapter.Preserve {
			if i != j && files.Within(files.PathKey(filepath.Clean(a)), files.PathKey(filepath.Clean(b))) {
				return nil, errors.New("overlapping preservation paths")
			}
		}
	}
	return &Config{Manifest: absolute, Root: root, Instance: instance, Adapter: adapter}, nil
}
