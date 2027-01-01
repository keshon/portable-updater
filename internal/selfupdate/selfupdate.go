// Package selfupdate replaces only the running updater.
package selfupdate

import (
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/keshon/portable-updater/internal/download"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
	"github.com/keshon/portable-updater/internal/release"
)

func ArchiveName(version string) string {
	return "portable-updater-" + version + "-" + runtime.GOOS + "-x64.zip"
}

var stableVersion = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)$`)

func homeFor(executable string) (string, error) {
	absolute, err := filepath.Abs(executable)
	if err != nil {
		return "", err
	}
	home := filepath.Dir(absolute)
	if files.SamePath(filepath.Base(absolute), Binary) {
		if _, err = files.Join(home, Binary); err != nil {
			return "", err
		}
		return home, nil
	}
	return "", errors.New("self-update requires " + Binary)
}

func checkRunningCopy(executable string) error {
	if runtime.GOOS == "linux" {
		running, err := os.Stat("/proc/self/exe")
		if err != nil {
			return err
		}
		target, err := os.Stat(executable)
		if err != nil {
			return err
		}
		if !os.SameFile(running, target) {
			return errors.New("this updater has already been replaced. Restart it before updating")
		}
	}
	return nil
}

// Start installs a stable release for this copy only.
func Start(ctx context.Context, executable, current string, out io.Writer) error {
	if err := checkRunningCopy(executable); err != nil {
		return err
	}
	return start(ctx, executable, current, out, nil)
}

func Check(ctx context.Context, current string) (Offer, error) {
	_, offer, err := latest(ctx, current, nil)
	return offer, err
}

func latest(ctx context.Context, current string, client *http.Client) (release.Selection, Offer, error) {
	source := release.Source{Provider: "github", Repository: "keshon/portable-updater", AssetPattern: `^portable-updater-v[0-9]+\.[0-9]+\.[0-9]+-` + runtime.GOOS + `-x64\.zip$`}
	provider := release.GitHubProvider{Client: client}
	selected, err := provider.Latest(ctx, source, "stable")
	if err != nil {
		return release.Selection{}, Offer{}, fmt.Errorf("could not find a published Portable Updater release: %w", err)
	}
	if !stableVersion.MatchString(selected.Tag) || selected.Asset.Name != ArchiveName(selected.Tag) {
		return release.Selection{}, Offer{}, errors.New("unexpected Portable Updater release name")
	}
	if selected.Asset.Size > 64<<20 {
		return release.Selection{}, Offer{}, errors.New("updater archive exceeds 64 MiB")
	}

	return selected, Offer{Tag: selected.Tag, Digest: selected.Asset.Digest, Size: selected.Asset.Size, StableCurrent: stableVersion.MatchString(current), Available: newer(selected.Tag, current)}, nil
}

func InstallForMenu(ctx context.Context, current, manifest string, approved Offer) (func() error, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if err = checkRunningCopy(exe); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(manifest)
	if err != nil {
		return nil, err
	}
	if err = install(ctx, exe, current, io.Discard, nil, &approved, path); err != nil {
		return nil, err
	}
	return restartMenu(exe, path), nil
}

func start(ctx context.Context, executable, current string, out io.Writer, client *http.Client) error {
	return install(ctx, executable, current, out, client, nil, "")
}

func install(ctx context.Context, executable, current string, out io.Writer, client *http.Client, approved *Offer, manifest string) (result error) {
	root, err := homeFor(executable)
	if err != nil {
		return err
	}
	unlock, err := platform.LockUpdater(root)
	if err != nil {
		return err
	}
	defer unlock()
	fmt.Fprintln(out, "Checking for Portable Updater releases...")
	selected, offer, err := latest(ctx, current, client)
	if err != nil {
		return err
	}
	if approved != nil && (!offer.Available || *approved != offer) {
		return errors.New("the release changed. Check again before installing")
	}
	if !offer.Available {
		fmt.Fprintln(out, "Portable Updater is already current ("+current+").")
		return nil
	}
	before, err := files.Digest(executable)
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, "updater.self-")
	if err != nil {
		return err
	}
	started := false
	defer func() {
		if !started {
			result = errors.Join(result, os.RemoveAll(stage))
		}
	}()
	archive := filepath.Join(stage, selected.Asset.Name)
	downloader := download.Downloader{Client: client}
	if err = downloader.Fetch(ctx, selected.Asset, archive, out); err != nil {
		return err
	}
	packageDir := filepath.Join(stage, "package")
	if err = files.ExtractLimit(archive, packageDir, 128<<20); err != nil {
		return err
	}
	candidate, err := files.Join(packageDir, Binary)
	if err != nil {
		return err
	}
	if err = validateBinary(ctx, candidate, selected.Tag); err != nil {
		return err
	}
	after, err := files.Digest(candidate)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Installing Portable Updater", selected.Tag)
	started, err = handoff(ctx, stage, candidate, executable, before, after, manifest)
	if err == nil && !started {
		fmt.Fprintln(out, "Portable Updater updated.")
	}
	return err
}

// Unknown development versions may opt into the latest stable release. Stable
// versions never downgrade, even when GitHub marks an older tag as latest.
func newer(latest, current string) bool {
	a, b := stableVersion.FindStringSubmatch(latest), stableVersion.FindStringSubmatch(current)
	if a == nil {
		return false
	}
	if b == nil {
		return true
	}
	for i := 1; i <= 3; i++ {
		x, y := strings.TrimLeft(a[i], "0"), strings.TrimLeft(b[i], "0")
		if len(x) != len(y) {
			return len(x) > len(y)
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func validateBinary(ctx context.Context, path, version string) error {
	if err := platform.ValidateBinary(path); err != nil {
		return err
	}
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return err
	}
	if info.Path != "github.com/keshon/portable-updater/cmd/portable-updater" {
		return errors.New("unexpected updater entry point")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(output)) != "Portable Updater "+version {
		return errors.New("downloaded updater version does not match release")
	}
	return nil
}
