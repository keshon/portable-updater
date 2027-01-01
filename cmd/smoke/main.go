// Command smoke verifies an extracted release using a disposable runtime.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	bundle "github.com/keshon/portable-updater"
	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/selfupdate"
)

func main() {
	archive := flag.String("archive", "", "release ZIP to extract and verify")
	version := flag.String("version", "", "expected updater version")
	flag.Parse()
	err := smoke(*archive, *version)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Extracted release smoke check passed.")
}

func smoke(archive, version string) (result error) {
	workspace, err := os.MkdirTemp("", "portable updater smoke ")
	if err != nil {
		return err
	}
	defer func() {
		// workspace comes directly from MkdirTemp and contains only this check's fixtures.
		deadline := time.Now().Add(3 * time.Second)
		for {
			cleanupErr := os.RemoveAll(workspace)
			if cleanupErr == nil {
				return
			}
			if time.Now().After(deadline) {
				result = errors.Join(result, cleanupErr)
				return
			}
			// Windows may briefly retain an exited image mapping after Wait returns.
			time.Sleep(50 * time.Millisecond)
		}
	}()
	packageDir := filepath.Join(workspace, "extracted release")
	err = files.Extract(archive, packageDir)
	if err != nil {
		return err
	}
	executable := filepath.Join(packageDir, selfupdate.Binary)
	err = invoke(executable, []string{"--version"}, "", "Portable Updater "+version, false)
	if err != nil {
		return err
	}
	err = invoke(executable, []string{"--help"}, "", "Usage", true)
	if err != nil {
		return err
	}

	container := filepath.Join(workspace, "application with spaces")
	err = runtimeFixture(container)
	if err != nil {
		return err
	}
	before, err := treeHashes(container)
	if err != nil {
		return err
	}
	installed := filepath.Join(container, selfupdate.Binary)
	if err = files.CopyFile(executable, installed); err != nil {
		return err
	}
	path := filepath.Join(container, "updater.json")
	body, err := bundle.Files.ReadFile(example())
	if err != nil {
		return err
	}
	var draft config.Instance
	if err = json.Unmarshal(body, &draft); err != nil {
		return err
	}
	if err = config.SaveSettings(path, draft, nil); err != nil {
		return err
	}
	if err = invoke(installed, []string{"--non-interactive", "--rollback"}, "", "no previous version", true); err != nil {
		return err
	}
	after, err := treeHashes(container)
	if err != nil {
		return err
	}
	if len(after) != len(before)+2 {
		return fmt.Errorf("unexpected files: %v", after)
	}
	if _, err = config.Load(path); err != nil {
		return err
	}
	entries, err := os.ReadDir(container)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		switch entry.Name() {
		case "updater.json", selfupdate.Binary, "launch.cmd", "llama", "data":
		default:
			return fmt.Errorf("unexpected entry %s", entry.Name())
		}
	}
	return checkHashes(before, after)
}

func invoke(executable string, args []string, input, expected string, allowFailure bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, args...)
	command.Dir = filepath.Dir(executable)
	command.Stdin = strings.NewReader(input)
	output, err := command.CombinedOutput()
	if err != nil && !allowFailure {
		return fmt.Errorf("%s %v: %w\n%s", executable, args, err, output)
	}
	if !strings.Contains(string(output), expected) {
		return fmt.Errorf("%v: expected %q, got %s", args, expected, output)
	}
	return nil
}

func example() string {
	if selfupdate.Binary == "updater" {
		return "examples/llamacpp-linux.json"
	}
	return "examples/llamacpp.json"
}

func runtimeFixture(root string) error {
	body, err := bundle.Files.ReadFile(example())
	if err != nil {
		return err
	}
	var draft config.Instance
	err = json.Unmarshal(body, &draft)
	adapter := draft.Rules
	if err != nil {
		return err
	}
	for _, rel := range append(adapter.RequiredPackage, adapter.RequiredState...) {
		path := filepath.Join(root, "llama", filepath.FromSlash(rel))
		err = os.MkdirAll(filepath.Dir(path), 0755)
		if err != nil {
			return err
		}
		err = os.WriteFile(path, []byte("synthetic runtime fixture"), 0644)
		if err != nil {
			return err
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	// The smoke executable is a native executable; fixture libraries are never executed.
	err = os.Remove(filepath.Join(root, "llama", adapter.Executable))
	if err != nil {
		return err
	}
	err = files.CopyFile(executable, filepath.Join(root, "llama", adapter.Executable))
	if err != nil {
		return err
	}
	err = os.MkdirAll(filepath.Join(root, "data"), 0755)
	if err != nil {
		return err
	}
	err = os.WriteFile(filepath.Join(root, "data", "settings.json"), []byte(`{"operator":"settings"}`), 0644)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "launch.cmd"), []byte("existing application launcher"), 0644)
}

func treeHashes(root string) (map[string]string, error) {
	hashes := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		hashes[rel], err = files.Digest(path)
		return err
	})
	return hashes, err
}

func checkHashes(before, after map[string]string) error {
	for path, hash := range before {
		if after[path] != hash {
			return fmt.Errorf("setup changed existing file %s", path)
		}
	}
	return nil
}
