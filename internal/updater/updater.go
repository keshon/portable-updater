package updater

import (
	"context"
	"io"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/platform"
	"github.com/keshon/portable-updater/internal/release"
)

type Engine struct {
	*transaction
	manifest          string
	Instance          config.Instance
	Adapter           config.Adapter
	provider          release.ReleaseProvider
	executableVersion func(string) (string, error)
	unpack            func(context.Context, string, string, string, []string, io.Writer) error
}

// Open locks the installation before reconciling its saved state. The caller must
// defer release until all operations finish. Use the engine sequentially.
func Open(c *config.Config) (*Engine, func(), error) {
	releaseLock, err := platform.LockUpdater(c.Root)
	if err != nil {
		return nil, nil, err
	}
	engine, err := loadEngine(c)
	if err == nil {
		err = engine.checkConfig()
	}
	if err == nil && engine.PendingRecovery() {
		err = engine.resume()
	}
	if err == nil {
		err = engine.cleanInterruptedWork()
	}
	if err != nil {
		releaseLock()
		return nil, nil, err
	}
	return engine, releaseLock, nil
}

func loadEngine(c *config.Config) (*Engine, error) {
	instance, adapter := c.Instance, c.Adapter
	u := &transaction{
		root: c.Root,
		work: c.Root,
		policy: installPolicy{
			Name:            instance.Name,
			Subtree:         instance.Subtree,
			Runtime:         instance.Runtime,
			Executable:      adapter.Executable,
			Preserve:        adapter.Preserve,
			Saves:           instance.Saves,
			RequiredState:   adapter.RequiredState,
			RequiredPackage: adapter.RequiredPackage,
		},
	}
	p := &Engine{manifest: c.Manifest, transaction: u, Instance: instance, Adapter: adapter}
	p.refreshState()
	return p, nil
}

func (e *Engine) SetOutput(out io.Writer) { e.logWriter = out }

// PendingRecovery prevents configuration edits during an interrupted swap.
func (e *Engine) PendingRecovery() bool {
	return e.Instance.Recovering()
}

func (e *Engine) CanRestore() bool {
	if !e.PendingRecovery() && e.Instance.Previous != nil {
		_, err := e.checked(*e.Instance.Previous, "previous")
		return err == nil
	}
	return false
}

// InstallationStatus reads the last receipt and rollback availability without changing the installation.
func InstallationStatus(c *config.Config) (string, bool, error) {
	e, err := loadEngine(c)
	if err != nil {
		return "", false, err
	}
	if e.PendingRecovery() {
		return "Recovery pending", false, nil
	}
	if c.Instance.Installed == nil {
		return "Version unknown", e.CanRestore(), nil
	}
	return c.Instance.Installed.Tag, e.CanRestore(), nil
}
