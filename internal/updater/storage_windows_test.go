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
	"sync/atomic"
	"testing"
	"time"

	"github.com/keshon/portable-updater/internal/config"
	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
	"golang.org/x/sys/windows"
)

func TestKoboldStorage(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.ServeContent(w, r, "kobold.exe", time.Time{}, bytes.NewReader(payload))
	}))
	defer server.Close()
	for _, scenario := range []string{"adopt", "preview", "failure", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			u, _ := fixture(t)
			temp := t.TempDir()
			t.Setenv("TEMP", temp)
			t.Setenv("TMP", temp)
			u.logWriter = io.Discard
			if err := os.WriteFile(filepath.Join(u.runtime(), "emu.exe"), payload, 0644); err != nil {
				t.Fatal(err)
			}
			provider := &fixedProvider{selection: release.Selection{Tag: "v1", Asset: release.Asset{Name: "kobold.exe", URL: server.URL + "/kobold.exe", Size: int64(len(payload)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(payload))}}}
			adapter := config.Adapter{ID: "koboldcpp", Package: "executable-unpack", Unpack: &config.Unpack{}, RequiredPackage: []string{"emu.exe"}}
			adapter.Version.Kind = "artifact-sha256"
			p := Engine{transaction: u, provider: provider, Adapter: adapter, Instance: config.Instance{Channel: "stable", Schema: config.ReaderVersion, Runtime: u.policy.Runtime, KeepPrevious: true}}
			p.unpack = func(_ context.Context, _, dest, tmp string, _ []string, _ io.Writer) error {
				if err := os.Mkdir(dest, 0755); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(dest, "emu.exe"), payload, 0644); err != nil {
					return err
				}
				if scenario == "failure" {
					return fmt.Errorf("injected unpack failure")
				}
				return nil
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			before, err := files.Size(u.root)
			if err != nil {
				t.Fatal(err)
			}
			requests.Store(0)
			req := Request{Mode: Install, AllowUnpack: true, Progress: func(phase Phase) {
				if phase == Comparing {
					n, err := files.Size(u.work)
					if err != nil {
						t.Fatal(err)
					}
					n -= before
					if n >= int64(2*len(payload)) {
						t.Fatal("duplicate unpacked tree")
					}
					t.Logf("payload=%d comparing=%d", len(payload), n)
					if scenario == "cancel" {
						cancel()
					}
				}
			}}
			if scenario == "preview" {
				req.Mode = Preview
			}
			plan, err := p.Run(ctx, io.Discard, req)
			if scenario == "failure" || scenario == "cancel" {
				if err == nil {
					t.Fatal("expected interruption")
				}
			} else if err != nil || plan.Status != "current" {
				t.Fatalf("%s: %v", plan.Status, err)
			}
			n, err := files.Size(u.work)
			if err != nil {
				t.Fatal(err)
			}
			n -= before
			if n != 0 {
				t.Errorf("work retained %d bytes", n)
			}
			assertNoScratch(t, u.work)
			assertNoScratch(t, temp)
			t.Logf("remaining=%d metadata=%d payload requests=%d", n, provider.calls, requests.Load())
			if scenario == "adopt" {
				before := requests.Load()
				plan, err = p.Run(ctx, io.Discard, req)
				if err != nil || plan.Status != "current" || requests.Load() != before {
					t.Fatalf("repeat check: %s %v", plan.Status, err)
				}
			}
		})
	}
}

func assertNoScratch(t *testing.T, work string) {
	t.Helper()
	for _, pattern := range []string{"updater.tmp-*", "*.next-*", "unpacked-*", "executable-unpack-*", "cache"} {
		found, err := filepath.Glob(filepath.Join(work, pattern))
		if err != nil || len(found) > 0 {
			t.Fatalf("scratch remained: %v %v", found, err)
		}
	}
}

func TestScratchOwnership(t *testing.T) {
	parent := t.TempDir()
	a, err := newScratch(parent, "test")
	if err != nil {
		t.Fatal(err)
	}
	b, err := newScratch(parent, "test")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(b.path, "neighbor"), "keep")
	if err = os.Rename(a.path, a.path+".moved"); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(a.path, "foreign"), "keep")
	if a.close(false) == nil {
		t.Fatal("accepted replacement")
	}
	if read(t, filepath.Join(a.path, "foreign")) != "keep" || read(t, filepath.Join(b.path, "neighbor")) != "keep" {
		t.Fatal("unrelated directory changed")
	}
	src := filepath.Join(b.path, "runtime")
	put(t, filepath.Join(src, "emu.exe"), "pending")
	stage := filepath.Join(parent, "emu.next-test")
	if err = b.promote(src, stage); err != nil {
		t.Fatal(err)
	}
	if err = b.close(true); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(stage, "emu.exe")) != "pending" {
		t.Fatal("lost recovery candidate")
	}
}

func TestPCSX2Storage(t *testing.T) {
	u, _ := fixture(t)
	u.logWriter = io.Discard
	u.work = u.root
	put(t, filepath.Join(u.root, "start.cmd"), "emulator/emu.exe")
	put(t, filepath.Join(u.root, "data/cards/card.ps2"), "card")
	protected := map[string]string{}
	for _, rel := range []string{"start.cmd", "data/cards/card.ps2", "data/saves/progress", "emulator/config/settings.ini", "emulator/portable.ini", "emulator/emu.exe"} {
		hash, err := files.Digest(filepath.Join(u.root, rel))
		if err != nil {
			t.Fatal(err)
		}
		protected[rel] = hash
	}
	data := archiveBytes(t, map[string][]byte{"bin/emu.exe": []byte("new"), "bin/plugin.dll": []byte("plugin")})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "pcsx2.zip", time.Time{}, bytes.NewReader(data))
	}))
	defer server.Close()
	provider := &fixedProvider{selection: release.Selection{Tag: "v2.0.0", Asset: release.Asset{Name: "pcsx2.zip", URL: server.URL + "/pcsx2.zip", Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}}}
	p := Engine{transaction: u, provider: provider, Instance: config.Instance{Channel: "stable", Schema: config.ReaderVersion, Runtime: u.policy.Runtime, KeepPrevious: true}, Adapter: config.Adapter{ID: "pcsx2"}, executableVersion: func(path string) (string, error) {
		if read(t, path) == "old" {
			return "1.0.0", nil
		}
		return "2.0.0", nil
	}}
	preview, err := p.Run(t.Context(), io.Discard, Request{Mode: Preview})
	if err != nil || preview.Token == "" {
		t.Fatalf("preview %v: %v", preview, err)
	}
	for _, step := range []string{"preview", "install", "rollback"} {
		switch step {
		case "install":
			_, err = p.Run(t.Context(), io.Discard, Request{Mode: Install, Approval: preview.Token})
		case "rollback":
			err = p.Restore(io.Discard)
		}
		if err != nil {
			t.Fatal(err)
		}
		assertNoScratch(t, u.work)
		for rel, hash := range protected {
			actual, err := files.Digest(filepath.Join(u.root, rel))
			changed := step == "install" && rel == "emulator/emu.exe"
			if err != nil || (actual != hash) != changed {
				t.Fatalf("%s %s: %v", step, rel, err)
			}
		}
		n, err := files.Size(u.work)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s work=%d metadata=%d", step, n, provider.calls)
	}
}

func TestPromoteWindowsPaths(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	scratch, err := newScratch(parent, "test")
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(parent, "next")
	put(t, "outside/app.exe", "foreign")
	if err := scratch.promote("outside", dest); err == nil || files.Exists(dest) {
		t.Fatal("promoted unrelated directory")
	}

	src := filepath.Join(scratch.path, "runtime")
	put(t, filepath.Join(src, "app.exe"), "build")
	alias := shortTestPath(t, src)
	if alias == src {
		// Volumes without 8.3 names still exercise mixed path forms.
		alias = filepath.Join(filepath.Base(scratch.path), "runtime")
	}
	if err := scratch.promote(alias, dest); err != nil {
		t.Fatalf("promote %s: %v", alias, err)
	}
	if read(t, filepath.Join(dest, "app.exe")) != "build" {
		t.Fatal("lost build")
	}
}

func shortTestPath(t *testing.T, src string) string {
	t.Helper()
	input, err := windows.UTF16PtrFromString(src)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetShortPathName(input, &buf[0], uint32(len(buf)))
	if err != nil || n >= uint32(len(buf)) {
		t.Fatalf("short path: %v", err)
	}
	return windows.UTF16ToString(buf)
}
