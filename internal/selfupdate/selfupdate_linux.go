package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
	"golang.org/x/sys/unix"
)

const Binary = "updater"

func Apply(string, io.Writer) error { return errors.New("the self-update helper is Windows-only") }

// Bubble Tea must restore the terminal before replacing this process.
func restartMenu(exe, manifest string) func() error {
	return func() error { return unix.Exec(exe, []string{exe, "--menu", "--manifest", manifest}, os.Environ()) }
}

func handoff(ctx context.Context, stage, candidate, target, before, after, manifest string) (bool, error) {
	f, err := os.Open(candidate)
	if err != nil {
		return false, err
	}
	if err = errors.Join(f.Sync(), f.Close()); err != nil {
		return false, err
	}
	if err = ctx.Err(); err != nil {
		return false, err
	}
	return false, replaceBinary(candidate, target, before, after, time.Time{})
}

func replaceBinary(exe, target, before, after string, _ time.Time) error {
	for path, want := range map[string]string{exe: after, target: before} {
		got, err := files.Digest(path)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("file changed: %s", path)
		}
	}
	return platform.Move(exe, target, true)
}

func checkRunningCopy(executable string) error {
	running, err := os.Stat("/proc/self/exe")
	if err != nil {
		return err
	}
	target, err := os.Stat(executable)
	if err != nil {
		return err
	}
	if !os.SameFile(running, target) {
		return errors.New("this updater has already been replaced. Restart it before updating")
	}
	return nil
}
