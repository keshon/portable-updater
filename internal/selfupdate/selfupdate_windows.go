package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/platform"
	"golang.org/x/sys/windows"
)

const Binary = "updater.exe"

func restartMenu(exe, manifest string) func() error { return nil }

func handoff(ctx context.Context, stage, candidate, target, before, after, manifest string) (bool, error) {
	home := filepath.Dir(target)
	var err error
	helper := filepath.Join(stage, "updater.exe")
	if err = os.Rename(candidate, helper); err != nil {
		return false, err
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.Name() != "updater.exe" {
			if err = os.RemoveAll(filepath.Join(stage, entry.Name())); err != nil {
				return false, err
			}
		}
	}
	command := exec.Command(helper, "--internal-self-update", before+"|"+after)
	if manifest != "" {
		command.Args = append(command.Args, "--menu", manifest)
		command.Stdin = os.Stdin
	}
	command.Dir = home
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr

	if err = ctx.Err(); err != nil {
		return false, err
	}
	if err = command.Start(); err != nil {
		return false, err
	}
	return true, command.Process.Release()
}

// The verified new executable runs from a private sibling directory. Moving
// its own image leaves no running helper to delete after the handoff.
func Apply(proof string, out io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	root := filepath.Dir(dir)
	if filepath.Base(exe) != "updater.exe" || !strings.HasPrefix(filepath.Base(dir), "updater.self-") {
		return errors.New("invalid self-update location")
	}
	target, err := files.Join(root, "updater.exe")
	if err != nil {
		return err
	}
	before, after, ok := strings.Cut(proof, "|")
	if !ok {
		return errors.New("invalid update evidence")
	}
	deadline := time.Now().Add(15 * time.Second)
	var unlock func()
	for {
		unlock, err = platform.LockUpdater(root)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer unlock()
	if err = replaceBinary(exe, target, before, after, deadline); err != nil {
		return fmt.Errorf("self-update stopped. Check %s: %w", dir, err)
	}
	if err = os.Remove(dir); err != nil {
		return err
	}
	fmt.Fprintln(out, "Portable Updater updated.")
	return nil
}

func replaceBinary(exe, target, before, after string, deadline time.Time) error {
	src, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	for {
		for path, want := range map[string]string{exe: after, target: before} {
			got, err := files.Digest(path)
			if err != nil {
				return err
			}
			if got != want {
				return fmt.Errorf("file changed: %s", path)
			}
		}
		err = windows.MoveFileEx(src, dst, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Windows holds the running image open until process exit.
func checkRunningCopy(string) error { return nil }
