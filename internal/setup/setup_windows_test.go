package setup

import (
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "duckstation/duckstation-qt-x64-ReleaseLTCG.exe"), data)
	for _, rel := range []string{"portable.txt", "settings.ini", "playtime.dat", "Qt6Core.dll", "Qt6Gui.dll", "Qt6Widgets.dll"} {
		put(t, filepath.Join(root, "duckstation", rel), []byte("keep "+rel))
	}
	for _, rel := range []string{"QtPlugins", "resources", "translations"} {
		if err := os.Mkdir(filepath.Join(root, "duckstation", rel), 0755); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(root, "data/memcards/save.mcd"), []byte("my save"))
	put(t, filepath.Join(root, "launch-game.cmd"), []byte("existing launcher"))
	return root, exe
}
func put(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
}
