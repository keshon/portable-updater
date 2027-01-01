package updater

import (
	"context"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/console"
	"github.com/keshon/portable-updater/internal/download"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
	"github.com/keshon/portable-updater/internal/release"
)

func (p *Engine) validateCandidate(path string, expected Version) error {
	err := files.ValidateTree(path)
	if err != nil {
		return err
	}
	for _, rel := range p.Adapter.RequiredPackage {
		target, err := files.Join(path, rel)
		if err != nil {
			return err
		}
		if !files.Exists(target) {
			return fmt.Errorf("downloaded package is incomplete: missing %s", rel)
		}
	}
	if p.Adapter.Version.Kind == "artifact-sha256" {
		f, err := pe.Open(filepath.Join(path, p.policy.Executable))
		if err != nil {
			return fmt.Errorf("candidate is not a Windows executable: %w", err)
		}
		defer f.Close()
		if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
			return errors.New("candidate is not Windows x64")
		}
		return nil
	}
	value, err := p.fileVersion(filepath.Join(path, p.policy.Executable))
	if err != nil {
		return err
	}
	version, err := parseVersion(value)
	if err != nil {
		return err
	}
	if compareVersion(version, expected) != 0 {
		return errors.New("downloaded executable version does not match its release tag")
	}
	return nil
}

func (p *Engine) Update(ctx context.Context, display io.Writer) error {
	_, err := p.Run(ctx, display, Request{Mode: Install})
	return err
}

func (p *Engine) run(ctx context.Context, display io.Writer, request Request, plan *Plan) (resultErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.checkConfig(); err != nil {
		return err
	}
	console.New(display).Heading("%s\nChecking for updates...", p.policy.Name)
	if p.PendingRecovery() {
		if p.preview {
			return errors.New("recover the interrupted transaction before preview")
		}
		fmt.Fprintln(display, "Recovering the interrupted update...")
		err := p.resume()
		if err != nil {
			return err
		}
	}
	err := platform.GuardProcesses(p.runtime())
	if err != nil {
		return err
	}
	for _, r := range p.Adapter.RequiredState {
		target, err := files.Join(p.runtime(), r)
		if err != nil {
			return err
		}
		if !files.Exists(target) {
			return fmt.Errorf("required portable setting is missing: %s; current runtime kept", r)
		}
	}
	executable := filepath.Join(p.runtime(), p.policy.Executable)
	currentHash, err := files.Digest(executable)
	missingExecutable := os.IsNotExist(err)
	if err != nil && !missingExecutable {
		return err
	}
	var current, latest Version
	currentString := "installed build"
	numeric := p.Adapter.Version.Kind != "artifact-sha256"
	if numeric && !missingExecutable {
		currentString, err = p.fileVersion(executable)
		if err != nil {
			return err
		}
		current, err = parseVersion(currentString)
		if err != nil {
			return err
		}
	}
	request.report(Resolving)
	provider := p.provider
	if provider == nil {
		provider, err = release.Lookup(p.Adapter.Source.Provider)
		if err != nil {
			return err
		}
	}
	source := p.Adapter.Source
	source.StrictLatest = p.Instance.StrictLatest
	var selected release.Selection
	if gh, ok := provider.(release.GitHubProvider); ok && request.Interactive {
		selected, err = gh.ResolveInteractive(ctx, source, p.Instance.Channel, request.Pinned)
	} else {
		selected, err = provider.Latest(ctx, source, p.Instance.Channel)
	}
	if err != nil {
		return err
	}
	plan.Release = selected
	if request.Selected != nil {
		request.Selected(selected)
	}
	plan.Status = "selected"
	for _, asset := range append([]release.Asset{selected.Asset}, selected.Companions...) {
		plan.DownloadBytes += asset.Size
	}
	if len(selected.Companions) != len(p.Adapter.Source.CompanionPatterns) {
		return errors.New("release did not supply all configured companion archives")
	}
	if numeric {
		latest, err = parseVersion(selected.Tag)
		if err != nil {
			return err
		}
		if compareVersion(current, latest) > 0 {
			err = p.requiredInstalled()
			if err != nil {
				return fmt.Errorf("installed version is newer than %s but incomplete; refusing a downgrade: %w", selected.Tag, err)
			}
			plan.Status = "newer"
			plan.DownloadBytes = 0
			fmt.Fprintf(display, "Installed version %s is newer than %s. Kept the installed runtime.\n", currentString, selected.Tag)
			return nil
		}
	}
	verified, err := p.receiptMatches(selected, currentHash)
	if err != nil {
		return err
	}
	if verified {
		plan.DownloadBytes = 0
		plan.Status = "current"
		console.New(display).Success("Already current (%s).", selected.Tag)
		return nil
	}
	for _, asset := range append([]release.Asset{selected.Asset}, selected.Companions...) {
		if asset.Digest == "" && (p.Adapter.Source.Checksum != "when-published" || p.Adapter.Package == "executable-unpack") {
			return errors.New("checksum policy requires a published release digest; current runtime kept")
		}
	}
	if request.Mode == Estimate {
		return nil
	}
	if p.Adapter.Package == "executable-unpack" && !request.AllowUnpack && (p.preview || p.Instance.Schema == config.ReaderVersion) {
		return errors.New("package preparation runs a downloaded executable, review the source and pass --allow-unpack")
	}
	fmt.Fprintf(display, "Updating %s -> %s (%s).\n", currentString, selected.Tag, p.Instance.Channel)
	fmt.Fprintf(p.output(), "Integrity policy: %s; published digest: %s\n", p.Adapter.Source.Checksum, selected.Asset.Digest)
	owner, err := platform.DirectoryID(p.root)
	if err != nil {
		return err
	}
	scratch, err := newScratch(p.work, owner)
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := scratch.close(p.PendingRecovery()); cleanupErr != nil {
			resultErr = fmt.Errorf("could not remove temporary files: %w", errors.Join(cleanupErr, resultErr))
		}
	}()
	parent, err := p.downloadFolder()
	if err != nil {
		return err
	}
	var reserve Plan
	if err = p.checkSpace(&reserve); err != nil {
		return err
	}
	if request.Approval == "" || request.Downloads == nil {
		needed := plan.DownloadBytes
		if strings.EqualFold(filepath.VolumeName(parent), filepath.VolumeName(p.root)) {
			needed += reserve.CopyBytes
		}
		if err = requireFree(parent, needed); err != nil {
			return err
		}
	}
	lease := request.Downloads
	if lease == nil {
		lease = &ReviewDownloads{}
		defer func() { resultErr = errors.Join(resultErr, lease.Close()) }()
	}
	downloads, err := lease.acquire(parent, owner)
	if err != nil {
		return err
	}
	defer lease.mu.Unlock()
	request.report(Downloading)
	path, err := download.CachePath(downloads, selected.Asset)
	if err != nil {
		return err
	}
	downloader := download.Downloader{Progress: request.Transfer}
	err = downloader.Fetch(ctx, selected.Asset, path, display)
	if err != nil {
		return fmt.Errorf("could not download the update; the new package was not installed. Check the connection and run the updater again: %w", err)
	}
	var companionPaths []string
	for _, asset := range selected.Companions {
		companion, err := download.CachePath(downloads, asset)
		if err != nil {
			return err
		}
		fmt.Fprintf(display, "Downloading required package: %s\n", asset.Name)
		err = downloader.Fetch(ctx, asset, companion, display)
		if err != nil {
			return fmt.Errorf("companion download failed; the new package was not installed: %w", err)
		}
		companionPaths = append(companionPaths, companion)
	}

	err = platform.GuardProcesses(p.runtime())
	if err != nil {
		return err
	}

	fmt.Fprintln(display, "Checking the downloaded files...")
	previousJournal := p.state
	defer func() {
		if p.state.Phase == "staged" && !p.PendingRecovery() {
			p.state = previousJournal
		}
	}()
	request.report(Preparing)
	if err = ctx.Err(); err != nil {
		return err
	}
	path, err = p.preparePackage(ctx, path, scratch.path, latest)
	if err != nil {
		return err
	}
	err = p.stageCandidate(path, scratch)
	if err != nil {
		return err
	}
	candidate, err := files.Join(p.root, p.state.Stage)
	if err != nil {
		return err
	}
	err = p.mergeCompanions(candidate, companionPaths)
	if err != nil {
		return err
	}

	err = p.validateCandidate(candidate, latest)
	if err != nil {
		return err
	}
	candidateHash, err := files.Digest(filepath.Join(candidate, p.policy.Executable))
	if err != nil {
		return err
	}
	packageFiles, err := p.packageHashes(candidate)
	if err != nil {
		return err
	}
	request.report(Comparing)
	if err = ctx.Err(); err != nil {
		return err
	}
	matches, err := p.matchesInstalled(packageFiles)
	if err != nil {
		return err
	}
	if matches {
		if request.Approval != "" {
			return errors.New("reviewed plan changed, application already matches package")
		}
		plan.Status = "current"
		if p.preview {
			return nil
		}
		p.state = previousJournal
		err = p.writeReceipt(selected, currentHash, packageFiles)
		if err != nil {
			return err
		}
		console.New(display).Success("Already current (%s).", selected.Tag)
		return nil
	}
	if p.preview || p.Instance.Schema == config.ReaderVersion || request.Approval != "" {
		plan.Status = "prepared"
		err = p.compare(plan, packageFiles, true)
		if err != nil {
			return err
		}
		if p.preview {
			return nil
		}
		if request.Approval != "" && request.Approval != plan.Token {
			return errors.New("reviewed plan changed, preview again")
		}
		if plan.ReviewRequired && request.Approval == "" {
			return ErrReview
		}
	}
	if len(p.policy.Saves) > 0 {
		fmt.Fprintln(display, "Backing up configured data and preparing application files...")
	} else {
		fmt.Fprintln(display, "Preparing application files...")
	}
	if err = p.checkConfig(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = lease.release(); err != nil {
		return err
	}
	request.report(Applying)
	err = p.applyChecked(p.receipt(selected, candidateHash, packageFiles), func() error {
		if err := p.checkConfig(); err != nil {
			return err
		}
		if plan.Token != "" {
			staged, err := p.packageHashes(candidate)
			if err != nil {
				return err
			}
			checked := Plan{Release: selected}
			if err = p.compare(&checked, staged, false); err != nil {
				return err
			}
			if checked.Token != plan.Token {
				return errors.New("installation or staged files changed before swap")
			}
		}
		return ctx.Err()
	})
	if err != nil {
		return err
	}
	plan.Status = "installed"
	console.New(display).Success("Updated to %s.", selected.Tag)
	return nil
}
func (p *Engine) Restore(display io.Writer) error { return p.RestoreWithProgress(display, nil) }

func (p *Engine) RestoreWithProgress(display io.Writer, report func(Phase)) error {
	fmt.Fprintf(display, "%s\nRestoring the previous runtime...\n", p.policy.Name)
	if p.PendingRecovery() {
		err := p.resume()
		if err != nil {
			return err
		}
	}
	if err := p.restorePrevious(report); err != nil {
		return err
	}
	console.New(display).Success("Previous version restored.")
	return nil
}

func sameCompanions(a, b []release.Asset) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameRelease(a[i], b[i]) {
			return false
		}
	}
	return true
}

func (p *Engine) mergeCompanions(candidate string, archives []string) error {
	for _, archive := range archives {
		size, err := files.Size(candidate)
		if err != nil {
			return err
		}
		if size > 2<<30 {
			return errors.New("combined package exceeds 2 GiB")
		}
		err = files.ExtractLimit(archive, candidate, uint64((2<<30)-size))
		if err != nil {
			return fmt.Errorf("cannot merge companion archive: %w", err)
		}
	}
	return nil
}
