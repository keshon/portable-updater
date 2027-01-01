package files

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func tarFixture(t *testing.T, headers ...tar.Header) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "package.tar.gz")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, h := range headers {
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err = tw.Write(make([]byte, h.Size)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, closeFile := range []func() error{tw.Close, gz.Close, f.Close} {
		if err := closeFile(); err != nil {
			t.Fatal(err)
		}
	}
	return name
}

func TestTarGzipSafety(t *testing.T) {
	file := tar.Header{Name: "./bin/tool", Size: 4, Mode: 0755}
	src := tarFixture(t, file)
	if err := ExtractLimit(src, t.TempDir(), 4); err != nil {
		t.Fatal(err)
	}
	if err := ExtractLimit(src, t.TempDir(), 3); err == nil {
		t.Fatal("size limit ignored")
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Truncate(src, info.Size()-4); err != nil {
		t.Fatal(err)
	}
	if err = Extract(src, t.TempDir()); err == nil {
		t.Fatal("truncated gzip trailer accepted")
	}

	link := func(name, target string) tar.Header {
		return tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: target}
	}
	for name, headers := range map[string][]tar.Header{
		"escape":         {{Name: "../escape"}},
		"absolute":       {{Name: "/escape"}},
		"duplicate":      {file, file},
		"device":         {{Name: "device", Typeflag: tar.TypeChar}},
		"hardlink":       {{Name: "hard", Typeflag: tar.TypeLink, Linkname: "bin/tool"}},
		"external":       {link("lib.so", "../lib.so.1")},
		"absolute link":  {link("lib.so", "/tmp/lib.so.1")},
		"dangling":       {link("lib.so", "lib.so.1")},
		"cycle":          {link("lib.so", "lib.so.1"), link("lib.so.1", "lib.so")},
		"directory":      {link("lib.so", "lib.so.1"), {Name: "lib.so.1/", Typeflag: tar.TypeDir}},
		"link as parent": {link("lib.so", "lib.so.1"), {Name: "lib.so.1"}, {Name: "lib.so/child"}},
		"link collision": {link("lib.so", "lib.so.1"), {Name: "lib.so"}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := Extract(tarFixture(t, headers...), t.TempDir()); err == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
}

func TestLibraryChain(t *testing.T) {
	src := tarFixture(t, tar.Header{Name: "lib.so", Typeflag: tar.TypeSymlink, Linkname: "lib.so.1"}, tar.Header{Name: "lib.so.1", Typeflag: tar.TypeSymlink, Linkname: "lib.so.1.2"}, tar.Header{Name: "lib.so.1.2", Mode: 0644, Size: 7})
	root := t.TempDir()
	err := Extract(src, root)
	if runtime.GOOS != "linux" {
		if err == nil {
			t.Fatal("links allowed outside Linux")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidateTree(root); err != nil {
		t.Fatal(err)
	}
	if size, err := RuntimeSize(root); err != nil || size != 7 {
		t.Fatal(size, err)
	}
	if _, err := Join(root, "lib.so"); err == nil {
		t.Fatal("writable link")
	}
	p, err := RuntimePath(root, "lib.so")
	if err != nil {
		t.Fatal(err)
	}
	before, err := RuntimeDigest(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("lib.so.1.2", p); err != nil {
		t.Fatal(err)
	}
	after, err := RuntimeDigest(p)
	if err != nil || before == after {
		t.Fatal("retarget was not detected", err)
	}
}
