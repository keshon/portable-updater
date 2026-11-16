package updater

import (
	"context"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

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

func (p *Engine) Update(ctx context.Context, display io.Writer) (resultErr error) {
	console.New(display).Heading("%s\nChecking for updates...", p.policy.Name)
	if p.state.Phase == "swapping" || p.state.Phase == "old_moved" || p.state.Phase == "rolling_back" {
		fmt.Fprintln(display, "Recovering the interrupted update...")
		err := p.recover()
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
	provider := p.provider
	if provider == nil {
		provider, err = release.Lookup(p.Adapter.Source.Provider)
		if err != nil {
			return err
		}
	}
	selected, err := provider.Latest(ctx, p.Adapter.Source, p.Instance.Channel)
	if err != nil {
		return err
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
			fmt.Fprintf(display, "Installed version %s is newer than %s. Kept the installed runtime.\n", currentString, selected.Tag)
			return nil
		}
	}
	verified, err := p.receiptMatches(selected, currentHash)
	if err != nil {
		return err
	}
	if verified {
		console.New(display).Success("Already current (%s).", selected.Tag)
		return nil
	}
	for _, asset := range append([]release.Asset{selected.Asset}, selected.Companions...) {
		if asset.Digest == "" && (p.Adapter.Source.Checksum != "when-published" || p.Adapter.Package == "executable-unpack") {
			return errors.New("checksum policy requires a published release digest; current runtime kept")
		}
	}
	fmt.Fprintf(display, "Updating %s -> %s (%s).\n", currentString, selected.Tag, p.Instance.Channel)
	fmt.Fprintf(p.output(), "Integrity policy: %s; published digest: %s\n", p.Adapter.Source.Checksum, selected.Asset.Digest)
	path, err := download.CachePath(p.work, selected.Asset)
	if err != nil {
		return err
	}
	err = download.Fetch(ctx, selected.Asset, path, display)
	if err != nil {
		return fmt.Errorf("could not download the update; the new package was not installed. Check the connection and run updater-update.cmd again: %w", err)
	}
	var companionPaths []string
	for _, asset := range selected.Companions {
		companion, err := download.CachePath(p.work, asset)
		if err != nil {
			return err
		}
		fmt.Fprintf(display, "Downloading required package: %s\n", asset.Name)
		err = download.Fetch(ctx, asset, companion, display)
		if err != nil {
			return fmt.Errorf("companion download failed; the new package was not installed: %w", err)
		}
		companionPaths = append(companionPaths, companion)
	}

	err = platform.GuardProcesses(p.runtime())
	if err != nil {
		return err
	}
	if p.state.Phase == "staged" {
		p.state.Phase = "abandoned"
		err = p.save()
		if err != nil {
			return err
		}
	}
	fmt.Fprintln(display, "Verifying and preparing the application package...")
	previousJournal := p.state
	// Candidate validation and preservation must not consume an existing rollback.
	// Keep the applied journal on disk until apply reaches its swap boundary.
	defer func() {
		if resultErr == nil || previousJournal.Phase != "applied" || p.state.Phase != "staged" {
			return
		}
		hash, err := files.Digest(executable)
		if err != nil || hash != currentHash {
			return
		}
		previous, err := files.Join(p.root, previousJournal.Previous)
		if err != nil || !files.Exists(previous) {
			return
		}
		p.state = previousJournal
		err = p.save()
		if err != nil {
			resultErr = fmt.Errorf("%w; could not restore prior rollback journal: %v", resultErr, err)
		}
	}()
	path, err = p.preparePackage(ctx, path, latest)
	if err != nil {
		return err
	}
	err = p.stageCandidate(path, false)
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
	matches, err := p.matchesInstalled(packageFiles)
	if err != nil {
		return err
	}
	if matches {
		p.state.Phase = "verified_current"
		if previousJournal.Phase == "applied" {
			p.state = previousJournal
		}
		err = p.save()
		if err != nil {
			return err
		}
		err = p.writeReceipt(selected, currentHash, packageFiles)
		if err != nil {
			return err
		}
		console.New(display).Success("Already current (%s).", selected.Tag)
		return nil
	}
	if len(p.policy.Saves) > 0 {
		fmt.Fprintln(display, "Backing up configured data and preparing application files...")
	} else {
		fmt.Fprintln(display, "Preparing application files...")
	}
	err = p.apply(false)
	if err != nil {
		return err
	}
	err = p.writeReceipt(selected, candidateHash, packageFiles)
	if err != nil {
		fmt.Fprintf(p.output(), "Saving release receipt: %v\n", err)
		console.New(display).Warning("Application updated, but its release record could not be saved. See update.log.")
	}
	console.New(display).Success("Updated to %s. Previous version available via updater-rollback.cmd.", selected.Tag)
	return nil
}
func (p *Engine) Restore(display io.Writer) error {
	fmt.Fprintf(display, "%s\nRestoring the previous runtime...\n", p.policy.Name)
	if p.state.Phase == "swapping" || p.state.Phase == "old_moved" || p.state.Phase == "rolling_back" {
		err := p.recover()
		if err != nil {
			return err
		}
	}
	err := p.rollback()
	if err != nil {
		return err
	}
	if p.Adapter.Version.Kind == "artifact-sha256" {
		console.New(display).Success("Previous application restored. External data kept at its current state.")
		return nil
	}
	value, err := p.fileVersion(filepath.Join(p.runtime(), p.policy.Executable))
	if err != nil {
		return err
	}
	console.New(display).Success("Restored %s. External data kept at its current state.", value)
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
