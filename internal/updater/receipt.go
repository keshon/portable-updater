package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
)

type Receipt = config.Receipt

func (p *Engine) writeReceipt(selected release.Selection, hash string, packageFiles map[string]string) error {
	next := p.Instance
	next.Installed = p.receipt(selected, hash, packageFiles)
	return p.persist(next)
}

func (p *Engine) receipt(selected release.Selection, hash string, packageFiles map[string]string) *Receipt {
	return &Receipt{
		Adapter:        p.Adapter.ID,
		Tag:            selected.Tag,
		Asset:          selected.Asset,
		Companions:     selected.Companions,
		ExecutableHash: hash,
		Files:          packageFiles,
		InstalledAt:    files.Stamp(),
	}
}

func sameRelease(a, b release.Asset) bool {
	return a.URL == b.URL && a.Size == b.Size && a.Digest == b.Digest && a.ID == b.ID && a.UpdatedAt == b.UpdatedAt
}

func (p *Engine) requiredInstalled() error {
	for _, rel := range append([]string{p.policy.Executable}, p.Adapter.RequiredPackage...) {
		target, err := files.RuntimePath(p.runtime(), rel)
		if err != nil {
			return err
		}
		_, err = os.Stat(target)
		if err != nil {
			return fmt.Errorf("required runtime entry %s: %w", rel, err)
		}
	}
	return nil
}

func (p *Engine) receiptMatches(selected release.Selection, executableHash string) (bool, error) {
	receipt := p.Instance.Installed
	if receipt == nil || receipt.Adapter != p.Adapter.ID || receipt.Tag != selected.Tag {
		return false, nil
	}
	if !sameRelease(receipt.Asset, selected.Asset) || !sameCompanions(receipt.Companions, selected.Companions) || receipt.ExecutableHash != executableHash {
		return false, nil
	}
	// A matching launcher alone cannot establish that the package is complete.
	if len(receipt.Files) == 0 || receipt.Files[filepath.ToSlash(p.policy.Executable)] != executableHash {
		return false, nil
	}
	return p.matchesInstalled(receipt.Files)
}

func (p *Engine) preserved(rel string) bool {
	for _, keep := range p.policy.Preserve {
		if files.Within(files.PathKey(filepath.Clean(filepath.FromSlash(keep))), files.PathKey(filepath.Clean(rel))) {
			return true
		}
	}
	return false
}

func (p *Engine) packageHashes(candidate string) (map[string]string, error) {
	hashes := make(map[string]string)
	err := filepath.WalkDir(candidate, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(candidate, path)
		if err != nil {
			return err
		}
		if p.preserved(rel) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		hash, err := files.RuntimeDigest(path)
		if err != nil {
			return err
		}
		hashes[filepath.ToSlash(rel)] = hash
		return nil
	})
	return hashes, err
}

func (p *Engine) matchesInstalled(hashes map[string]string) (bool, error) {
	err := p.requiredInstalled()
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for rel, expected := range hashes {
		if p.preserved(filepath.FromSlash(rel)) {
			continue
		}
		target, err := files.RuntimePath(p.runtime(), rel)
		if err != nil {
			return false, err
		}
		info, err := os.Lstat(target)
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return false, nil
		}
		actual, err := files.RuntimeDigest(target)
		if err != nil {
			return false, err
		}
		if actual != expected {
			return false, nil
		}
	}
	return true, nil
}
