package updater

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
	"golang.org/x/sys/windows"
)

var ErrReview = errors.New("local files need review, run --preview before using --approve")

type Mode string

const (
	Estimate Mode = "estimate"
	Preview  Mode = "preview"
	Install  Mode = "install"
)

type Request struct {
	Downloads   *ReviewDownloads
	Interactive bool
	Pinned      *release.Selection
	Mode        Mode
	Approval    string
	AllowUnpack bool
	Progress    func(Phase)
	Selected    func(release.Selection)
	Transfer    func(release.Asset, int64)
}

type Phase string

const (
	Resolving   Phase = "resolving"
	Downloading Phase = "downloading"
	Preparing   Phase = "preparing"
	Comparing   Phase = "comparing"
	Applying    Phase = "applying"
)

func (r Request) report(phase Phase) {
	if r.Progress != nil {
		r.Progress(phase)
	}
}

type Change struct {
	Path   string
	Action string
	Effect string
}

type Plan struct {
	Warning                  string
	Status                   string
	Release                  release.Selection
	Destination              string
	Preserve, Backups        []string
	Changes                  []Change
	ReviewRequired           bool
	FirstUpdate              bool
	Token                    string
	DownloadBytes, CopyBytes int64
}

// Run keeps preview state separate from the durable transaction. An approval
// refers to file evidence, never to a user-supplied staging path.
func (p *Engine) Run(ctx context.Context, display io.Writer, request Request) (Plan, error) {
	plan := Plan{Destination: p.policy.Runtime, Preserve: slices.Clone(p.policy.Preserve), Backups: slices.Clone(p.policy.Saves)}
	switch request.Mode {
	case Preview, Estimate:
		isolated := *p.transaction
		isolated.preview = true
		copyEngine := *p
		copyEngine.transaction = &isolated
		p = &copyEngine
	case Install:
	default:
		return plan, errors.New("invalid update operation")
	}
	err := p.run(ctx, display, request, &plan)
	return plan, err
}

func (p *Engine) compare(plan *Plan, next map[string]string, checkSpace bool) error {
	live, err := p.packageHashes(p.runtime())
	if err != nil {
		return err
	}
	var receipt Receipt
	if saved := p.Instance.Installed; saved != nil && saved.Adapter == p.Adapter.ID {
		receipt = *saved
	}
	plan.FirstUpdate = receipt.Files == nil && len(live) > 0
	plan.ReviewRequired = plan.FirstUpdate
	names := map[string]bool{}
	for _, tree := range []map[string]string{live, next, receipt.Files} {
		for name := range tree {
			if !p.preserved(name) {
				names[name] = true
			}
		}
	}
	for name := range names {
		before, after, old := live[name], next[name], receipt.Files[name]
		action := ""
		switch {
		case before == after:
			continue
		case before == "" && old == "":
			action = "add"
		case before == "":
			action = "missing"
		case old == "":
			action = "untracked"
		case old != before:
			action = "modified"
		case after == "":
			action = "remove"
		default:
			action = "replace"
		}
		if action == "missing" || action == "untracked" || action == "modified" {
			plan.ReviewRequired = true
		}
		effect := "replace"
		if before == "" {
			effect = "add"
		} else if after == "" {
			effect = "remove"
		}
		plan.Changes = append(plan.Changes, Change{Path: name, Action: action, Effect: effect})
	}
	slices.SortFunc(plan.Changes, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	if checkSpace {
		if err = p.checkSpace(plan); err != nil {
			return err
		}
	}
	evidence := []any{p.root, p.Instance, p.Adapter, plan.Release, live, next, receipt.Files, plan.Changes}
	data, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	plan.Token = fmt.Sprintf("%x", sha256.Sum256(data))
	return nil
}

func (p *Engine) checkSpace(plan *Plan) error {
	for _, group := range []struct {
		root  string
		paths []string
	}{{p.root, p.policy.Saves}, {p.runtime(), p.policy.Preserve}} {
		for _, name := range group.paths {
			path, err := files.Join(group.root, name)
			if err != nil {
				return err
			}
			if !files.Exists(path) {
				continue
			}
			size, err := files.Size(path)
			if err != nil {
				return err
			}
			plan.CopyBytes += size
			if group.root == p.root && plan.CopyBytes > 2<<30 {
				return errors.New("save snapshot exceeds 2 GiB")
			}
		}
	}
	return requireFree(p.work, plan.CopyBytes)
}

func requireFree(folder string, needed int64) error {
	path, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return err
	}
	var free uint64
	if err = windows.GetDiskFreeSpaceEx(path, &free, nil, nil); err != nil {
		return err
	}
	if needed < 0 || uint64(needed) > free {
		return fmt.Errorf("not enough space in %s. Need %.1f MiB, %.1f MiB free", folder, float64(needed)/(1<<20), float64(free)/(1<<20))
	}
	return nil
}

func (p *Engine) checkConfig() error {
	if p.manifest == "" {
		return nil
	}
	fresh, err := config.Load(p.manifest)
	if err != nil {
		return err
	}
	original, err := json.Marshal([]any{p.Instance, p.Adapter})
	if err != nil {
		return err
	}
	current, err := json.Marshal([]any{fresh.Instance, fresh.Adapter})
	if err != nil {
		return err
	}
	if string(current) != string(original) {
		return errors.New("configuration changed, review again")
	}
	return nil
}
