package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
)

func TestReceiptRepairsRuntimeAndKeepsSettings(t *testing.T) {
	t.Parallel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	archive := archiveBytes(t, map[string][]byte{
		"emu.exe":             binary,
		"dependency.dll":      []byte("verified dependency"),
		"optional.dll":        []byte("verified optional file"),
		"config/settings.ini": []byte("upstream defaults"),
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "app.zip", time.Time{}, bytes.NewReader(archive))
	}))
	defer server.Close()
	selected := release.Selection{
		Tag: "v1.0.0",
		Asset: release.Asset{
			Name: "app.zip", URL: server.URL + "/app.zip", Size: int64(len(archive)),
			Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(archive)),
		},
	}
	for _, kind := range []string{"artifact-sha256", "windows-file-version"} {
		for _, damage := range []string{"missing-dll", "modified-dll", "optional-dll", "missing-executable", "missing-evidence"} {
			t.Run(kind+"/"+damage, func(t *testing.T) {
				u, _ := fixture(t)
				u.logWriter = io.Discard
				adapter := config.Adapter{ID: "fixture", RequiredPackage: []string{"emu.exe", "dependency.dll"}}
				adapter.Version.Kind = kind
				u.policy.RequiredPackage = adapter.RequiredPackage
				project := Engine{
					transaction: u, Adapter: adapter,
					Instance:          config.Instance{Channel: "stable", Runtime: u.policy.Runtime, KeepPrevious: true},
					provider:          &fixedProvider{selection: selected},
					executableVersion: func(string) (string, error) { return "1.0.0", nil },
				}
				err := project.Update(context.Background(), io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				put(t, filepath.Join(u.runtime(), "config/settings.ini"), "operator settings")
				before := u.state
				err = project.Update(context.Background(), io.Discard)
				if err != nil || u.state != before {
					t.Fatalf("settings invalidated receipt: %v", err)
				}
				switch damage {
				case "missing-dll":
					err = os.Remove(filepath.Join(u.runtime(), "dependency.dll"))
				case "modified-dll":
					put(t, filepath.Join(u.runtime(), "dependency.dll"), "damaged")
				case "optional-dll":
					put(t, filepath.Join(u.runtime(), "optional.dll"), "damaged")
				case "missing-executable":
					err = os.Remove(filepath.Join(u.runtime(), "emu.exe"))
				case "missing-evidence":
					hash, hashErr := files.Digest(filepath.Join(u.runtime(), "emu.exe"))
					if hashErr != nil {
						t.Fatal(hashErr)
					}
					err = project.writeReceipt(selected, hash, nil)
				}
				if err != nil {
					t.Fatal(err)
				}
				err = project.Update(context.Background(), io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				if read(t, filepath.Join(u.runtime(), "dependency.dll")) != "verified dependency" || read(t, filepath.Join(u.runtime(), "optional.dll")) != "verified optional file" {
					t.Fatal("damaged dependencies were not repaired")
				}
				if read(t, filepath.Join(u.runtime(), "config/settings.ini")) != "operator settings" {
					t.Fatal("repair replaced preserved settings")
				}
				if damage == "missing-evidence" && u.state != before {
					t.Fatal("rebuilding missing evidence consumed existing rollback")
				}
				after := u.state
				err = project.Update(context.Background(), io.Discard)
				if err != nil || u.state != after {
					t.Fatalf("repaired runtime was replaced again: %v", err)
				}
			})
		}
	}
}
