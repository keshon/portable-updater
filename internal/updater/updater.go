package updater

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
)

type Engine struct {
	*transaction
	Instance          config.Instance
	Adapter           config.Adapter
	provider          release.ReleaseProvider
	executableVersion func(string) (string, error)
	unpack            func(context.Context, string, string, string, []string, io.Writer) error
}

// New reads transaction state. The caller must hold the container lock until
// all engine operations finish; Engine is not safe for concurrent use.
func New(c *config.Config) (*Engine, error) {
	instance, adapter := c.Instance, c.Adapter
	u := &transaction{
		root: c.Root,
		home: c.Home,
		work: c.Work,
		policy: installPolicy{
			Name:            instance.Name,
			Runtime:         instance.Runtime,
			Executable:      adapter.Executable,
			Preserve:        adapter.Preserve,
			Saves:           instance.Saves,
			RequiredState:   adapter.RequiredState,
			RequiredPackage: adapter.RequiredPackage,
		},
	}
	body, err := os.ReadFile(u.journalPath())
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil {
		err = json.Unmarshal(body, &u.state)
		if err != nil {
			return nil, err
		}
	}

	for _, path := range []string{u.state.Stage, u.state.Previous, u.state.Snapshot} {
		if path == "" {
			continue
		}
		_, err = files.Join(c.Root, path)
		if err != nil {
			return nil, err
		}
	}
	if u.state.Previous != "" && !strings.HasPrefix(filepath.ToSlash(u.state.Previous), u.runtimeCopy("previous", "")) {
		return nil, errors.New("journal previous runtime does not match this container")
	}
	stage := filepath.ToSlash(u.state.Stage)
	candidate := strings.HasPrefix(stage, u.runtimeCopy("next", ""))
	rejected := strings.HasPrefix(stage, u.runtimeCopy("rejected", ""))
	if stage != "" && !candidate && !rejected {
		return nil, errors.New("journal candidate does not match this runtime")
	}

	return &Engine{transaction: u, Instance: instance, Adapter: adapter}, nil
}

func (e *Engine) SetOutput(out io.Writer) { e.logWriter = out }
