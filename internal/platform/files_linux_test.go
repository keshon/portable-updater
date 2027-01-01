package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPublishSettings(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "updater.json")
	src := filepath.Join(root, "incoming")
	for path, value := range map[string]string{dest: "original", src: "new"} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Move(src, dest, false); !os.IsExist(err) {
		t.Fatalf("expected destination conflict: %v", err)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "original" {
		t.Fatal("overwritten settings", err)
	}
	if err := Move(src, dest, true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "new" {
		t.Fatal("replacement failed", err)
	}
}
