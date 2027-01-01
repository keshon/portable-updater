package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
	"github.com/keshon/portable-updater/internal/release"
	"golang.org/x/sys/windows"
)

const ReaderVersion = 4

type Receipt struct {
	Adapter        string            `json:"adapter"`
	Tag            string            `json:"tag"`
	Asset          release.Asset     `json:"asset"`
	Companions     []release.Asset   `json:"companions,omitempty"`
	ExecutableHash string            `json:"executable_hash"`
	Files          map[string]string `json:"files"`
	InstalledAt    string            `json:"installed_at"`
}

type Backup struct {
	Removing bool     `json:"removing,omitempty"`
	Path     string   `json:"path"`
	Identity string   `json:"identity"`
	Receipt  *Receipt `json:"receipt,omitempty"`
}

// Change records both directory identities before the first rename. Recovery
// can distinguish all three layouts without guessing which version is live.
type Change struct {
	Runtime   string  `json:"runtime"`
	From      Backup  `json:"from"`
	To        Backup  `json:"to"`
	Rollback  bool    `json:"rollback,omitempty"`
	Committed bool    `json:"committed,omitempty"`
	Discard   *Backup `json:"discard,omitempty"`
}

func (c *Config) Portable() Instance {
	instance := c.Instance
	rules := c.Adapter
	rules.JSONSchema = ""
	instance.JSONSchema = ""
	instance.Schema = ReaderVersion
	instance.MinReader = ReaderVersion
	instance.Rules = &rules
	instance.Installed, instance.Previous, instance.Pending = nil, nil, nil
	return instance
}

func checkOldSwap(root string) error {
	for _, rel := range []string{".updater/state/update-state.json", "util/portable-update/state/update-state.json"} {
		path := filepath.Join(root, rel)
		var state struct{ Phase string }
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &state); err != nil {
			return fmt.Errorf("check old update journal %s: %w", path, err)
		}
		switch state.Phase {
		case "old_moved", "swapping", "rolling_back":
			return fmt.Errorf("finish recovery with the original updater first: %s", path)
		}
	}
	return nil
}

func (i Instance) Recovering() bool {
	return i.Pending != nil || i.Previous != nil && i.Previous.Removing
}

func SaveSettings(path string, instance Instance, original *Config) error {
	unlock, err := platform.LockUpdater(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer unlock()
	instance.Installed, instance.Previous, instance.Pending = nil, nil, nil
	if original != nil {
		old := original.Instance
		if old.Recovering() {
			return errors.New("finish the interrupted update before editing settings")
		}
		same := instance.Runtime == old.Runtime && instance.Rules != nil && instance.Rules.Executable == original.Adapter.Executable
		if old.Previous != nil && !same {
			return errors.New("restore or remove the previous version before changing the application folder or executable")
		}
		if same {
			instance.Previous = old.Previous
			if reflect.DeepEqual(instance.Rules, old.Rules) && instance.Subtree == old.Subtree {
				instance.Installed = old.Installed
			}
		}
	}
	return Replace(path, instance, original)
}

// Replace requires the installation lock. Both settings and generated evidence
// cross the same atomic boundary.
func Replace(path string, next Instance, original *Config) (result error) {
	if _, err := resolve(path, next); err != nil {
		return err
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "updater.write-*")
	if err != nil {
		return err
	}
	defer func() {
		if result != nil {
			if cleanup := os.Remove(f.Name()); cleanup != nil && !os.IsNotExist(cleanup) {
				result = errors.Join(result, cleanup)
			}
		}
	}()
	_, err = f.Write(append(data, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}

	var flags uint32 = windows.MOVEFILE_WRITE_THROUGH
	if original != nil {
		current, err := Load(path)
		if err != nil {
			return err
		}
		before, err := json.Marshal(original.Instance)
		if err != nil {
			return err
		}
		disk, err := json.Marshal(current.Instance)
		if err != nil {
			return err
		}
		if !bytes.Equal(before, disk) {
			return errors.New("settings changed on disk, reopen the updater")
		}
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	} else if files.Exists(path) {
		return errors.New("updater.json already exists, reopen the updater")
	}
	from, err := windows.UTF16PtrFromString(f.Name())
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, flags)
}
