package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func GuardProcesses(roots ...string) error {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		exe, err := os.Readlink(filepath.Join("/proc", entry.Name(), "exe"))
		if os.IsNotExist(err) || os.IsPermission(err) {
			continue
		}
		if err != nil {
			return err
		}
		for _, root := range roots {
			if root != "" && strings.HasPrefix(exe, filepath.Clean(root)+"/") {
				return fmt.Errorf("close application before updating: %s", exe)
			}
		}
	}
	return nil
}

func FileVersion(string) (string, error) {
	return "", errors.New("Windows version resources are unavailable on Linux")
}
func OSVersion() string { return "linux" }
