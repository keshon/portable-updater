package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPortableExamples(t *testing.T) {
	paths, err := filepath.Glob("../../examples/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatal(err)
	}
	for _, example := range paths {
		t.Run(filepath.Base(example), func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "updater.json")
			var draft Instance
			if err := decodeFile(example, &draft); err != nil {
				t.Fatal(err)
			}
			if draft.Rules != nil && draft.Rules.Platform == "linux" {
				t.Skip("Linux template")
			}
			if err := SaveSettings(path, draft, nil); err != nil {
				t.Fatal(err)
			}
			original, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			draft.Name = "renamed"
			if err = SaveSettings(path, draft, original); err != nil {
				t.Fatal(err)
			}
			if err = SaveSettings(path, draft, original); err == nil {
				t.Fatal("stale settings accepted")
			}
			current, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			name, err := windows.UTF16PtrFromString(path)
			if err != nil {
				t.Fatal(err)
			}
			h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			draft.Name = "blocked"
			err = SaveSettings(path, draft, current)
			windows.CloseHandle(h)
			if err == nil {
				t.Fatal("locked file replaced")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("failed commit damaged settings")
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 {
				t.Fatalf("residue %v %v", entries, err)
			}
		})
	}
}
