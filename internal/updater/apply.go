package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
)

func (p *Engine) applyChecked(receipt *Receipt, beforeSwap func() error) error {
	u := p.transaction
	if u.state.Phase != "staged" {
		return errors.New("stage a candidate first")
	}
	runtime := u.runtime()
	stage, e := files.Join(u.root, u.state.Stage)
	if e != nil {
		return e
	}
	if e = files.ValidateTree(runtime); e != nil {
		return e
	}
	if e = files.ValidateTree(stage); e != nil {
		return e
	}
	if !files.Exists(filepath.Join(stage, u.policy.Executable)) {
		return errors.New("candidate executable missing")
	}
	if e = platform.GuardProcesses(runtime, stage); e != nil {
		return e
	}
	id := files.Stamp()
	if len(u.policy.Saves) > 0 {
		var total int64
		for _, r := range u.policy.Saves {
			p, e := files.Join(u.root, r)
			if e != nil {
				return e
			}
			if !files.Exists(p) {
				continue
			}
			n, e := files.Size(p)
			if e != nil {
				return e
			}
			total += n
		}
		if total > 2<<30 {
			return errors.New("save snapshot exceeds 2 GiB; current runtime kept. Review snapshot paths in settings")
		}
		u.state.Snapshot = "updater.backups/" + id
		for _, r := range u.policy.Saves {
			p, e := files.Join(u.root, r)
			if e != nil {
				return e
			}
			if files.Exists(p) {
				dst, e := files.Join(u.root, u.state.Snapshot+"/"+filepath.ToSlash(r))
				if e != nil {
					return e
				}
				if e = files.CopyTree(p, dst); e != nil {
					return e
				}
			}
		}
	}
	for _, r := range u.policy.Preserve {
		src, e := files.Join(runtime, r)
		if e != nil {
			return e
		}
		dst, e := files.Join(stage, r)
		if e != nil {
			return e
		}
		if files.Exists(dst) {
			// Only discard defaults inside the validated candidate.
			if e = os.RemoveAll(dst); e != nil {
				return e
			}
		}
		if files.Exists(src) {
			if e = files.CopyTree(src, dst); e != nil {
				return e
			}
		}
	}
	for _, rel := range append(append([]string{u.policy.Executable}, u.policy.RequiredPackage...), u.policy.RequiredState...) {
		path, err := files.RuntimePath(stage, rel)
		if err != nil {
			return err
		}
		if !files.Exists(path) {
			return fmt.Errorf("candidate is missing required file after settings preservation: %s", rel)
		}
	}
	if e = platform.GuardProcesses(runtime, stage); e != nil {
		return e
	}
	if beforeSwap != nil {
		if e = beforeSwap(); e != nil {
			return e
		}
	}
	return p.swap(u.state.Stage, u.runtimeCopy("previous", id), receipt, false)
}
