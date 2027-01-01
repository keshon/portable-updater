package updater

import (
	"archive/zip"
	"bytes"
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
	"github.com/keshon/portable-updater/internal/release"
)

func TestLinuxArchiveLifecycle(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	path := filepath.Join(root, "updater.json")
	exe := filepath.Join(root, "app", "tool")
	put(t, exe, "old")
	put(t, filepath.Join(root, "app", "Config"), "personal")
	rules := config.Adapter{Schema: 1, ID: "linux-test", Platform: "linux", Architecture: "amd64", Executable: "tool", RequiredPackage: []string{"tool"}, Preserve: []string{"Config"}, Source: release.Source{Provider: "github", Repository: "local/tool", AssetPattern: "^tool[.]zip$", Checksum: "required"}}
	rules.Version.Kind = "artifact-sha256"
	draft := config.Instance{Schema: config.ReaderVersion, MinReader: config.ReaderVersion, Name: "Tool", Runtime: "app", Channel: "stable", Rules: &rules, KeepPrevious: true}
	if err := config.SaveSettings(path, draft, nil); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p, unlock, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, other, err := Open(c); err == nil {
		other()
		t.Fatal("second lock acquired")
	}

	binary, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	var payload bytes.Buffer
	z := zip.NewWriter(&payload)
	for name, data := range map[string][]byte{"tool": binary, "config": []byte("default")} {
		h := &zip.FileHeader{Name: name}
		h.SetMode(0755)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "tool.zip", time.Time{}, bytes.NewReader(payload.Bytes()))
	}))
	defer server.Close()
	asset := release.Asset{Name: "tool.zip", URL: server.URL + "/tool.zip", Size: int64(payload.Len()), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(payload.Bytes()))}
	p.provider = &fixedProvider{selection: release.Selection{Tag: "v1", Asset: asset}}
	run := func(req Request) Plan {
		t.Helper()
		plan, err := p.Run(t.Context(), io.Discard, req)
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	preview := run(Request{Mode: Preview})
	if !preview.ReviewRequired || preview.Token == "" || read(t, exe) != "old" {
		t.Fatal("invalid preview")
	}
	run(Request{Mode: Install, Approval: preview.Token})
	info, err := os.Stat(exe)
	if err != nil || info.Mode()&0100 == 0 {
		t.Fatal("missing executable mode", err)
	}
	if read(t, filepath.Join(root, "app", "Config")) != "personal" || read(t, filepath.Join(root, "app", "config")) != "default" {
		t.Fatal("case-sensitive preservation failed")
	}
	if run(Request{Mode: Install}).Status != "current" {
		t.Fatal("unexpected repeat update")
	}
	if err = p.Restore(io.Discard); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != "old" {
		t.Fatal("wrong rollback")
	}
}
