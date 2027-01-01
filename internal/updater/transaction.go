package updater

import (
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

type installPolicy struct {
	Name            string
	Subtree         string
	Runtime         string
	Executable      string
	Preserve        []string
	Saves           []string
	RequiredState   []string
	RequiredPackage []string
}

type journal struct{ Phase, Stage, Previous, Snapshot string }

type transaction struct {
	root, work string
	policy     installPolicy
	state      journal
	preview    bool
	logWriter  io.Writer

	renamePath func(string, string) error
}

func (u *transaction) rename(from, to string) error {
	if u.renamePath != nil {
		return u.renamePath(from, to)
	}
	src, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(src, dst, windows.MOVEFILE_WRITE_THROUGH)
}

func (u *transaction) runtime() string {
	return filepath.Join(u.root, filepath.FromSlash(u.policy.Runtime))
}

func (u *transaction) output() io.Writer {
	if u.logWriter != nil {
		return u.logWriter
	}
	return os.Stdout
}

// Sibling paths let Windows rename the trees without copying their contents.
func (u *transaction) runtimeCopy(kind, id string) string { return "updater." + kind + "-" + id }
