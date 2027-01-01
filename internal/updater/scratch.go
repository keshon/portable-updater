package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
)

// Only directories created by this run can be released. Never sweep the parent.
type operationScratch struct {
	path     string
	identity os.FileInfo
	stage    string
	staged   os.FileInfo
}

// On Windows path-based Stat can defer reading the file ID until SameFile,
// by which time the candidate may already have moved.
func directoryIdentity(path string) (os.FileInfo, error) {
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Stat()
}

func newScratch(parent, owner string) (*operationScratch, error) {
	if err := os.MkdirAll(parent, 0755); err != nil {
		return nil, err
	}
	path, err := os.MkdirTemp(parent, scratchPrefix(owner))
	if err != nil {
		return nil, err
	}
	info, err := directoryIdentity(path)
	if err != nil {
		return nil, errors.Join(err, os.Remove(path))
	}
	s := &operationScratch{path: path, identity: info}
	id, err := platform.DirectoryID(path)
	if err == nil {
		err = os.WriteFile(filepath.Join(path, "owner"), []byte(id), 0600)
	}
	if err != nil {
		return nil, errors.Join(err, s.close(false))
	}
	return s, nil
}

// Both unpackers produce a private tree on the installation volume.
func (s *operationScratch) promote(src, dest string) error {
	root, err := files.Canonical(s.path)
	if err != nil {
		return err
	}
	// Windows TEMP may use an 8.3 alias for an ancestor of both paths.
	candidate, err := files.Canonical(src)
	if err != nil {
		return err
	}
	if !files.Within(root, candidate) {
		return errors.New("candidate outside operation directory")
	}
	if err := files.ValidateTree(src); err != nil {
		return err
	}
	info, err := directoryIdentity(src)
	if err != nil {
		return err
	}
	id, err := platform.DirectoryID(src)
	if err != nil {
		return err
	}
	record := filepath.Base(dest) + "|" + id
	if err = os.WriteFile(filepath.Join(s.path, "candidate"), []byte(record), 0600); err != nil {
		return err
	}
	if err = os.Rename(src, dest); err != nil {
		return err
	}
	s.stage, s.staged = dest, info
	return nil
}

// ReviewDownloads keeps only the downloaded assets available between preview
// and approval. The caller must Close it on dismissal or exit.
type ReviewDownloads struct {
	mu     sync.Mutex
	dir    *operationScratch
	unlock func()
}

func (d *ReviewDownloads) acquire(parent, owner string) (string, error) {
	d.mu.Lock()
	if d.dir == nil {
		var err error
		d.dir, err = newScratch(parent, owner)
		if err == nil {
			d.unlock, err = platform.LockUpdater(d.dir.path)
			if err != nil {
				err = errors.Join(err, d.dir.close(false))
				d.dir = nil
			}
		}
		if err != nil {
			d.mu.Unlock()
			return "", err
		}
	} else {
		info, err := os.Lstat(d.dir.path)
		if err != nil || !info.IsDir() || !os.SameFile(info, d.dir.identity) || !files.Within(parent, d.dir.path) {
			d.mu.Unlock()
			return "", errors.New("review download directory changed")
		}
	}
	return d.dir.path, nil
}

func (d *ReviewDownloads) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dir == nil {
		return nil
	}
	return d.release()
}

func (d *ReviewDownloads) release() error {
	if d.dir == nil {
		return nil
	}
	defer d.unlock()
	err := d.dir.close(false)
	d.dir = nil
	return err
}

func removeOwnedDirectory(path string, original os.FileInfo) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || !os.SameFile(original, info) {
		return fmt.Errorf("directory replaced, refusing cleanup: %s", path)
	}
	return os.RemoveAll(path)
}

func (s *operationScratch) releaseUnpack() error {
	if s.identity == nil {
		return nil
	}
	if err := removeOwnedDirectory(s.path, s.identity); err != nil {
		return err
	}
	s.identity = nil
	return nil
}

func (s *operationScratch) close(recovering bool) error {
	if !recovering && s.stage != "" {
		if err := removeOwnedDirectory(s.stage, s.staged); err != nil {
			return err
		}
	}
	return s.releaseUnpack()
}

func (p *Engine) downloadFolder() (string, error) {
	path := p.Instance.Scratch
	switch path {
	case "":
		path = os.TempDir()
	case "portable":
		path = p.root
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("choose an existing temporary folder: %s", path)
	}
	parent, err := files.Canonical(path)
	if err != nil {
		return "", err
	}
	for _, rel := range append([]string{p.policy.Runtime, "updater.backups"}, p.policy.Saves...) {
		protected, err := files.Canonical(filepath.Join(p.root, rel))
		if err != nil {
			return "", err
		}
		if files.Within(strings.ToLower(protected), strings.ToLower(parent)) {
			return "", fmt.Errorf("choose a temporary folder outside %s", protected)
		}
	}
	rel, err := filepath.Rel(p.root, parent)
	if err == nil && strings.HasPrefix(strings.ToLower(rel), "updater.") {
		return "", errors.New("temporary folder overlaps reserved updater storage")
	}
	return parent, nil
}
