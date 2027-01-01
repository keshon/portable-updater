package files

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
)

var sharedObject = regexp.MustCompile("^[A-Za-z0-9_+.-]+[.]so([.][0-9]+)*$")

func libraryLink(path, target string) bool {
	return runtime.GOOS == "linux" && sharedObject.MatchString(filepath.Base(path)) && sharedObject.MatchString(target)
}

// Only sibling filenames are accepted at every hop. Never follow a directory link.
func libraryTarget(path string) (string, error) {
	current := path
	var first string
	for hop := 0; hop < 16; hop++ {
		target, err := os.Readlink(current)
		if err != nil {
			return "", err
		}
		if !libraryLink(current, target) {
			return "", fmt.Errorf("unsafe library link: %s", current)
		}
		if hop == 0 {
			first = target
		}
		current = filepath.Join(filepath.Dir(current), target)
		info, err := os.Lstat(current)
		if err != nil {
			return "", err
		}
		if info.Mode().IsRegular() {
			return first, nil
		}
		if info.Mode()&os.ModeSymlink == 0 {
			break
		}
	}
	return "", fmt.Errorf("library link does not resolve to a regular file: %s", path)
}

// RuntimeDigest records the link itself. Its target has a separate receipt entry.
func RuntimeDigest(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := libraryTarget(path)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("symlink:%x", sha256.Sum256([]byte(target))), nil
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular runtime file: %s", path)
	}
	return Digest(path)
}
