package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
)

func (p *Engine) persist(next config.Instance) error {
	if p.manifest != "" {
		original := &config.Config{Instance: p.Instance}
		if err := config.Replace(p.manifest, next, original); err != nil {
			return err
		}
	}
	p.Instance = next
	return nil
}

func (p *Engine) refreshState() {
	p.state = journal{Snapshot: p.state.Snapshot}
	if b := p.Instance.Previous; b != nil {
		p.state.Phase = "applied"
		p.state.Previous = b.Path
	}
}

func (p *Engine) location(b config.Backup, kind string) (string, error) {
	prefix := p.runtimeCopy(kind, "")
	stamp, ok := strings.CutPrefix(b.Path, prefix)
	if _, err := time.Parse("20060102T150405.000000000Z", stamp); !ok || err != nil || b.Identity == "" {
		return "", fmt.Errorf("invalid %s folder in updater.json", kind)
	}
	return files.Join(p.root, b.Path)
}

func (p *Engine) checked(b config.Backup, kind string) (string, error) {
	path, err := p.location(b, kind)
	if err != nil {
		return "", err
	}
	id, err := platform.DirectoryID(path)
	if err != nil {
		return "", err
	}
	if id != b.Identity {
		return "", fmt.Errorf("folder has been replaced, leaving it untouched: %s", path)
	}
	return path, nil
}

func (p *Engine) removeCopy(b config.Backup, kind string) error {
	path, err := p.checked(b, kind)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = files.ValidateTree(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

func (p *Engine) restorePrevious(report func(Phase)) error {
	b := p.Instance.Previous
	if b == nil {
		return errors.New("no previous version was saved")
	}
	path, err := p.checked(*b, "previous")
	if err != nil {
		return err
	}
	if err = files.ValidateTree(path); err != nil {
		return err
	}
	if !files.Exists(filepath.Join(path, p.policy.Executable)) {
		return errors.New("the previous version is missing its executable")
	}
	if err = platform.GuardProcesses(p.runtime(), path); err != nil {
		return err
	}
	if report != nil {
		report(Applying)
	}
	return p.swap(b.Path, p.runtimeCopy("rejected", files.Stamp()), b.Receipt, true)
}

func (p *Engine) swap(incoming, outgoing string, receipt *Receipt, rollback bool) error {
	src, err := files.Join(p.root, incoming)
	if err != nil {
		return err
	}
	dst, err := files.Join(p.root, outgoing)
	if err != nil {
		return err
	}
	liveID, err := platform.DirectoryID(p.runtime())
	if err != nil {
		return err
	}
	newID, err := platform.DirectoryID(src)
	if err != nil {
		return err
	}
	if files.Exists(dst) || liveID == newID {
		return errors.New("unexpected folder at the swap destination")
	}
	next := p.Instance
	change := &config.Change{Runtime: next.Runtime, Rollback: rollback,
		From: config.Backup{Path: outgoing, Identity: liveID, Receipt: next.Installed},
		To:   config.Backup{Path: incoming, Identity: newID, Receipt: receipt}}
	if !rollback {
		change.Discard = next.Previous
	}
	next.Pending = change
	if err = p.persist(next); err != nil {
		return err
	}

	if err = p.rename(p.runtime(), dst); err == nil {
		err = p.rename(src, p.runtime())
	}
	return errors.Join(err, p.resume())
}

// The pending record is durable before either directory moves. A failed
// second rename restores the old pair. A completed swap commits evidence
// before any displaced copy is released.
func (p *Engine) resume() error {
	c := p.Instance.Pending
	if c == nil {
		if p.Instance.Previous != nil && p.Instance.Previous.Removing {
			return p.ForgetPrevious()
		}
		return nil
	}
	if !c.Rollback && p.manifest != "" && (c.To.Receipt == nil || len(c.To.Receipt.Files) == 0) {
		return errors.New("missing file hashes in the recovery record. Both versions have been kept")
	}
	if c.Runtime != p.policy.Runtime || c.From.Identity == c.To.Identity {
		return errors.New("recovery record does not match the application")
	}
	fromKind, toKind := "previous", "next"
	if c.Rollback {
		fromKind, toKind = "rejected", "previous"
	}
	from, err := p.location(c.From, fromKind)
	if err != nil {
		return err
	}
	to, err := p.location(c.To, toKind)
	if err != nil {
		return err
	}
	live, err := files.Join(p.root, c.Runtime)
	if err != nil {
		return err
	}
	id, err := platform.DirectoryID(live)
	if os.IsNotExist(err) && !c.Committed {
		if _, err = p.checked(c.From, fromKind); err != nil {
			return err
		}
		if _, err = p.checked(c.To, toKind); err != nil {
			return err
		}
		if err = p.rename(from, live); err != nil {
			return err
		}
		id = c.From.Identity
	} else if err != nil {
		return err
	}

	next := p.Instance
	switch {
	case id == c.From.Identity && !c.Committed && !files.Exists(from):
		if !c.Rollback {
			if err = p.removeCopy(c.To, toKind); err != nil {
				return err
			}
		}
	case id == c.To.Identity && !files.Exists(to):
		if !c.Committed {
			if _, err = p.checked(c.From, fromKind); err != nil {
				return err
			}
			if !c.Rollback && c.To.Receipt != nil {
				match, err := p.matchesInstalled(c.To.Receipt.Files)
				if err != nil {
					return err
				}
				if !match {
					return fmt.Errorf("installed files changed during the swap. Previous files kept at %s", from)
				}
			}
			committed := *c
			committed.Committed = true
			next.Pending = &committed
			next.Installed = c.To.Receipt
			next.Previous = nil
			if next.KeepPrevious && !c.Rollback {
				next.Previous = &committed.From
			}
			if err = p.persist(next); err != nil {
				return err
			}
		}
		if err = p.checkConfig(); err != nil {
			return err
		}
		if next.Previous == nil {
			if err = p.removeCopy(c.From, fromKind); err != nil {
				return err
			}
		}
		if c.Discard != nil {
			if err = p.removeCopy(*c.Discard, "previous"); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("cannot safely recover %s. Check %s and %s", live, from, to)
	}
	next.Pending = nil
	if err = p.persist(next); err != nil {
		return err
	}
	p.refreshState()
	return nil
}

// ForgetPrevious is a separate, explicitly confirmed user action.
func (p *Engine) ForgetPrevious() error {
	b := p.Instance.Previous
	if b == nil {
		return errors.New("no saved version to delete")
	}
	if err := p.checkConfig(); err != nil {
		return err
	}
	path, err := p.checked(*b, "previous")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil {
		if err = platform.GuardProcesses(path); err != nil {
			return err
		}
		if !b.Removing {
			marked := *b
			marked.Removing = true
			next := p.Instance
			next.Previous = &marked
			if err = p.persist(next); err != nil {
				return err
			}
		}
		if err = p.removeCopy(*b, "previous"); err != nil {
			return err
		}
	}
	next := p.Instance
	next.Previous = nil
	if err = p.persist(next); err != nil {
		return err
	}
	p.refreshState()
	return nil
}

func PreviousSize(c *config.Config) (int64, error) {
	p, err := loadEngine(c)
	if err != nil || c.Instance.Previous == nil {
		return 0, err
	}
	path, err := p.checked(*c.Instance.Previous, "previous")
	if err != nil {
		return 0, err
	}
	return files.RuntimeSize(path)
}
