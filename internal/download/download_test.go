package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keshon/portable-updater/internal/files"
	"github.com/keshon/portable-updater/internal/release"
)

func TestParallelRangesAssembledInOrder(t *testing.T) {
	data := []byte("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	var calls atomic.Int32
	server, downloader := testNetwork(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var start, end int
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end)
		time.Sleep(time.Duration((start/4)%4) * time.Millisecond)
		serveRange(w, r, data)
	})
	downloader.workers = 8
	var samples []int64
	downloader.Progress = func(a release.Asset, n int64) {
		if n < 0 || n > a.Size || len(samples) > 0 && n < samples[len(samples)-1] {
			t.Fatal(n)
		}
		samples = append(samples, n)
	}
	p := filepath.Join(t.TempDir(), "package.7z")
	if e := downloader.Fetch(context.Background(), testAsset(data, server.URL), p, io.Discard); e != nil {
		t.Fatal(e)
	}
	if len(samples) < 3 || samples[0] != 0 || samples[len(samples)-1] != int64(len(data)) {
		t.Fatal(samples)
	}
	if read(t, p) != string(data) || calls.Load() < 8 {
		t.Fatal("parallel archive order/content incorrect")
	}
	if files.Exists(p + ".chunks") {
		t.Fatal("verified temporary range files not cleaned")
	}
}

func TestOversizedRangeDoesNotPoisonResume(t *testing.T) {
	data := []byte("valid package")
	var oversized atomic.Bool
	oversized.Store(true)
	server, downloader := testNetwork(t, func(w http.ResponseWriter, r *http.Request) {
		if oversized.Load() {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(data)-1, len(data)))
			w.WriteHeader(http.StatusPartialContent)
			w.(http.Flusher).Flush()
			w.Write(append(append([]byte{}, data...), byte('!')))
			return
		}
		serveRange(w, r, data)
	})
	p := filepath.Join(t.TempDir(), "package.zip")
	asset := testAsset(data, server.URL)
	if err := downloader.Fetch(context.Background(), asset, p, io.Discard); err == nil {
		t.Fatal("oversized body accepted")
	}
	oversized.Store(false)
	if err := downloader.Fetch(context.Background(), asset, p, io.Discard); err != nil {
		t.Fatal("oversized response poisoned a later retry:", err)
	}
	if read(t, p) != string(data) {
		t.Fatal("retried package differs")
	}
}

func TestPartialRangeContinuesFromReceivedBytes(t *testing.T) {
	data := []byte("01234567")
	first := true
	server, downloader := testNetwork(t, func(w http.ResponseWriter, r *http.Request) {
		if first {
			first = false
			w.Header().Set("Content-Range", "bytes 0-3/8")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(206)
			w.Write(data[:2])
			return
		}
		serveRange(w, r, data)
	})
	p := filepath.Join(t.TempDir(), "package.7z")
	if e := downloader.Fetch(context.Background(), testAsset(data, server.URL), p, io.Discard); e != nil {
		t.Fatal(e)
	}
	if read(t, p) != string(data) {
		t.Fatal("partial response prefix was not resumed correctly")
	}
}

func testAsset(data []byte, url string) release.Asset {
	h := sha256.Sum256(data)
	return release.Asset{Name: "package.7z", URL: url, Digest: "sha256:" + hex.EncodeToString(h[:]), Size: int64(len(data))}
}

func testNetwork(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *Downloader) {
	t.Helper()
	server := httptest.NewServer(handler)
	client := server.Client()
	client.Timeout = time.Second
	t.Cleanup(server.Close)
	return server, &Downloader{Client: client, workers: 1, chunkBytes: 4}
}

func serveRange(w http.ResponseWriter, r *http.Request, data []byte) {
	var a, b int
	fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &a, &b)
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", a, b, len(data)))
	w.Header().Set("Content-Length", strconv.Itoa(b-a+1))
	w.WriteHeader(206)
	w.Write(data[a : b+1])
}

func TestDownloadResumeRetryAndChecksum(t *testing.T) {
	data := []byte("0123456789abcdef")
	attempts := 0
	server, downloader := testNetwork(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(503)
			return
		}
		serveRange(w, r, data)
	})
	asset := testAsset(data, server.URL)
	p := filepath.Join(t.TempDir(), "package.7z")
	put(t, filepath.Join(p+".chunks", chunkName(downloadRange{0, 3})+".chunk"), string(data[:4]))
	if e := downloader.Fetch(context.Background(), asset, p, io.Discard); e != nil {
		t.Fatal(e)
	}
	if read(t, p) != string(data) || attempts != 4 {
		t.Fatalf("resume/retry failed; attempts=%d", attempts)
	}
	if e := downloader.Fetch(context.Background(), asset, p, io.Discard); e != nil {
		t.Fatal(e)
	}
	if attempts != 4 {
		t.Fatal("verified cache downloaded again")
	}
}

func TestDownloadRejectsWrongRangeAndChecksum(t *testing.T) {
	data := []byte("01234567")
	t.Run("wrong range", func(t *testing.T) {
		server, downloader := testNetwork(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-3/999")
			w.WriteHeader(206)
			w.Write([]byte("0123"))
		})
		p := filepath.Join(t.TempDir(), "package.7z")
		if e := downloader.Fetch(context.Background(), testAsset(data, server.URL), p, io.Discard); e == nil {
			t.Fatal("wrong range accepted")
		}
		if files.Exists(p) {
			t.Fatal("failed download marked complete")
		}
	})
	t.Run("wrong digest", func(t *testing.T) {
		server, downloader := testNetwork(t, func(w http.ResponseWriter, r *http.Request) { serveRange(w, r, []byte("abcdefgh")) })
		p := filepath.Join(t.TempDir(), "package.7z")
		if e := downloader.Fetch(context.Background(), testAsset(data, server.URL), p, io.Discard); e == nil {
			t.Fatal("wrong digest accepted")
		}
		if files.Exists(p) {
			t.Fatal("bad digest marked complete")
		}
	})
}

func TestStalledDownloadIsBounded(t *testing.T) {
	server, downloader := testNetwork(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", "bytes 0-3/4")
		w.WriteHeader(206)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	downloader.Client.Timeout = 50 * time.Millisecond
	p := filepath.Join(t.TempDir(), "package.7z")
	start := time.Now()
	if e := downloader.Fetch(context.Background(), testAsset([]byte("0123"), server.URL), p, io.Discard); e == nil {
		t.Fatal("stall accepted")
	}
	if time.Since(start) > time.Second {
		t.Fatal("stall exceeded retry bound")
	}
	if files.Exists(p) {
		t.Fatal("incomplete download accepted")
	}
}
func put(t *testing.T, p, s string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(s), 0644); e != nil {
		t.Fatal(e)
	}
}
func read(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
