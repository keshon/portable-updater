// Package selfupdate replaces only updater.exe.
package selfupdate

import (
	"context"
	"debug/buildinfo"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/keshon/portable-updater/internal/download"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
	"github.com/keshon/portable-updater/internal/release"
	"golang.org/x/sys/windows"
)

var stableVersion = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)$`)

func homeFor(executable string) (string, string, error) {
	absolute, err := filepath.Abs(executable)
	if err != nil {
		return "", "", err
	}
	home := filepath.Dir(absolute)
	if strings.EqualFold(filepath.Base(absolute), "updater.exe") {
		if _, err = files.Join(home, "updater.exe"); err != nil {
			return "", "", err
		}
		return home, home, nil
	}
	return "", "", errors.New("self-update requires updater.exe")
}

// Start verifies a stable official release before handing off to a temporary
// copy of the current updater. The helper waits for this process's lock and
// executable to be released; no shell or installed runtime is involved.
func Start(ctx context.Context, executable, current string, out io.Writer) error {
	return start(ctx, executable, current, out, nil)
}

// Offer pins the release shown in the confirmation dialog.
type Offer struct {
	Tag, Digest              string
	Size                     int64
	Available, StableCurrent bool
}

func Check(ctx context.Context, current string) (Offer, error) {
	_, offer, err := latest(ctx, current, nil)
	return offer, err
}

func latest(ctx context.Context, current string, client *http.Client) (release.Selection, Offer, error) {
	source := release.Source{Provider: "github", Repository: "keshon/portable-updater", AssetPattern: `^portable-updater-v[0-9]+\.[0-9]+\.[0-9]+-windows-x64\.zip$`}
	provider := release.GitHubProvider{Client: client}
	selected, err := provider.Latest(ctx, source, "stable")
	if err != nil {
		return release.Selection{}, Offer{}, fmt.Errorf("could not find a published Portable Updater release: %w", err)
	}
	if !stableVersion.MatchString(selected.Tag) || selected.Asset.Name != "portable-updater-"+selected.Tag+"-windows-x64.zip" {
		return release.Selection{}, Offer{}, errors.New("unexpected Portable Updater release name")
	}
	if selected.Asset.Size > 64<<20 {
		return release.Selection{}, Offer{}, errors.New("updater archive exceeds 64 MiB")
	}

	return selected, Offer{Tag: selected.Tag, Digest: selected.Asset.Digest, Size: selected.Asset.Size, StableCurrent: stableVersion.MatchString(current), Available: newer(selected.Tag, current)}, nil
}

func InstallAndRestart(ctx context.Context, current, manifest string, approved Offer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := filepath.Abs(manifest)
	if err != nil {
		return err
	}
	return install(ctx, exe, current, io.Discard, nil, &approved, path)
}

func start(ctx context.Context, executable, current string, out io.Writer, client *http.Client) error {
	return install(ctx, executable, current, out, client, nil, "")
}

func install(ctx context.Context, executable, current string, out io.Writer, client *http.Client, approved *Offer, manifest string) (result error) {
	root, home, err := homeFor(executable)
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
	candidate := filepath.Join(packageDir, "updater.exe")
	if err = validateBinary(ctx, candidate, selected.Tag); err != nil {
		return err
	}
	before, err := files.Digest(executable)
	if err != nil {
		return err
	}
	after, err := files.Digest(candidate)
	if err != nil {
		return err
	}
	helper := filepath.Join(stage, "updater.exe")
	if err = os.Rename(candidate, helper); err != nil {
		return err
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() != "updater.exe" {
			if err = os.RemoveAll(filepath.Join(stage, entry.Name())); err != nil {
				return err
			}
		}
	}
	command := exec.Command(helper, "--internal-self-update", before+"|"+after)
	if approved != nil {
		command.Args = append(command.Args, "--menu", manifest)
		command.Stdin = os.Stdin
	}
	command.Dir = home
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	fmt.Fprintln(out, "Installing Portable Updater", selected.Tag)
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = command.Start(); err != nil {
		return err
	}
	started = true
	return command.Process.Release()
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
	image, err := pe.Open(path)
	if err != nil {
		return err
	}
	machine := image.Machine
	image.Close()
	if machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return errors.New("updater is not Windows x64")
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

// The verified new executable runs from a private sibling directory. Moving
// its own image leaves no running helper to delete after the handoff.
func Apply(proof string, out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	root := filepath.Dir(dir)
	if filepath.Base(exe) != "updater.exe" || !strings.HasPrefix(filepath.Base(dir), "updater.self-") {
		return errors.New("invalid self-update location")
	}
	target, err := files.Join(root, "updater.exe")
	if err != nil {
		return err
	}
	before, after, ok := strings.Cut(proof, "|")
	if !ok {
		return errors.New("invalid update evidence")
	}
	deadline := time.Now().Add(15 * time.Second)
	var unlock func()
	for {
		unlock, err = platform.LockUpdater(root)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer unlock()
	if err = replaceBinary(exe, target, before, after, deadline); err != nil {
		return fmt.Errorf("self-update stopped. Check %s: %w", dir, err)
	}
	if err = os.Remove(dir); err != nil {
		return err
	}
	fmt.Fprintln(out, "Portable Updater updated.")
	return nil
}

func replaceBinary(exe, target, before, after string, deadline time.Time) error {
	src, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	for {
		for path, want := range map[string]string{exe: after, target: before} {
			got, err := files.Digest(path)
			if err != nil {
				return err
			}
			if got != want {
				return fmt.Errorf("file changed: %s", path)
			}
		}
		err = windows.MoveFileEx(src, dst, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}
