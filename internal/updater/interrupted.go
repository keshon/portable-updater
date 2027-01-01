package updater

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
)

func scratchPrefix(owner string) string { return "updater.tmp-" + owner + "-" }

// The installation lock serializes preparation. A review can outlive that
// lock, so it holds a separate Windows mutex on its download directory.
func (p *Engine) cleanInterruptedWork() error {
	owner, err := platform.DirectoryID(p.root)
	if err != nil {
		return err
	}
	parents := []string{p.root}
	if temp, e := p.downloadFolder(); e == nil && !strings.EqualFold(temp, p.root) {
		parents = append(parents, temp)
	}
	for _, parent := range parents {
		entries, err := os.ReadDir(parent)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), scratchPrefix(owner)) {
				continue
			}
			path, err := files.Join(parent, entry.Name())
			if err != nil {
				return err
			}
			if err = p.cleanOrphan(path, strings.EqualFold(parent, p.root)); err != nil {
				return fmt.Errorf("cannot clean %s: %w", path, err)
			}
		}
	}
	return nil
}

func (p *Engine) cleanOrphan(path string, local bool) error {
	unlock, err := platform.LockUpdater(path)
	if err != nil {
		return nil
	}
	defer unlock()
	marker, err := files.Join(path, "owner")
	if err != nil {
		return err
	}
	data, err := os.ReadFile(marker)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	id, err := platform.DirectoryID(path)
	if err != nil {
		return err
	}
	if string(data) != id {
		return errors.New("folder identity changed")
	}
	if local {
		candidate, err := files.Join(path, "candidate")
		if err != nil {
			return err
		}
		record, err := os.ReadFile(candidate)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil {
			name, identity, ok := strings.Cut(string(record), "|")
			if !ok {
				return errors.New("incomplete candidate record")
			}
			if err = p.removeCopy(config.Backup{Path: name, Identity: identity}, "next"); err != nil {
				return err
			}
		}
	}
	if err = files.ValidateTree(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}
