package updater

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
)

type Receipt struct {
	Adapter         string            `json:"adapter"`
	Tag             string            `json:"tag"`
	Asset           release.Asset     `json:"asset"`
	Companions      []release.Asset   `json:"companions,omitempty"`
	ExecutableHash  string            `json:"executable_hash"`
	Files           map[string]string `json:"files,omitempty"`
	InstalledAt     string            `json:"installed_at"`
	PreviousRuntime string            `json:"previous_runtime"`
}

func (p *Engine) writeReceipt(selected release.Selection, hash string, packageFiles map[string]string) error {
	receipt := Receipt{
		Adapter:         p.Adapter.ID,
		Tag:             selected.Tag,
		Asset:           selected.Asset,
		Companions:      selected.Companions,
		ExecutableHash:  hash,
		Files:           packageFiles,
		InstalledAt:     files.Stamp(),
		PreviousRuntime: p.state.Previous,
	}
	return jsonFile(filepath.Join(p.home, "state/installed.json"), receipt)
}

func sameRelease(a, b release.Asset) bool {
	return a.URL == b.URL && a.Size == b.Size && a.Digest == b.Digest && a.ID == b.ID && a.UpdatedAt == b.UpdatedAt
}

func (p *Engine) requiredInstalled() error {
	for _, rel := range append([]string{p.policy.Executable}, p.Adapter.RequiredPackage...) {
		target, err := files.Join(p.runtime(), rel)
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
	// Rollback can restore different DLLs behind an identical launcher.
	if p.state.Phase == "rolled_back" {
		return false, nil
	}
	body, err := os.ReadFile(filepath.Join(p.home, "state/installed.json"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var receipt Receipt
	err = json.Unmarshal(body, &receipt)
	if err != nil || receipt.Adapter != p.Adapter.ID || receipt.Tag != selected.Tag {
		return false, nil
	}
	if !sameRelease(receipt.Asset, selected.Asset) || !sameCompanions(receipt.Companions, selected.Companions) || receipt.ExecutableHash != executableHash {
		return false, nil
	}
	// Older receipts have no manifest; verify their package once to establish it.
	if len(receipt.Files) == 0 || receipt.Files[filepath.ToSlash(p.policy.Executable)] != executableHash {
		return false, nil
	}
	return p.matchesInstalled(receipt.Files)
}

func (p *Engine) preserved(rel string) bool {
	for _, keep := range p.policy.Preserve {
		if files.Within(strings.ToLower(filepath.Clean(filepath.FromSlash(keep))), strings.ToLower(filepath.Clean(rel))) {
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
		hash, err := files.Digest(path)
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
		target, err := files.Join(p.runtime(), rel)
		if err != nil {
			return false, err
		}
		info, err := os.Stat(target)
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() {
			return false, nil
		}
		actual, err := files.Digest(target)
		if err != nil {
			return false, err
		}
		if actual != expected {
			return false, nil
		}
	}
	return true, nil
}
